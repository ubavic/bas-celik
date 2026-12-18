package document

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type rfzoTransport func(*http.Request) (*http.Response, error)

func (f rfzoTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRFZOUpdate(t *testing.T) {
	original := rfzoClient
	t.Cleanup(func() { rfzoClient = original })
	for _, tc := range []struct {
		name, body, date, branch string
		fail                     bool
	}{
		{"both", `[{"overena_do_poslednja":"3.4.2030","ustanova_naziv":" Филијала Ниш "}]`, "3.4.2030.", "Филијала Ниш", false},
		{"missing branch", `[{"overena_do_poslednja":"3.4.2030."}]`, "3.4.2030.", "Card branch", false},
		{"blank branch", `[{"overena_do_poslednja":"3.4.2030.","ustanova_naziv":" "}]`, "3.4.2030.", "Card branch", false},
		{"missing date", `[{"ustanova_naziv":"New"}]`, "old", "Card branch", true},
		{"malformed", `[{`, "old", "Card branch", true},
		{"network error", "", "old", "Card branch", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := MedicalDocument{CardId: "12345678901", InsurantNumber: "98765432109", ValidUntil: "old", InsurerBranch: "Card branch"}
			rfzoClient = &http.Client{Transport: rfzoTransport(func(req *http.Request) (*http.Response, error) {
				body := tc.body
				if req.URL.String() == rfzoPageUrl {
					body = `'X-API-Secret': 'test'`
				} else if body == "" {
					return nil, context.DeadlineExceeded
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			err := doc.UpdateValidUntilDateFromRfzo(t.Context())
			if (err != nil) != tc.fail || doc.ValidUntil != tc.date || doc.InsurerBranch != tc.branch {
				t.Fatalf("date %q branch %q error %v", doc.ValidUntil, doc.InsurerBranch, err)
			}
			if tc.body == "" && (!errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), doc.CardId) || strings.Contains(err.Error(), doc.InsurantNumber)) {
				t.Error("expected a timeout without identifiers")
			}
		})
	}
}
