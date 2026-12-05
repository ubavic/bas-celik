package pkcs11

import (
	"crypto/x509"
	"time"
)

func FilterValidCertificates(certs []NamedCert, vendor CardVendor, now time.Time) []NamedCert {
	valid := make([]NamedCert, 0, len(certs))

	for _, namedCert := range certs {
		cert := namedCert.Certificate

		if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
			continue
		}

		if vendor == CardVendorMup && cert.KeyUsage&x509.KeyUsageContentCommitment == 0 {
			continue
		}

		valid = append(valid, namedCert)
	}

	return valid
}
