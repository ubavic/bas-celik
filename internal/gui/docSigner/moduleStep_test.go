package docSigning

import (
	"errors"
	"slices"
	"testing"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

func moduleStepOf(t *testing.T, h *harness) *moduleStep {
	t.Helper()

	step, ok := h.w.current().(*moduleStep)
	if !ok {
		t.Fatalf("the current step is %T, want the module step", h.w.current())
	}

	return step
}

func TestModuleStepOffersTheVendorsAndPreselectsTheFirst(t *testing.T) {
	h := newHarness(t, twoVendors...)
	step := moduleStepOf(t, h)

	want := []string{pkcs11.CardVendorPosta.String(), pkcs11.CardVendorHalcom.String()}
	if !slices.Equal(step.picker.Options, want) {
		t.Errorf("options = %q, want %q", step.picker.Options, want)
	}
	if step.picker.SelectedIndex() != 0 {
		t.Errorf("selected = %d, want 0", step.picker.SelectedIndex())
	}
}

func TestModuleStepOpensTheSessionOfTheChosenVendor(t *testing.T) {
	h := newHarness(t, twoVendors...)

	moduleStepOf(t, h).picker.SetSelectedIndex(1)
	h.clickNext()

	if !slices.Equal(h.opened, []pkcs11.CardVendor{pkcs11.CardVendorHalcom}) {
		t.Errorf("opened modules = %v, want only Halcom", h.opened)
	}

	slot, ok := h.w.current().(*slotStep)
	if !ok {
		t.Fatalf("the current step is %T, want the slot step", h.w.current())
	}
	if slot.vendor != pkcs11.CardVendorHalcom || slot.session != tokenSession(h.token(pkcs11.CardVendorHalcom)) {
		t.Error("the slot step must get the vendor and the session of the choice")
	}
}

func TestModuleStepFreezesWhenLeftForwardAndKeepsTheChoiceOnReturn(t *testing.T) {
	h := newHarness(t, twoVendors...)
	step := moduleStepOf(t, h)

	step.picker.SetSelectedIndex(1)
	h.clickNext()

	if !step.picker.Disabled() {
		t.Error("the choice can be changed after moving on")
	}

	h.clickBack()

	if step.picker.Disabled() {
		t.Error("the picker must be usable again")
	}
	if step.picker.SelectedIndex() != 1 {
		t.Errorf("the choice was lost: selected = %d, want 1", step.picker.SelectedIndex())
	}
	if h.w.nextBtn.Disabled() {
		t.Error("Next should be usable: there is a choice")
	}
}

func TestModuleStepStaysWhenTheSessionCannotBeOpened(t *testing.T) {
	h := newHarness(t, twoVendors...)
	step := moduleStepOf(t, h)
	h.openErr = errors.New("library failed")

	h.clickNext()

	if h.w.current() != step {
		t.Error("the wizard moved on without a session")
	}
	if step.picker.Disabled() {
		t.Error("the user must be able to choose again")
	}
	if len(h.status) != 1 || h.status[0] != "xmlSign.signError" {
		t.Errorf("status = %q, want the error shown", h.status)
	}
}
