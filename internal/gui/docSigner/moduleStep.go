package docSigning

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// moduleStep lets the user choose the PKCS#11 module (the card vendor).
type moduleStep struct {
	w      *SignWizard
	picker *widget.Select
}

func newModuleStep(w *SignWizard) *moduleStep {
	names := make([]string, len(w.env.vendors))
	for i, v := range w.env.vendors {
		names[i] = v.String()
	}

	m := &moduleStep{w: w}

	m.picker = widget.NewSelect(names, nil)
	m.picker.PlaceHolder = w.t("xmlSign.step.selectModule")
	m.picker.OnChanged = func(_ string) {
		w.setReady(m.picker.SelectedIndex() >= 0)
	}

	return m
}

func (m *moduleStep) view() fyne.CanvasObject {
	return container.New(layout.NewVBoxLayout(), m.picker)
}

// oneWay: with a single module the step can't be returned to, as there is
// nothing to choose.
func (m *moduleStep) oneWay() bool {
	return len(m.w.env.vendors) == 1
}

func (m *moduleStep) enter(_ direction) {
	if m.oneWay() {
		m.picker.Disable() // Only shows which module is used.
	} else {
		m.picker.Enable()
	}

	if m.picker.SelectedIndex() < 0 && len(m.w.env.vendors) > 0 {
		m.picker.SetSelectedIndex(0)
	}

	m.w.setReady(m.picker.SelectedIndex() >= 0)
}

func (m *moduleStep) leave(to direction) {
	if to == forward {
		m.picker.Disable()
	}
}

func (m *moduleStep) advance() *stepError {
	idx := m.picker.SelectedIndex()
	if idx < 0 {
		return notReady()
	}

	next, err := m.w.stepAfterModule(m.w.env.vendors[idx])
	if err != nil {
		return err
	}

	m.w.push(next)

	return nil
}

// stepAfterModule opens a session for the module of the vendor and returns the
// step that follows the module step.
func (w *SignWizard) stepAfterModule(vendor pkcs11.CardVendor) (step, *stepError) {
	session, err := w.env.openSession(vendor)
	if err != nil {
		return nil, &stepError{"xmlSign.signError", fmt.Errorf("getting PKCS#11 session: %w", err)}
	}

	return newSlotStep(w, vendor, session), nil
}
