package pkcs11

import (
	"crypto/x509"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/miekg/pkcs11"

	"github.com/ubavic/bas-celik/v2/internal/logger"
)

type NamedCert struct {
	Id          []byte
	Certificate *x509.Certificate
}

// moduleContext is a loaded PKCS#11 module.
//
// Modules are initialized without CKF_OS_LOCKING_OK and many of them are not
// thread-safe, so every call into ctx is made with mu held. This is what
// serializes the sessions that share a module, e.g. two smartbox sessions of
// the same vendor, or a slot refresh racing with a signature in the wizard.
// mu also guards the state of every PkcsModuleSession of the module.
type moduleContext struct {
	mu     sync.Mutex
	ctx    *pkcs11.Ctx
	closed bool // set by Deinit; ctx must not be used afterwards

	path string // as given by the caller, for messages
	key  string // moduleKey(path); immutable
}

// wrapper around pkcs11.SessionHandle
// caches module certificates
//
// A session must be obtained with GetPkcsSession and is safe for concurrent
// use: its methods are serialized per module.
type PkcsModuleSession struct {
	module  *moduleContext
	session pkcs11.SessionHandle
	certs   []NamedCert
}

var gModuleContextsMu sync.Mutex
var gModuleContexts map[CardVendor]*moduleContext

var ErrNilPkcsContext = fmt.Errorf("nil PKCS#11 context")
var ErrInvalidPkcsSession = fmt.Errorf("invalid PKCS#11 session")
var ErrNoUsableCertificates = fmt.Errorf("no usable certificates")
var ErrModuleClosed = fmt.Errorf("PKCS#11 module is closed")

var (
	ErrPinIncorrect = errors.New("incorrect PIN")
	ErrPinLocked    = errors.New("PIN is locked")
	ErrPinLenRange  = errors.New("PIN length is out of range")
	ErrPinExpired   = errors.New("PIN has expired")
)

func loginError(err error) error {
	var pkcsErr pkcs11.Error

	var reason error
	if errors.As(err, &pkcsErr) {
		switch uint(pkcsErr) {
		case pkcs11.CKR_PIN_INCORRECT:
			reason = ErrPinIncorrect
		case pkcs11.CKR_PIN_LOCKED:
			reason = ErrPinLocked
		case pkcs11.CKR_PIN_LEN_RANGE:
			reason = ErrPinLenRange
		case pkcs11.CKR_PIN_EXPIRED:
			reason = ErrPinExpired
		}
	}

	if reason == nil {
		return fmt.Errorf("failed to login to smart card: %w", err)
	}

	return fmt.Errorf("failed to login to smart card: %w: %w", reason, err)
}

func isPkcsError(err error, code uint) bool {
	var pkcsErr pkcs11.Error
	return errors.As(err, &pkcsErr) && uint(pkcsErr) == code
}

func init() {
	gModuleContexts = make(map[CardVendor]*moduleContext)
}

func GetLoadedVendors() []CardVendor {
	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	vendors := make([]CardVendor, 0, len(gModuleContexts))
	for v, m := range gModuleContexts {
		if m != nil && m.ctx != nil {
			vendors = append(vendors, v)
		}
	}
	return vendors
}

// Deinit closes and unloads all modules. It waits for the operations that are
// in progress; operations started afterwards fail with ErrModuleClosed instead
// of using the destroyed module. It is safe to call more than once.
func Deinit() {
	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	for _, m := range gModuleContexts {
		if m == nil {
			continue
		}

		m.mu.Lock()

		if !m.closed {
			slots, _ := m.ctx.GetSlotList(true)
			for _, s := range slots {
				m.ctx.CloseAllSessions(s)
			}

			if err := m.ctx.Finalize(); err != nil {
				logger.Error(fmt.Errorf("finalizing module `%s`: %w", m.path, err))
			}

			m.ctx.Destroy()
			m.closed = true
		}

		m.mu.Unlock()
	}

	clear(gModuleContexts)
}

