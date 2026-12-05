package docSigning

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"github.com/ubavic/bas-celik/v2/internal/logger"
	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// newTestWizard builds a wizard with two vendors (so that it waits on the
// first step) and returns the status messages shown to the user.
func newTestWizard(t *testing.T) *[]string {
	t.Helper()

	logger.DisableLog()
	test.NewApp()

	gWizard = nil
	t.Cleanup(func() { gWizard = nil })

	var messages []string
	translate := func(key string, _ ...any) string { return key }

	InitSignWizard(
		test.NewWindow(container.NewVBox()),
		translate,
		[]pkcs11.CardVendor{pkcs11.CardVendorPosta, pkcs11.CardVendorHalcom},
		func(msg string) { messages = append(messages, msg) },
	)

	return &messages
}

func namedCerts(t *testing.T, opts ...certOptions) []pkcs11.NamedCert {
	t.Helper()

	certs := make([]pkcs11.NamedCert, len(opts))
	for i, o := range opts {
		certs[i] = pkcs11.NamedCert{Id: []byte{byte(i + 1)}, Certificate: newCert(t, o)}
	}

	return certs
}

// fakeStep is a step whose completion result is set by the test.
type fakeStep struct{ result *stepError }

func (f *fakeStep) activate() *fyne.Container { return container.NewVBox() }
func (f *fakeStep) complete() *stepError      { return f.result }
func (f *fakeStep) revert()                   {}

func TestCertStepSimilarCertificatesCanBeToldApart(t *testing.T) {
	newTestWizard(t)

	same := certOptions{subject: "Petar Petrović", issuer: "Test CA"}
	gWizard.certs = namedCerts(t, same, same)

	step := &certStep{}
	step.activate()

	// Choosing the second one must select the second one, not the first
	// certificate that has the same text.
	step.certSelect.SetSelectedIndex(1)
	if gWizard.selectedCertIdx != 1 {
		t.Errorf("selectedCertIdx = %d, want 1", gWizard.selectedCertIdx)
	}

	step.certSelect.SetSelected(step.certSelect.Options[0])
	if gWizard.selectedCertIdx != 0 {
		t.Errorf("selectedCertIdx = %d, want 0", gWizard.selectedCertIdx)
	}
}

func TestCertStepSingleCertificateIsPreselected(t *testing.T) {
	newTestWizard(t)

	gWizard.certs = namedCerts(t, certOptions{subject: "Petar"})
	gWizard.nextBtn.Disable()

	(&certStep{}).activate()

	if gWizard.selectedCertIdx != 0 {
		t.Errorf("selectedCertIdx = %d, want 0", gWizard.selectedCertIdx)
	}
	if gWizard.nextBtn.Disabled() {
		t.Error("Next should be enabled when the only certificate is selected")
	}
}

func TestCertStepSeveralCertificatesNeedAnExplicitChoice(t *testing.T) {
	newTestWizard(t)

	gWizard.certs = namedCerts(t, certOptions{subject: "Petar"}, certOptions{subject: "Marko"})
	gWizard.nextBtn.Disable()

	step := &certStep{}
	step.activate()

	if gWizard.selectedCertIdx != -1 {
		t.Errorf("nothing should be preselected, selectedCertIdx = %d", gWizard.selectedCertIdx)
	}
	if gWizard.nextBtn.Disabled() == false {
		t.Error("Next must stay disabled until a certificate is chosen")
	}
	if step.complete() == nil {
		t.Error("the step must not complete without a choice")
	}

	step.certSelect.SetSelectedIndex(1)
	if gWizard.nextBtn.Disabled() {
		t.Error("Next should be enabled after choosing")
	}
	if step.complete() != nil {
		t.Error("the step should complete after a choice")
	}
}

func TestCertStepKeepsTheChoiceWhenUserComesBack(t *testing.T) {
	newTestWizard(t)

	gWizard.certs = namedCerts(t, certOptions{subject: "Petar"}, certOptions{subject: "Marko"}, certOptions{subject: "Ana"})

	step := &certStep{}
	step.activate()
	step.certSelect.SetSelectedIndex(2)
	step.complete() // Leaves the select disabled, as going forward does.

	step.activate() // Back from the signing step.

	if gWizard.selectedCertIdx != 2 {
		t.Errorf("the choice was lost: selectedCertIdx = %d, want 2", gWizard.selectedCertIdx)
	}
	if step.certSelect.SelectedIndex() != 2 {
		t.Errorf("the select shows index %d, want 2", step.certSelect.SelectedIndex())
	}
	if step.certSelect.Disabled() {
		t.Error("the select must be usable again")
	}
}

