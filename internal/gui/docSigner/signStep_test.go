package docSigning

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"fyne.io/fyne/v2"
)

const testXML = `<?xml version="1.0"?><document><a>1</a></document>`

func newSignHarness(t *testing.T) (*harness, *signStep, *fakeToken) {
	t.Helper()

	var token *fakeToken

	h := newConfiguredHarness(t, func(h *harness) {
		token = h.token(vendor)
	}, vendor)

	return h, h.goToSigning(), token
}

// pickAndSign plays the user choosing the file to sign, and returns once the
// signing has finished and the dialog for saving is open.
func pickAndSign(t *testing.T, h *harness, sign *signStep) {
	t.Helper()

	sign.signBtn.OnTapped()

	if h.pickPending == nil {
		t.Fatal("the file dialog was not opened")
	}

	h.pickPending(newFakeFile("doc.xml", testXML), nil)
}

func TestSignStepIsTheLastOne(t *testing.T) {
	h, sign, _ := newSignHarness(t)

	if !h.w.nextBtn.Disabled() {
		t.Error("there is no step after signing")
	}
	if h.w.backBtn.Disabled() || sign.signBtn.Disabled() {
		t.Error("the user can sign, or go back")
	}
}

func TestSignStepSignsAndSavesTheFile(t *testing.T) {
	h, sign, token := newSignHarness(t)

	pickAndSign(t, h, sign)

	if len(token.signed) != 1 {
		t.Fatalf("the token signed %d digests, want 1", len(token.signed))
	}
	if h.saves != 1 || h.saveName != "signed_doc.xml" {
		t.Fatalf("save dialogs = %d for %q, want one for signed_doc.xml", h.saves, h.saveName)
	}

	out := &fakeOutput{}
	h.savePending(out, nil)

	if !strings.Contains(out.String(), "<document>") || !strings.Contains(out.String(), "Signature") {
		t.Errorf("the saved file is not the signed document: %s", out.String())
	}
	if !out.closed {
		t.Error("the saved file was not closed")
	}
	if h.lastStatus() != "xmlSign.xmlSaved" {
		t.Errorf("status = %q, want the file saved", h.status)
	}
	if h.w.busy || sign.signBtn.Disabled() || h.w.backBtn.Disabled() {
		t.Error("the user must be able to sign another file, or go back")
	}
}

func TestSignStepIsBusyUntilTheSequenceEnds(t *testing.T) {
	h, sign, _ := newSignHarness(t)

	sign.signBtn.OnTapped() // The file dialog is open.

	if !h.w.busy || !h.w.backBtn.Disabled() || !sign.signBtn.Disabled() {
		t.Error("the wizard must be locked while the file dialog is open")
	}

	// Going back in the meantime would close the session being used.
	h.w.goBack()
	if h.w.current() != sign {
		t.Error("the signing step was left while a file dialog was open")
	}

	h.hold = true
	h.pickPending(newFakeFile("doc.xml", testXML), nil)

	if !h.w.busy || !h.w.backBtn.Disabled() {
		t.Error("the wizard must be locked while the file is signed")
	}

	h.flush()

	if !h.w.busy || !h.w.backBtn.Disabled() {
		t.Error("the wizard must be locked while the save dialog is open")
	}

	h.savePending(nil, nil)

	if h.w.busy || h.w.backBtn.Disabled() || sign.signBtn.Disabled() {
		t.Error("the wizard must be free after the sequence")
	}
}

func TestSignStepCancelledDialogsGiveTheControlsBack(t *testing.T) {
	t.Run("choosing the file", func(t *testing.T) {
		h, sign, token := newSignHarness(t)

		sign.signBtn.OnTapped()
		h.pickPending(nil, nil)

		if h.w.busy || sign.signBtn.Disabled() || len(token.signed) != 0 || len(h.status) != 0 {
			t.Error("cancelling must leave things as they were, without a message")
		}
	})

	t.Run("choosing the file fails", func(t *testing.T) {
		h, sign, _ := newSignHarness(t)

		sign.signBtn.OnTapped()
		h.pickPending(nil, errors.New("dialog error"))

		if h.w.busy || sign.signBtn.Disabled() {
			t.Error("the controls must be given back")
		}
	})

	t.Run("saving the file", func(t *testing.T) {
		h, sign, _ := newSignHarness(t)

		pickAndSign(t, h, sign)
		h.savePending(nil, nil)

		if h.w.busy || sign.signBtn.Disabled() || len(h.status) != 0 {
			t.Error("cancelling must leave things as they were, without a message")
		}
	})
}

