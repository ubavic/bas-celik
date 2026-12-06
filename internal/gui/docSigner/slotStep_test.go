package docSigning

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

const vendor = pkcs11.CardVendorPosta

// newSlotHarness creates a wizard with one module, so that it starts with the
// slot step, on a token that has the given readers.
func newSlotHarness(t *testing.T, ids []uint, names []string) (*harness, *slotStep, *fakeToken) {
	t.Helper()

	var token *fakeToken

	h := newConfiguredHarness(t, func(h *harness) {
		token = &fakeToken{slotIds: ids, slotNames: names, pin: testPin}
		h.tokens[vendor] = token
	}, vendor)

	step, ok := h.w.current().(*slotStep)
	if !ok {
		t.Fatalf("the current step is %T, want the slot step", h.w.current())
	}

	return h, step, token
}

func TestSlotStepListsTheSlotsWhenEntered(t *testing.T) {
	h, step, _ := newSlotHarness(t, []uint{10, 20}, []string{"Reader A", "Reader B"})

	if !slices.Equal(step.slotSelect.Options, []string{"Reader A", "Reader B"}) {
		t.Errorf("options = %q", step.slotSelect.Options)
	}
	if step.slotSelect.SelectedIndex() != 0 || h.w.nextBtn.Disabled() {
		t.Errorf("the first slot should be selected: idx=%d, Next disabled=%v", step.slotSelect.SelectedIndex(), h.w.nextBtn.Disabled())
	}
	if step.slotSelect.Disabled() || step.refreshButton.Disabled() {
		t.Error("the controls must be usable after loading")
	}
}

func TestSlotStepIsNotReadyWhileLoading(t *testing.T) {
	h, step, _ := newSlotHarness(t, []uint{10}, []string{"Reader"})

	h.hold = true
	step.refreshButton.OnTapped()

	if !h.w.nextBtn.Disabled() || !step.slotSelect.Disabled() || !step.refreshButton.Disabled() {
		t.Error("the controls must be disabled while the slots are being listed")
	}

	h.flush()

	if h.w.nextBtn.Disabled() || step.slotSelect.Disabled() || step.refreshButton.Disabled() {
		t.Error("the controls must be usable again")
	}
}

func TestSlotStepIdenticalReadersCanBeToldApart(t *testing.T) {
	h, step, _ := newSlotHarness(t, []uint{10, 20}, []string{"Reader", "Reader"})

	step.slotSelect.SetSelectedIndex(1)
	h.clickNext()

	login := h.w.current().(*loginStep)
	if login.slotId != 20 {
		t.Errorf("slotId = %d, want 20, the second reader", login.slotId)
	}
}

func TestSlotStepKeepsThePreviousSlotAfterRefresh(t *testing.T) {
	_, step, token := newSlotHarness(t, []uint{10, 20}, []string{"Reader A", "Reader B"})
	step.slotSelect.SetSelectedIndex(1) // Reader B, slot 20.

	// The order changes: the chosen slot moves to the front.
	token.slotIds, token.slotNames = []uint{20, 10}, []string{"Reader B", "Reader A"}
	step.refreshButton.OnTapped()

	if step.slotSelect.SelectedIndex() != 0 || step.slotIds[0] != 20 {
		t.Errorf("slot 20 should stay selected, selected = %d of %v", step.slotSelect.SelectedIndex(), step.slotIds)
	}

	// The chosen slot is gone: fall back to the first.
	token.slotIds, token.slotNames = []uint{10, 30}, []string{"Reader A", "Reader C"}
	step.refreshButton.OnTapped()

	if step.slotSelect.SelectedIndex() != 0 {
		t.Errorf("selected = %d, want 0", step.slotSelect.SelectedIndex())
	}
}

func TestSlotStepReportsAnErrorAndRecovers(t *testing.T) {
	h, step, token := newSlotHarness(t, []uint{10}, []string{"Reader"})

	token.slotsErr = errors.New("device error")
	step.refreshButton.OnTapped()

	if len(h.status) != 1 || !strings.Contains(h.status[0], "error.noReader") || !strings.Contains(h.status[0], "device error") {
		t.Errorf("status messages = %q, want one naming the problem", h.status)
	}
	if len(step.slotSelect.Options) != 0 || len(step.slotIds) != 0 || step.slotSelect.SelectedIndex() != -1 {
		t.Error("slots of the failed listing must not be kept")
	}
	if !h.w.nextBtn.Disabled() {
		t.Error("Next must be disabled without a slot")
	}
	if step.refreshButton.Disabled() {
		t.Error("the user must be able to try again")
	}

	token.slotsErr = nil
	step.refreshButton.OnTapped()

	if len(step.slotSelect.Options) != 1 || h.w.nextBtn.Disabled() {
		t.Error("the step must recover when the listing works again")
	}
}

