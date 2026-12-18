package card

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

type registrationReader struct {
	Card
	files    map[uint16][]byte
	selected uint16
}

func (r *registrationReader) Transmit(cmd []byte) ([]byte, error) {
	switch cmd[1] {
	case 0xa4:
		r.selected = binary.BigEndian.Uint16(cmd[5:])
		if r.files[r.selected] != nil {
			return []byte{0x90, 0}, nil
		}
	case 0xb0:
		data := r.files[r.selected]
		start := int(binary.BigEndian.Uint16(cmd[2:]))
		end := start + int(cmd[4])
		if end <= len(data) {
			return append(bytes.Clone(data[start:end]), 0x90, 0), nil
		}
	}
	return []byte{0x6a, 0x82}, nil
}

func TestRegistrationSignatures(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), KeyUsage: x509.KeyUsageDigitalSignature, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	files := map[uint16][]byte{}
	for _, id := range []uint16{1, 17, 33, 49} {
		data := []byte{0x78, 2, 0x4f, 0, 0x71, 3, 0x81, 1, byte(id)}
		files[0xd000+id] = append(bytes.Clone(data), make([]byte, 64)...)
		if id == 49 {
			continue
		}
		digest := sha256.Sum256(data)
		// A and C mirror the physical card. B exercises direct signing.
		if id != 17 {
			digest = sha256.Sum256(digest[:])
		}
		sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		files[0xe000+id] = append(sig, 0, 0)
		files[0xc000+id] = append(bytes.Clone(der), 0, 0)
	}
	v := VehicleCard{smartCard: &registrationReader{files: files}}
	if err := v.ReadCard(); err != nil {
		t.Fatal(err)
	}
	for i, result := range v.RegistrationSignatures() {
		if result.ChainVerified {
			t.Fatal("trusted a self-signed signer")
		}
		if result.Err != nil || result.Algorithm != x509.SHA256WithRSA || !bytes.Equal(result.Certificate.Raw, der) {
			t.Fatalf("file %d verification failed: %v", i, result.Err)
		}
	}
	v.files[0][4] ^= 1
	delete(files, 0xc011)
	results := v.RegistrationSignatures()
	if results[0].Err == nil || results[0].Certificate == nil || results[1].Certificate != nil || results[1].Err == nil || results[2].Err != nil {
		t.Fatal("expected independent results for tampered, missing and valid files")
	}
	files[0xc001] = []byte{0x30, 0x82, 0xff, 0xff}
	files[0xe021] = files[0xe021][:255]
	results = v.RegistrationSignatures()
	if results[0].Certificate != nil || results[2].Err == nil {
		t.Fatal("accepted oversized certificate or truncated signature")
	}
}

func TestVehicleAuthorities(t *testing.T) {
	parse := func(data []byte, expected string) *x509.Certificate {
		t.Helper()
		block, _ := pem.Decode(data)
		if block == nil {
			t.Fatal("missing CA certificate")
		}
		sum := sha256.Sum256(block.Bytes)
		if hex.EncodeToString(sum[:]) != expected {
			t.Fatal("unexpected CA fingerprint")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			t.Fatal(err)
		}
		return cert
	}
	root := parse(vehicleRoot4, "6dca4ab9cabd18e5cb0023054316abf78c99b531b2e3aa103109afb9dfa836d4")
	issuer := parse(vehicleIssuer4, "5d71c57ba744ffdfd532c7914193a7e1264f2e97d890d69595edab2f623544f1")
	check := func(root, issuer *x509.Certificate) {
		t.Helper()
		roots := x509.NewCertPool()
		roots.AddCert(root)
		if _, err := issuer.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
			t.Fatal(err)
		}
		if verifyRegistrationChain(issuer) == nil {
			t.Fatal("accepted CA as a document signer")
		}
	}
	check(root, issuer)
	check(parse(vehicleRoot3, "68c197522983366a263a5e3bf45e672df509adf794b9eb1e9314d7487573df1f"),
		parse(vehicleIssuer3, "df9f1f1f4844119d9ef60fec211e19a44e8fd652013299be0533a5b12ee606f0"))
}
