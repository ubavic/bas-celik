package card

import (
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"fmt"

	"github.com/ubavic/bas-celik/v2/card/ber"
)

// RegistrationSignature describes one of the three signed registration files.
// A match establishes integrity against the supplied key only. The card itself
// supplies the certificate, so this does not authenticate the issuing authority.
type RegistrationSignature struct {
	Certificate   *x509.Certificate
	Algorithm     x509.SignatureAlgorithm
	Err           error
	ChainVerified bool
}

// RegistrationSignatures checks A, B and C independently. The national fourth
// file is unsigned. See docs/eVehicleRegistrationAPI/eVehicleRegistrationSDK.md.
func (card *VehicleCard) RegistrationSignatures() [3]RegistrationSignature {
	var results [3]RegistrationSignature
	for i := range results {
		r := &results[i]
		id := byte(1 + 16*i)
		r.Certificate, r.Err = card.registrationCertificate(id)
		if r.Err == nil {
			r.ChainVerified = verifyRegistrationChain(r.Certificate) == nil
			r.Algorithm, r.Err = card.verifyRegistration(id, card.signedData[i], r.Certificate)
		}
	}
	return results
}

func (card *VehicleCard) registrationCertificate(id byte) (*x509.Certificate, error) {
	if _, err := card.selectFile([]byte{0xc0, id}); err != nil {
		return nil, err
	}
	header, err := card.readCryptoBytes(0, 4)
	if err != nil {
		return nil, err
	}
	size, n, err := ber.ParseLength(header[1:])
	if err != nil || header[0] != 0x30 || size < 4 || size > 4096-1-n {
		return nil, fmt.Errorf("invalid registration certificate header")
	}
	// Read exactly the DER sequence, excluding any zero padding.
	rest, err := card.readCryptoBytes(4, uint(size+n+1)-4)
	if err != nil {
		return nil, err
	}
	return x509.ParseCertificate(append(header, rest...))
}

func (card *VehicleCard) verifyRegistration(id byte, data []byte, cert *x509.Certificate) (x509.SignatureAlgorithm, error) {
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok || key.Size() > 1024 {
		return 0, fmt.Errorf("unsupported registration signing key")
	}
	if len(data) == 0 || data[0] != 0x78 {
		return 0, fmt.Errorf("missing registration template")
	}
	if _, err := card.selectFile([]byte{0xe0, id}); err != nil {
		return 0, err
	}
	// Raw RSA signatures have the modulus width, including any trailing zeros.
	sig, err := card.readCryptoBytes(0, uint(key.Size()))
	if err != nil {
		return 0, err
	}
	// Observed on Serbian vehicle cards: the signer passes the SHA-256
	// digest of both templates (78 and 71/72) to SHA256WithRSA, which
	// hashes its input again. CheckSignature performs that second hash.
	digest := sha256.Sum256(data)
	if cert.CheckSignature(x509.SHA256WithRSA, digest[:], sig) == nil {
		return x509.SHA256WithRSA, nil
	}

	// The raw signature file contains no algorithm identifier.
	for _, alg := range []x509.SignatureAlgorithm{
		x509.SHA256WithRSA, x509.SHA384WithRSA, x509.SHA512WithRSA,
		x509.SHA256WithRSAPSS, x509.SHA384WithRSAPSS, x509.SHA512WithRSAPSS,
		x509.SHA1WithRSA,
	} {
		if cert.CheckSignature(alg, data, sig) == nil {
			return alg, nil
		}
	}
	return 0, fmt.Errorf("registration signature mismatch or unsupported algorithm")
}

func (card *VehicleCard) readCryptoBytes(offset, length uint) ([]byte, error) {
	out := make([]byte, 0, length)
	for uint(len(out)) < length {
		pos := offset + uint(len(out))
		count := min(length-uint(len(out)), 100)
		rsp, err := card.smartCard.Transmit(buildAPDU(0, 0xb0, byte(pos>>8), byte(pos), nil, count))
		if err != nil {
			return nil, err
		}
		if !responseOK(rsp) || len(rsp) != int(count)+2 {
			return nil, fmt.Errorf("failed reading registration cryptographic data at offset %d", pos)
		}
		out = append(out, rsp[:len(rsp)-2]...)
	}
	return out, nil
}
