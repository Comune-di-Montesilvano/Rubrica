package remota

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

const testPassword = "password-di-prova-lunga"

type fakeCercatore struct {
	res   Risultati
	err   error
	calls []string
}

func (f *fakeCercatore) Cerca(_ context.Context, q string) (Risultati, error) {
	f.calls = append(f.calls, q)
	return f.res, f.err
}

type testEnv struct {
	h      http.Handler
	clock  *fakeClock
	sleeps []time.Duration
	fake   *fakeCercatore
	lim    *Limiter
}

func newTestEnv(t *testing.T, trustProxy bool) *testEnv {
	t.Helper()
	e := &testEnv{clock: newFakeClock(), fake: &fakeCercatore{}}
	e.lim = NewLimiter(e.clock.now)
	cfg := Config{Port: "8090", RubricaURL: "http://x", Password: testPassword, SessionSecret: strings.Repeat("k", 32), TrustProxy: trustProxy}
	s := NewServer(cfg, e.fake, e.lim)
	s.Sleep = func(d time.Duration) { e.sleeps = append(e.sleeps, d) }
	s.Now = e.clock.now
	e.h = s.Handler()
	return e
}

var csrfRe = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

func (e *testEnv) do(req *http.Request, cookie *http.Cookie) *httptest.ResponseRecorder {
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == "rubrica_remota" {
			return c
		}
	}
	return nil
}

// loginForm: GET /login → cookie di sessione e token CSRF.
func (e *testEnv) loginForm(t *testing.T) (*http.Cookie, string) {
	t.Helper()
	rec := e.do(httptest.NewRequest("GET", "/login", nil), nil)
	m := csrfRe.FindStringSubmatch(rec.Body.String())
	c := sessionCookie(rec)
	if rec.Code != 200 || m == nil || c == nil {
		t.Fatalf("form login: %d cookie=%v\n%s", rec.Code, c, rec.Body)
	}
	return c, m[1]
}

