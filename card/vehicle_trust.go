package card

import (
	"crypto/x509"
	_ "embed"
	"fmt"
)

// Public CA certificates from https://crl.mup.gov.rs/{name}.crt, checked
// against https://ca.mup.gov.rs/ca/ca_cyr/start/ca_crl/ on 2026-12-18.
// Keep this trust store separate from the OS and other document types.
//
//go:embed vehicle_ca/MUPRootCA4.pem
var vehicleRoot4 []byte

//go:embed vehicle_ca/MUPResursiCA4.pem
var vehicleIssuer4 []byte

// The published SHA-1 thumbprint for Resursi 3 differs from the linked
// file. The downloaded intermediate verifies under the published Root 3,
// and is never itself trusted as a root.
//
//go:embed vehicle_ca/MUPCARoot3.pem
var vehicleRoot3 []byte

//go:embed vehicle_ca/MUPCAResursi3.pem
var vehicleIssuer3 []byte

// verifyRegistrationChain checks the current certificate path, independently
// of the file signature. Offline verification does not check revocation.
func verifyRegistrationChain(cert *x509.Certificate) error {
	if cert.IsCA || cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		return fmt.Errorf("expected a document signing certificate")
	}
	roots, issuers := x509.NewCertPool(), x509.NewCertPool()
	if !roots.AppendCertsFromPEM(vehicleRoot4) || !issuers.AppendCertsFromPEM(vehicleIssuer4) ||
		!roots.AppendCertsFromPEM(vehicleRoot3) || !issuers.AppendCertsFromPEM(vehicleIssuer3) {
		return fmt.Errorf("invalid embedded vehicle CA certificate")
	}
	chains, err := cert.Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: issuers,
		// Go defaults to TLS server authentication. Registration signatures
		// use the digitalSignature key usage checked above.
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err != nil {
		return err
	}
	for _, chain := range chains {
		// Require the pinned Resursi intermediate, even for a root-issued leaf.
		if len(chain) == 3 {
			return nil
		}
	}
	return fmt.Errorf("unexpected registration issuer")
}
