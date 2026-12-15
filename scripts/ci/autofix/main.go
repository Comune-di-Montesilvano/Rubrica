// Comando autofix: piano delle correzioni di sicurezza per security-autofix.yml.
//
// Legge l'output JSON di govulncheck (main) e decide:
//
//   - moduli Go: versione corretta piu' bassa che chiude tutti gli advisory del modulo,
//     pubblicata sul proxy da almeno -min-age (una release appena uscita, anche compromessa,
//     non entra in automatico); piu' giovane → in attesa;
//
//   - libreria standard: versione Go minima che chiude gli advisory (la applica il workflow
//     aggiornando il digest del FROM golang).
//
//     go run ./scripts/ci/autofix -govulncheck vuln.json [-proxy URL] [-min-age 48h] > plan.json
//
// Nessuna modifica ai file: il workflow applica il piano (go get, digest) e lo prova.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Plan e' l'output (JSON) letto dal workflow.
type Plan struct {
	Modules []ModuleFix `json:"modules"` // da applicare: go get path@to
	Pending []ModuleFix `json:"pending"` // versione corretta troppo recente o non verificabile
	Stdlib  *StdlibFix  `json:"stdlib"`  // nil: nessun advisory della libreria standard
	IDs     []string    `json:"ids"`     // tutti gli advisory con correzione
}

