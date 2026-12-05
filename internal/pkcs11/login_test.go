package pkcs11

import (
	"errors"
	"fmt"
	"testing"

	"github.com/miekg/pkcs11"
)

const (
	testSoPin    = "5678"
	testUserPin  = "1234"
	testWrongPin = "9999"
)

// newTokenFixture loads SoftHSM with a freshly initialized token (user PIN
// testUserPin) and returns the id of its slot. Both vendors use the same
// module, so sessions of CardVendorMup and CardVendorPks work on one token
// the way two smartbox sessions do.
func newTokenFixture(t *testing.T) uint {
	t.Helper()

	lib := setupSoftHsm(t)

	if _, err := LoadModules([]ModulePath{
		{Vendor: CardVendorMup, Path: lib},
		{Vendor: CardVendorPks, Path: lib},
	}); err != nil {
		t.Fatalf("LoadModules: %v", err)
	}

	ctx := mustSession(t, CardVendorMup).module.ctx

	slots, err := ctx.GetSlotList(true)
	if err != nil || len(slots) == 0 {
		t.Fatalf("no slot to initialize a token in: %v", err)
	}

	if err := ctx.InitToken(slots[0], testSoPin, "test"); err != nil {
		t.Fatalf("InitToken: %v", err)
	}

	// SoftHSM changes slot ids when a token is initialized.
	slot := findInitializedSlot(t, ctx)

	session, err := ctx.OpenSession(slot, pkcs11.CKF_SERIAL_SESSION|pkcs11.CKF_RW_SESSION)
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	defer ctx.CloseSession(session)

	if err := ctx.Login(session, pkcs11.CKU_SO, testSoPin); err != nil {
		t.Fatalf("SO login: %v", err)
	}
	if err := ctx.InitPIN(session, testUserPin); err != nil {
		t.Fatalf("InitPIN: %v", err)
	}
	if err := ctx.Logout(session); err != nil {
		t.Fatalf("SO logout: %v", err)
	}

	return slot
}

func findInitializedSlot(t *testing.T, ctx *pkcs11.Ctx) uint {
	t.Helper()

	slots, err := ctx.GetSlotList(true)
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range slots {
		info, err := ctx.GetTokenInfo(s)
		if err == nil && info.Flags&pkcs11.CKF_TOKEN_INITIALIZED != 0 {
			return s
		}
	}

	t.Fatal("no initialized token found")
	return 0
}

func TestLoginCorrectPin(t *testing.T) {
	slot := newTokenFixture(t)
	pm := mustSession(t, CardVendorMup)

	if err := pm.OpenSessionAndLogin(testUserPin, int(slot)); err != nil {
		t.Fatalf("login with the correct PIN: %v", err)
	}

	if err := pm.CloseSession(); err != nil {
		t.Errorf("CloseSession: %v", err)
	}
}

func TestLoginWrongPin(t *testing.T) {
	slot := newTokenFixture(t)
	pm := mustSession(t, CardVendorMup)

	err := pm.OpenSessionAndLogin(testWrongPin, int(slot))
	if !errors.Is(err, ErrPinIncorrect) {
		t.Fatalf("got %v, want ErrPinIncorrect", err)
	}

	// The cause stays available.
	var pkcsErr pkcs11.Error
	if !errors.As(err, &pkcsErr) || uint(pkcsErr) != pkcs11.CKR_PIN_INCORRECT {
		t.Errorf("the PKCS#11 error should be in the chain, got %v", err)
	}

	if _, err := pm.GetCertificates(); !errors.Is(err, ErrInvalidPkcsSession) {
		t.Errorf("a failed login must not leave a session behind, got %v", err)
	}
}

// B19: CKR_USER_ALREADY_LOGGED_IN used to be treated as a successful login,
// whatever PIN was given. Another session of the token being logged in must
// not let a client in without the PIN.
func TestLoginWhileTokenIsLoggedInChecksPin(t *testing.T) {
	slot := newTokenFixture(t)

	first := mustSession(t, CardVendorMup)
	second := mustSession(t, CardVendorPks)

	if err := first.OpenSessionAndLogin(testUserPin, int(slot)); err != nil {
		t.Fatalf("first login: %v", err)
	}

	err := second.OpenSessionAndLogin(testWrongPin, int(slot))
	if !errors.Is(err, ErrPinIncorrect) {
		t.Fatalf("a wrong PIN was accepted while the token was logged in by another session: %v", err)
	}

	if _, err := second.GetCertificates(); !errors.Is(err, ErrInvalidPkcsSession) {
		t.Errorf("the rejected session must not be usable, got %v", err)
	}
}

func TestLoginWhileTokenIsLoggedInWithCorrectPin(t *testing.T) {
	slot := newTokenFixture(t)

	first := mustSession(t, CardVendorMup)
	second := mustSession(t, CardVendorPks)

	if err := first.OpenSessionAndLogin(testUserPin, int(slot)); err != nil {
		t.Fatalf("first login: %v", err)
	}

	if err := second.OpenSessionAndLogin(testUserPin, int(slot)); err != nil {
		t.Fatalf("login with the correct PIN while the token is logged in: %v", err)
	}

	// The second session is really logged in: it can use private objects.
	if _, err := second.GetCertificates(); err != nil {
		t.Errorf("GetCertificates after login: %v", err)
	}
}

// CKR_PIN_LOCKED can't be provoked with SoftHSM, which never locks the PIN,
// so the mapping of the return values is tested directly.
func TestLoginErrorMapping(t *testing.T) {
	tests := []struct {
		code     uint
		sentinel error
	}{
		{pkcs11.CKR_PIN_INCORRECT, ErrPinIncorrect},
		{pkcs11.CKR_PIN_LOCKED, ErrPinLocked},
		{pkcs11.CKR_PIN_LEN_RANGE, ErrPinLenRange},
		{pkcs11.CKR_PIN_EXPIRED, ErrPinExpired},
	}

	for _, tc := range tests {
		err := loginError(pkcs11.Error(tc.code))
		if !errors.Is(err, tc.sentinel) {
			t.Errorf("code 0x%X: %v is not %v", tc.code, err, tc.sentinel)
		}

		for _, other := range tests {
			if other.sentinel != tc.sentinel && errors.Is(err, other.sentinel) {
				t.Errorf("code 0x%X also matches %v", tc.code, other.sentinel)
			}
		}
	}

	// Other errors are wrapped, not classified.
	other := pkcs11.Error(pkcs11.CKR_DEVICE_ERROR)
	err := loginError(fmt.Errorf("wrapped: %w", other))
	if !errors.Is(err, other) {
		t.Error("an unclassified error must stay in the chain")
	}
	for _, tc := range tests {
		if errors.Is(err, tc.sentinel) {
			t.Errorf("an unrelated error matches %v", tc.sentinel)
		}
	}
}
