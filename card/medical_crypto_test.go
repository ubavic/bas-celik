package card

import (
	"bytes"
	"compress/zlib"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"math/big"
	"testing"
	"time"

	"go.mozilla.org/pkcs7"
)

type medicalCryptoChip struct {
	Card
	files    map[uint16][]byte
	selected uint16
}

func (c *medicalCryptoChip) Transmit(cmd []byte) ([]byte, error) {
	switch cmd[1] {
	case 0xa4:
		if cmd[2] == 4 {
			return []byte{0x90, 0}, nil
		}
		c.selected = binary.BigEndian.Uint16(cmd[5:])
		if c.files[c.selected] != nil {
			return []byte{0x90, 0}, nil
		}
	case 0xb0:
		data := c.files[c.selected]
		start := int(binary.BigEndian.Uint16(cmd[2:]))
		end := start + int(cmd[4])
		if end <= len(data) && cmd[4] <= 32 {
			return append(bytes.Clone(data[start:end]), 0x90, 0), nil
		}
	}
	return []byte{0x6a, 0x82}, nil
}

func TestMedicalCrypto(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	files := map[uint16][]byte{}
	var hashes [4][32]byte
	for i := range hashes {
		id := uint16(0xd01 + i)
		files[id] = medRecord(id, []byte{byte(i), 42})
		hashes[i] = sha256.Sum256(files[id])
	}
	fixed := make([]byte, 128)
	copy(fixed[32:], hashes[0][:])
	copy(fixed[64:], hashes[1][:])
	for i, content := range [][]byte{fixed, hashes[2][:], hashes[3][:]} {
		sd, err := pkcs7.NewSignedData(content)
		if err != nil {
			t.Fatal(err)
		}
		sd.SetDigestAlgorithm(pkcs7.OIDDigestAlgorithmSHA256)
		if err := sd.AddSigner(cert, key, pkcs7.SignerInfoConfig{}); err != nil {
			t.Fatal(err)
		}
		signed, err := sd.Finish()
		if err != nil {
			t.Fatal(err)
		}
		id := []uint16{0xd05, 0xd06, 0xd09}[i]
		files[id] = medRecord(id, medRecord(uint16(0x750+16*i), signed))
	}
	buf := bytes.NewBuffer(make([]byte, 6))
	z := zlib.NewWriter(buf)
	if _, err := z.Write(der); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint16(buf.Bytes(), uint16(buf.Len()-2))
	files[0x7102] = buf.Bytes()
	v := MedicalCard{smartCard: &medicalCryptoChip{files: files}}
	if err := v.ReadCard(); err != nil {
		t.Fatal(err)
	}
	result := v.ReadCrypto()
	if result.Holder == nil || !result.Holder.Equal(cert) || result.Matches != [4]bool{true, true, true, true} {
		t.Fatalf("failed to read holder or match signatures: %v", result.Matches)
	}
	v.fixedPersonalFile[0] ^= 1
	sig := files[0xd06]
	sig[len(sig)-1] ^= 1
	delete(files, 0xd09)
	files[0x7102] = []byte{1, 0, 0, 0, 0, 0}
	result = v.ReadCrypto()
	if result.Holder != nil || result.Matches != [4]bool{true, false, false, false} {
		t.Fatalf("unexpected result for altered data, invalid signature or missing record: %v", result.Matches)
	}
}