func (e *testEnv) postLogin(cookie *http.Cookie, csrf, pw, remoteAddr, xff string) *httptest.ResponseRecorder {
	form := url.Values{"csrf": {csrf}, "password": {pw}}
	req := httptest.NewRequest("POST", "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remoteAddr
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	return e.do(req, cookie)
}

func (e *testEnv) login(t *testing.T) *http.Cookie {
	t.Helper()
	c, tok := e.loginForm(t)
	rec := e.postLogin(c, tok, testPassword, "9.9.9.9:1234", "")
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "./" {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	return sessionCookie(rec)
}

func (e *testEnv) failLogins(t *testing.T, n int, remoteAddr, xff string) {
	t.Helper()
	for i := 0; i < n; i++ {
		c, tok := e.loginForm(t)
		e.postLogin(c, tok, "sbagliata", remoteAddr, xff)
	}
}

func TestRedirectSenzaSessione(t *testing.T) {
	e := newTestEnv(t, false)
	for _, p := range []string{"/", "/cerca?q=ro"} {
		rec := e.do(httptest.NewRequest("GET", p, nil), nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "login" {
			t.Errorf("%s: %d %q", p, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := e.do(httptest.NewRequest("GET", "/health", nil), nil); rec.Code != 200 {
		t.Errorf("/health: %d", rec.Code)
	}
	if len(e.fake.calls) != 0 {
		t.Fatal("ricerca eseguita senza sessione")
	}
}

func TestAssetStatici(t *testing.T) {
	e := newTestEnv(t, false)
	for _, p := range []string{"/static/stile.css", "/static/tastiera.js"} {
		if rec := e.do(httptest.NewRequest("GET", p, nil), nil); rec.Code != 200 || rec.Body.Len() == 0 {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}

func TestLoginOK(t *testing.T) {
	e := newTestEnv(t, false)
	c := e.login(t)
	if c == nil || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 7*24*3600 {
		t.Fatalf("cookie %#v", c)
	}
	if rec := e.do(httptest.NewRequest("GET", "/", nil), c); rec.Code != 200 {
		t.Fatalf("/ dopo login: %d", rec.Code)
	}
}

func TestLoginPasswordErrata(t *testing.T) {
	e := newTestEnv(t, false)
	c, tok := e.loginForm(t)
	rec := e.postLogin(c, tok, "sbagliata", "1.1.1.1:5", "")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "Password non corretta.") || !strings.Contains(body, `role="alert"`) {
		t.Fatalf("%d %s", rec.Code, body)
	}
	if len(e.sleeps) != 1 || e.sleeps[0] != time.Second {
		t.Fatalf("sleeps %v", e.sleeps)
	}
	if strings.Contains(body, "sbagliata") {
		t.Fatal("password rimandata nella pagina")
	}
	// il form rimandato è riutilizzabile: nuovo token valido
	if m := csrfRe.FindStringSubmatch(body); m == nil {
		t.Fatal("form senza token dopo errore")
	}
}

func TestLoginCSRF(t *testing.T) {
	e := newTestEnv(t, false)
	c, _ := e.loginForm(t)
	for _, tok := range []string{"", "token-falso"} {
		rec := e.postLogin(c, tok, testPassword, "1.1.1.1:5", "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Sessione scaduta") || !strings.Contains(rec.Body.String(), `role="alert"`) || sessionCookie(rec) == nil {
			t.Errorf("csrf %q: %d %s", tok, rec.Code, rec.Body)
		}
	}
	// nessun cookie di sessione: niente token da confrontare
	if rec := e.postLogin(nil, "qualsiasi", testPassword, "1.1.1.1:5", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "HTTPS") {
		t.Errorf("senza cookie: %d", rec.Code)
	}
	if len(e.sleeps) != 0 {
		t.Fatal("Fail chiamato su CSRF non valido")
	}
}

func TestLoginBloccato(t *testing.T) {
	e := newTestEnv(t, false)
	e.failLogins(t, 10, "1.1.1.1:5", "")
	c, tok := e.loginForm(t)
	rec := e.postLogin(c, tok, testPassword, "1.1.1.1:6", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Troppi tentativi, riprova tra 15 minuti.") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	e.clock.add(14*time.Minute + 30*time.Second)
	c, tok = e.loginForm(t)
	if rec := e.postLogin(c, tok, testPassword, "1.1.1.1:6", ""); !strings.Contains(rec.Body.String(), "riprova tra 1 minuto.") {
		t.Fatalf("arrotondamento: %s", rec.Body)
	}
}

func TestXForwardedForIgnorato(t *testing.T) {
	e := newTestEnv(t, false)
	for i := 0; i < 10; i++ {
		c, tok := e.loginForm(t)
		e.postLogin(c, tok, "sbagliata", "1.1.1.1:5", fmt.Sprintf("8.8.8.%d", i))
	}
	c, tok := e.loginForm(t)
	if rec := e.postLogin(c, tok, testPassword, "1.1.1.1:5", "7.7.7.7"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Troppi tentativi") {
		t.Fatalf("XFF non fidato usato: %d", rec.Code)
	}
}

func TestXForwardedForFidato(t *testing.T) {
	e := newTestEnv(t, true)
	e.failLogins(t, 10, "10.0.0.1:5", "3.3.3.3, 1.1.1.1")
	c, tok := e.loginForm(t)
	if rec := e.postLogin(c, tok, testPassword, "10.0.0.1:5", "2.2.2.2"); rec.Code != http.StatusSeeOther {
		t.Fatalf("IP diverso bloccato: %d", rec.Code)
	}
	c, tok = e.loginForm(t)
	if rec := e.postLogin(c, tok, testPassword, "10.0.0.1:5", "1.1.1.1"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Troppi tentativi") {
		t.Fatalf("IP bloccato (ultimo hop XFF) non bloccato: %d", rec.Code)
	}
}

func TestSessioneValidaDuranteBlocco(t *testing.T) {
	e := newTestEnv(t, false)
	c := e.login(t)
	e.failLogins(t, 10, "9.9.9.9:1234", "")
	req := httptest.NewRequest("GET", "/cerca?q=ro", nil)
	req.RemoteAddr = "9.9.9.9:1234"
	if rec := e.do(req, c); rec.Code != 200 || len(e.fake.calls) != 1 {
		t.Fatalf("%d calls=%v", rec.Code, e.fake.calls)
	}
}

func (e *testEnv) cerca(t *testing.T, c *http.Cookie, q string) string {
	t.Helper()
	rec := e.do(httptest.NewRequest("GET", "/cerca?q="+url.QueryEscape(q), nil), c)
	if rec.Code != 200 {
		t.Fatalf("cerca: %d", rec.Code)
	}
	return rec.Body.String()
}

func TestCercaRender(t *testing.T) {
	e := newTestEnv(t, false)
	e.fake.res = Risultati{
		Uffici:  []Ufficio{{Nome: "Ufficio Tributi", Numero: "600"}},
		Persone: []Persona{{Nome: "Mario <b>Rossi</b>", Reparto: "Tributi & Co", Interno: "700, 701", Mail: "m@x.it"}},
	}
	body := e.cerca(t, e.login(t), "ro")
	for _, want := range []string{
		`id="esito"`, "2 risultati per «ro»", `value="ro"`,
		// nome e numero subito, nello stesso titolo (tasto H dello screen reader)
		`<h4><span role="text">Ufficio Tributi, numero <span class="num"><span aria-hidden="true">600</span><span class="sr">6 0 0</span></span></span></h4>`,
		`<h4><span role="text">Mario &lt;b&gt;Rossi&lt;/b&gt;, interno <span class="num"><span aria-hidden="true">700, 701</span><span class="sr">7 0 0, 7 0 1</span></span></span></h4>`,
		// reparto per ultimo, dopo il titolo
		`<p class="reparto">Tributi &amp; Co</p>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("manca %q", want)
		}
	}
	for _, unwanted := range []string{"m@x.it", "mailto:", "Email", "<ul>", "<li>"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("presente %q (mail/elenchi non servono, rumore per lo screen reader)", unwanted)
		}
	}
	if u, p := strings.Index(body, "<h3>Uffici</h3>"), strings.Index(body, "<h3>Persone</h3>"); u < 0 || p < 0 || u > p {
		t.Errorf("ordine sezioni: uffici=%d persone=%d", u, p)
	}
	if strings.Contains(body, "autofocus") {
		t.Error("autofocus sul campo con risultati presenti")
	}
}

func TestCercaUnRisultatoSenzaUffici(t *testing.T) {
	e := newTestEnv(t, false)
	e.fake.res = Risultati{Persone: []Persona{{Nome: "Anna Bianchi", Interno: "702"}}}
	body := e.cerca(t, e.login(t), "anna")
	if !strings.Contains(body, "1 risultato per «anna»") || strings.Contains(body, "<h3>Uffici</h3>") || strings.Contains(body, `class="reparto"`) {
		t.Fatalf("%s", body)
	}
}

func TestCercaSenzaNumeroEsclusi(t *testing.T) {
	e := newTestEnv(t, false)
	e.fake.res = Risultati{
		Uffici:  []Ufficio{{Nome: "Ufficio Vuoto", Numero: " "}, {Nome: "Ufficio Tari", Numero: "431"}},
		Persone: []Persona{{Nome: "Angela Erspamer", Reparto: "Segreteria"}, {Nome: "Luca Verdi", Interno: "702"}},
	}
	body := e.cerca(t, e.login(t), "tari")
	if strings.Contains(body, "Erspamer") || strings.Contains(body, "Ufficio Vuoto") || strings.Contains(body, "nessun interno") {
		t.Errorf("voci senza numero mostrate")
	}
	if !strings.Contains(body, "2 risultati per «tari»") {
		t.Errorf("conteggio deve escludere le voci senza numero")
	}

	e.fake.res = Risultati{Persone: []Persona{{Nome: "Angela Erspamer"}}}
	if body := e.cerca(t, e.login(t), "erspamer"); !strings.Contains(body, "Nessun risultato per «erspamer»") || strings.Contains(body, "<h3>Persone</h3>") {
		t.Errorf("solo voci senza numero: atteso nessun risultato")
	}
}

func TestCercaMaiuscoleLeggibili(t *testing.T) {
	e := newTestEnv(t, false)
	e.fake.res = Risultati{
		Uffici:  []Ufficio{{Nome: "UFFICIO PROTOCOLLO", Numero: "601"}},
		Persone: []Persona{{Nome: "ALFREDO CAPOGROSSO", Reparto: "POLIZIA LOCALE", Interno: "590"}},
	}
	body := e.cerca(t, e.login(t), "al")
	for _, want := range []string{"<h4><span role=\"text\">Ufficio Protocollo, numero", "<h4><span role=\"text\">Alfredo Capogrosso, interno", `<p class="reparto">Polizia Locale</p>`} {
		if !strings.Contains(body, want) {
			t.Errorf("manca %q", want)
		}
	}
}

func TestLeggibile(t *testing.T) {
	cases := map[string]string{
		"ALFREDO CAPOGROSSO":  "Alfredo Capogrosso",
		"GABRIELE D'ANNUNZIO": "Gabriele D'Annunzio",
		"ROSSI-BIANCHI ANNA":  "Rossi-Bianchi Anna",
		"NICOLÒ DI ROSARIO":   "Nicolò Di Rosario",
		"Mario Rossi":         "Mario Rossi",        // già misto: invariato
		"Amministrazione IT":  "Amministrazione IT", // misto: invariato
		"":                    "",
		"700":                 "700",
	}
	for in, want := range cases {
		if got := leggibile(in); got != want {
			t.Errorf("leggibile(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestCercaZeroEcorta(t *testing.T) {
	e := newTestEnv(t, false)
	c := e.login(t)
	if body := e.cerca(t, c, "xx"); !strings.Contains(body, "Nessun risultato per «xx». Prova con il solo cognome.") {
		t.Errorf("zero: %s", body)
	}
	e.fake.calls = nil
	if body := e.cerca(t, c, "a"); !strings.Contains(body, "Scrivi almeno 2 lettere.") || len(e.fake.calls) != 0 {
		t.Errorf("corta: calls=%v", e.fake.calls)
	}
	if body := e.cerca(t, c, ""); !strings.Contains(body, "autofocus") || strings.Contains(body, `id="esito"`) {
		t.Errorf("pagina vuota senza autofocus o con esito")
	}
}

func TestCercaRubricaGiu(t *testing.T) {
	e := newTestEnv(t, false)
	e.fake.err = errors.New("connection refused")
	body := e.cerca(t, e.login(t), "rossi")
	if !strings.Contains(body, `role="alert"`) || !strings.Contains(body, "Ricerca non disponibile, riprova tra poco.") {
		t.Fatalf("%s", body)
	}
}

func TestHeaderSicurezza(t *testing.T) {
	e := newTestEnv(t, false)
	c := e.login(t)
	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
		"X-Frame-Options":         "DENY",
		"Cache-Control":           "no-store",
	}
	for _, p := range []string{"/login", "/cerca?q=ro"} {
		h := e.do(httptest.NewRequest("GET", p, nil), c).Header()
		for k, v := range want {
			if h.Get(k) != v {
				t.Errorf("%s %s = %q", p, k, h.Get(k))
			}
		}
	}
}

func TestLogout(t *testing.T) {
	e := newTestEnv(t, false)
	c := e.login(t)
	m := csrfRe.FindStringSubmatch(e.do(httptest.NewRequest("GET", "/", nil), c).Body.String())
	if m == nil {
		t.Fatal("token CSRF assente nel form di uscita")
	}
	bad := httptest.NewRequest("POST", "/logout", strings.NewReader("csrf=x"))
	bad.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := e.do(bad, c); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "./" || sessionCookie(rec) != nil {
		t.Fatalf("logout con csrf errato: %d", rec.Code)
	}
	req := httptest.NewRequest("POST", "/logout", strings.NewReader("csrf="+url.QueryEscape(m[1])))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := e.do(req, c)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "login" {
		t.Fatalf("logout: %d", rec.Code)
	}
	if out := sessionCookie(rec); out == nil || out.MaxAge >= 0 {
		t.Fatalf("cookie non cancellato: %#v", out)
	}
}

func TestCifre(t *testing.T) {
	cases := map[string]string{"700": "7 0 0", "700, 701": "7 0 0, 7 0 1", "": "", "0850000000": "0 8 5 0 0 0 0 0 0 0"}
	for in, want := range cases {
		if got := cifre(in); got != want {
			t.Errorf("cifre(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestXForwardedForNonIP(t *testing.T) {
	e := newTestEnv(t, true)
	for i := 0; i < 10; i++ {
		c, tok := e.loginForm(t)
		e.postLogin(c, tok, "sbagliata", "10.0.0.1:5", fmt.Sprintf("spazzatura-%d", i))
	}
	c, tok := e.loginForm(t)
	if rec := e.postLogin(c, tok, testPassword, "10.0.0.1:5", "altra-spazzatura"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Troppi tentativi") {
		t.Fatalf("XFF non IP usato come chiave: %d", rec.Code)
	}
	e.lim.mu.Lock()
	n := len(e.lim.ips)
	e.lim.mu.Unlock()
	if n != 1 {
		t.Fatalf("chiavi nel limiter: %d", n)
	}
}

func TestSessioneScadeDopo7Giorni(t *testing.T) {
	e := newTestEnv(t, false)
	c := e.login(t)
	e.clock.add(7*24*time.Hour - time.Minute)
	if rec := e.do(httptest.NewRequest("GET", "/", nil), c); rec.Code != 200 {
		t.Fatalf("sessione scaduta troppo presto: %d", rec.Code)
	}
	e.clock.add(2 * time.Minute)
	if rec := e.do(httptest.NewRequest("GET", "/", nil), c); rec.Code != http.StatusSeeOther {
		t.Fatalf("sessione di 7 giorni ancora valida: %d", rec.Code)
	}
}

func TestErroriAnnunciati(t *testing.T) {
	e := newTestEnv(t, false)
	c, tok := e.loginForm(t)
	body := e.postLogin(c, tok, "sbagliata", "1.1.1.1:5", "").Body.String()
	for _, want := range []string{`id="errore"`, `aria-invalid="true"`, `aria-describedby="errore"`} {
		if !strings.Contains(body, want) {
			t.Errorf("login: manca %q", want)
		}
	}
	e.fake.err = errors.New("giù")
	body = e.cerca(t, e.login(t), "rossi")
	if !strings.Contains(body, `id="esito"`) || !strings.Contains(body, "Ricerca non disponibile, riprova tra poco.") {
		t.Errorf("errore ricerca non focalizzabile: %s", body)
	}
}

func TestCercaNumeriBrevi(t *testing.T) {
	e := newTestEnv(t, false)
	e.fake.res = Risultati{
		Persone: []Persona{
			{Nome: "GIANNI DAMICO", Interno: "820", Breve: "0820"},
			{Nome: "Luca Verdi", Breve: "0731"}, // solo numero breve: ora visibile
		},
		Altri: []Altro{{Nome: "BIBLIOTECA CENTRALE", Breve: "7151"}, {Nome: "Senza Codice", Breve: " "}},
	}
	body := e.cerca(t, e.login(t), "ve")
	for _, want := range []string{
		`<h4><span role="text">Gianni Damico, interno <span class="num"><span aria-hidden="true">820</span><span class="sr">8 2 0</span></span>, numero breve <span class="num"><span aria-hidden="true">0820</span><span class="sr">0 8 2 0</span></span></span></h4>`,
		`<h4><span role="text">Luca Verdi, numero breve <span class="num"><span aria-hidden="true">0731</span><span class="sr">0 7 3 1</span></span></span></h4>`,
		`<h4><span role="text">Biblioteca Centrale, numero breve <span class="num"><span aria-hidden="true">7151</span><span class="sr">7 1 5 1</span></span></span></h4>`,
		"3 risultati per «ve»",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("manca %q", want)
		}
	}
	if p, a := strings.Index(body, "<h3>Persone</h3>"), strings.Index(body, "<h3>Altri numeri</h3>"); p < 0 || a < 0 || a < p {
		t.Errorf("Altri numeri deve seguire Persone: persone=%d altri=%d", p, a)
	}
	if strings.Contains(body, "cellulare") || strings.Contains(body, "Senza Codice") {
		t.Error("parola cellulare o voce senza codice presenti")
	}
}

func TestCookieSecure(t *testing.T) {
	for _, insecure := range []bool{false, true} {
		cfg := Config{Port: "8090", RubricaURL: "http://x", Password: testPassword, SessionSecret: strings.Repeat("k", 32), InsecureCookie: insecure}
		h := NewServer(cfg, &fakeCercatore{}, NewLimiter(newFakeClock().now)).Handler()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/login", nil))
		c := sessionCookie(rec)
		if c == nil || c.Secure == insecure || !c.HttpOnly {
			t.Errorf("InsecureCookie=%v: cookie %+v", insecure, c)
		}
	}
}

func TestLoginSenzaCookieSpiegaHTTPS(t *testing.T) {
	e := newTestEnv(t, false)
	_, tok := e.loginForm(t)
	rec := e.postLogin(nil, tok, testPassword, "9.9.9.9:1234", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "HTTPS") || !strings.Contains(rec.Body.String(), `role="alert"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestNonIndicizzabile(t *testing.T) {
	e := newTestEnv(t, false)
	c := e.login(t)
	for _, p := range []string{"/login", "/cerca?q=ro", "/static/stile.css", "/robots.txt", "/inesistente"} {
		if got := e.do(httptest.NewRequest("GET", p, nil), c).Header().Get("X-Robots-Tag"); got != "noindex, nofollow, noarchive" {
			t.Errorf("%s X-Robots-Tag = %q", p, got)
		}
	}
	for p, ck := range map[string]*http.Cookie{"/login": nil, "/cerca?q=ro": c} {
		if body := e.do(httptest.NewRequest("GET", p, nil), ck).Body.String(); !strings.Contains(body, `<meta name="robots" content="noindex, nofollow, noarchive">`) {
			t.Errorf("%s: manca meta robots", p)
		}
	}
	// robots.txt senza login
	rec := e.do(httptest.NewRequest("GET", "/robots.txt", nil), nil)
	if rec.Code != 200 || rec.Body.String() != "User-agent: *\nDisallow: /\n" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("robots.txt: %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
}

// Dietro un proxy che pubblica la remota sotto /ext e toglie il prefisso:
// le rotte restano senza prefisso, ogni URL generato lo ha. I redirect sono
// relativi ("./", "login"): nginx con proxy_redirect aggiunge già il prefisso
// a un Location che inizia con "/" (era /ext/ext/login → 404 dopo il login).
func TestBasePath(t *testing.T) {
	e := &testEnv{clock: newFakeClock(), fake: &fakeCercatore{}}
	e.lim = NewLimiter(e.clock.now)
	cfg := Config{Port: "8090", RubricaURL: "http://x", Password: testPassword, SessionSecret: strings.Repeat("k", 32), BasePath: "/ext"}
	s := NewServer(cfg, e.fake, e.lim)
	s.Sleep = func(time.Duration) {}
	s.Now = e.clock.now
	e.h = s.Handler()

	rec := e.do(httptest.NewRequest("GET", "/", nil), nil)
	if loc := rec.Header().Get("Location"); loc != "login" {
		t.Errorf("redirect senza sessione: %q", loc)
	}
	rec = e.do(httptest.NewRequest("GET", "/login", nil), nil)
	body := rec.Body.String()
	for _, want := range []string{`href="/ext/static/stile.css"`, `action="/ext/login"`} {
		if !strings.Contains(body, want) {
			t.Errorf("login: manca %s", want)
		}
	}
	if c := sessionCookie(rec); c == nil || c.Path != "/ext" {
		t.Errorf("cookie: %+v", c)
	}
	ck, tok := e.loginForm(t)
	rec = e.postLogin(ck, tok, testPassword, "9.9.9.9:1234", "")
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || loc != "./" {
		t.Fatalf("login: %d %q", rec.Code, loc)
	}
	c := sessionCookie(rec)
	body = e.cerca(t, c, "ro")
	for _, want := range []string{`href="/ext/static/stile.css"`, `src="/ext/static/tastiera.js"`, `action="/ext/logout"`, `action="/ext/cerca"`} {
		if !strings.Contains(body, want) {
			t.Errorf("pagina: manca %s", want)
		}
	}
	if strings.Contains(body, `="/static`) || strings.Contains(body, `="/cerca"`) {
		t.Error("URL senza prefisso nella pagina")
	}
	form := url.Values{"csrf": {csrfRe.FindStringSubmatch(body)[1]}}
	req := httptest.NewRequest("POST", "/logout", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if loc := e.do(req, c).Header().Get("Location"); loc != "login" {
		t.Errorf("logout: %q", loc)
	}
}

// Nessuna risposta 4xx visibile all'utente: il reverse proxy di produzione
// sostituisce i 4xx con la sua pagina di cortesia, che nasconde l'avviso.
func TestErroriLoginSenza4xx(t *testing.T) {
	e := newTestEnv(t, false)
	c, tok := e.loginForm(t)
	for _, rec := range []*httptest.ResponseRecorder{
		e.postLogin(c, tok, "sbagliata", "1.1.1.1:5", ""),
		e.postLogin(c, "token-falso", testPassword, "1.1.1.1:5", ""),
		e.postLogin(nil, tok, testPassword, "1.1.1.1:5", ""),
	} {
		if rec.Code >= 400 {
			t.Errorf("status %d: %s", rec.Code, rec.Body)
		}
	}
}

func TestDerivePassword(t *testing.T) {
	salt := []byte("0123456789abcdef")
	a := derivePassword("segreta", salt)
	if len(a) != 32 {
		t.Fatalf("lunghezza %d, attesa 32", len(a))
	}
	if string(a) != string(derivePassword("segreta", salt)) {
		t.Error("stessa password e salt: derivazioni diverse")
	}
	if string(a) == string(derivePassword("segreta!", salt)) {
		t.Error("password diverse: stessa derivazione")
	}
	if string(a) == string(derivePassword("segreta", []byte("fedcba9876543210"))) {
		t.Error("salt diversi: stessa derivazione")
	}
}
