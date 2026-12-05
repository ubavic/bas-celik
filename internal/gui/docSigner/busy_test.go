package docSigning

import (
	"strings"
	"testing"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

func TestBeginBusyDisablesNavigation(t *testing.T) {
	newTestWizard(t)

	gWizard.nextBtn.Enable()
	gWizard.backBtn.Enable()

	gWizard.beginBusy()

	if !gWizard.busy || !gWizard.nextBtn.Disabled() || !gWizard.backBtn.Disabled() {
		t.Errorf("busy=%v, Next disabled=%v, Back disabled=%v; want all true",
			gWizard.busy, gWizard.nextBtn.Disabled(), gWizard.backBtn.Disabled())
	}
}

func TestBusyWizardIgnoresNavigation(t *testing.T) {
	newTestWizard(t)

	gWizard.appendStep(&fakeStep{}) // Index 1, can be completed and left.
	steps := len(gWizard.steps)

	gWizard.beginBusy()

	// Even if something enables the buttons while busy, as a stray OnChanged
	// handler could, the wizard must not move.
	gWizard.nextBtn.Enable()
	gWizard.backBtn.Enable()

	gWizard.goNext()
	if len(gWizard.steps) != steps {
		t.Errorf("goNext moved the wizard while busy: %d steps, want %d", len(gWizard.steps), steps)
	}

	gWizard.goBack()
	if len(gWizard.steps) != steps {
		t.Errorf("goBack moved the wizard while busy: %d steps, want %d", len(gWizard.steps), steps)
	}
}

func TestWizardNavigatesAgainAfterBusy(t *testing.T) {
	newTestWizard(t)

	gWizard.appendStep(&fakeStep{})
	steps := len(gWizard.steps)

	gWizard.beginBusy()
	gWizard.endBusy()

	if gWizard.busy {
		t.Fatal("still busy after endBusy")
	}

	gWizard.goNext()
	if len(gWizard.steps) != steps+1 {
		t.Errorf("goNext should work again: %d steps, want %d", len(gWizard.steps), steps+1)
	}
}

func TestEndBusyLeavesTheButtonsToTheCaller(t *testing.T) {
	newTestWizard(t)

	gWizard.beginBusy()
	gWizard.endBusy()

	if !gWizard.nextBtn.Disabled() || !gWizard.backBtn.Disabled() {
		t.Error("endBusy must not enable buttons by itself: the step decides which ones apply")
	}
}

func newSignStep(t *testing.T) (*signStep, *[]string) {
	t.Helper()

	messages := newTestWizard(t)

	step := &signStep{}
	gWizard.appendStep(step)

	return step, messages
}

func TestSignStepBusyPeriod(t *testing.T) {
	step, _ := newSignStep(t)

	step.begin()

	if !gWizard.busy || !gWizard.backBtn.Disabled() || !gWizard.nextBtn.Disabled() || !step.signBtn.Disabled() {
		t.Errorf("signing must lock the wizard: busy=%v, Back disabled=%v, Next disabled=%v, Sign disabled=%v",
			gWizard.busy, gWizard.backBtn.Disabled(), gWizard.nextBtn.Disabled(), step.signBtn.Disabled())
	}

	step.finish()

	if gWizard.busy {
		t.Error("still busy after finish")
	}
	if gWizard.backBtn.Disabled() {
		t.Error("the user must be able to go Back after signing")
	}
	if !gWizard.nextBtn.Disabled() {
		t.Error("Next stays disabled on the last step")
	}
	if step.signBtn.Disabled() {
		t.Error("the user must be able to sign another file")
	}
}

func TestSignStepFailEndsTheBusyPeriodAndReports(t *testing.T) {
	step, messages := newSignStep(t)

	step.begin()
	step.fail(errTest("token removed"))

	if gWizard.busy || step.signBtn.Disabled() || gWizard.backBtn.Disabled() {
		t.Error("a failure must give the controls back")
	}
	if len(*messages) != 1 || !strings.Contains((*messages)[0], "xmlSign.signError") || !strings.Contains((*messages)[0], "token removed") {
		t.Errorf("status messages = %q, want the signing error", *messages)
	}
}

func TestSignStepWithoutCertificateFailsInsteadOfPanicking(t *testing.T) {
	step, messages := newSignStep(t)
	gWizard.certs = nil
	gWizard.selectedCertIdx = -1

	step.begin()
	step.signAsync([]byte("<a/>"), "a.xml") // Must not panic or start signing.

	if gWizard.busy || len(*messages) != 1 {
		t.Errorf("busy=%v, messages=%q; want the busy period ended with one error", gWizard.busy, *messages)
	}
}

func TestSignStepFinishAfterTheWizardIsGone(t *testing.T) {
	step, _ := newSignStep(t)
	step.begin()

	gWizard = nil // The window was closed while signing.

	step.finish() // Must not panic.
	step.fail(errTest("late"))
}

func TestSignStepOpenFileLocksTheWizardUntilTheDialogEnds(t *testing.T) {
	step, _ := newSignStep(t)
	gWizard.certs = []pkcs11.NamedCert{}

	step.openFile() // Shows the file dialog and returns.

	if !gWizard.busy || !gWizard.backBtn.Disabled() {
		t.Error("the wizard must be locked while the file dialog is open")
	}

	// Going Back is ignored.
	steps := len(gWizard.steps)
	gWizard.goBack()
	if len(gWizard.steps) != steps {
		t.Error("the signing step was left while a file dialog was open")
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }
