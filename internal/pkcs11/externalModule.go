package pkcs11

import (
	"crypto/x509"
	"errors"
	"fmt"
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

// wrapper around pkcs11.SessionHandle
// caches module certificates
type PkcsModuleSession struct {
	context *pkcs11.Ctx
	session pkcs11.SessionHandle
	certs   []NamedCert
}

var gModuleContextsMu sync.Mutex
var gModuleContexts map[CardVendor]*pkcs11.Ctx

var ErrNilPkcsContext = fmt.Errorf("nil PKCS#11 context")
var ErrInvalidPkcsSession = fmt.Errorf("invalid PKCS#11 session")
var ErrNoUsableCertificates = fmt.Errorf("no usable certificates")

func init() {
	gModuleContexts = make(map[CardVendor]*pkcs11.Ctx)
}

func GetLoadedVendors() []CardVendor {
	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	vendors := make([]CardVendor, 0, len(gModuleContexts))
	for v, ctx := range gModuleContexts {
		if ctx != nil {
			vendors = append(vendors, v)
		}
	}
	return vendors
}

func Deinit() {
	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	for _, c := range gModuleContexts {
		if c == nil {
			continue
		}

		slots, _ := c.GetSlotList(true)
		for _, s := range slots {
			c.CloseAllSessions(s)
		}

		c.Destroy()
	}
}

func LoadModules(modulePaths []ModulePath) ([]CardVendor, error) {
	var loadedVendors []CardVendor
	var errs []error

	var foundVendor []CardVendor
	for _, mp := range modulePaths {
		if slices.Contains(foundVendor, mp.Vendor) {
			return nil, fmt.Errorf("duplicate vendor found: %d %s", mp.Vendor, mp.Path)
		}
		foundVendor = append(foundVendor, mp.Vendor)
	}

	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	for _, mp := range modulePaths {
		pkcsCtx := pkcs11.New(mp.Path)
		if pkcsCtx == nil {
			errs = append(errs, fmt.Errorf("loading module `%s`", mp.Path))
			continue
		}

		err := pkcsCtx.Initialize()
		if err != nil {
			errs = append(errs, fmt.Errorf("initializing module `%s`", mp.Path))
			continue
		}

		gModuleContexts[mp.Vendor] = pkcsCtx
		loadedVendors = append(loadedVendors, mp.Vendor)
	}

	return loadedVendors, errors.Join(errs...)
}

func GetPkcsSession(vendor CardVendor) (PkcsModuleSession, error) {
	gModuleContextsMu.Lock()
	defer gModuleContextsMu.Unlock()

	var ctx *pkcs11.Ctx

	ctx, ok := gModuleContexts[vendor]
	if !ok {
		return PkcsModuleSession{}, fmt.Errorf("module context not found")
	}

	return PkcsModuleSession{context: ctx}, nil
}

func (pm *PkcsModuleSession) ListSlots() ([]uint, []string, error) {
	if pm.context == nil {
		return nil, nil, ErrNilPkcsContext
	}

	slots, err := pm.context.GetSlotList(true)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get slot list: %w", err)
	}

	slotIds := make([]uint, 0, len(slots))
	slotNames := make([]string, 0, len(slots))

	for _, slot := range slots {
		info, err := pm.context.GetSlotInfo(slot)
		if err != nil {
			continue
		}

		// some modules (looking at you NetSet) don't properly set SlotInfo flags
		// therefore this should be more reliable way to check if slot has token
		_, err = pm.context.GetTokenInfo(slot)
		if err != nil {
			continue
		}

		slotIds = append(slotIds, slot)
		slotNames = append(slotNames, info.SlotDescription)
	}

	return slotIds, slotNames, nil
}

func (pm *PkcsModuleSession) OpenSessionAndLogin(pin string, slotId int) error {
	if pm.context == nil {
		return ErrNilPkcsContext
	}

	if slotId < 0 {
		return fmt.Errorf("invalid slot id: %d", slotId)
	}

	_ = pm.CloseSession()

	session, err := pm.context.OpenSession(uint(slotId), pkcs11.CKF_SERIAL_SESSION|pkcs11.CKF_RW_SESSION)
	if err != nil {
		return fmt.Errorf("failed to open PKCS#11 session: %w", err)
	}

	err = pm.context.Login(session, pkcs11.CKU_USER, pin)
	if err != nil {
		if strings.Contains(err.Error(), "CKR_USER_ALREADY_LOGGED_IN") {
			pm.session = session
			return nil
		}

		pm.context.CloseSession(session)
		return fmt.Errorf("failed to login to smart card: %w", err)
	}

	pm.session = session

	return nil
}

const findObjectsBatchSize = 8

func (pm *PkcsModuleSession) findObjects(template []*pkcs11.Attribute) (objects []pkcs11.ObjectHandle, err error) {
	if pm.context == nil {
		return nil, ErrNilPkcsContext
	}

	err = pm.context.FindObjectsInit(pm.session, template)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize object search: %w", err)
	}

	defer func() {
		finalErr := pm.context.FindObjectsFinal(pm.session)
		if finalErr != nil {
			objects = nil
			err = errors.Join(err, fmt.Errorf("failed to finalize object search: %w", finalErr))
		}
	}()

	for {
		batch, _, findErr := pm.context.FindObjects(pm.session, findObjectsBatchSize)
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
func (pm *PkcsModuleSession) getRawCertificates() ([]rawCertificate, []error, error) {
	if pm.context == nil {
		return nil, nil, ErrNilPkcsContext
	}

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
		attr, err := pm.context.GetAttributeValue(pm.session, object, getTemplate)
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
	if pm.context == nil {
		return nil, ErrNilPkcsContext
	}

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

	if pm.context == nil {
		return nil, ErrNilPkcsContext
	}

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

	err = pm.context.SignInit(pm.session, mech, objects[0])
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

	sig, err := pm.context.Sign(pm.session, pkcsMessage)
	if err != nil {
		return nil, fmt.Errorf("signing message: %w", err)
	}

	return sig, nil
}

// CloseSession logs out and closes the current session, if there is one, and
// drops everything that was cached from it. It is safe to call repeatedly;
// calling it without an open session is a no-op.
func (pm *PkcsModuleSession) CloseSession() error {
	if pm.context == nil {
		return ErrNilPkcsContext
	}

	if pm.session == 0 {
		pm.certs = nil
		return nil
	}

	session := pm.session

	pm.session = 0
	pm.certs = nil

	err1 := pm.context.Logout(session)
	err2 := pm.context.CloseSession(session)

	return errors.Join(err1, err2)
}