func (pm *PkcsModuleSession) lockModule() (func(), error) {
	if pm == nil || pm.module == nil || pm.module.ctx == nil {
		return nil, ErrNilPkcsContext
	}

	pm.module.mu.Lock()

	if pm.module.closed {
		pm.module.mu.Unlock()
		return nil, ErrModuleClosed
	}

	return pm.module.mu.Unlock, nil
}

// moduleKey identifies the library file behind a module path, so that
// different spellings of the same path (relative, with "..", through a
// symlink, differing in case on Windows) are recognized as one module.
func moduleKey(path string) string {
	key := filepath.Clean(path)

	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}

	if resolved, err := filepath.EvalSymlinks(key); err == nil {
		key = resolved
	}

	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}

	return key
}

// LoadModules loads the PKCS#11 modules and returns the vendors that are
// available afterwards. Vendors that fail to load are left out and described
// in the returned error, so a partial result comes with a non-nil error.
//
//   - Vendors that point to the same library (the same file, also through
//     a symlink or a different spelling of the path) share one module. A
//     library can be initialized only once per process.
//   - It can be called repeatedly. A vendor that is already loaded from the
//     same library is reported as loaded and its module is kept; a vendor that
//     is loaded from another library is an error. Modules are replaced only
//     after Deinit.
func LoadModules(modulePaths []ModulePath) ([]CardVendor, error) {
	var loadedVendors []CardVendor
	var errs []error

	var foundVendor []CardVendor
	for _, mp := range modulePaths {
		if slices.Contains(foundVendor, mp.Vendor) {
			return nil, fmt.Errorf("duplicate vendor found: %s (`%s`)", mp.Vendor, mp.Path)
		}
		foundVendor = append(foundVendor, mp.Vendor)
	}

	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	byKey := make(map[string]*moduleContext)
	for _, m := range gModuleContexts {
		if m != nil {
			byKey[m.key] = m
		}
	}

	for _, mp := range modulePaths {
		if mp.Path == "" {
			errs = append(errs, fmt.Errorf("empty module path for vendor %s", mp.Vendor))
			continue
		}

		key := moduleKey(mp.Path)

		if existing := gModuleContexts[mp.Vendor]; existing != nil {
			if existing.key == key {
				loadedVendors = append(loadedVendors, mp.Vendor)
			} else {
				errs = append(errs, fmt.Errorf(
					"vendor %s is already loaded from `%s`, can't load `%s`",
					mp.Vendor, existing.path, mp.Path,
				))
			}
			continue
		}

		m, shared := byKey[key]
		if !shared {
			pkcsCtx := pkcs11.New(mp.Path)
			if pkcsCtx == nil {
				errs = append(errs, fmt.Errorf("loading module `%s`", mp.Path))
				continue
			}

			if err := pkcsCtx.Initialize(); err != nil {
				pkcsCtx.Destroy()
				errs = append(errs, fmt.Errorf("initializing module `%s`: %w", mp.Path, err))
				continue
			}

			m = &moduleContext{ctx: pkcsCtx, path: mp.Path, key: key}
			byKey[key] = m
		}

		gModuleContexts[mp.Vendor] = m
		loadedVendors = append(loadedVendors, mp.Vendor)
	}

	return loadedVendors, errors.Join(errs...)
}

func GetPkcsSession(vendor CardVendor) (*PkcsModuleSession, error) {
	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	m, ok := gModuleContexts[vendor]
	if !ok || m == nil {
		return nil, fmt.Errorf("module context not found")
	}

	return &PkcsModuleSession{module: m}, nil
}

func (pm *PkcsModuleSession) ListSlots() ([]uint, []string, error) {
	unlock, err := pm.lockModule()
	if err != nil {
		return nil, nil, err
	}
	defer unlock()

	ctx := pm.module.ctx

	slots, err := ctx.GetSlotList(true)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get slot list: %w", err)
	}

	slotIds := make([]uint, 0, len(slots))
	slotNames := make([]string, 0, len(slots))

	for _, slot := range slots {
		info, err := ctx.GetSlotInfo(slot)
		if err != nil {
			continue
		}

		// some modules (looking at you NetSet) don't properly set SlotInfo flags
		// therefore this should be more reliable way to check if slot has token
		_, err = ctx.GetTokenInfo(slot)
		if err != nil {
			continue
		}

		slotIds = append(slotIds, slot)
		slotNames = append(slotNames, info.SlotDescription)
	}

	return slotIds, slotNames, nil
}

func (pm *PkcsModuleSession) OpenSessionAndLogin(pin string, slotId int) error {
	unlock, err := pm.lockModule()
	if err != nil {
		return err
	}
	defer unlock()

	ctx := pm.module.ctx

	if slotId < 0 {
		return fmt.Errorf("invalid slot id: %d", slotId)
	}

	_ = pm.closeSessionLocked()

	session, err := ctx.OpenSession(uint(slotId), pkcs11.CKF_SERIAL_SESSION|pkcs11.CKF_RW_SESSION)
	if err != nil {
		return fmt.Errorf("failed to open PKCS#11 session: %w", err)
	}

	err = ctx.Login(session, pkcs11.CKU_USER, pin)

	if isPkcsError(err, pkcs11.CKR_USER_ALREADY_LOGGED_IN) {
		err = ctx.Logout(session)
		if err != nil {
			ctx.CloseSession(session)
			return fmt.Errorf("failed to end the existing login: %w", err)
		}

		err = ctx.Login(session, pkcs11.CKU_USER, pin)
	}

	if err != nil {
		ctx.CloseSession(session)
		return loginError(err)
	}

	pm.session = session

	return nil
}

const findObjectsBatchSize = 8

// findObjects expects the module lock to be held.
func (pm *PkcsModuleSession) findObjects(template []*pkcs11.Attribute) (objects []pkcs11.ObjectHandle, err error) {
	ctx := pm.module.ctx

	err = ctx.FindObjectsInit(pm.session, template)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize object search: %w", err)
	}

	defer func() {
		finalErr := ctx.FindObjectsFinal(pm.session)
		if finalErr != nil {
			objects = nil
			err = errors.Join(err, fmt.Errorf("failed to finalize object search: %w", finalErr))
		}
	}()

	for {
		batch, _, findErr := ctx.FindObjects(pm.session, findObjectsBatchSize)
		if findErr != nil {
			return nil, fmt.Errorf("failed to find objects: %w", findErr)
		}

		objects = append(objects, batch...)

		if len(batch) < findObjectsBatchSize {
			return objects, nil
		}
	}
}

type rawCertificate struct {
	id    []byte
	value []byte
}

// getRawCertificates reads all certificate objects visible in the session.
//
// The returned error is non-nil only if the search itself failed. Objects
// whose attributes can't be read are skipped and reported in the second
// result, so that one broken object doesn't hide the usable ones.
// It expects the module lock to be held.
func (pm *PkcsModuleSession) getRawCertificates() ([]rawCertificate, []error, error) {
	ctx := pm.module.ctx

	searchTemplate := []*pkcs11.Attribute{
		pkcs11.NewAttribute(pkcs11.CKA_CLASS, pkcs11.CKO_CERTIFICATE),
	}

	getTemplate := []*pkcs11.Attribute{
		pkcs11.NewAttribute(pkcs11.CKA_ID, nil),
		pkcs11.NewAttribute(pkcs11.CKA_VALUE, nil),
	}

	objects, err := pm.findObjects(searchTemplate)
	if err != nil {
		return nil, nil, err
	}

	raws := make([]rawCertificate, 0, len(objects))
	var skipped []error
	for _, object := range objects {
		attr, err := ctx.GetAttributeValue(pm.session, object, getTemplate)
		if err != nil {
			skipped = append(skipped, fmt.Errorf("reading certificate object %d: %w", object, err))
			continue
		}

		if len(attr) < 2 {
			skipped = append(skipped, fmt.Errorf("reading certificate object %d: got %d attributes, expected 2", object, len(attr)))
			continue
		}

		raws = append(raws, rawCertificate{id: attr[0].Value, value: attr[1].Value})
	}

	return raws, skipped, nil
}

