package docSigning

import (
	"errors"
	"testing"
	"time"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// newLoginHarness creates a wizard with one module and moves it to the login
// step.
func newLoginHarness(t *testing.T, configure func(*fakeToken)) (*harness, *loginStep, *fakeToken) {
	t.Helper()

	var token *fakeToken

	h := newConfiguredHarness(t, func(h *harness) {
		token = &fakeToken{
			slotIds:   []uint{10},
			slotNames: []string{"Reader"},
			pin:       testPin,
			certs:     namedCerts(t, certOptions{subject: "Petar", issuer: "CA"}),
		}
		if configure != nil {
			configure(token)
		}
		h.tokens[vendor] = token
	}, vendor)

	return h, h.goToLogin(), token
}

func TestLoginStepIsNotReadyWithoutAPin(t *testing.T) {
	h, login, _ := newLoginHarness(t, nil)

	if !h.w.nextBtn.Disabled() {
		t.Error("Next must be disabled until a PIN is typed")
	}

	login.pinEntry.SetText("1")
	if h.w.nextBtn.Disabled() {
		t.Error("Next should be usable with a PIN")
	}

	login.pinEntry.SetText("")
	if !h.w.nextBtn.Disabled() {
		t.Error("Next must be disabled again when the PIN is erased")
	}
}

func TestLoginStepLogsInAndOffersTheCertificates(t *testing.T) {
	h, login, token := newLoginHarness(t, nil)

	h.types(testPin)
	h.clickNext()

	cert, ok := h.w.current().(*certStep)
	if !ok {
		t.Fatalf("the current step is %T, want the certificates", h.w.current())
	}
	if len(token.logins) != 1 || token.logins[0] != testPin || token.loginSlots[0] != 10 {
		t.Errorf("logins = %q on slots %v, want one with the PIN on slot 10", token.logins, token.loginSlots)
	}
	if !token.loggedIn {
		t.Error("the token must stay logged in for signing")
	}
	if len(cert.certs) != 1 || cert.session != tokenSession(token) {
		t.Error("the certificate step must get the certificates and the open session")
	}
	if h.w.busy || h.w.backBtn.Disabled() {
		t.Error("the user must be able to go back")
	}
	if !login.pinEntry.Disabled() || login.pinWarning.Visible() || login.errLabel.Visible() {
		t.Error("the login step must be frozen and quiet when left")
	}
}

func TestLoginStepIsBusyWhileLoggingIn(t *testing.T) {
	h, login, _ := newLoginHarness(t, nil)
	h.types(testPin)

	h.hold = true
	h.clickNext()

	if !h.w.busy || !h.w.backBtn.Disabled() || !h.w.nextBtn.Disabled() {
		t.Errorf("busy=%v, Back disabled=%v, Next disabled=%v; want the navigation locked",
			h.w.busy, h.w.backBtn.Disabled(), h.w.nextBtn.Disabled())
	}
	if !login.pinEntry.Disabled() || login.pinEntry.Text == testPin {
		t.Error("the PIN must be hidden and not editable while it is checked")
	}

	h.flush()

	if h.w.busy {
		t.Error("still busy after the login finished")
	}
}

func TestLoginStepShowsWhyTheLoginFailedAndAllowsAnotherTry(t *testing.T) {
	tests := []struct {
		name   string
		cause  error
		msgKey string
	}{
		{"wrong PIN", pkcs11.ErrPinIncorrect, "xmlSign.pinIncorrect"},
		{"locked PIN", pkcs11.ErrPinLocked, "xmlSign.pinLocked"},
		{"PIN of a wrong length", pkcs11.ErrPinLenRange, "xmlSign.pinLength"},
		{"expired PIN", pkcs11.ErrPinExpired, "xmlSign.pinExpired"},
		{"other failure", errors.New("device error"), "xmlSign.loginError"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, login, token := newLoginHarness(t, func(f *fakeToken) { f.loginErr = tt.cause })

			h.types(testPin)
			h.clickNext()

			if h.w.current() != login {
				t.Fatal("the wizard moved on after a failed login")
			}
			if !login.errLabel.Visible() || login.errLabel.Text != tt.msgKey {
				t.Errorf("error = %q (visible %v), want %q", login.errLabel.Text, login.errLabel.Visible(), tt.msgKey)
			}
			if login.pinEntry.Disabled() || login.pinEntry.Text != "" {
				t.Error("the PIN entry must be empty and usable for another try")
			}
			if h.w.busy || h.w.backBtn.Disabled() {
				t.Error("the user must be able to go back")
			}
			if !h.w.nextBtn.Disabled() {
				t.Error("Next must wait for a new PIN")
			}

			// The next try works.
			token.loginErr = nil
			h.types(testPin)
			h.clickNext()

			if _, ok := h.w.current().(*certStep); !ok {
				t.Errorf("the current step is %T, want the certificates after a good PIN", h.w.current())
			}
		})
	}
}