func TestSlotStepReportsNoSlots(t *testing.T) {
	h, step, _ := newSlotHarness(t, nil, nil)

	if len(h.status) != 1 || h.status[0] != "error.noReader" {
		t.Errorf("status messages = %q, want error.noReader", h.status)
	}
	if !h.w.nextBtn.Disabled() || !step.slotSelect.Disabled() {
		t.Error("nothing can be chosen without slots")
	}
}

func TestSlotStepDropsTheResultOfAnOutdatedListing(t *testing.T) {
	h, step, token := newSlotHarness(t, []uint{10}, []string{"Initial"})

	h.hold = true

	token.slotNames = []string{"Old"}
	step.refreshButton.OnTapped() // Lists "Old", result held.

	token.slotNames = []string{"New"}
	step.refreshButton.OnTapped() // Lists "New", result held.

	// The results arrive in the wrong order: the outdated one comes last.
	pending := h.pending
	h.pending, h.hold = nil, false
	pending[1]()
	pending[0]()

	if !slices.Equal(step.slotSelect.Options, []string{"New"}) {
		t.Errorf("options = %q, want only the result of the latest listing", step.slotSelect.Options)
	}
}

func TestSlotStepDropsTheResultAfterTheUserLeft(t *testing.T) {
	h := newHarness(t, twoVendors...)
	h.clickNext()
	step := h.w.current().(*slotStep)

	h.hold = true
	h.token(pkcs11.CardVendorPosta).slotNames = []string{"Changed"}
	step.refreshButton.OnTapped()

	// While the listing runs, Back stays usable.
	h.clickBack()
	h.flush()

	if slices.Contains(step.slotSelect.Options, "Changed") {
		t.Error("a result was applied to a step the user has left")
	}
}

func TestSlotStepDropsTheResultAfterTheWizardIsClosed(t *testing.T) {
	h, step, _ := newSlotHarness(t, []uint{10}, []string{"Reader"})

	h.hold = true
	step.refreshButton.OnTapped()
	h.w.close()
	statuses := len(h.status)

	h.flush() // Must not panic.

	if len(h.status) != statuses {
		t.Error("a closed wizard showed a message")
	}
}

func TestSlotStepAdvancesToTheLoginOfTheChosenSlot(t *testing.T) {
	h, step, token := newSlotHarness(t, []uint{10, 20}, []string{"Reader A", "Reader B"})

	step.slotSelect.SetSelectedIndex(1)
	h.clickNext()

	login, ok := h.w.current().(*loginStep)
	if !ok {
		t.Fatalf("the current step is %T, want the login step", h.w.current())
	}
	if login.slotId != 20 || login.vendor != vendor || login.session != tokenSession(token) {
		t.Errorf("login = slot %d, vendor %v; want slot 20 of the same module", login.slotId, login.vendor)
	}
	if !step.slotSelect.Disabled() || !step.refreshButton.Disabled() {
		t.Error("the slot choice can be changed after moving on")
	}
}

func TestSlotStepListsAgainAndKeepsTheChoiceWhenUserComesBack(t *testing.T) {
	h, step, token := newSlotHarness(t, []uint{10, 20}, []string{"Reader A", "Reader B"})
	step.slotSelect.SetSelectedIndex(1)
	h.clickNext()
	listings := token.listings

	h.clickBack()

	if token.listings != listings+1 {
		t.Errorf("listings = %d, want the tokens to be listed again", token.listings)
	}
	if step.slotSelect.SelectedIndex() != 1 || step.slotSelect.Disabled() || h.w.nextBtn.Disabled() {
		t.Errorf("selected = %d, disabled = %v, Next disabled = %v; want the choice kept and usable",
			step.slotSelect.SelectedIndex(), step.slotSelect.Disabled(), h.w.nextBtn.Disabled())
	}
}