// GetCertificates returns the certificates found on the token.
//
// Certificates that can't be read or parsed are skipped and logged, so one
// broken object doesn't prevent the use of the others. An error is returned
// only if the search itself fails, or if the token holds certificates but none
// of them is usable (ErrNoUsableCertificates). A token without any
// certificate objects yields an empty list and no error.
//
// The result is cached until the session is closed. Only successful results
// are cached, and the caller gets its own copy of the slice.
func (pm *PkcsModuleSession) GetCertificates() ([]NamedCert, error) {
	unlock, err := pm.lockModule()
	if err != nil {
		return nil, err
	}
	defer unlock()

	if pm.session == 0 {
		return nil, ErrInvalidPkcsSession
	}

	if len(pm.certs) > 0 {
		return slices.Clone(pm.certs), nil
	}

	raws, skipped, err := pm.getRawCertificates()
	if err != nil {
		return nil, err
	}

	certs, err := parseCertificates(raws, skipped)
	if err != nil {
		return nil, err
	}

	pm.certs = certs

	return slices.Clone(certs), nil
}

// parseCertificates parses the raw certificates and applies the skipping
// rules documented on GetCertificates. The skipped argument holds failures
// that happened earlier, while reading the objects.
func parseCertificates(raws []rawCertificate, skipped []error) ([]NamedCert, error) {
	certs := make([]NamedCert, 0, len(raws))
	for _, raw := range raws {
		cert, err := x509.ParseCertificate(raw.value)
		if err != nil {
			skipped = append(skipped, fmt.Errorf("parsing certificate %x: %w", raw.id, err))
			continue
		}

		certs = append(certs, NamedCert{Certificate: cert, Id: raw.id})
	}

	for _, skippedErr := range skipped {
		logger.Error(fmt.Errorf("skipping certificate: %w", skippedErr))
	}

	if len(certs) == 0 && len(skipped) > 0 {
		return nil, fmt.Errorf("%w: %w", ErrNoUsableCertificates, errors.Join(skipped...))
	}

	return certs, nil
}

func (pm *PkcsModuleSession) SignDigest(certId []byte, sha256digest []byte) ([]byte, error) {
	unlock, err := pm.lockModule()
	if err != nil {
		return nil, err
	}
	defer unlock()

	ctx := pm.module.ctx

	if pm.session == 0 {
		return nil, ErrInvalidPkcsSession
	}

	objects, err := pm.findObjects([]*pkcs11.Attribute{
		pkcs11.NewAttribute(pkcs11.CKA_CLASS, pkcs11.CKO_PRIVATE_KEY),
		pkcs11.NewAttribute(pkcs11.CKA_ID, certId),
	})
	if err != nil {
		return nil, fmt.Errorf("private key search: %w", err)
	}

	if len(objects) == 0 {
		return nil, fmt.Errorf("no private key found")
	}

	mech := []*pkcs11.Mechanism{
		pkcs11.NewMechanism(pkcs11.CKM_RSA_PKCS, nil),
	}

	err = ctx.SignInit(pm.session, mech, objects[0])
	if err != nil {
		return nil, fmt.Errorf("sign initialization: %w", err)
	}

	pkcsMessage := []byte{
		0x30, 0x31,
		0x30, 0x0d,
		0x06, 0x09,
		0x60, 0x86, 0x48, 0x01, 0x65, 0x03, 0x04, 0x02, 0x01,
		0x05, 0x00,
		0x04, 0x20,
	}
	pkcsMessage = append(pkcsMessage, sha256digest...)

	sig, err := ctx.Sign(pm.session, pkcsMessage)
	if err != nil {
		return nil, fmt.Errorf("signing message: %w", err)
	}

	return sig, nil
}

// CloseSession logs out and closes the current session, if there is one, and
// drops everything that was cached from it. It is safe to call repeatedly;
// calling it without an open session is a no-op.
func (pm *PkcsModuleSession) CloseSession() error {
	unlock, err := pm.lockModule()
	if err != nil {
		return err
	}
	defer unlock()

	return pm.closeSessionLocked()
}

func (pm *PkcsModuleSession) closeSessionLocked() error {
	ctx := pm.module.ctx

	if pm.session == 0 {
		pm.certs = nil
		return nil
	}

	session := pm.session

	pm.session = 0
	pm.certs = nil

	err1 := ctx.Logout(session)
	err2 := ctx.CloseSession(session)

	return errors.Join(err1, err2)
}
