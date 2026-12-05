package docSigning

import (
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/ubavic/bas-celik/v2/internal/logger"
)

type slotStep struct {
	slotSelect    *widget.Select
	refreshButton *widget.Button

	// loadGen identifies the most recent slot listing. Only that one may
	// update the step; older ones finish late and are dropped.
	loadGen int
}

func (s *slotStep) activate() *fyne.Container {
	if s.slotSelect == nil {
		s.slotSelect = widget.NewSelect(nil, nil)
		s.slotSelect.PlaceHolder = gWizard.t("xmlSign.step.selectSlot")
		s.slotSelect.OnChanged = func(_ string) {
			idx := s.slotSelect.SelectedIndex()
			gWizard.selectedSlotIdx = idx

			if idx >= 0 {
				gWizard.nextBtn.Enable()
			} else {
				gWizard.nextBtn.Disable()
			}
		}
	}
	s.slotSelect.Disable()

	if s.refreshButton == nil {
		s.refreshButton = widget.NewButton(gWizard.t("xmlSign.refresh"), s.loadSlots)
	}
	s.refreshButton.Disable()

	s.loadSlots()

	return container.New(layout.NewHBoxLayout(), s.slotSelect, s.refreshButton)
}

// loadSlots lists the slots in the background. It must be called on the UI
// goroutine.
func (s *slotStep) loadSlots() {
	session := gWizard.session
	if session == nil {
		return
	}

	// Remember the chosen slot, to keep it selected if it is still there.
	var previousId uint
	hasPrevious := gWizard.selectedSlotIdx >= 0 && gWizard.selectedSlotIdx < len(gWizard.slotIds)
	if hasPrevious {
		previousId = gWizard.slotIds[gWizard.selectedSlotIdx]
	}

	s.loadGen++
	gen := s.loadGen

	s.slotSelect.Disable()
	s.refreshButton.Disable()
	gWizard.nextBtn.Disable()

	go func() {
		slotIds, slotNames, err := session.ListSlots()

		fyne.Do(func() {
			s.applySlots(gen, slotIds, slotNames, err, previousId, hasPrevious)
		})
	}()
}

// applySlots shows the result of a slot listing. It runs on the UI goroutine.
func (s *slotStep) applySlots(gen int, slotIds []uint, slotNames []string, err error, previousId uint, hasPrevious bool) {
	// The wizard can be gone (window closed), the user can have left the step,
	// or a newer listing can have been started.
	if gWizard == nil || s.loadGen != gen || !gWizard.isCurrent(s) {
		return
	}

	s.refreshButton.Enable()

	if err != nil || len(slotIds) == 0 {
		gWizard.slotIds = nil
		gWizard.slotNames = nil
		gWizard.selectedSlotIdx = -1

		s.slotSelect.Options = nil
		s.slotSelect.ClearSelected()
		s.slotSelect.Disable()
		gWizard.nextBtn.Disable()

		msg := gWizard.t("error.noReader")
		if err != nil {
			logger.Error(err)
			msg += ": " + err.Error()
		}

		if gWizard.onStatusMsg != nil {
			gWizard.onStatusMsg(msg)
		}

		return
	}

	gWizard.slotIds = slotIds
	gWizard.slotNames = slotNames

	// Unique labels: two identical readers must stay distinguishable.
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
}

func (s *slotStep) complete() *stepError {
	if gWizard.selectedSlotIdx < 0 || gWizard.selectedSlotIdx >= len(gWizard.slotIds) {
		return &stepError{"", nil}
	}

	s.slotSelect.DisableableWidget.Disable()
	s.refreshButton.DisableableWidget.Disable()

	return nil
}

func (s *slotStep) revert() {
	gWizard.selectedSlotIdx = -1
	gWizard.slotIds = nil
	gWizard.slotNames = nil
}
