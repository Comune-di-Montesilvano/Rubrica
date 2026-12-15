package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

const stream = `{"config":{"protocol_version":"v1.0.0","scanner_name":"govulncheck"}}
{"osv":{"id":"GO-2026-0001"}}
{"finding":{"osv":"GO-2026-0001","fixed_version":"v1.27.6","trace":[{"module":"stdlib","version":"v1.27.5","package":"net/http","function":"Serve"}]}}
{"finding":{"osv":"GO-2026-0002","fixed_version":"v1.27.7","trace":[{"module":"stdlib","version":"v1.27.5","package":"crypto/tls"}]}}
{"finding":{"osv":"GO-2026-0010","fixed_version":"v0.61.0","trace":[{"module":"golang.org/x/crypto","version":"v0.60.0","package":"golang.org/x/crypto/ssh","function":"Dial"}]}}
{"finding":{"osv":"GO-2026-0011","fixed_version":"v0.62.0","trace":[{"module":"golang.org/x/crypto","version":"v0.60.0"}]}}
{"finding":{"osv":"GO-2026-0020","fixed_version":"v1.2.0","trace":[{"module":"example.com/Nuovo","version":"v1.1.0"}]}}
{"finding":{"osv":"GO-2026-0030","trace":[{"module":"example.com/senzafix","version":"v1.0.0"}]}}
{"finding":{"osv":"GO-2026-0040","fixed_version":"v2.0.1","trace":[{"module":"example.com/rotto","version":"v2.0.0"}]}}
`

func TestBuild(t *testing.T) {
	fs, err := Findings(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	px := fakeProxy{
		published: map[string]time.Time{
			"golang.org/x/crypto@v0.62.0": now.Add(-72 * time.Hour),
			"example.com/Nuovo@v1.2.0":    now.Add(-2 * time.Hour),
		},
	}
	p := Build(fs, px, 48*time.Hour, now)

	// x/crypto: la versione che chiude ENTRAMBI gli advisory (la piu' alta delle corrette).
	if len(p.Modules) != 1 || p.Modules[0].Path != "golang.org/x/crypto" || p.Modules[0].To != "v0.62.0" ||
		p.Modules[0].From != "v0.60.0" || !reflect.DeepEqual(p.Modules[0].IDs, []string{"GO-2026-0010", "GO-2026-0011"}) {
		t.Errorf("modules = %+v", p.Modules)
	}
	// Troppo recente e non verificabile: in attesa, mai applicate. Senza fix: ignorato.
	if len(p.Pending) != 2 || p.Pending[0].Path != "example.com/Nuovo" || !strings.Contains(p.Pending[0].Reason, "meno di") ||
		p.Pending[1].Path != "example.com/rotto" || !strings.Contains(p.Pending[1].Reason, "non verificabile") {
		t.Errorf("pending = %+v", p.Pending)
	}
	if p.Stdlib == nil || p.Stdlib.MinGo != "1.27.7" || len(p.Stdlib.IDs) != 2 {
		t.Errorf("stdlib = %+v", p.Stdlib)
	}
	if len(p.IDs) != 6 {
		t.Errorf("ids = %v", p.IDs)
	}
}

type fakeProxy struct {
	published map[string]time.Time
	tags      map[string][]string
}

func (f fakeProxy) Info(path, v string) (time.Time, error) {
	if t, ok := f.published[path+"@"+v]; ok {
		return t, nil
	}
	return time.Time{}, errors.New("404")
}

func (f fakeProxy) List(path string) ([]string, error) {
	if t, ok := f.tags[path]; ok {
		return t, nil
	}
	return nil, errors.New("404")
}

func TestTarget(t *testing.T) {
	px := fakeProxy{tags: map[string][]string{
		"golang.org/x/crypto":  {"v0.57.0", "v0.58.0", "v0.59.0-rc.1", "v0.59.0", "v0.58.1"},
		"example.com/senzatag": {"v1.0.0"},
	}}
	for _, tc := range []struct{ path, fixed, want string }{
		// Pseudo-versione del commit della fix → primo tag che la contiene (v0.58.1 > v0.58.1-0.x).
		{"golang.org/x/crypto", "v0.58.1-0.20261009181718-2f1f834330b2", "v0.58.1"},
		{"golang.org/x/crypto", "v0.58.0", "v0.58.0"},
		// Nessun tag successivo, o elenco non leggibile: la versione dell'advisory.
		{"example.com/senzatag", "v1.0.1-0.20261201000000-abcdef123456", "v1.0.1-0.20261201000000-abcdef123456"},
		{"example.com/assente", "v2.0.0", "v2.0.0"},
	} {
		if got := Target(px, tc.path, tc.fixed); got != tc.want {
			t.Errorf("Target(%s, %s) = %s, want %s", tc.path, tc.fixed, got, tc.want)
		}
	}
}

func TestBuildNessunaRegressione(t *testing.T) {
	// go.mod gia' oltre la versione corretta (analisi vecchia): niente downgrade.
	fs := []finding{{OSV: "GO-1", FixedVersion: "v1.2.0"}}
	fs[0].Trace = append(fs[0].Trace, struct {
		Module  string `json:"module"`
		Version string `json:"version"`
	}{"example.com/m", "v1.3.0"})
	p := Build(fs, fakeProxy{}, time.Hour, now)
	if len(p.Modules) != 0 || len(p.Pending) != 0 || p.Stdlib != nil {
		t.Errorf("plan = %+v", p)
	}
}

func TestFindingsInputNonValido(t *testing.T) {
	for _, in := range []string{`{"SchemaVersion":2}`, `{"finding":`, ``} {
		if _, err := Findings(strings.NewReader(in)); err == nil {
			t.Errorf("%q: atteso errore", in)
		}
	}
}

func TestCompare(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"v1.2.3", "v1.2.3", 0},
		{"v1.2.10", "v1.2.9", 1},
		{"v0.60.0", "v0.62.0", -1},
		{"v1.0.0-rc.1", "v1.0.0", -1},
		{"go1.27.6", "v1.27.5", 1},
		{"", "v0.0.1", -1},
		{"v2.0.0", "", 1},
	} {
		if got := Compare(tc.a, tc.b); got != tc.want {
			t.Errorf("Compare(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestHTTPProxy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Case-encoding del protocollo GOPROXY.
		switch r.URL.Path {
		case "/example.com/!nuovo/@v/v1.2.0.info":
			_ = json.NewEncoder(w).Encode(map[string]string{"Version": "v1.2.0", "Time": "2026-12-01T10:00:00Z"})
		case "/example.com/!nuovo/@v/list":
			_, _ = w.Write([]byte("v1.1.0\nv1.2.0\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	px := HTTPProxy{Base: srv.URL, Client: srv.Client()}
	got, err := px.Info("example.com/Nuovo", "v1.2.0")
	if err != nil || !got.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %v, %v", got, err)
	}
	if tags, err := px.List("example.com/Nuovo"); err != nil || !reflect.DeepEqual(tags, []string{"v1.1.0", "v1.2.0"}) {
		t.Fatalf("list = %v, %v", tags, err)
	}
	if _, err := px.Info("example.com/assente", "v1.0.0"); err == nil {
		t.Fatal("atteso errore su 404")
	}
}
