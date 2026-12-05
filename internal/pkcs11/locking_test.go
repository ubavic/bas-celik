package pkcs11

import (
	"errors"
	"testing"
	"time"

	"github.com/miekg/pkcs11"
)

// A module with a non-nil, never dereferenced context. Tests below only use
// paths that return before the context is touched.
func fakeModule(closed bool) *moduleContext {
	return &moduleContext{ctx: &pkcs11.Ctx{}, closed: closed}
}

func TestMethodsOnZeroSession(t *testing.T) {
	var pm PkcsModuleSession

	if _, _, err := pm.ListSlots(); !errors.Is(err, ErrNilPkcsContext) {
		t.Errorf("ListSlots: got %v, want ErrNilPkcsContext", err)
	}
	if err := pm.OpenSessionAndLogin("1234", 0); !errors.Is(err, ErrNilPkcsContext) {
		t.Errorf("OpenSessionAndLogin: got %v, want ErrNilPkcsContext", err)
	}
	if _, err := pm.GetCertificates(); !errors.Is(err, ErrNilPkcsContext) {
		t.Errorf("GetCertificates: got %v, want ErrNilPkcsContext", err)
	}
	if _, err := pm.SignDigest([]byte{1}, make([]byte, 32)); !errors.Is(err, ErrNilPkcsContext) {
		t.Errorf("SignDigest: got %v, want ErrNilPkcsContext", err)
	}
	if err := pm.CloseSession(); !errors.Is(err, ErrNilPkcsContext) {
		t.Errorf("CloseSession: got %v, want ErrNilPkcsContext", err)
	}
}

func TestMethodsOnClosedModule(t *testing.T) {
	pm := PkcsModuleSession{module: fakeModule(true)}

	if _, _, err := pm.ListSlots(); !errors.Is(err, ErrModuleClosed) {
		t.Errorf("ListSlots: got %v, want ErrModuleClosed", err)
	}
	if err := pm.OpenSessionAndLogin("1234", 0); !errors.Is(err, ErrModuleClosed) {
		t.Errorf("OpenSessionAndLogin: got %v, want ErrModuleClosed", err)
	}
	if _, err := pm.GetCertificates(); !errors.Is(err, ErrModuleClosed) {
		t.Errorf("GetCertificates: got %v, want ErrModuleClosed", err)
	}
	if _, err := pm.SignDigest([]byte{1}, make([]byte, 32)); !errors.Is(err, ErrModuleClosed) {
		t.Errorf("SignDigest: got %v, want ErrModuleClosed", err)
	}
	if err := pm.CloseSession(); !errors.Is(err, ErrModuleClosed) {
		t.Errorf("CloseSession: got %v, want ErrModuleClosed", err)
	}

	// A failed lock attempt must not leave the module locked.
	if !pm.module.mu.TryLock() {
		t.Error("module stayed locked after ErrModuleClosed")
	}
}

func TestSessionsOfOneModuleAreSerialized(t *testing.T) {
	module := fakeModule(false)
	first := PkcsModuleSession{module: module}
	second := PkcsModuleSession{module: module}

	unlockFirst, err := first.lockModule()
	if err != nil {
		t.Fatal(err)
	}

	acquired := make(chan func(), 1)
	go func() {
		unlock, err := second.lockModule()
		if err != nil {
			t.Error(err)
			close(acquired)
			return
		}
		acquired <- unlock
	}()

	select {
	case <-acquired:
		t.Fatal("second session entered the module while the first one held it")
	case <-time.After(50 * time.Millisecond):
	}

	unlockFirst()

	select {
	case unlockSecond := <-acquired:
		unlockSecond()
	case <-time.After(time.Second):
		t.Fatal("second session did not enter the module after it was released")
	}
}

func TestSessionsOfDifferentModulesDoNotBlockEachOther(t *testing.T) {
	first := PkcsModuleSession{module: fakeModule(false)}
	second := PkcsModuleSession{module: fakeModule(false)}

	unlockFirst, err := first.lockModule()
	if err != nil {
		t.Fatal(err)
	}
	defer unlockFirst()

	done := make(chan struct{})
	go func() {
		defer close(done)
		unlock, err := second.lockModule()
		if err != nil {
			t.Error(err)
			return
		}
		unlock()
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("sessions of different modules block each other")
	}
}