func TestModuleStepKeepsTheChoiceWhenUserComesBack(t *testing.T) {
	newTestWizard(t)

	step := gWizard.steps[0].(*moduleStep)
	step.moduleSelect.SetSelectedIndex(1)

	step.activate()

	if gWizard.selectedVendorIdx != 1 || step.moduleSelect.SelectedIndex() != 1 {
		t.Errorf("the choice was lost: selectedVendorIdx = %d, shown = %d",
			gWizard.selectedVendorIdx, step.moduleSelect.SelectedIndex())
	}
}

func TestModuleStepPreselectsTheFirstVendor(t *testing.T) {
	newTestWizard(t)

	if gWizard.selectedVendorIdx != 0 {
		t.Errorf("selectedVendorIdx = %d, want 0", gWizard.selectedVendorIdx)
	}
}

func TestGoNextStaysOnAStepThatIsNotReady(t *testing.T) {
	newTestWizard(t)

	gWizard.selectedVendorIdx = -1 // Nothing selected.
	steps := len(gWizard.steps)

	gWizard.goNext()

	if len(gWizard.steps) != steps {
		t.Errorf("the wizard advanced from a step that isn't ready: %d steps, want %d", len(gWizard.steps), steps)
	}
}

func TestGoNextShowsAndKeepsTheErrorOfAFailedStep(t *testing.T) {
	messages := newTestWizard(t)

	gWizard.appendStep(&fakeStep{result: &stepError{msg: "xmlSign.signError", err: errors.New("boom")}})
	steps := len(gWizard.steps)

	gWizard.goNext()

	if len(gWizard.steps) != steps {
		t.Error("the wizard advanced from a step that failed")
	}
	if len(*messages) != 1 || (*messages)[0] != "xmlSign.signError" {
		t.Errorf("status messages = %q, want the translated error", *messages)
	}
}

func TestGoNextAdvancesFromACompletedStep(t *testing.T) {
	newTestWizard(t)

	gWizard.appendStep(&fakeStep{}) // Index 1, completes successfully.
	steps := len(gWizard.steps)

	gWizard.goNext()

	if len(gWizard.steps) != steps+1 {
		t.Errorf("expected the next step to be added, got %d steps", len(gWizard.steps))
	}
}

func newSlotStep(t *testing.T) *slotStep {
	t.Helper()

	newTestWizard(t)

	step := &slotStep{}
	gWizard.appendStep(step) // No session yet, so no background listing.
	step.loadGen = 1

	return step
}

func TestSlotStepShowsSlots(t *testing.T) {
	step := newSlotStep(t)

	step.applySlots(1, []uint{10, 20}, []string{"Reader A", "Reader B"}, nil, 0, false)

	if !slices.Equal(step.slotSelect.Options, []string{"Reader A", "Reader B"}) {
		t.Errorf("options = %q", step.slotSelect.Options)
	}
	if gWizard.selectedSlotIdx != 0 || gWizard.nextBtn.Disabled() {
		t.Errorf("the first slot should be selected: idx=%d, Next disabled=%v", gWizard.selectedSlotIdx, gWizard.nextBtn.Disabled())
	}
	if step.slotSelect.Disabled() || step.refreshButton.Disabled() {
		t.Error("the controls must be usable after loading")
	}
}

func TestSlotStepIdenticalReadersCanBeToldApart(t *testing.T) {
	step := newSlotStep(t)

	step.applySlots(1, []uint{10, 20}, []string{"Reader", "Reader"}, nil, 0, false)

	step.slotSelect.SetSelectedIndex(1)
	if gWizard.selectedSlotIdx != 1 {
		t.Errorf("selectedSlotIdx = %d, want 1", gWizard.selectedSlotIdx)
	}
}

