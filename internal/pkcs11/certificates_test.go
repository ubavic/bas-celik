package pkcs11

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/ubavic/bas-celik/v2/internal/logger"
)

func testCertDER(t *testing.T, commonName string) []byte {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}

	return der
}

func TestParseCertificatesSkipsBrokenOnes(t *testing.T) {
	logger.DisableLog()

	raws := []rawCertificate{
		{id: []byte{0x01}, value: []byte("not a certificate")},
		{id: []byte{0x02}, value: testCertDER(t, "good")},
	}

	certs, err := parseCertificates(raws, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(certs) != 1 {
		t.Fatalf("expected 1 certificate, got %d", len(certs))
	}

	if !bytes.Equal(certs[0].Id, []byte{0x02}) || certs[0].Certificate.Subject.CommonName != "good" {
		t.Errorf("unexpected certificate returned: id=%x cn=%q", certs[0].Id, certs[0].Certificate.Subject.CommonName)
	}
}

func TestParseCertificatesKeepsUsableWhenReadFailed(t *testing.T) {
	logger.DisableLog()

	raws := []rawCertificate{
		{id: []byte{0x01}, value: testCertDER(t, "good")},
	}
	readErrs := []error{fmt.Errorf("reading certificate object 7: CKR_DEVICE_ERROR")}

	certs, err := parseCertificates(raws, readErrs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(certs) != 1 {
		t.Fatalf("expected 1 certificate, got %d", len(certs))
	}
}

func TestParseCertificatesNothingUsable(t *testing.T) {
	logger.DisableLog()

	raws := []rawCertificate{
		{id: []byte{0x01}, value: []byte("garbage")},
	}
	readErrs := []error{fmt.Errorf("reading certificate object 7: CKR_DEVICE_ERROR")}

	certs, err := parseCertificates(raws, readErrs)
	if !errors.Is(err, ErrNoUsableCertificates) {
		t.Fatalf("expected ErrNoUsableCertificates, got %v", err)
	}

	if certs != nil {
		t.Errorf("expected no certificates, got %d", len(certs))
	}
}

func TestParseCertificatesOnlyReadFailures(t *testing.T) {
	logger.DisableLog()

	readErrs := []error{fmt.Errorf("reading certificate object 7: CKR_DEVICE_ERROR")}

	_, err := parseCertificates(nil, readErrs)
	if !errors.Is(err, ErrNoUsableCertificates) {
		t.Fatalf("expected ErrNoUsableCertificates, got %v", err)
	}
}

func TestParseCertificatesEmptyToken(t *testing.T) {
	logger.DisableLog()

	certs, err := parseCertificates(nil, nil)
	if err != nil {
		t.Fatalf("a token without certificates is not an error, got %v", err)
	}

	if len(certs) != 0 {
		t.Errorf("expected no certificates, got %d", len(certs))
	}
}
