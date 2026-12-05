package pkcs11

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests load a real PKCS#11 library, SoftHSM2, and are skipped when it
// isn't installed. They use no token: loading, sharing and unloading modules
// doesn't need one.

var softHsmPaths = []string{
	"/usr/lib/pkcs11/libsofthsm2.so",
	"/usr/lib64/pkcs11/libsofthsm2.so",
	"/usr/lib/softhsm/libsofthsm2.so",
	"/usr/lib/x86_64-linux-gnu/softhsm/libsofthsm2.so",
	"/usr/local/lib/softhsm/libsofthsm2.so",
	"/opt/homebrew/lib/softhsm/libsofthsm2.so",
}

// setupSoftHsm points SoftHSM at an empty temporary token directory, makes
// sure every test starts and ends without loaded modules and returns the path
// of the library.
func setupSoftHsm(t *testing.T) string {
	t.Helper()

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
	content := fmt.Sprintf("directories.tokendir = %s\nobjectstore.backend = file\nlog.level = ERROR\n", tokens)
	if err := os.WriteFile(conf, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOFTHSM2_CONF", conf)

	Deinit()
	t.Cleanup(Deinit)

	return lib
}

func mustSession(t *testing.T, vendor CardVendor) *PkcsModuleSession {
	t.Helper()

	s, err := GetPkcsSession(vendor)
	if err != nil {
		t.Fatalf("GetPkcsSession(%v): %v", vendor, err)
	}
	return s
}

func mustListSlots(t *testing.T, s *PkcsModuleSession) {
	t.Helper()

	if _, _, err := s.ListSlots(); err != nil {
		t.Fatalf("ListSlots: %v", err)
	}
}

// B15: MUP and PKS use the same library by default on Windows. The library
// can be initialized only once per process, so both vendors must share it.
func TestLoadModulesTwoVendorsSameLibrary(t *testing.T) {
	lib := setupSoftHsm(t)

	vendors, err := LoadModules([]ModulePath{
		{Vendor: CardVendorMup, Path: lib},
		{Vendor: CardVendorPks, Path: lib},
	})
	if err != nil {
		t.Fatalf("LoadModules: %v", err)
	}
	if len(vendors) != 2 {
		t.Fatalf("loaded vendors = %v, want both", vendors)
	}

	mup := mustSession(t, CardVendorMup)
	pks := mustSession(t, CardVendorPks)
	mustListSlots(t, mup)
	mustListSlots(t, pks)

	if mup.module != pks.module {
		t.Error("vendors using the same library must share one module")
	}
}

func TestLoadModulesSameLibraryThroughSymlink(t *testing.T) {
	lib := setupSoftHsm(t)

	link := filepath.Join(t.TempDir(), "link.so")
	if err := os.Symlink(lib, link); err != nil {
		t.Skipf("can't create symlink: %v", err)
	}

	vendors, err := LoadModules([]ModulePath{
		{Vendor: CardVendorMup, Path: lib},
		{Vendor: CardVendorPks, Path: link},
	})
	if err != nil {
		t.Fatalf("LoadModules: %v", err)
	}
	if len(vendors) != 2 {
		t.Fatalf("loaded vendors = %v, want both", vendors)
	}

	if mustSession(t, CardVendorMup).module != mustSession(t, CardVendorPks).module {
		t.Error("a symlink to the library must resolve to the same module")
	}
}

// B14: calling LoadModules again must not replace (and leak) loaded modules.
func TestLoadModulesTwice(t *testing.T) {
	lib := setupSoftHsm(t)
	paths := []ModulePath{{Vendor: CardVendorPosta, Path: lib}}

	if _, err := LoadModules(paths); err != nil {
		t.Fatalf("first LoadModules: %v", err)
	}
	first := mustSession(t, CardVendorPosta)

	vendors, err := LoadModules(paths)
	if err != nil {
		t.Fatalf("second LoadModules: %v", err)
	}
	if len(vendors) != 1 || vendors[0] != CardVendorPosta {
		t.Fatalf("loaded vendors = %v, want [Posta]", vendors)
	}

	second := mustSession(t, CardVendorPosta)
	if first.module != second.module {
		t.Error("the loaded module was replaced by the second LoadModules")
	}

	// A session obtained before the second call keeps working.
	mustListSlots(t, first)
	mustListSlots(t, second)
}

func TestLoadModulesVendorAlreadyLoadedFromAnotherPath(t *testing.T) {
	lib := setupSoftHsm(t)

	// A copy is a different file, so it is a different module.
	other := filepath.Join(t.TempDir(), "copy.so")
	data, err := os.ReadFile(lib)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, data, 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadModules([]ModulePath{{Vendor: CardVendorPosta, Path: lib}}); err != nil {
		t.Fatalf("first LoadModules: %v", err)
	}
	loaded := mustSession(t, CardVendorPosta)

	vendors, err := LoadModules([]ModulePath{{Vendor: CardVendorPosta, Path: other}})
	if err == nil {
		t.Fatal("expected an error: the vendor is already loaded from another path")
	}
	if len(vendors) != 0 {
		t.Errorf("loaded vendors = %v, want none", vendors)
	}

	// The original module is untouched.
	if mustSession(t, CardVendorPosta).module != loaded.module {
		t.Error("the loaded module was replaced")
	}
	mustListSlots(t, loaded)
}

func TestLoadModulesReportsCauses(t *testing.T) {
	lib := setupSoftHsm(t)

	missing := filepath.Join(t.TempDir(), "missing.so")

	vendors, err := LoadModules([]ModulePath{
		{Vendor: CardVendorHalcom, Path: missing},
		{Vendor: CardVendorPosta, Path: lib},
	})

	if len(vendors) != 1 || vendors[0] != CardVendorPosta {
		t.Fatalf("loaded vendors = %v, want [Posta]", vendors)
	}
	if err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("error should name the module that failed, got %v", err)
	}
}

