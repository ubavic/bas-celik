package docSigning

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

type certStep struct {
	certSelect *widget.Select
}

func (c *certStep) activate() *fyne.Container {
	if c.certSelect == nil {
		gWizard.selectedCertIdx = -1

		// Labels are unique, so SelectedIndex identifies the chosen
		// certificate even when several have the same name.
		c.certSelect = widget.NewSelect(certLabels(gWizard.certs), nil)
		c.certSelect.PlaceHolder = gWizard.t("xmlSign.step.selectCert")
		c.certSelect.OnChanged = func(_ string) {
			idx := c.certSelect.SelectedIndex()
			gWizard.selectedCertIdx = idx

			if idx >= 0 {
				gWizard.nextBtn.Enable()
			} else {
				gWizard.nextBtn.Disable()
			}
		}

		// The certificate decides in whose name the document is signed, so
		// with more than one the user has to choose explicitly instead of
		// getting a default they may not notice.
		if len(c.certSelect.Options) == 1 {
			c.certSelect.SetSelectedIndex(0)
		}
	}

	// When the user comes back from the signing step, the choice stays.
	c.certSelect.Enable()

	return container.New(layout.NewVBoxLayout(), c.certSelect)
}

func (c *certStep) complete() *stepError {
	if gWizard.selectedCertIdx < 0 || gWizard.selectedCertIdx >= len(gWizard.certs) {
		return &stepError{"", nil}
	}
	c.certSelect.Disable()
	return nil
}

func (c *certStep) revert() {
	gWizard.selectedCertIdx = -1
}
