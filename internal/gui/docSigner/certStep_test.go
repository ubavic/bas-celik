package docSigning

import "testing"

// newCertHarness creates a wizard that is at the certificates, with the
// certificates given.
func newCertHarness(t *testing.T, certs ...certOptions) (*harness, *certStep, *fakeToken) {
	t.Helper()

	h, _, token := newLoginHarness(t, func(f *fakeToken) { f.certs = namedCerts(t, certs...) })

	h.types(testPin)
	h.clickNext()

	step, ok := h.w.current().(*certStep)
	if !ok {
		t.Fatalf("the current step is %T, want the certificates", h.w.current())
	}

	return h, step, token
}

func TestCertStepSimilarCertificatesCanBeToldApart(t *testing.T) {
	same := certOptions{subject: "Petar Petrović", issuer: "Test CA"}
	h, step, _ := newCertHarness(t, same, same)

	// Choosing the second one must select the second one, not the first
	// certificate that has the same text.
	step.picker.SetSelectedIndex(1)
	h.clickNext()

	sign := h.w.current().(*signStep)
	if string(sign.cert.Id) != string(step.certs[1].Id) {
		t.Errorf("the signing step got certificate %v, want the second one", sign.cert.Id)
	}
}

func TestCertStepSingleCertificateIsPreselected(t *testing.T) {
	h, step, _ := newCertHarness(t, certOptions{subject: "Petar", issuer: "CA"})

	if step.picker.SelectedIndex() != 0 {
		t.Errorf("selected = %d, want 0", step.picker.SelectedIndex())
	}
	if h.w.nextBtn.Disabled() {
		t.Error("Next should be usable when the only certificate is selected")
	}
}

func TestCertStepSeveralCertificatesNeedAnExplicitChoice(t *testing.T) {
	h, step, _ := newCertHarness(t, certOptions{subject: "Petar", issuer: "CA"}, certOptions{subject: "Marko", issuer: "CA"})

	if step.picker.SelectedIndex() != -1 {
		t.Errorf("nothing should be preselected, selected = %d", step.picker.SelectedIndex())
	}
	if !h.w.nextBtn.Disabled() {
		t.Error("Next must stay disabled until a certificate is chosen")
	}
	if err := step.advance(); err == nil {
		t.Error("the step must not advance without a choice")
	}

	step.picker.SetSelectedIndex(1)
	if h.w.nextBtn.Disabled() {
		t.Error("Next should be usable after choosing")
	}
}

func TestCertStepAdvancesWithTheChosenCertificateAndSession(t *testing.T) {
	h, step, token := newCertHarness(t, certOptions{subject: "Petar", issuer: "CA"}, certOptions{subject: "Marko", issuer: "CA"})

	step.picker.SetSelectedIndex(1)
	h.clickNext()

	sign, ok := h.w.current().(*signStep)
	if !ok {
		t.Fatalf("the current step is %T, want the signing", h.w.current())
	}
	if sign.cert.Certificate.Subject.CommonName != "Marko" || sign.session != tokenSession(token) {
		t.Error("the signing step must get the chosen certificate and the open session")
	}
	if !step.picker.Disabled() {
		t.Error("the choice can be changed after moving on")
	}
}

func TestCertStepKeepsTheChoiceWhenUserComesBack(t *testing.T) {
	h, step, token := newCertHarness(t,
		certOptions{subject: "Petar", issuer: "CA"},
		certOptions{subject: "Marko", issuer: "CA"},
		certOptions{subject: "Ana", issuer: "CA"},
	)

	step.picker.SetSelectedIndex(2)
	h.clickNext() // To the signing.
	h.clickBack()

	if h.w.current() != step {
		t.Fatalf("the current step is %T, want the certificates", h.w.current())
	}
	if step.picker.SelectedIndex() != 2 {
		t.Errorf("the choice was lost: selected = %d, want 2", step.picker.SelectedIndex())
	}
	if step.picker.Disabled() || h.w.nextBtn.Disabled() {
		t.Error("the picker and Next must be usable again")
	}
	if !token.loggedIn {
		t.Error("the session must stay open when going back from the signing")
	}
}
