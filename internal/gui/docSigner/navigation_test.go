package docSigning

import (
	"errors"
	"slices"
	"testing"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

var twoVendors = []pkcs11.CardVendor{pkcs11.CardVendorPosta, pkcs11.CardVendorHalcom}

// newRecordingWizard creates a wizard with two modules, which waits on the
// module step. Steps made by newStep log their hooks to the returned log.
func newRecordingWizard(t *testing.T) (*harness, *[]string, func(name string) *recordingStep) {
	t.Helper()

	h := newHarness(t, twoVendors...)

	log := &[]string{}
	newStep := func(name string) *recordingStep {
		return &recordingStep{name: name, log: log, w: h.w}
	}

	return h, log, newStep
}

func TestStartWithSeveralModulesShowsTheModuleStep(t *testing.T) {
	h := newHarness(t, twoVendors...)

	if got := h.stepsOf(); !slices.Equal(got, []string{"moduleStep"}) {
		t.Fatalf("steps = %q, want the module step only", got)
	}
	if len(h.opened) != 0 {
		t.Errorf("a session was opened before the user chose a module: %v", h.opened)
	}
	if h.w.nextBtn.Disabled() {
		t.Error("Next should be usable, the first module is preselected")
	}
	if !h.w.backBtn.Disabled() {
		t.Error("there is nothing to go back to")
	}
}

func TestStartWithOneModuleMovesOnAndShowsWhichModuleIsUsed(t *testing.T) {
	h := newHarness(t, pkcs11.CardVendorPosta)

	if got := h.stepsOf(); !slices.Equal(got, []string{"moduleStep", "slotStep"}) {
		t.Fatalf("steps = %q, want the module step above the slot step", got)
	}
	if !slices.Equal(h.opened, []pkcs11.CardVendor{pkcs11.CardVendorPosta}) {
		t.Errorf("opened modules = %v, want Posta", h.opened)
	}

	module := h.w.stack[0].step.(*moduleStep)
	if module.picker.Selected != pkcs11.CardVendorPosta.String() || !module.picker.Disabled() {
		t.Errorf("the module list shows %q, disabled = %v; want Posta, disabled",
			module.picker.Selected, module.picker.Disabled())
	}
}

func TestStartWithOneModuleOffersNoWayBackToTheModule(t *testing.T) {
	h := newHarness(t, pkcs11.CardVendorPosta)

	if !h.w.backBtn.Disabled() {
		t.Error("Back must not lead to a module that can't be chosen")
	}

	h.w.goBack()
	if got := h.stepsOf(); !slices.Equal(got, []string{"moduleStep", "slotStep"}) {
		t.Errorf("steps = %q, goBack must not remove the slot step", got)
	}

	// Further steps can be returned to, down to the slot step.
	h.clickNext()
	if h.w.backBtn.Disabled() {
		t.Fatal("Back should be usable at the login")
	}

	h.clickBack()
	if _, ok := h.w.current().(*slotStep); !ok || !h.w.backBtn.Disabled() {
		t.Errorf("the current step is %T, Back disabled = %v; want the slot step, with Back disabled",
			h.w.current(), h.w.backBtn.Disabled())
	}
}

func TestStartWithOneModuleThatFailsStaysOnTheModuleStep(t *testing.T) {
	h := newConfiguredHarness(t, func(h *harness) { h.openErr = errors.New("library failed") }, pkcs11.CardVendorPosta)

	if got := h.stepsOf(); !slices.Equal(got, []string{"moduleStep"}) {
		t.Fatalf("steps = %q, want the module step, to try again", got)
	}
	if len(h.status) != 1 || h.status[0] != "xmlSign.signError" {
		t.Errorf("status = %q, want the error shown", h.status)
	}
	if h.w.nextBtn.Disabled() {
		t.Error("Next must be usable, to try again")
	}

	// The module works now.
	h.openErr = nil
	h.clickNext()

	if got := h.stepsOf(); !slices.Equal(got, []string{"moduleStep", "slotStep"}) {
		t.Fatalf("steps = %q, want the slot step after the retry", got)
	}
	if !h.w.backBtn.Disabled() {
		t.Error("Back must not lead to the module step after the retry either")
	}
}

func TestPushLeavesTheCurrentStepForwardAndEntersTheNewOne(t *testing.T) {
	h, log, newStep := newRecordingWizard(t)

	a, b := newStep("a"), newStep("b")
	*log = nil
	h.w.push(a)
	h.w.push(b)

	want := []string{"a.enter(forward)", "a.leave(forward)", "b.enter(forward)"}
	if !slices.Equal(*log, want) {
		t.Errorf("hooks = %q, want %q", *log, want)
	}
	if !h.w.isCurrent(b) || h.w.isCurrent(a) {
		t.Error("only the pushed step is current")
	}
}

func TestGoBackRemovesTheStepAndReturnsToThePreviousOne(t *testing.T) {
	h, log, newStep := newRecordingWizard(t)

	a, b := newStep("a"), newStep("b")
	h.w.push(a)
	h.w.push(b)
	shown := len(h.w.stepsBox.Objects)
	*log = nil

	h.w.goBack()

	want := []string{"b.leave(backward)", "a.enter(backward)"}
	if !slices.Equal(*log, want) {
		t.Errorf("hooks = %q, want %q", *log, want)
	}
	if !h.w.isCurrent(a) {
		t.Error("the previous step should be current")
	}
	if len(h.w.stepsBox.Objects) != shown-1 {
		t.Errorf("the removed step is still shown: %d objects, want %d", len(h.w.stepsBox.Objects), shown-1)
	}
}

func TestBackIsUsableOnlyAfterTheFirstStep(t *testing.T) {
	h := newHarness(t, twoVendors...) // Waits on the module step.

	if !h.w.backBtn.Disabled() {
		t.Error("Back is usable on the first step")
	}

	h.clickNext()
	if h.w.backBtn.Disabled() {
		t.Error("Back should be usable after the first step")
	}

	h.clickBack()
	if !h.w.backBtn.Disabled() {
		t.Error("Back is usable on the first step again")
	}

	// Must not remove the only step.
	h.w.goBack()
	if got := h.stepsOf(); !slices.Equal(got, []string{"moduleStep"}) {
		t.Errorf("steps = %q, the first step must stay", got)
	}
}

func TestBackIsNotOfferedToAOneWayStep(t *testing.T) {
	h, log, newStep := newRecordingWizard(t)

	a, b, c := newStep("a"), newStep("b"), newStep("c")
	a.cantReturn = true
	h.w.push(a)
	h.w.push(b)

	if !h.w.backBtn.Disabled() {
		t.Error("Back leads to a step that can't be returned to")
	}

	*log = nil
	h.w.goBack()
	if !h.w.isCurrent(b) || len(*log) != 0 {
		t.Errorf("goBack returned to a one way step: hooks = %q", *log)
	}

	// Steps after it can be returned to, but only down to the one way step.
	h.w.push(c)
	if h.w.backBtn.Disabled() {
		t.Fatal("Back should lead to b")
	}

	h.clickBack()
	if !h.w.isCurrent(b) || !h.w.backBtn.Disabled() {
		t.Errorf("steps = %q, Back disabled = %v; want to be at b with Back disabled", h.stepsOf(), h.w.backBtn.Disabled())
	}
}

func TestNextFollowsTheReadinessOfTheCurrentStep(t *testing.T) {
	h, _, newStep := newRecordingWizard(t)

	a, b := newStep("a"), newStep("b")
	a.readyOnEnter = true
	h.w.push(a)

	if h.w.nextBtn.Disabled() {
		t.Error("Next should be usable: the step is ready")
	}

	// A step starts as not ready, so a step that never announces it can't be
	// advanced because of the value left by the previous one.
	h.w.push(b)
	if !h.w.nextBtn.Disabled() {
		t.Error("Next should not be usable: the new step wasn't ready")
	}

	h.w.goBack()
	if h.w.nextBtn.Disabled() {
		t.Error("Next should be usable again, as the step announces it on enter")
	}

	h.w.setReady(false)
	if !h.w.nextBtn.Disabled() {
		t.Error("Next should follow setReady(false)")
	}
}

func TestGoNextDoesNothingWhenTheStepIsNotReady(t *testing.T) {
	h, _, newStep := newRecordingWizard(t)

	a := newStep("a")
	h.w.push(a)

	h.w.goNext()

	if a.advanced != 0 {
		t.Error("a step that isn't ready was advanced")
	}
}

func TestGoNextAdvancesTheCurrentStep(t *testing.T) {
	h, _, newStep := newRecordingWizard(t)

	a, b := newStep("a"), newStep("b")
	a.readyOnEnter = true
	a.nextStep = b
	h.w.push(a)

	h.clickNext()

	if !h.w.isCurrent(b) {
		t.Errorf("steps = %q, want the next step to be pushed", h.stepsOf())
	}
}

func TestGoNextStaysAndReportsWhenTheStepFails(t *testing.T) {
	h, _, newStep := newRecordingWizard(t)

	a := newStep("a")
	a.readyOnEnter = true
	a.failure = &stepError{msg: "xmlSign.signError", err: errors.New("boom")}
	h.w.push(a)
	steps := len(h.w.stack)

	h.clickNext()

	if !h.w.isCurrent(a) || len(h.w.stack) != steps {
		t.Error("the wizard moved on from a step that failed")
	}
	if len(h.status) != 1 || h.status[0] != "xmlSign.signError" {
		t.Errorf("status messages = %q, want the translated error", h.status)
	}
}

func TestGoNextStaysSilentWhenTheStepHasNothingToSay(t *testing.T) {
	h, _, newStep := newRecordingWizard(t)

	a := newStep("a")
	a.readyOnEnter = true
	a.failure = notReady()
	h.w.push(a)

	h.clickNext()

	if len(h.status) != 0 {
		t.Errorf("status messages = %q, want none", h.status)
	}
}

func TestBusyWizardDisablesAndIgnoresNavigation(t *testing.T) {
	h, _, newStep := newRecordingWizard(t)

	a, b := newStep("a"), newStep("b")
	a.readyOnEnter, b.readyOnEnter = true, true
	h.w.push(a)
	h.w.push(b)
	steps := len(h.w.stack)

	h.w.beginBusy()

	if !h.w.busy || !h.w.nextBtn.Disabled() || !h.w.backBtn.Disabled() {
		t.Errorf("busy=%v, Next disabled=%v, Back disabled=%v; want all true",
			h.w.busy, h.w.nextBtn.Disabled(), h.w.backBtn.Disabled())
	}

	// Even if something else calls them, the wizard must not move.
	h.w.goNext()
	h.w.goBack()

	if len(h.w.stack) != steps || b.advanced != 0 {
		t.Error("the wizard navigated while busy")
	}

	// A step announcing readiness meanwhile doesn't enable Next either.
	h.w.setReady(true)
	if !h.w.nextBtn.Disabled() {
		t.Error("Next was enabled while busy")
	}
}

func TestEndBusyRestoresTheButtonsOfTheState(t *testing.T) {
	h, _, newStep := newRecordingWizard(t)

	a, b := newStep("a"), newStep("b")
	b.readyOnEnter = true
	h.w.push(a)
	h.w.push(b)

	h.w.beginBusy()
	h.w.endBusy()

	if h.w.busy || h.w.nextBtn.Disabled() || h.w.backBtn.Disabled() {
		t.Errorf("busy=%v, Next disabled=%v, Back disabled=%v; want navigation back",
			h.w.busy, h.w.nextBtn.Disabled(), h.w.backBtn.Disabled())
	}
}

func TestCloseLeavesAllStepsStartingWithTheCurrent(t *testing.T) {
	h, log, newStep := newRecordingWizard(t)

	h.w.push(newStep("a"))
	h.w.push(newStep("b"))
	h.w.push(newStep("c"))
	*log = nil

	h.w.close()

	// The module step of the harness was at the bottom.
	want := []string{"c.leave(closing)", "b.leave(closing)", "a.leave(closing)"}
	if !slices.Equal(*log, want) {
		t.Errorf("hooks = %q, want %q", *log, want)
	}
	if h.w.current() != nil {
		t.Error("steps are left after closing")
	}
}

func TestClosedWizardIgnoresEverything(t *testing.T) {
	h, log, newStep := newRecordingWizard(t)

	a := newStep("a")
	a.readyOnEnter = true
	h.w.push(a)
	h.w.close()
	*log = nil

	// Late results of background work, and stray clicks, must neither panic
	// nor bring the wizard back to life.
	h.w.push(newStep("late"))
	h.w.goNext()
	h.w.goBack()
	h.w.close()

	if len(h.w.stack) != 0 || len(*log) != 0 {
		t.Errorf("a closed wizard did something: steps=%q, hooks=%q", h.stepsOf(), *log)
	}
	if !h.w.nextBtn.Disabled() || !h.w.backBtn.Disabled() {
		t.Error("a closed wizard has usable buttons")
	}
	if h.w.isCurrent(a) {
		t.Error("no step is current in a closed wizard")
	}
}
