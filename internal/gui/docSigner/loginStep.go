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

type loginStep struct {
	pinEntry   *widget.Entry
	pinWarning *widget.Label
	errLabel   *widget.Label
}

func (l *loginStep) activate() *fyne.Container {
	if l.pinEntry == nil {
		l.pinEntry = widget.NewPasswordEntry()
		l.pinEntry.PlaceHolder = gWizard.t("xmlSign.step.login")
		l.pinEntry.OnChanged = func(s string) {
			if s != "" {
				gWizard.nextBtn.Enable()
			} else {
				gWizard.nextBtn.Disable()
			}
		}
		l.pinEntry.OnSubmitted = func(_ string) {
			if gWizard.isCurrent(l) && !gWizard.nextBtn.Disabled() {
				gWizard.goNext()
			}
		}
	}

	if l.pinWarning == nil {
		l.pinWarning = widget.NewLabel(gWizard.t("xmlSign.pinWarning"))
		l.pinWarning.Importance = widget.DangerImportance
	}

	if l.errLabel == nil {
		l.errLabel = widget.NewLabel("")
	}

	gWizard.pinEntry = l.pinEntry
	l.pinEntry.SetText("")
	l.pinEntry.Enable()

	l.pinWarning.Show()

	l.errLabel.SetText("")
	l.errLabel.Hide()
	gWizard.loginErr = l.errLabel

	gWizard.nextBtn.Disable()

	return container.New(layout.NewVBoxLayout(), l.pinEntry, l.pinWarning, l.errLabel)
}

func (l *loginStep) complete() *stepError {
	if l.pinEntry == nil || l.pinEntry.Text == "" {
		return &stepError{"", nil}
	}

	slotIdx := gWizard.selectedSlotIdx
	if gWizard.session == nil || slotIdx < 0 || slotIdx >= len(gWizard.slotIds) || gWizard.selectedVendorIdx < 0 {
		return &stepError{"", nil}
	}

	// Everything the background work needs is read here, on the UI goroutine.
	pin := l.pinEntry.Text
	slotId := int(gWizard.slotIds[slotIdx])
	session := gWizard.session
	vendor := gWizard.loadedVendors[gWizard.selectedVendorIdx]

	l.pinEntry.SetText("XXXXXXXX")
	l.pinEntry.DisableableWidget.Disable()

	gWizard.nextBtn.Disable()
	gWizard.backBtn.Disable()
	if l.errLabel != nil {
		l.errLabel.Hide()
	}

	go func() {
		// The PKCS#11 calls are slow, so they stay off the Fyne goroutine;
		// only the widget updates below are queued with fyne.Do.
		certs, failure := loginAndListCertificates(session, pin, slotId, vendor)

		fyne.Do(func() {
			if gWizard == nil {
				return
			}

			if failure != nil {
				logger.Error(failure.cause)
				l.showError(gWizard.t(failure.msgKey))

				l.pinEntry.DisableableWidget.Enable()
				l.pinEntry.SetText("")
				gWizard.backBtn.Enable()
				return
			}

			gWizard.certs = certs
			if l.errLabel != nil {
				l.errLabel.Hide()
			}
			if l.pinWarning != nil {
				l.pinWarning.Hide()
			}

			gWizard.nextBtn.SetText(gWizard.t("xmlSign.next"))
			gWizard.nextBtn.Disable()
			gWizard.backBtn.Enable()

			gWizard.appendStep(&certStep{})
		})
	}()

	return nil
}

type loginFailure struct {
	msgKey string
	cause  error
}

// loginAndListCertificates logs in to the token and returns the certificates
// that can be used for signing. If it fails after the login succeeded, it logs
// out again, so that the keys aren't left unlocked while the user is told that
// nothing worked.
func loginAndListCertificates(session *pkcs11.PkcsModuleSession, pin string, slotId int, vendor pkcs11.CardVendor) ([]pkcs11.NamedCert, *loginFailure) {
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

func (l *loginStep) showError(msg string) {
	if l.errLabel == nil {
		return
	}
	l.errLabel.SetText(msg)
	l.errLabel.Show()
	l.errLabel.Refresh()
}

func (l *loginStep) revert() {
	gWizard.loginErr = nil
	gWizard.pinEntry = nil
}
