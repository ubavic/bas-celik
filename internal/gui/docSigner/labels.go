package docSigning

import (
	"crypto/x509"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// uniqueLabels returns the labels, with later duplicates numbered ("x",
// "x #2", "x #3"), so that no two labels are equal.
func uniqueLabels(labels []string) []string {
	unique := make([]string, len(labels))
	used := make(map[string]bool, len(labels))
	repeats := make(map[string]int, len(labels))

	for i, label := range labels {
		candidate := label

		for used[candidate] {
			repeats[label]++
			candidate = fmt.Sprintf("%s #%d", label, repeats[label]+1)
		}

		used[candidate] = true
		unique[i] = candidate
	}

	return unique
}

// certLabel describes a certificate well enough to tell certificates of the
// same person apart: subject, issuer and validity period. Dates are ISO 8601,
// so the label needs no translation.
func certLabel(cert *x509.Certificate) string {
	name := cert.Subject.CommonName
	if name == "" {
		name = cert.Subject.String()
	}

	issuer := cert.Issuer.CommonName
	if issuer == "" {
		issuer = cert.Issuer.String()
	}

	const day = "2006-01-02"

	return fmt.Sprintf("%s (%s, %s – %s)", name, issuer, cert.NotBefore.Format(day), cert.NotAfter.Format(day))
}

// certLabels returns unique labels for the certificates, in the same order.
func certLabels(certs []pkcs11.NamedCert) []string {
	labels := make([]string, len(certs))
	for i, cert := range certs {
		labels[i] = certLabel(cert.Certificate)
	}

	return uniqueLabels(labels)
}

// signingCandidates returns the certificates that make sense to offer for
// signing: valid at the given time (the same rule smartbox applies), and not
// CA certificates, which tokens also store but which have no private key.
func signingCandidates(certs []pkcs11.NamedCert, vendor pkcs11.CardVendor, now time.Time) []pkcs11.NamedCert {
	candidates := pkcs11.FilterValidCertificates(certs, vendor, now)

	return slices.DeleteFunc(candidates, func(c pkcs11.NamedCert) bool {
		return c.Certificate.IsCA
	})
}

// loginErrorKey returns the translation key of the message that explains
// a failed login.
func loginErrorKey(err error) string {
	switch {
	case errors.Is(err, pkcs11.ErrPinIncorrect):
		return "xmlSign.pinIncorrect"
	case errors.Is(err, pkcs11.ErrPinLocked):
		return "xmlSign.pinLocked"
	case errors.Is(err, pkcs11.ErrPinLenRange):
		return "xmlSign.pinLength"
	case errors.Is(err, pkcs11.ErrPinExpired):
		return "xmlSign.pinExpired"
	default:
		return "xmlSign.loginError"
	}
}