type ModuleFix struct {
	Path      string   `json:"path"`
	From      string   `json:"from"`
	To        string   `json:"to"`
	IDs       []string `json:"ids"`
	Published string   `json:"published,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

type StdlibFix struct {
	MinGo string   `json:"min_go"` // es. 1.27.6 (senza "go"/"v")
	IDs   []string `json:"ids"`
}

type finding struct {
	OSV          string `json:"osv"`
	FixedVersion string `json:"fixed_version"`
	Trace        []struct {
		Module  string `json:"module"`
		Version string `json:"version"`
	} `json:"trace"`
}

// Findings legge lo stream JSON di govulncheck (oggetti concatenati) e restituisce i
// finding con versione corretta. Senza il messaggio "config" l'input non e' di govulncheck.
func Findings(r io.Reader) ([]finding, error) {
	dec := json.NewDecoder(bufio.NewReader(r))
	var out []finding
	seenConfig := false
	for {
		var msg struct {
			Config  json.RawMessage `json:"config"`
			Finding *finding        `json:"finding"`
		}
		if err := dec.Decode(&msg); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("JSON di govulncheck non valido: %w", err)
		}
		if msg.Config != nil {
			seenConfig = true
		}
		if f := msg.Finding; f != nil && f.FixedVersion != "" && len(f.Trace) > 0 && f.Trace[0].Module != "" {
			out = append(out, *f)
		}
	}
	if !seenConfig {
		return nil, fmt.Errorf("input senza messaggio config: non e' output di govulncheck -format json")
	}
	return out, nil
}

// Proxy e' il proxy dei moduli: data di pubblicazione di path@version ed elenco delle
// versioni taggate.
type Proxy interface {
	Info(path, version string) (time.Time, error)
	List(path string) ([]string, error)
}

// Target: la release taggata piu' bassa >= fixed. Gli advisory indicano spesso come
// correzione una pseudo-versione (il commit della fix): se esiste gia' un tag che la
// contiene si usa quello; altrimenti fixed cosi' com'e'.
func Target(p Proxy, path, fixed string) string {
	tags, err := p.List(path)
	if err != nil {
		return fixed
	}
	best := ""
	for _, t := range tags {
		if _, pre := split(t); pre != "" || Compare(t, fixed) < 0 {
			continue
		}
		if best == "" || Compare(t, best) < 0 {
			best = t
		}
	}
	if best == "" {
		return fixed
	}
	return best
}

// Build costruisce il piano: per modulo la versione corretta piu' alta tra quelle dei suoi
// advisory (la piu' bassa che li chiude tutti), portata al primo tag che la contiene; mai un
// downgrade.
func Build(fs []finding, px Proxy, minAge time.Duration, now time.Time) Plan {
	type acc struct {
		from, to string
		ids      map[string]bool
	}
	mods := map[string]*acc{}
	std := map[string]bool{}
	stdMin := ""
	all := map[string]bool{}
	for _, f := range fs {
		mod := f.Trace[0].Module
		all[f.OSV] = true
		if mod == "stdlib" || mod == "toolchain" {
			std[f.OSV] = true
			if Compare(f.FixedVersion, stdMin) > 0 {
				stdMin = f.FixedVersion
			}
			continue
		}
		a := mods[mod]
		if a == nil {
			a = &acc{ids: map[string]bool{}}
			mods[mod] = a
		}
		a.ids[f.OSV] = true
		if v := f.Trace[0].Version; v != "" {
			a.from = v
		}
		if Compare(f.FixedVersion, a.to) > 0 {
			a.to = f.FixedVersion
		}
	}

	p := Plan{Modules: []ModuleFix{}, Pending: []ModuleFix{}, IDs: keys(all)}
	for _, path := range sortedKeys(mods) {
		a := mods[path]
		if a.from != "" && Compare(a.to, a.from) <= 0 {
			continue // gia' alla versione corretta (go.mod piu' avanti dell'analisi)
		}
		m := ModuleFix{Path: path, From: a.from, To: Target(px, path, a.to), IDs: keys(a.ids)}
		t, err := px.Info(path, m.To)
		switch {
		case err != nil:
			m.Reason = "data di pubblicazione non verificabile: " + err.Error()
			p.Pending = append(p.Pending, m)
		case now.Sub(t) < minAge:
			m.Published = t.UTC().Format(time.RFC3339)
			m.Reason = fmt.Sprintf("pubblicata da meno di %s", minAge)
			p.Pending = append(p.Pending, m)
		default:
			m.Published = t.UTC().Format(time.RFC3339)
			p.Modules = append(p.Modules, m)
		}
	}
	if len(std) > 0 {
		p.Stdlib = &StdlibFix{MinGo: strings.TrimPrefix(strings.TrimPrefix(stdMin, "v"), "go"), IDs: keys(std)}
	}
	return p
}

// Compare confronta versioni semver (vX.Y.Z[-pre], anche goX.Y.Z); "" e' la piu' bassa.
func Compare(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return -1
	}
	if b == "" {
		return 1
	}
	na, pa := split(a)
	nb, pb := split(b)
	for i := range 3 {
		if na[i] != nb[i] {
			if na[i] < nb[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case pa == pb:
		return 0
	case pa == "": // release > pre-release
		return 1
	case pb == "":
		return -1
	case pa < pb:
		return -1
	default:
		return 1
	}
}

func split(v string) ([3]int, string) {
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "go")
	pre := ""
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v, pre = v[:i], v[i:]
	}
	var n [3]int
	for i, s := range strings.SplitN(v, ".", 3) {
		n[i], _ = strconv.Atoi(s)
	}
	return n, pre
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedKeys[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// escapePath applica il case-encoding del protocollo GOPROXY (maiuscola → !minuscola).
func escapePath(p string) string {
	var b strings.Builder
	for _, r := range p {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// HTTPProxy parla il protocollo GOPROXY (<proxy>/<path>/@v/...).
type HTTPProxy struct {
	Base   string
	Client *http.Client
}

func (h HTTPProxy) get(path, file string) ([]byte, error) {
	u := strings.TrimSuffix(h.Base, "/") + "/" + escapePath(path) + "/@v/" + file
	resp, err := h.Client.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

// Info legge {Version, Time} da @v/<version>.info.
func (h HTTPProxy) Info(path, version string) (time.Time, error) {
	b, err := h.get(path, url.PathEscape(escapePath(version))+".info")
	if err != nil {
		return time.Time{}, err
	}
	var info struct{ Time time.Time }
	if err := json.Unmarshal(b, &info); err != nil {
		return time.Time{}, err
	}
	if info.Time.IsZero() {
		return time.Time{}, fmt.Errorf("%s@%s: data assente", path, version)
	}
	return info.Time, nil
}

// List legge le versioni taggate da @v/list (una per riga).
func (h HTTPProxy) List(path string) ([]string, error) {
	b, err := h.get(path, "list")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(b)), nil
}

func main() {
	in := flag.String("govulncheck", "", "file JSON di govulncheck -format json")
	proxy := flag.String("proxy", "https://proxy.golang.org", "proxy dei moduli Go")
	minAge := flag.Duration("min-age", 48*time.Hour, "eta' minima della versione corretta")
	flag.Parse()
	f, err := os.Open(*in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	defer f.Close()
	fs, err := Findings(f)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	plan := Build(fs, HTTPProxy{Base: *proxy, Client: &http.Client{Timeout: 20 * time.Second}}, *minAge, time.Now())
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(plan); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
