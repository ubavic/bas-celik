package docSigning

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// certStep lets the user choose the certificate to sign with.
type certStep struct {
	w       *SignWizard
	session tokenSession
	certs   []pkcs11.NamedCert

	picker *widget.Select
}

func newCertStep(w *SignWizard, session tokenSession, certs []pkcs11.NamedCert) *certStep {
	c := &certStep{w: w, session: session, certs: certs}

	c.picker = widget.NewSelect(certLabels(certs), nil)
	c.picker.PlaceHolder = w.t("xmlSign.step.selectCert")
	c.picker.OnChanged = func(_ string) {
		w.setReady(c.picker.SelectedIndex() >= 0)
	}

	return c
}

func (c *certStep) oneWay() bool { return false }

func (c *certStep) view() fyne.CanvasObject {
	return container.New(layout.NewVBoxLayout(), c.picker)
}

func (c *certStep) enter(from direction) {
	if from == forward && len(c.certs) == 1 {
		c.picker.SetSelectedIndex(0)
	}

	c.picker.Enable()

	c.w.setReady(c.picker.SelectedIndex() >= 0)
}

func (c *certStep) leave(to direction) {
	if to == forward {
		c.picker.Disable()
	}
}

func (c *certStep) advance() *stepError {
	idx := c.picker.SelectedIndex()
	if idx < 0 {
		return notReady()
	}

	c.w.push(newSignStep(c.w, c.session, c.certs[idx]))

	return nil
}
