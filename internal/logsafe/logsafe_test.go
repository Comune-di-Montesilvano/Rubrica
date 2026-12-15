package logsafe

import (
	"errors"
	"strings"
	"testing"
)

func TestS(t *testing.T) {
	cases := map[string]string{
		"mario.rossi":                   "mario.rossi",
		"x\n2026/01/01 [AUTH] login ok": "x 2026/01/01 [AUTH] login ok",
		"a\r\nb":                        "a  b",
		"":                              "",
	}
	for in, want := range cases {
		if got := S(in); got != want {
			t.Errorf("S(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestE(t *testing.T) {
	if got := E(nil); got != "<nil>" {
		t.Errorf("E(nil) = %q", got)
	}
	if got := E(errors.New("utente\nfalso")); got != "utente falso" {
		t.Errorf("E = %q", got)
	}
}

func FuzzS(f *testing.F) {
	for _, s := range []string{"utente", "a\nb", "a\r\nb", "\n\n", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := S(s)
		if strings.ContainsAny(out, "\r\n") {
			t.Fatalf("S(%q) = %q contiene a capo", s, out)
		}
		if len(out) != len(s) {
			t.Fatalf("S(%q) cambia lunghezza: %q", s, out)
		}
	})
}
