package docSigning

import (
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	miek "github.com/miekg/pkcs11"

	"github.com/ubavic/bas-celik/v2/internal/logger"
	"github.com/ubavic/bas-celik/v2/internal/pkcs11"
)

// These tests run the login step against SoftHSM2 and are skipped when it
// isn't installed.

const (
	testSoPin   = "5678"
	testUserPin = "1234"
	testVendor  = pkcs11.CardVendorPosta
)

var softHsmPaths = []string{
	"/usr/lib/pkcs11/libsofthsm2.so",
	"/usr/lib64/pkcs11/libsofthsm2.so",
	"/usr/lib/softhsm/libsofthsm2.so",
	"/usr/lib/x86_64-linux-gnu/softhsm/libsofthsm2.so",
	"/usr/local/lib/softhsm/libsofthsm2.so",
	"/opt/homebrew/lib/softhsm/libsofthsm2.so",
}

// newToken creates a SoftHSM token with the user PIN testUserPin holding the
// given certificates, loads the module and returns a session and the slot.
func newToken(t *testing.T, certs ...*x509.Certificate) (*pkcs11.PkcsModuleSession, int) {
	t.Helper()

	logger.DisableLog()

	var lib string
	for _, p := range softHsmPaths {
		if _, err := os.Stat(p); err == nil {
			lib = p
			break
		}
	}
	if lib == "" {
		t.Skip("SoftHSM2 not installed")
	}

	dir := t.TempDir()
	tokens := filepath.Join(dir, "tokens")
	if err := os.Mkdir(tokens, 0o700); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(dir, "softhsm2.conf")
	if err := os.WriteFile(conf, fmt.Appendf(nil, "directories.tokendir = %s\nobjectstore.backend = file\nlog.level = ERROR\n", tokens), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOFTHSM2_CONF", conf)

	pkcs11.Deinit()

	initToken(t, lib, certs)

	if _, err := pkcs11.LoadModules([]pkcs11.ModulePath{{Vendor: testVendor, Path: lib}}); err != nil {
		t.Fatalf("LoadModules: %v", err)
	}
	t.Cleanup(pkcs11.Deinit)

	session, err := pkcs11.GetPkcsSession(testVendor)
	if err != nil {
		t.Fatal(err)
	}

	return session, findTokenSlot(t, session)
}

// findTokenSlot returns the slot of the prepared token. SoftHSM numbers slots
// anew every time the library is loaded, so the number from the preparation
// can't be used; the slot that accepts the user PIN is the right one (the
// other is SoftHSM's empty, uninitialized token).
func findTokenSlot(t *testing.T, session *pkcs11.PkcsModuleSession) int {
	t.Helper()

	slots, _, err := session.ListSlots()
	if err != nil {
		t.Fatal(err)
	}

	for _, slot := range slots {
		if session.OpenSessionAndLogin(testUserPin, int(slot)) == nil {
			if err := session.CloseSession(); err != nil {
				t.Fatal(err)
			}
			return int(slot)
		}
	}

	t.Fatalf("no slot accepts the user PIN, slots: %v", slots)
	return 0
}

// initToken prepares the token with the library directly, then releases the
// library again so that the code under test can load it.
func initToken(t *testing.T, lib string, certs []*x509.Certificate) {
	t.Helper()

	ctx := miek.New(lib)
	if ctx == nil {
		t.Fatal("can't load SoftHSM")
	}
	defer ctx.Destroy()

	if err := ctx.Initialize(); err != nil {
		t.Fatal(err)
	}
	defer ctx.Finalize()

	slots, err := ctx.GetSlotList(true)
	if err != nil || len(slots) == 0 {
		t.Fatalf("no slot to initialize a token in: %v", err)
	}
	if err := ctx.InitToken(slots[0], testSoPin, "test"); err != nil {
		t.Fatal(err)
	}

	// SoftHSM changes slot ids when a token is initialized.
	slots, err = ctx.GetSlotList(true)
	if err != nil {
		t.Fatal(err)
	}

	slot := ^uint(0)
	for _, s := range slots {
		if info, err := ctx.GetTokenInfo(s); err == nil && info.Flags&miek.CKF_TOKEN_INITIALIZED != 0 {
			slot = s
		}
	}
	if slot == ^uint(0) {
		t.Fatal("no initialized token found")
	}

	session, err := ctx.OpenSession(slot, miek.CKF_SERIAL_SESSION|miek.CKF_RW_SESSION)
	if err != nil {
		t.Fatal(err)
	}
	defer ctx.CloseSession(session)

	if err := ctx.Login(session, miek.CKU_SO, testSoPin); err != nil {
		t.Fatal(err)
	}
	if err := ctx.InitPIN(session, testUserPin); err != nil {
		t.Fatal(err)
	}
	if err := ctx.Logout(session); err != nil {
		t.Fatal(err)
	}

	if err := ctx.Login(session, miek.CKU_USER, testUserPin); err != nil {
		t.Fatal(err)
	}
	for i, cert := range certs {
		_, err := ctx.CreateObject(session, []*miek.Attribute{
			miek.NewAttribute(miek.CKA_CLASS, miek.CKO_CERTIFICATE),
			miek.NewAttribute(miek.CKA_CERTIFICATE_TYPE, miek.CKC_X_509),
			miek.NewAttribute(miek.CKA_TOKEN, true),
			miek.NewAttribute(miek.CKA_PRIVATE, false),
			miek.NewAttribute(miek.CKA_LABEL, fmt.Sprintf("cert %d", i)),
			miek.NewAttribute(miek.CKA_ID, []byte{byte(i + 1)}),
			miek.NewAttribute(miek.CKA_SUBJECT, cert.RawSubject),
			miek.NewAttribute(miek.CKA_ISSUER, cert.RawIssuer),
			miek.NewAttribute(miek.CKA_VALUE, cert.Raw),
		})
		if err != nil {
			t.Fatalf("storing certificate %d: %v", i, err)
		}
	}
	if err := ctx.Logout(session); err != nil {
		t.Fatal(err)
	}
}

// assertLoggedOut checks that the session is closed, which is what keeps the
// token's keys locked.
func assertLoggedOut(t *testing.T, session *pkcs11.PkcsModuleSession) {
	t.Helper()

	if _, err := session.GetCertificates(); !errors.Is(err, pkcs11.ErrInvalidPkcsSession) {
		t.Errorf("the session should be closed after a failure, got %v", err)
	}
}

func TestLoginListsOnlySigningCertificates(t *testing.T) {
	now := time.Now()

	valid := newCert(t, certOptions{subject: "valid", usage: x509.KeyUsageContentCommitment})
	expired := newCert(t, certOptions{subject: "expired", notBefore: now.Add(-48 * time.Hour), notAfter: now.Add(-24 * time.Hour)})
	ca := newCert(t, certOptions{subject: "ca", isCA: true, usage: x509.KeyUsageCertSign})

	session, slot := newToken(t, expired, ca, valid)

	certs, failure := loginAndListCertificates(session, testUserPin, slot, testVendor)
	if failure != nil {
		t.Fatalf("unexpected failure: %v", failure.cause)
	}

	if len(certs) != 1 || certs[0].Certificate.Subject.CommonName != "valid" {
		t.Fatalf("expected only the valid certificate, got %d", len(certs))
	}

	// The login stays: the user goes on to sign with this session.
	if _, err := session.GetCertificates(); err != nil {
		t.Errorf("the session should stay open after a success: %v", err)
	}
}

func TestLoginWithNothingValidLogsOutAgain(t *testing.T) {
	now := time.Now()

	expired := newCert(t, certOptions{subject: "expired", notBefore: now.Add(-48 * time.Hour), notAfter: now.Add(-24 * time.Hour)})
	ca := newCert(t, certOptions{subject: "ca", isCA: true, usage: x509.KeyUsageCertSign})

	session, slot := newToken(t, expired, ca)

	certs, failure := loginAndListCertificates(session, testUserPin, slot, testVendor)

	if failure == nil || failure.msgKey != "xmlSign.noValidCert" {
		t.Fatalf("expected xmlSign.noValidCert, got certs=%d failure=%+v", len(certs), failure)
	}
	assertLoggedOut(t, session)
}

func TestLoginWithEmptyTokenLogsOutAgain(t *testing.T) {
	session, slot := newToken(t)

	_, failure := loginAndListCertificates(session, testUserPin, slot, testVendor)

	if failure == nil || failure.msgKey != "crypto.noCertFound" {
		t.Fatalf("expected crypto.noCertFound, got %+v", failure)
	}
	assertLoggedOut(t, session)
}

func TestLoginWithWrongPinAndRetry(t *testing.T) {
	valid := newCert(t, certOptions{subject: "valid"})
	session, slot := newToken(t, valid)

	_, failure := loginAndListCertificates(session, "9999", slot, testVendor)

	if failure == nil || failure.msgKey != "xmlSign.pinIncorrect" {
		t.Fatalf("expected xmlSign.pinIncorrect, got %+v", failure)
	}
	assertLoggedOut(t, session)

	// The user types the right PIN.
	certs, failure := loginAndListCertificates(session, testUserPin, slot, testVendor)
	if failure != nil || len(certs) != 1 {
		t.Fatalf("retry with the right PIN failed: certs=%d failure=%+v", len(certs), failure)
	}
}