func TestSlotStepKeepsThePreviousSlotAfterReload(t *testing.T) {
	step := newSlotStep(t)

	// The order changed: the slot the user had chosen (20) moved to the front.
	step.applySlots(1, []uint{20, 10}, []string{"Reader B", "Reader A"}, nil, 20, true)

	if gWizard.selectedSlotIdx != 0 || gWizard.slotIds[gWizard.selectedSlotIdx] != 20 {
		t.Errorf("slot 20 should stay selected, selectedSlotIdx = %d", gWizard.selectedSlotIdx)
	}

	// The previous slot is gone: fall back to the first.
	step.applySlots(1, []uint{10, 30}, []string{"Reader A", "Reader C"}, nil, 20, true)

	if gWizard.selectedSlotIdx != 0 {
		t.Errorf("selectedSlotIdx = %d, want 0", gWizard.selectedSlotIdx)
	}
}

func TestSlotStepReportsAnError(t *testing.T) {
	step := newSlotStep(t)
	messages := &[]string{}
	gWizard.onStatusMsg = func(m string) { *messages = append(*messages, m) }

	step.applySlots(1, []uint{10}, []string{"Reader A"}, nil, 0, false)
	step.applySlots(1, nil, nil, errors.New("device error"), 0, false)

	if len(*messages) != 1 || !strings.Contains((*messages)[0], "error.noReader") || !strings.Contains((*messages)[0], "device error") {
		t.Errorf("status messages = %q, want one naming the problem", *messages)
	}
	if len(step.slotSelect.Options) != 0 || gWizard.selectedSlotIdx != -1 || len(gWizard.slotIds) != 0 {
		t.Error("slots of the failed listing must not be kept")
	}
	if !gWizard.nextBtn.Disabled() {
		t.Error("Next must be disabled without a slot")
	}
	if step.refreshButton.Disabled() {
		t.Error("the user must be able to try again")
	}
}

func TestSlotStepReportsNoSlots(t *testing.T) {
	step := newSlotStep(t)
	messages := &[]string{}
	gWizard.onStatusMsg = func(m string) { *messages = append(*messages, m) }

	step.applySlots(1, nil, nil, nil, 0, false)

	if len(*messages) != 1 || (*messages)[0] != "error.noReader" {
		t.Errorf("status messages = %q, want error.noReader", *messages)
	}
}

func TestSlotStepDropsStaleResults(t *testing.T) {
	step := newSlotStep(t)
	step.loadGen = 2 // A newer listing was started.

	step.applySlots(1, []uint{10}, []string{"Reader A"}, nil, 0, false)

	if len(step.slotSelect.Options) != 0 || gWizard.selectedSlotIdx != -1 {
		t.Error("the result of an outdated listing was applied")
	}
}

func TestSlotStepDropsResultsAfterTheUserLeft(t *testing.T) {
	step := newSlotStep(t)
	gWizard.appendStep(&fakeStep{}) // The user moved on.

	step.applySlots(1, []uint{10}, []string{"Reader A"}, nil, 0, false)

	if len(step.slotSelect.Options) != 0 || gWizard.selectedSlotIdx != -1 {
		t.Error("a result was applied to a step the user has left")
	}
}

func TestSlotStepResultAfterTheWizardIsGone(t *testing.T) {
	step := newSlotStep(t)
	gWizard = nil // The window was closed.

	step.applySlots(1, []uint{10}, []string{"Reader A"}, nil, 0, false) // Must not panic.
}

func TestIsCurrent(t *testing.T) {
	newTestWizard(t)

	first := gWizard.steps[0]
	second := &fakeStep{}
	gWizard.appendStep(second)

	if gWizard.isCurrent(first) || !gWizard.isCurrent(second) {
		t.Error("only the last step is current")
	}

	gWizard.removeLastStep()
	if !gWizard.isCurrent(first) || gWizard.isCurrent(second) {
		t.Error("the first step is current again")
	}
}

func TestPinEntrySubmitsOnEnter(t *testing.T) {
	newTestWizard(t)

	login := &loginStep{}
	gWizard.appendStep(login)
	steps := len(gWizard.steps)

	// Nothing typed: Enter does nothing.
	login.pinEntry.OnSubmitted("")
	if len(gWizard.steps) != steps {
		t.Fatal("Enter without a PIN must not proceed")
	}

	// Typing a PIN enables Next; Enter then behaves like clicking it. With
	// no session the step isn't ready, which is also not an advance.
	login.pinEntry.SetText("1234")
	if gWizard.nextBtn.Disabled() {
		t.Fatal("Next should be enabled once a PIN is typed")
	}
	login.pinEntry.OnSubmitted("1234")

	if len(gWizard.steps) != steps || login.pinEntry.Text != "1234" {
		t.Error("without a session the login must not start")
	}
}
