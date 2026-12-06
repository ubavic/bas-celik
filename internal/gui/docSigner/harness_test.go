package docSigning

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/test"

	"github.com/ubavic/bas-celik/v2/internal/logger"
	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

const testPin = "1234"

// fakeToken is a tokenSession that records what was done to it.
type fakeToken struct {
	slotIds   []uint
	slotNames []string
	slotsErr  error

	pin      string // The PIN it accepts.
	loginErr error
	certs    []pkcs11.NamedCert
	certsErr error
	signErr  error

	loggedIn   bool
	logins     []string // The PINs it was given.
	loginSlots []int
	closes     int
	listings   int
	signed     [][]byte
}

func (f *fakeToken) ListSlots() ([]uint, []string, error) {
	f.listings++
	return f.slotIds, f.slotNames, f.slotsErr
}

func (f *fakeToken) OpenSessionAndLogin(pin string, slotId int) error {
	f.logins = append(f.logins, pin)
	f.loginSlots = append(f.loginSlots, slotId)

	if f.loginErr != nil {
		return f.loginErr
	}
	if pin != f.pin {
		return pkcs11.ErrPinIncorrect
	}

	f.loggedIn = true

	return nil
}

func (f *fakeToken) GetCertificates() ([]pkcs11.NamedCert, error) {
	if !f.loggedIn {
		return nil, errors.New("not logged in")
	}

	return f.certs, f.certsErr
}

func (f *fakeToken) SignDigest(_ []byte, digest []byte) ([]byte, error) {
	if !f.loggedIn {
		return nil, errors.New("not logged in")
	}
	if f.signErr != nil {
		return nil, f.signErr
	}

	f.signed = append(f.signed, digest)

	return []byte("signature"), nil
}

func (f *fakeToken) CloseSession() error {
	f.closes++
	f.loggedIn = false

	return nil
}

// harness is a wizard whose environment is under the control of the test.
type harness struct {
	t *testing.T
	w *SignWizard

	status []string

	// tokens by the vendor whose module is opened. A missing one is made
	// by newToken.
	tokens  map[pkcs11.CardVendor]*fakeToken
	opened  []pkcs11.CardVendor
	openErr error

	// With hold set, the results of background work are queued instead of
	// being delivered, until flush. The work itself still runs at once.
	hold    bool
	pending []func()

	pickPending func(fyne.URIReadCloser, error)
	savePending func(fyne.URIWriteCloser, error)
	saveName    string
	picks       int
	saves       int
}

// newHarness creates a wizard for the vendors. Everything happens on the test
// goroutine: background work runs inline.
func newHarness(t *testing.T, vendors ...pkcs11.CardVendor) *harness {
	t.Helper()

	return newConfiguredHarness(t, nil, vendors...)
}

// newConfiguredHarness is newHarness for tests that have to prepare the
// environment before the wizard starts, since it already does things then.
func newConfiguredHarness(t *testing.T, configure func(*harness), vendors ...pkcs11.CardVendor) *harness {
	t.Helper()

	logger.DisableLog()
	test.NewApp()

	h := &harness{t: t, tokens: map[pkcs11.CardVendor]*fakeToken{}}
	if configure != nil {
		configure(h)
	}

	h.w = newSignWizard(&environment{
		window:  test.NewWindow(container.NewVBox()),
		t:       func(key string, _ ...any) string { return key },
		vendors: vendors,
		status:  func(msg string) { h.status = append(h.status, msg) },

		openSession: func(vendor pkcs11.CardVendor) (tokenSession, error) {
			h.opened = append(h.opened, vendor)
			if h.openErr != nil {
				return nil, h.openErr
			}

			return h.token(vendor), nil
		},

		async: func(work func(), done func()) {
			work()

			if h.hold {
				h.pending = append(h.pending, done)
				return
			}

			done()
		},

		pickFile: func(done func(fyne.URIReadCloser, error)) {
			h.picks++
			h.pickPending = done
		},

		saveFile: func(name string, done func(fyne.URIWriteCloser, error)) {
			h.saves++
			h.saveName = name
			h.savePending = done
		},
	})

	t.Cleanup(h.w.close)

	return h
}

// token returns the token behind the module of the vendor, with one reader
// and one valid certificate unless the test configured it otherwise.
func (h *harness) token(vendor pkcs11.CardVendor) *fakeToken {
	if tok, ok := h.tokens[vendor]; ok {
		return tok
	}

	tok := &fakeToken{
		slotIds:   []uint{10},
		slotNames: []string{"Reader"},
		pin:       testPin,
		certs:     namedCerts(h.t, certOptions{subject: "Petar", issuer: "CA"}),
	}
	h.tokens[vendor] = tok

	return tok
}

// flush delivers the held results.
func (h *harness) flush() {
	h.hold = false

	pending := h.pending
	h.pending = nil

	for _, done := range pending {
		done()
	}
}

