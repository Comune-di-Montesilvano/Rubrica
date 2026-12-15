package pbx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Pinning del certificato del centralino: primo contatto accettato e registrato, poi
// solo lo stesso certificato.
func TestClientTLSPinning(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	want := Fingerprint(srv.Certificate().Raw)

	get := func(c *Client) error {
		resp, err := c.http.Get(srv.URL)
		if err == nil {
			resp.Body.Close()
		}
		return err
	}

	tofu := NewClient(srv.URL, "")
	if err := get(tofu); err != nil {
		t.Fatalf("senza pin: %v", err)
	}
	if got := tofu.SeenFingerprint(); got != want {
		t.Fatalf("SeenFingerprint = %q, atteso %q", got, want)
	}

	if err := get(NewClient(srv.URL, want)); err != nil {
		t.Fatalf("pin corretto rifiutato: %v", err)
	}
	if err := get(NewClient(srv.URL, "  "+string([]rune(want))+"  ")); err != nil {
		t.Fatalf("pin con spazi rifiutato: %v", err)
	}

	err := get(NewClient(srv.URL, "00"+want[2:]))
	var mismatch *PinMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("pin diverso: errore %v, atteso PinMismatchError", err)
	}
	if mismatch.Got != want {
		t.Errorf("PinMismatchError.Got = %q, atteso %q", mismatch.Got, want)
	}
}
