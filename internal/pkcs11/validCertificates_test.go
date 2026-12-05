package pkcs11

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"
)

func newTestCert(t *testing.T, notBefore, notAfter time.Time, usage x509.KeyUsage) *x509.Certificate {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "Test User"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		KeyUsage:     usage,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}

	return cert
}

func TestFilterValidCertificates(t *testing.T) {
	now := time.Now()
	hour := time.Hour

	valid := newTestCert(t, now.Add(-hour), now.Add(hour), x509.KeyUsageDigitalSignature)
	expired := newTestCert(t, now.Add(-48*hour), now.Add(-24*hour), x509.KeyUsageDigitalSignature)
	future := newTestCert(t, now.Add(24*hour), now.Add(48*hour), x509.KeyUsageDigitalSignature)
	validToo := newTestCert(t, now.Add(-hour), now.Add(hour), x509.KeyUsageDigitalSignature)

	certs := []NamedCert{
		{Id: []byte{1}, Certificate: valid},
		{Id: []byte{2}, Certificate: expired},
		{Id: []byte{3}, Certificate: future},
		{Id: []byte{4}, Certificate: validToo},
	}

	got := FilterValidCertificates(certs, CardVendorPosta, now)

	if len(got) != 2 || !bytes.Equal(got[0].Id, []byte{1}) || !bytes.Equal(got[1].Id, []byte{4}) {
		t.Fatalf("expected certificates 1 and 4 in this order, got %v", got)
	}

	if len(certs) != 4 {
		t.Error("the input slice must not be modified")
	}
}

func TestFilterValidCertificatesUsesGivenTime(t *testing.T) {
	now := time.Now()
	cert := newTestCert(t, now.Add(-time.Hour), now.Add(time.Hour), x509.KeyUsageDigitalSignature)
	certs := []NamedCert{{Id: []byte{1}, Certificate: cert}}

	if got := FilterValidCertificates(certs, CardVendorPosta, now.Add(2*time.Hour)); len(got) != 0 {
		t.Error("the certificate has expired by then")
	}
	if got := FilterValidCertificates(certs, CardVendorPosta, now.Add(-2*time.Hour)); len(got) != 0 {
		t.Error("the certificate isn't valid yet by then")
	}
}

func TestFilterValidCertificatesMupNeedsContentCommitment(t *testing.T) {
	now := time.Now()

	signing := newTestCert(t, now.Add(-time.Hour), now.Add(time.Hour), x509.KeyUsageContentCommitment)
	authentication := newTestCert(t, now.Add(-time.Hour), now.Add(time.Hour), x509.KeyUsageDigitalSignature)

	certs := []NamedCert{
		{Id: []byte{1}, Certificate: signing},
		{Id: []byte{2}, Certificate: authentication},
	}

	got := FilterValidCertificates(certs, CardVendorMup, now)
	if len(got) != 1 || !bytes.Equal(got[0].Id, []byte{1}) {
		t.Errorf("MUP: expected only the ContentCommitment certificate, got %v", got)
	}

	if got := FilterValidCertificates(certs, CardVendorPks, now); len(got) != 2 {
		t.Errorf("other vendors don't have this rule, got %d certificates", len(got))
	}
}

func TestFilterValidCertificatesEmpty(t *testing.T) {
	if got := FilterValidCertificates(nil, CardVendorPosta, time.Now()); len(got) != 0 {
		t.Errorf("expected no certificates, got %v", got)
	}
}