func (h *harness) clickNext() {
	h.t.Helper()

	if h.w.nextBtn.Disabled() {
		h.t.Fatal("Next is disabled")
	}

	h.w.nextBtn.OnTapped()
}

func (h *harness) clickBack() {
	h.t.Helper()

	if h.w.backBtn.Disabled() {
		h.t.Fatal("Back is disabled")
	}

	h.w.backBtn.OnTapped()
}

// types enters the PIN, as the user would.
func (h *harness) types(pin string) {
	h.t.Helper()

	login, ok := h.w.current().(*loginStep)
	if !ok {
		h.t.Fatalf("the current step is %T, not the login", h.w.current())
	}

	login.pinEntry.SetText(pin)
}

// stepsOf returns the types of the steps on the stack, bottom first.
func (h *harness) stepsOf() []string {
	names := make([]string, len(h.w.stack))
	for i, e := range h.w.stack {
		names[i] = strings.TrimPrefix(fmt.Sprintf("%T", e.step), "*docSigning.")
	}

	return names
}

// goToLogin leads the wizard to the login step, with one vendor.
func (h *harness) goToLogin() *loginStep {
	h.t.Helper()

	for {
		switch cur := h.w.current().(type) {
		case *loginStep:
			return cur
		case *moduleStep, *slotStep:
			h.clickNext()
		default:
			h.t.Fatalf("the wizard is at %T, which is past the login", cur)
		}
	}
}

// goToSigning leads the wizard through all steps, with a valid PIN.
func (h *harness) goToSigning() *signStep {
	h.t.Helper()

	h.goToLogin()
	h.types(testPin)
	h.clickNext()

	if _, ok := h.w.current().(*certStep); !ok {
		h.t.Fatalf("the current step is %T, want the certificates", h.w.current())
	}

	h.clickNext()

	sign, ok := h.w.current().(*signStep)
	if !ok {
		h.t.Fatalf("the current step is %T, want the signing", h.w.current())
	}

	return sign
}

func (h *harness) lastStatus() string {
	if len(h.status) == 0 {
		return ""
	}

	return h.status[len(h.status)-1]
}

// recordingStep is a step that logs the hooks called by the wizard.
type recordingStep struct {
	name string
	log  *[]string

	// readyOnEnter is announced when the step is entered.
	readyOnEnter bool

	// cantReturn is the result of oneWay.
	cantReturn bool

	// failure is returned by advance, and nextStep is pushed by it.
	failure  *stepError
	nextStep step
	w        *SignWizard
	advanced int
}

func (r *recordingStep) oneWay() bool { return r.cantReturn }

func (r *recordingStep) view() fyne.CanvasObject {
	return container.NewVBox()
}

func (r *recordingStep) enter(from direction) {
	*r.log = append(*r.log, r.name+".enter("+from.String()+")")

	// A step that isn't ready says nothing, as real steps may.
	if r.readyOnEnter {
		r.w.setReady(true)
	}
}

func (r *recordingStep) leave(to direction) {
	*r.log = append(*r.log, r.name+".leave("+to.String()+")")
}

func (r *recordingStep) advance() *stepError {
	r.advanced++

	if r.failure != nil {
		return r.failure
	}
	if r.nextStep != nil {
		r.w.push(r.nextStep)
	}

	return nil
}

func (d direction) String() string {
	switch d {
	case forward:
		return "forward"
	case backward:
		return "backward"
	case closing:
		return "closing"
	}

	return "?"
}

// fakeFile is a file offered by the file dialog.
type fakeFile struct {
	io.Reader
	name   string
	closed bool
}

func newFakeFile(name, content string) *fakeFile {
	return &fakeFile{Reader: strings.NewReader(content), name: name}
}

func (f *fakeFile) Close() error  { f.closed = true; return nil }
func (f *fakeFile) URI() fyne.URI { return storage.NewFileURI("/documents/" + f.name) }

// fakeOutput is a file the user chose to save to.
type fakeOutput struct {
	bytes.Buffer
	writeErr error
	closed   bool
}

func (f *fakeOutput) Write(p []byte) (int, error) {
	if f.writeErr != nil {
		return 0, f.writeErr
	}

	return f.Buffer.Write(p)
}

func (f *fakeOutput) Close() error  { f.closed = true; return nil }
func (f *fakeOutput) URI() fyne.URI { return storage.NewFileURI("/documents/out.xml") }

func namedCerts(t *testing.T, opts ...certOptions) []pkcs11.NamedCert {
	t.Helper()

	certs := make([]pkcs11.NamedCert, len(opts))
	for i, o := range opts {
		certs[i] = pkcs11.NamedCert{Id: []byte{byte(i + 1)}, Certificate: newCert(t, o)}
	}

	return certs
}
