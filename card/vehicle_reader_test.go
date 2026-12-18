//go:build vehicle_reader

package card

import (
	"testing"

	"github.com/ebfe/scard"
)

// Run with a single connected reader and a vehicle registration card inserted:
// go test -tags vehicle_reader ./card -run TestVehicleReader -v -count=1
func TestVehicleReader(t *testing.T) {
	ctx, err := scard.EstablishContext()
	if err != nil {
		t.Fatal(err)
	}
	defer ctx.Release()
	readers, err := ctx.ListReaders()
	if err != nil {
		t.Fatal(err)
	}
	if len(readers) != 1 {
		t.Fatalf("expected one PC/SC reader, found %d", len(readers))
	}
	sc, err := ctx.Connect(readers[0], scard.ShareShared, scard.ProtocolAny)
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Disconnect(scard.LeaveCard)
	v := VehicleCard{smartCard: sc}
	if v.InitCard() != nil {
		t.Fatal("vehicle application unavailable")
	}
	if v.ReadCard() != nil {
		t.Fatal("registration read failed")
	}
	for i, r := range v.RegistrationSignatures() {
		if r.Err != nil {
			t.Errorf("file %c: certificate loaded=%t, signature unverified", 'A'+i, r.Certificate != nil)
			continue
		}
		t.Logf("file %c: signature matches (%s)", 'A'+i, r.Algorithm)
		if !r.ChainVerified {
			t.Errorf("file %c: chain verification failed: %v", 'A'+i, verifyRegistrationChain(r.Certificate))
		}
	}
}