func TestLoginStepLogsOutWhenThereIsNothingToSignWith(t *testing.T) {
	expired := certOptions{subject: "Petar", issuer: "CA", notBefore: time.Now().Add(-2 * time.Hour), notAfter: time.Now().Add(-time.Hour)}

	tests := []struct {
		name   string
		config func(*fakeToken)
		msgKey string
	}{
		{"certificates can't be read", func(f *fakeToken) { f.certsErr = errors.New("read error") }, "crypto.noCertFound"},
		{"no certificates", func(f *fakeToken) { f.certs = nil }, "crypto.noCertFound"},
		{"only expired certificates", func(f *fakeToken) { f.certs = namedCerts(t, expired) }, "xmlSign.noValidCert"},
		{"only CA certificates", func(f *fakeToken) {
			f.certs = namedCerts(t, certOptions{subject: "CA", issuer: "CA", isCA: true})
		}, "xmlSign.noValidCert"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, login, token := newLoginHarness(t, tt.config)

			h.types(testPin)
			h.clickNext()

			if h.w.current() != login || login.errLabel.Text != tt.msgKey {
				t.Errorf("current = %T, error = %q; want the login with %q", h.w.current(), login.errLabel.Text, tt.msgKey)
			}
			if token.loggedIn {
				t.Error("the keys must not stay unlocked when the user is told that nothing works")
			}
		})
	}
}

func TestLoginStepOnlyOffersCertificatesThatCanSign(t *testing.T) {
	expired := certOptions{subject: "Old", issuer: "CA", notBefore: time.Now().Add(-2 * time.Hour), notAfter: time.Now().Add(-time.Hour)}

	h, _, _ := newLoginHarness(t, func(f *fakeToken) {
		f.certs = namedCerts(t,
			certOptions{subject: "CA", issuer: "CA", isCA: true},
			expired,
			certOptions{subject: "Petar", issuer: "CA"},
		)
	})

	h.types(testPin)
	h.clickNext()

	cert := h.w.current().(*certStep)
	if len(cert.certs) != 1 || cert.certs[0].Certificate.Subject.CommonName != "Petar" {
		t.Errorf("offered %d certificates, want only Petar's", len(cert.certs))
	}
}

func TestLoginStepSubmitsOnEnter(t *testing.T) {
	h, login, token := newLoginHarness(t, nil)

	// Nothing typed: Enter does nothing.
	login.pinEntry.OnSubmitted("")
	if len(token.logins) != 0 {
		t.Fatal("Enter without a PIN must not log in")
	}

	h.types(testPin)
	login.pinEntry.OnSubmitted(testPin)

	if _, ok := h.w.current().(*certStep); !ok || len(token.logins) != 1 {
		t.Errorf("Enter should behave as Next: current = %T, logins = %d", h.w.current(), len(token.logins))
	}
}

func TestLoginStepEnterIsIgnoredWhileLoggingIn(t *testing.T) {
	h, login, token := newLoginHarness(t, nil)
	h.types(testPin)

	h.hold = true
	h.clickNext()
	login.pinEntry.OnSubmitted(login.pinEntry.Text)

	if len(token.logins) != 1 {
		t.Errorf("logins = %d, want a second Enter to be ignored", len(token.logins))
	}
}

func TestLoginStepLogsOutAndStartsOverWhenUserComesBack(t *testing.T) {
	h, login, token := newLoginHarness(t, nil)
	h.types(testPin)
	h.clickNext() // At the certificates.
	closes := token.closes

	h.clickBack()

	if h.w.current() != login {
		t.Fatalf("the current step is %T, want the login", h.w.current())
	}
	if token.loggedIn || token.closes != closes+1 {
		t.Errorf("loggedIn = %v, closes = %d; want the session closed once", token.loggedIn, token.closes-closes)
	}
	if login.pinEntry.Text != "" || login.pinEntry.Disabled() || !login.pinWarning.Visible() {
		t.Error("the form must be fresh: empty, usable, with the warning")
	}
	if !h.w.nextBtn.Disabled() {
		t.Error("Next must wait for the PIN")
	}
}

func TestLoginStepClosesTheSessionWhenLeftBackward(t *testing.T) {
	h, _, token := newLoginHarness(t, nil)
	closes := token.closes

	h.clickBack() // To the slot step.

	if token.closes != closes+1 {
		t.Error("going back from the login must close the session")
	}
}

func TestClosingTheWizardLogsOutFromAnyStep(t *testing.T) {
	h, _, token := newLoginHarness(t, nil)
	h.types(testPin)
	h.clickNext() // The login step is below the certificates now.

	if !token.loggedIn {
		t.Fatal("expected to be logged in")
	}

	h.w.close()

	if token.loggedIn {
		t.Error("the token stayed logged in after the wizard was closed")
	}
}

func TestLoginResultAfterTheWizardIsClosedChangesNothing(t *testing.T) {
	h, _, token := newLoginHarness(t, nil)
	h.types(testPin)

	h.hold = true
	h.clickNext()
	h.w.close()

	h.flush() // Must not panic or push the certificates.

	if len(h.w.stack) != 0 {
		t.Errorf("steps = %q after the wizard was closed", h.stepsOf())
	}
	if token.loggedIn {
		t.Error("closing the wizard must have logged out")
	}
}
