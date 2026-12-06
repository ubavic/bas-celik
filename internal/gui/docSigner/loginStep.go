package docSigning

import (
	"errors"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/logger"
	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// loginStep asks for the PIN and logs in to the token. It owns the open
// session: it is opened by this step, and closed when the user comes back to the
// step, goes back from it, or when the wizard is closed.
type loginStep struct {
	w       *SignWizard
	vendor  pkcs11.CardVendor
	session tokenSession
	slotId  int

	pinEntry   *widget.Entry
	pinWarning *widget.Label
	errLabel   *widget.Label
}

func newLoginStep(w *SignWizard, vendor pkcs11.CardVendor, session tokenSession, slotId int) *loginStep {
	l := &loginStep{w: w, vendor: vendor, session: session, slotId: slotId}

	l.pinEntry = widget.NewPasswordEntry()
	l.pinEntry.PlaceHolder = w.t("xmlSign.step.login")
	l.pinEntry.OnChanged = func(pin string) {
		w.setReady(pin != "")
	}
	l.pinEntry.OnSubmitted = func(_ string) {
		if w.isCurrent(l) {
			w.goNext()
		}
	}

	l.pinWarning = widget.NewLabel(w.t("xmlSign.pinWarning"))
	l.pinWarning.Importance = widget.DangerImportance

	l.errLabel = widget.NewLabel("")

	return l
}

func (l *loginStep) oneWay() bool { return false }

func (l *loginStep) view() fyne.CanvasObject {
	return container.New(layout.NewVBoxLayout(), l.pinEntry, l.pinWarning, l.errLabel)
}

func (l *loginStep) enter(from direction) {
	if from == backward {
		l.logout()
	}

	l.pinEntry.SetText("")
	l.pinEntry.Enable()

	l.pinWarning.Show()

	l.errLabel.SetText("")
	l.errLabel.Hide()

	l.w.setReady(false)
}

func (l *loginStep) leave(to direction) {
	switch to {
	case forward:
		l.errLabel.Hide()
		l.pinWarning.Hide()
	default:
		l.logout()
	}
}

func (l *loginStep) logout() {
	if err := l.session.CloseSession(); err != nil {
		logger.Error(err)
	}
}

func (l *loginStep) advance() *stepError {
	pin := l.pinEntry.Text
	if pin == "" {
		return notReady()
	}

	l.w.beginBusy()

	l.pinEntry.SetText("XXXXXXXX") // Hides the length of the PIN while it's checked.
	l.pinEntry.Disable()
	l.errLabel.Hide()

	var (
		certs   []pkcs11.NamedCert
		failure *loginFailure
	)

	l.w.env.async(
		// The PKCS#11 calls are slow, so they stay off the UI goroutine.
		func() { certs, failure = loginAndListCertificates(l.session, pin, l.slotId, l.vendor) },
		func() { l.loggedIn(certs, failure) },
	)

	return nil
}

// loggedIn handles the result of the login.
func (l *loginStep) loggedIn(certs []pkcs11.NamedCert, failure *loginFailure) {
	if !l.w.isCurrent(l) {
		return
	}

	l.w.endBusy()

	if failure != nil {
		logger.Error(failure.cause)

		l.errLabel.SetText(l.w.t(failure.msgKey))
		l.errLabel.Show()

		l.pinEntry.Enable()
		l.pinEntry.SetText("")

		return
	}

	l.w.push(newCertStep(l.w, l.session, certs))
}

type loginFailure struct {
	msgKey string
	cause  error
}

// loginAndListCertificates logs in to the token and returns the certificates
// that can be used for signing. If it fails after the login succeeded, it logs
// out again, so that the keys aren't left unlocked while the user is told that
// nothing worked.
func loginAndListCertificates(session tokenSession, pin string, slotId int, vendor pkcs11.CardVendor) ([]pkcs11.NamedCert, *loginFailure) {
	err := session.OpenSessionAndLogin(pin, slotId)
	if err != nil {
		return nil, &loginFailure{msgKey: loginErrorKey(err), cause: err}
	}

	fail := func(msgKey string, cause error) ([]pkcs11.NamedCert, *loginFailure) {
		if closeErr := session.CloseSession(); closeErr != nil {
			logger.Error(closeErr)
		}
		return nil, &loginFailure{msgKey: msgKey, cause: cause}
	}

	certs, err := session.GetCertificates()
	if err != nil {
		return fail("crypto.noCertFound", err)
	}

	if len(certs) == 0 {
		return fail("crypto.noCertFound", errors.New("the token holds no certificates"))
	}

	candidates := signingCandidates(certs, vendor, time.Now())
	if len(candidates) == 0 {
		return fail("xmlSign.noValidCert", errors.New("the token holds no valid certificate for signing"))
	}

	return candidates, nil
}
