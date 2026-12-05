package docSigning

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

type certOptions struct {
	subject, issuer     string
	notBefore, notAfter time.Time
	usage               x509.KeyUsage
	isCA                bool
}

func newCert(t *testing.T, o certOptions) *x509.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	if o.notBefore.IsZero() {
		o.notBefore = time.Now().Add(-time.Hour)
	}
	if o.notAfter.IsZero() {
		o.notAfter = time.Now().Add(time.Hour)
	}

	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: o.subject, Organization: []string{"Org"}},
		NotBefore:             o.notBefore,
		NotAfter:              o.notAfter,
		KeyUsage:              o.usage,
		IsCA:                  o.isCA,
		BasicConstraintsValid: true,
	}

	parent := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: o.issuer, Organization: []string{"CA Org"}}}

	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	return cert
}

func assertUnique(t *testing.T, labels []string) {
	t.Helper()

	seen := map[string]bool{}
	for _, l := range labels {
		if seen[l] {
			t.Errorf("label %q is repeated in %q", l, labels)
		}
		seen[l] = true
	}
}

func TestUniqueLabels(t *testing.T) {
	got := uniqueLabels([]string{"a", "b", "a", "a", "c", "b"})
	want := []string{"a", "b", "a #2", "a #3", "c", "b #2"}

	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestUniqueLabelsKeepsUniqueOnesUnchanged(t *testing.T) {
	in := []string{"x", "y", "z"}

	if got := uniqueLabels(in); !slices.Equal(got, in) {
		t.Errorf("got %q, want %q", got, in)
	}
}

func TestUniqueLabelsAvoidsCollisionWithNumberedLabel(t *testing.T) {
	// "a #2" is taken by a real label, so the second "a" must not reuse it.
	got := uniqueLabels([]string{"a #2", "a", "a"})

	assertUnique(t, got)
	if got[0] != "a #2" || got[1] != "a" {
		t.Errorf("existing labels must not change, got %q", got)
	}
}

func TestUniqueLabelsEmpty(t *testing.T) {
	if got := uniqueLabels(nil); len(got) != 0 {
		t.Errorf("got %q", got)
	}
}

func TestCertLabel(t *testing.T) {
	cert := newCert(t, certOptions{
		subject:   "Petar Petrović",
		issuer:    "Test CA",
		notBefore: time.Date(2025, 1, 2, 12, 0, 0, 0, time.UTC),
		notAfter:  time.Date(2027, 3, 4, 12, 0, 0, 0, time.UTC),
	})

	got := certLabel(cert)
	want := "Petar Petrović (Test CA, 2025-01-02 – 2027-03-04)"

	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCertLabelFallsBackToSubjectAndIssuerNames(t *testing.T) {
	cert := newCert(t, certOptions{})

	got := certLabel(cert)

	if !strings.Contains(got, "O=Org") || !strings.Contains(got, "O=CA Org") {
		t.Errorf("without common names the full names should be used, got %q", got)
	}
}

func TestCertLabelsOfSimilarCertificatesAreUnique(t *testing.T) {
	// Same person, same issuer, same period: nothing but the order tells the
	// certificates apart, yet the user must be able to pick either.
	opts := certOptions{
		subject:   "Petar Petrović",
		issuer:    "Test CA",
		notBefore: time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC),
		notAfter:  time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC),
	}

	certs := []pkcs11.NamedCert{
		{Id: []byte{1}, Certificate: newCert(t, opts)},
		{Id: []byte{2}, Certificate: newCert(t, opts)},
		{Id: []byte{3}, Certificate: newCert(t, opts)},
	}

	labels := certLabels(certs)

	if len(labels) != 3 {
		t.Fatalf("got %d labels", len(labels))
	}
	assertUnique(t, labels)
}

func TestSigningCandidates(t *testing.T) {
	now := time.Now()

	valid := newCert(t, certOptions{subject: "valid", usage: x509.KeyUsageDigitalSignature})
	expired := newCert(t, certOptions{
		subject:   "expired",
		notBefore: now.Add(-48 * time.Hour),
		notAfter:  now.Add(-24 * time.Hour),
	})
	ca := newCert(t, certOptions{subject: "ca", isCA: true, usage: x509.KeyUsageCertSign})
	validToo := newCert(t, certOptions{subject: "valid too", usage: x509.KeyUsageContentCommitment})

	certs := []pkcs11.NamedCert{
		{Id: []byte{1}, Certificate: valid},
		{Id: []byte{2}, Certificate: expired},
		{Id: []byte{3}, Certificate: ca},
		{Id: []byte{4}, Certificate: validToo},
	}

	got := signingCandidates(certs, pkcs11.CardVendorPosta, now)

	if len(got) != 2 || got[0].Id[0] != 1 || got[1].Id[0] != 4 {
		var ids []byte
		for _, c := range got {
			ids = append(ids, c.Id...)
		}
		t.Fatalf("expected certificates 1 and 4, got %v", ids)
	}

	if len(certs) != 4 || certs[2].Certificate != ca {
		t.Error("the input slice must not be modified")
	}
}

func TestSigningCandidatesAppliesVendorRule(t *testing.T) {
	now := time.Now()

	authentication := newCert(t, certOptions{usage: x509.KeyUsageDigitalSignature})
	certs := []pkcs11.NamedCert{{Id: []byte{1}, Certificate: authentication}}

	if got := signingCandidates(certs, pkcs11.CardVendorMup, now); len(got) != 0 {
		t.Error("MUP certificates without ContentCommitment must be dropped")
	}
	if got := signingCandidates(certs, pkcs11.CardVendorPosta, now); len(got) != 1 {
		t.Error("the rule is specific to MUP")
	}
}

func TestLoginErrorKey(t *testing.T) {
	tests := []struct {
		err  error
		want string
	}{
		{pkcs11.ErrPinIncorrect, "xmlSign.pinIncorrect"},
		{pkcs11.ErrPinLocked, "xmlSign.pinLocked"},
		{pkcs11.ErrPinLenRange, "xmlSign.pinLength"},
		{pkcs11.ErrPinExpired, "xmlSign.pinExpired"},
		{fmt.Errorf("failed to login: %w: %w", pkcs11.ErrPinLocked, fmt.Errorf("device says no")), "xmlSign.pinLocked"},
		{fmt.Errorf("something else"), "xmlSign.loginError"},
		{pkcs11.ErrModuleClosed, "xmlSign.loginError"},
	}

	for _, tc := range tests {
		if got := loginErrorKey(tc.err); got != tc.want {
			t.Errorf("loginErrorKey(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