func TestSignStepReportsAFileThatCannotBeRead(t *testing.T) {
	h, sign, token := newSignHarness(t)

	sign.signBtn.OnTapped()
	reader := &fakeFile{Reader: iotest.ErrReader(errors.New("disk error")), name: "doc.xml"}
	h.pickPending(reader, nil)

	if !strings.Contains(h.lastStatus(), "xmlSign.signError") || !strings.Contains(h.lastStatus(), "disk error") {
		t.Errorf("status = %q, want the read error", h.status)
	}
	if !reader.closed {
		t.Error("the file was not closed")
	}
	if len(token.signed) != 0 || h.w.busy || sign.signBtn.Disabled() {
		t.Error("nothing should be signed, and the controls must be given back")
	}
}

func TestSignStepReportsAFailedSignature(t *testing.T) {
	tests := []struct {
		name   string
		xml    string
		config func(*fakeToken)
		want   string
	}{
		{"token error", testXML, func(f *fakeToken) { f.signErr = errors.New("token removed") }, "token removed"},
		{"malformed document", "<not xml", nil, "parsing XML"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, sign, token := newSignHarness(t)
			if tt.config != nil {
				tt.config(token)
			}

			sign.signBtn.OnTapped()
			h.pickPending(newFakeFile("doc.xml", tt.xml), nil)

			if !strings.Contains(h.lastStatus(), "xmlSign.signError") || !strings.Contains(h.lastStatus(), tt.want) {
				t.Errorf("status = %q, want the error containing %q", h.status, tt.want)
			}
			if h.saves != 0 {
				t.Error("the user was asked where to save a document that wasn't signed")
			}
			if h.w.busy || sign.signBtn.Disabled() || h.w.backBtn.Disabled() {
				t.Error("the controls must be given back")
			}
		})
	}
}

func TestSignStepReportsAFileThatCannotBeWritten(t *testing.T) {
	h, sign, _ := newSignHarness(t)

	pickAndSign(t, h, sign)
	out := &fakeOutput{writeErr: errors.New("disk full")}
	h.savePending(out, nil)

	if !strings.Contains(h.lastStatus(), "xmlSign.signError") || !strings.Contains(h.lastStatus(), "disk full") {
		t.Errorf("status = %q, want the write error", h.status)
	}
	if !out.closed || h.w.busy || sign.signBtn.Disabled() {
		t.Error("the file must be closed and the controls given back")
	}
}

func TestSignStepCanSignAgain(t *testing.T) {
	h, sign, token := newSignHarness(t)

	for i := 1; i <= 2; i++ {
		pickAndSign(t, h, sign)
		h.savePending(&fakeOutput{}, nil)

		if len(token.signed) != i {
			t.Fatalf("after %d rounds the token signed %d digests", i, len(token.signed))
		}
	}
}

func TestSignStepWhenTheWizardIsClosedMeanwhile(t *testing.T) {
	t.Run("while signing", func(t *testing.T) {
		h, sign, _ := newSignHarness(t)

		sign.signBtn.OnTapped()
		h.hold = true
		h.pickPending(newFakeFile("doc.xml", testXML), nil)
		h.w.close()

		h.flush() // Must not panic or ask where to save.

		if h.saves != 0 {
			t.Error("the user was asked where to save after the wizard was closed")
		}
	})

	t.Run("in a dialog", func(t *testing.T) {
		h, sign, _ := newSignHarness(t)

		sign.signBtn.OnTapped()
		h.w.close()

		var cb func(fyne.URIReadCloser, error) = h.pickPending
		cb(nil, errors.New("late")) // Must not panic.
		sign.fail(errors.New("late"))
		sign.finish()

		if len(h.status) != 0 {
			t.Errorf("a closed wizard showed %q", h.status)
		}
	})
}
