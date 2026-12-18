//go:build medical_reader

package card

import (
	"crypto/x509"
	"os"
	"testing"

	"github.com/ebfe/scard"
)

// go test -tags medical_reader ./card -run TestMedicalReader -count=1 -v
// Optional PEM bundles enable offline chain checks without system AIA requests.
func TestMedicalReader(t *testing.T) {
	ctx, e := scard.EstablishContext()
	if e != nil {
		t.Fatal("context")
	}
	defer ctx.Release()
	rs, e := ctx.ListReaders()
	if e != nil || len(rs) != 1 {
		t.Fatal("reader")
	}
	sc, e := ctx.Connect(rs[0], scard.ShareShared, scard.ProtocolAny)
	if e != nil {
		t.Fatal("connect")
	}
	defer sc.Disconnect(scard.LeaveCard)
	v := MedicalCard{smartCard: sc}
	if v.InitCard() != nil {
		t.Fatal("init")
	}
	if v.ReadCard() != nil {
		t.Fatal("read")
	}

	if _, e := v.GetDocument(); e != nil {
		t.Fatal("document parse failed")
	}
	result := v.ReadCrypto()
	if result.Holder == nil {
		t.Error("missing holder certificate")
	}
	for i, match := range result.Matches {
		if !match {
			t.Errorf("block %d unverified", i+1)
		}
	}
	t.Log("signature matches", result.Matches)
	if os.Getenv("RFZO_ROOTS") == "" {
		return
	}
	loadPool := func(name string) *x509.CertPool {
		pool := x509.NewCertPool()
		if path := os.Getenv(name); path != "" {
			data, err := os.ReadFile(path)
			if err != nil || !pool.AppendCertsFromPEM(data) {
				t.Fatalf("invalid %s bundle", name)
			}
		}
		return pool
	}
	opts := x509.VerifyOptions{Roots: loadPool("RFZO_ROOTS"), Intermediates: loadPool("RFZO_INTERMEDIATES"), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
	for i, c := range append(result.Signers[:], result.Holder) {
		if c == nil {
			t.Errorf("missing certificate %d", i)
			continue
		}
		if i == 3 {
			opts.KeyUsages = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
		if _, err := c.Verify(opts); err != nil {
			t.Errorf("certificate %d chain unverified (%T)", i, err)
		}
	}

}
