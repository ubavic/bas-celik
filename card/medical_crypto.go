package card

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"

	"go.mozilla.org/pkcs7"
)

// MedicalCrypto contains independent checks of the original chip data.
// RFZO online updates are outside the scope of the card signatures.
type MedicalCrypto struct {
	Holder  *x509.Certificate
	Signers [3]*x509.Certificate
	Matches [4]bool
}

// ReadCrypto reads the signed records before switching to the PKCS#15
// application. Missing records must not prevent viewing other certificates.
func (card *MedicalCard) ReadCrypto() MedicalCrypto {
	var result MedicalCrypto
	files := [][]byte{card.medicalDocumentFile, card.fixedPersonalFile, card.variablePersonalFile, card.variableAdminFile}
	if card.InitCard() == nil {
		for i, id := range []byte{5, 6, 9} {
			record, err := card.ReadFile([]byte{0x0d, id})
			if err != nil {
				continue
			}
			signer, hashes := medicalSignature(record, uint16(0x750+i*16))
			result.Signers[i] = signer
			// 0D05 contains four digest slots. The middle two cover 0D01 and
			// 0D02. 0D06 and 0D09 each contain one digest, for 0D03 and 0D04.
			if i == 0 && len(hashes) == 4*sha256.Size {
				result.Matches[0] = matchesMedicalFile(1, files[0], hashes[32:64])
				result.Matches[1] = matchesMedicalFile(2, files[1], hashes[64:96])
			} else if i > 0 {
				result.Matches[i+1] = matchesMedicalFile(byte(i+2), files[i+1], hashes)
			}
		}
	}
	result.Holder, _ = card.readHolderCertificate()
	return result
}

func medicalSignature(record []byte, tag uint16) (*x509.Certificate, []byte) {
	if len(record) < 4 || binary.LittleEndian.Uint16(record) != tag || int(binary.LittleEndian.Uint16(record[2:])) != len(record)-4 {
		return nil, nil
	}
	signed, err := pkcs7.Parse(record[4:])
	if err != nil {
		return nil, nil
	}
	signer := signed.GetOnlySigner()
	if signer == nil || signed.Verify() != nil {
		return signer, nil
	}
	return signer, signed.Content
}

func matchesMedicalFile(id byte, data, digest []byte) bool {
	if len(data) == 0 || len(data) > 65535 {
		return false
	}
	// MedicalCard.ReadFile strips the little-endian tag and length.
	header := []byte{id, 0x0d, byte(len(data)), byte(len(data) >> 8)}
	sum := sha256.Sum256(append(header, data...))
	return bytes.Equal(sum[:], digest)
}

func (card *MedicalCard) readHolderCertificate() (*x509.Certificate, error) {
	aid := []byte{0xa0, 0, 0, 0, 0x63, 0x50, 0x4b, 0x43, 0x53, 0x2d, 0x31, 0x35}
	if err := card.selectWithGetResponse(4, aid); err != nil {
		return nil, err
	}
	if err := card.selectWithGetResponse(0, []byte{0x71, 2}); err != nil {
		return nil, err
	}
	header, err := read(card.smartCard, 0, 6)
	if err != nil || len(header) != 6 {
		return nil, io.ErrUnexpectedEOF
	}
	size := int(binary.LittleEndian.Uint16(header)) - 4
	if size <= 0 {
		return nil, errors.New("invalid certificate size")
	}
	var compressed []byte
	for len(compressed) < size {
		count := min(32, size-len(compressed))
		chunk, err := read(card.smartCard, uint(6+len(compressed)), uint(count))
		if err != nil || len(chunk) == 0 || len(chunk) > count {
			return nil, io.ErrUnexpectedEOF
		}
		compressed = append(compressed, chunk...)
	}
	z, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	der, err := io.ReadAll(io.LimitReader(z, 65536))
	if err != nil || len(der) == 65536 {
		return nil, errors.New("invalid compressed certificate")
	}
	return x509.ParseCertificate(der)
}
