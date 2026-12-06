package docSigning

import (
	"image/color"
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/logger"
	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// slotStep lets the user choose the reader (slot) with the token.
type slotStep struct {
	w       *SignWizard
	vendor  pkcs11.CardVendor
	session tokenSession

	slotSelect    *widget.Select
	refreshButton *widget.Button

	// slotIds are the ids of the listed slots, in the order of the options.
	slotIds []uint

	// loadGen identifies the most recent slot listing. Only that one may
	// update the step; older ones finish late and are dropped.
	loadGen int
}

func newSlotStep(w *SignWizard, vendor pkcs11.CardVendor, session tokenSession) *slotStep {
	s := &slotStep{w: w, vendor: vendor, session: session}

	s.slotSelect = widget.NewSelect(nil, nil)
	s.slotSelect.PlaceHolder = w.t("xmlSign.step.selectSlot")
	s.slotSelect.OnChanged = func(_ string) {
		w.setReady(s.selected() >= 0)
	}

	s.refreshButton = widget.NewButton(w.t("xmlSign.refresh"), s.loadSlots)

	return s
}

func (s *slotStep) oneWay() bool { return false }

func (s *slotStep) view() fyne.CanvasObject {
	minWidthSpacer := canvas.NewRectangle(color.Transparent)
	minWidthSpacer.SetMinSize(fyne.NewSize(500, 0))

	stackContainer := container.NewStack(minWidthSpacer, s.slotSelect)

	return container.New(layout.NewHBoxLayout(), stackContainer, s.refreshButton)
}

// selected returns the index of the chosen slot in slotIds, or -1.
func (s *slotStep) selected() int {
	idx := s.slotSelect.SelectedIndex()
	if idx >= len(s.slotIds) {
		return -1
	}

	return idx
}

// enter lists the slots again each time, because the tokens may have changed
// while the user was away.
func (s *slotStep) enter(_ direction) {
	s.loadSlots()
}

func (s *slotStep) leave(to direction) {
	if to == forward {
		s.slotSelect.Disable()
		s.refreshButton.Disable()
	}
}

// loadSlots lists the slots in the background.
func (s *slotStep) loadSlots() {
	var previousId uint
	idx := s.selected()
	hasPrevious := idx >= 0
	if hasPrevious {
		previousId = s.slotIds[idx]
	}

	s.loadGen++
	gen := s.loadGen

	s.slotSelect.Disable()
	s.refreshButton.Disable()
	s.w.setReady(false)

	var (
		slotIds   []uint
		slotNames []string
		err       error
	)

	s.w.env.async(
		func() { slotIds, slotNames, err = s.session.ListSlots() },
		func() { s.applySlots(gen, slotIds, slotNames, err, previousId, hasPrevious) },
	)
}

// applySlots shows the result of a slot listing.
func (s *slotStep) applySlots(gen int, slotIds []uint, slotNames []string, err error, previousId uint, hasPrevious bool) {
	if !s.w.isCurrent(s) || s.loadGen != gen {
		return
	}

	s.refreshButton.Enable()

	if err != nil || len(slotIds) == 0 {
		s.slotIds = nil

		s.slotSelect.Options = nil
		s.slotSelect.ClearSelected()
		s.slotSelect.Disable()
		s.w.setReady(false)

		msg := s.w.t("error.noReader")
		if err != nil {
			logger.Error(err)
			msg += ": " + err.Error()
		}

		s.w.showStatus(msg)

		return
	}

	s.slotIds = slotIds

	s.slotSelect.Options = uniqueLabels(slotNames)
	s.slotSelect.Enable()

	selected := -1
	if hasPrevious {
		selected = slices.Index(slotIds, previousId)
	}
	if selected < 0 {
		selected = 0
	}

	s.slotSelect.SetSelectedIndex(selected)
	s.w.setReady(true)
}

func (s *slotStep) advance() *stepError {
	idx := s.selected()
	if idx < 0 {
		return notReady()
	}

	s.w.push(newLoginStep(s.w, s.vendor, s.session, int(s.slotIds[idx])))

	return nil
}