// B16
func TestLoadModulesRejectsEmptyPath(t *testing.T) {
	lib := setupSoftHsm(t)

	vendors, err := LoadModules([]ModulePath{
		{Vendor: CardVendorHalcom, Path: ""},
		{Vendor: CardVendorPosta, Path: lib},
	})

	if len(vendors) != 1 || vendors[0] != CardVendorPosta {
		t.Fatalf("loaded vendors = %v, want [Posta]", vendors)
	}
	if err == nil || !strings.Contains(err.Error(), CardVendorHalcom.String()) {
		t.Errorf("error should name the vendor with the empty path, got %v", err)
	}
}

func TestLoadModulesDuplicateVendor(t *testing.T) {
	lib := setupSoftHsm(t)

	vendors, err := LoadModules([]ModulePath{
		{Vendor: CardVendorPosta, Path: lib},
		{Vendor: CardVendorPosta, Path: lib},
	})
	if err == nil {
		t.Fatal("expected an error for a duplicate vendor")
	}
	if len(vendors) != 0 {
		t.Errorf("loaded vendors = %v, want none", vendors)
	}
	if len(GetLoadedVendors()) != 0 {
		t.Error("nothing should be loaded when the input is invalid")
	}
}

// B5
func TestDeinit(t *testing.T) {
	lib := setupSoftHsm(t)

	if _, err := LoadModules([]ModulePath{
		{Vendor: CardVendorMup, Path: lib},
		{Vendor: CardVendorPks, Path: lib},
	}); err != nil {
		t.Fatalf("LoadModules: %v", err)
	}
	session := mustSession(t, CardVendorMup)
	mustListSlots(t, session)

	Deinit()

	if v := GetLoadedVendors(); len(v) != 0 {
		t.Errorf("loaded vendors after Deinit = %v, want none", v)
	}
	if _, err := GetPkcsSession(CardVendorMup); err == nil {
		t.Error("GetPkcsSession should fail after Deinit")
	}
	if _, _, err := session.ListSlots(); !errors.Is(err, ErrModuleClosed) {
		t.Errorf("a session of an unloaded module: got %v, want ErrModuleClosed", err)
	}

	// Deinit is idempotent.
	Deinit()

	// And the modules can be loaded again.
	vendors, err := LoadModules([]ModulePath{
		{Vendor: CardVendorMup, Path: lib},
		{Vendor: CardVendorPks, Path: lib},
	})
	if err != nil || len(vendors) != 2 {
		t.Fatalf("LoadModules after Deinit: vendors=%v err=%v", vendors, err)
	}
	mustListSlots(t, mustSession(t, CardVendorPks))
}

func TestModuleKey(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "lib.so")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if moduleKey(file) != moduleKey(filepath.Join(dir, ".", "sub", "..", "lib.so")) {
		t.Error("equivalent paths must have the same key")
	}

	link := filepath.Join(dir, "link.so")
	if err := os.Symlink(file, link); err == nil {
		if moduleKey(file) != moduleKey(link) {
			t.Error("a symlink must have the key of its target")
		}
	}

	if moduleKey(file) == moduleKey(filepath.Join(dir, "other.so")) {
		t.Error("different files must have different keys")
	}

	// A path that doesn't exist still gets a stable key.
	if moduleKey("missing.so") != moduleKey("./missing.so") {
		t.Error("equivalent relative paths must have the same key")
	}
}
