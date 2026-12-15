package remota

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gorilla/sessions"
)

//go:embed assets
var assets embed.FS

const (
	cookieName = "rubrica_remota"
	sessionAge = 7 * 24 * time.Hour
)

// Server: rotte HTTP della rubrica remota.
type Server struct {
	cfg   Config
	cerca Cercatore
	lim   *Limiter
	store *sessions.CookieStore
	tmpl  *template.Template
	// PBKDF2 della password unica con salt casuale per processo: confronto in tempo
	// costante tra derivazioni di pari lunghezza, mai la password in chiaro in memoria.
	pwSalt []byte
	pwKey  []byte

	// Sleep applica il ritardo dei login falliti (sostituibile nei test).
	Sleep func(time.Duration)
	// Now è l'orologio per la scadenza della sessione (sostituibile nei test).
	Now func() time.Time
}

func NewServer(cfg Config, c Cercatore, l *Limiter) *Server {
	hashKey := sha256.Sum256([]byte(cfg.SessionSecret + "|auth"))
	blockKey := sha256.Sum256([]byte(cfg.SessionSecret + "|enc"))
	store := sessions.NewCookieStore(hashKey[:], blockKey[:])
	cookiePath := cfg.BasePath // "/ext" vale per /ext e /ext/...
	if cookiePath == "" {
		cookiePath = "/"
	}
	store.Options = &sessions.Options{
		Path:     cookiePath,
		MaxAge:   int(sessionAge / time.Second),
		Secure:   !cfg.InsecureCookie,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	// NewCookieStore imposta i codec a 30 giorni: va riallineato, altrimenti
	// un cookie copiato resterebbe decodificabile oltre la durata di sessione.
	store.MaxAge(int(sessionAge / time.Second))
	tmpl := template.Must(template.New("").Funcs(template.FuncMap{"cifre": cifre, "leggibile": leggibile, "url": func(p string) string { return cfg.BasePath + p }}).ParseFS(assets, "assets/*.html"))
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic("remota: salt casuale: " + err.Error())
	}
	return &Server{
		cfg: cfg, cerca: c, lim: l, store: store, tmpl: tmpl,
		pwSalt: salt,
		pwKey:  derivePassword(cfg.Password, salt),
		Sleep:  time.Sleep,
		Now:    time.Now,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(assets, "assets")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	// pagina esposta su internet: niente motori di ricerca (anche X-Robots-Tag
	// e meta robots, per i crawler che ignorano robots.txt)
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("User-agent: *\nDisallow: /\n"))
	})
	mux.HandleFunc("GET /login", s.handleLoginForm)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("GET /cerca", s.handleCerca)
	mux.HandleFunc("GET /{$}", s.handleCerca)
	return securityHeaders(mux)
}

// StartCleanup pulisce periodicamente il limiter finché ctx è attivo.
func (s *Server) StartCleanup(ctx context.Context) {
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.lim.Cleanup()
			}
		}
	}()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// session: sessione corrente; un cookie non valido (secret cambiato,
// manomesso) dà una sessione nuova vuota.
func (s *Server) session(r *http.Request) *sessions.Session {
	sess, err := s.store.Get(r, cookieName)
	if err != nil {
		sess, _ = s.store.New(r, cookieName)
	}
	return sess
}

// authenticated: sessione con login fatto e non scaduta (scadenza nella
// sessione stessa, così non dipende dal Max-Age che manda il browser).
func (s *Server) authenticated(sess *sessions.Session) bool {
	ok, _ := sess.Values["auth"].(bool)
	exp, _ := sess.Values["exp"].(int64)
	return ok && s.Now().Unix() < exp
}

// csrfToken: token della sessione, creato se manca.
func csrfToken(sess *sessions.Session) string {
	if tok, ok := sess.Values["csrf"].(string); ok && tok != "" {
		return tok
	}
	b := make([]byte, 32)
	rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	sess.Values["csrf"] = tok
	return tok
}

func validCSRF(sess *sessions.Session, r *http.Request) bool {
	want, _ := sess.Values["csrf"].(string)
	got := r.PostFormValue("csrf")
	return want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

// clientIP: RemoteAddr, oppure l'ultimo hop di X-Forwarded-For (quello
// aggiunto dal nostro reverse proxy) se TrustProxy.
func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		for i := len(parts) - 1; i >= 0; i-- {
			if hop := strings.TrimSpace(parts[i]); hop != "" {
				// un valore che non è un IP (falsificato o malformato) non
				// diventa una chiave del limiter: si ripiega su RemoteAddr.
				if ip := net.ParseIP(hop); ip != nil {
					return ip.String()
				}
				break
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type loginData struct {
	CSRF    string
	Errore  string
	Fermato bool
}

// renderLogin risponde sempre con lo status passato, ma gli errori del login
// usano 200: il reverse proxy di produzione sostituisce i 4xx con una sua
// pagina di cortesia, che nasconde l'avviso (role="alert") allo screen reader.
func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, sess *sessions.Session, status int, data loginData) {
	data.CSRF = csrfToken(sess)
	if err := sess.Save(r, w); err != nil {
		log.Printf("[remota] salvataggio sessione: %v", err)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := s.tmpl.ExecuteTemplate(w, "login.html", data); err != nil {
		log.Printf("[remota] template login: %v", err)
	}
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	sess := s.session(r)
	if s.authenticated(sess) {
		seeOther(w, "./")
		return
	}
	s.renderLogin(w, r, sess, http.StatusOK, loginData{})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	sess := s.session(r)
	if d := s.lim.Blocked(ip); d > 0 {
		s.renderLogin(w, r, sess, http.StatusOK, loginData{Errore: "Troppi tentativi, riprova tra " + minuti(d) + ".", Fermato: true})
		return
	}
	if _, err := r.Cookie(cookieName); err != nil {
		// il browser ha scartato il cookie Secure: pagina aperta in HTTP
		log.Printf("[remota] login senza cookie di sessione ip=%s: pagina aperta in HTTP? (REMOTA_COOKIE_SECURE)", ip)
		s.renderLogin(w, r, sess, http.StatusOK, loginData{Errore: "Il browser non ha accettato il cookie di sessione: apri la pagina in HTTPS."})
		return
	}
	if !validCSRF(sess, r) {
		s.renderLogin(w, r, sess, http.StatusOK, loginData{Errore: "Sessione scaduta, inserisci di nuovo la password."})
		return
	}
	if subtle.ConstantTimeCompare(derivePassword(r.PostFormValue("password"), s.pwSalt), s.pwKey) != 1 {
		s.Sleep(s.lim.Fail(ip))
		log.Printf("[remota] login fallito ip=%s", ip)
		s.renderLogin(w, r, sess, http.StatusOK, loginData{Errore: "Password non corretta."})
		return
	}
	s.lim.Success(ip)
	log.Printf("[remota] login riuscito ip=%s", ip)
	sess.Values["auth"] = true
	sess.Values["exp"] = s.Now().Add(sessionAge).Unix()
	delete(sess.Values, "csrf")
	csrfToken(sess) // token nuovo dopo il login
	if err := sess.Save(r, w); err != nil {
		log.Printf("[remota] salvataggio sessione: %v", err)
		http.Error(w, "Errore interno", http.StatusInternalServerError)
		return
	}
	seeOther(w, "./")
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	sess := s.session(r)
	if !validCSRF(sess, r) {
		// token scaduto: si torna alla pagina, che ne ha uno valido
		seeOther(w, "./")
		return
	}
	sess.Options.MaxAge = -1
	sess.Values = map[any]any{}
	sess.Save(r, w)
	seeOther(w, "login")
}

type paginaData struct {
	CSRF      string
	Q         string
	Esito     string // titolo dei risultati (h2#esito), "" = nessuna ricerca
	Errore    bool
	Autofocus bool
	Risultati
}

func (s *Server) handleCerca(w http.ResponseWriter, r *http.Request) {
	sess := s.session(r)
	if !s.authenticated(sess) {
		seeOther(w, "login")
		return
	}
	data := paginaData{CSRF: csrfToken(sess), Q: strings.TrimSpace(r.URL.Query().Get("q"))}
	switch n := utf8.RuneCountInString(data.Q); {
	case n == 0:
		data.Autofocus = true
	case n < 2:
		data.Esito = "Scrivi almeno 2 lettere."
	default:
		res, err := s.cerca.Cerca(r.Context(), data.Q)
		if err != nil {
			log.Printf("[remota] ricerca non riuscita: %v", err) // la query non va nei log
			data.Errore = true
			break
		}
		data.Risultati = conNumero(res)
		switch tot := len(data.Uffici) + len(data.Persone) + len(data.Altri); tot {
		case 0:
			data.Esito = "Nessun risultato per «" + data.Q + "». Prova con il solo cognome."
		case 1:
			data.Esito = "1 risultato per «" + data.Q + "»"
		default:
			data.Esito = strconv.Itoa(tot) + " risultati per «" + data.Q + "»"
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, "pagina.html", data); err != nil {
		log.Printf("[remota] template pagina: %v", err)
	}
}

// conNumero toglie le voci senza un numero da comporre: al centralinista
// servono solo per trasferire la chiamata.
func conNumero(res Risultati) Risultati {
	out := Risultati{}
	for _, u := range res.Uffici {
		if strings.TrimSpace(u.Numero) != "" {
			out.Uffici = append(out.Uffici, u)
		}
	}
	for _, p := range res.Persone {
		if strings.TrimSpace(p.Interno) != "" || strings.TrimSpace(p.Breve) != "" {
			out.Persone = append(out.Persone, p)
		}
	}
	for _, a := range res.Altri {
		if strings.TrimSpace(a.Breve) != "" {
			out.Altri = append(out.Altri, a)
		}
	}
	return out
}

// cifre separa con uno spazio le cifre consecutive ("700" → "7 0 0") così lo
// screen reader legge l'interno cifra per cifra invece di "settecento".
func cifre(s string) string {
	var b strings.Builder
	prevDigit := false
	for _, r := range s {
		d := unicode.IsDigit(r)
		if d && prevDigit {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
		prevDigit = d
	}
	return b.String()
}

// leggibile riscrive un testo tutto maiuscolo (nomi dal centralino, reparti
// da AD: "ALFREDO CAPOGROSSO") con l'iniziale maiuscola per parola, dopo
// apostrofo e trattino ("D'Annunzio", "Rossi-Bianchi"): alcune voci italiane
// leggono le parole maiuscole lettera per lettera come sigle. Un testo già
// misto passa invariato. Stessa idea di sentenceCase in cmd/server.
func leggibile(s string) string {
	if s == "" || s != strings.ToUpper(s) || s == strings.ToLower(s) {
		return s
	}
	var b strings.Builder
	start := true
	for _, r := range strings.ToLower(s) {
		if start && unicode.IsLetter(r) {
			r = unicode.ToUpper(r)
		}
		b.WriteRune(r)
		start = strings.ContainsRune(" '-’", r)
	}
	return b.String()
}

// minuti: durata residua arrotondata per eccesso, in italiano.
func minuti(d time.Duration) string {
	m := int((d + time.Minute - 1) / time.Minute)
	if m <= 1 {
		return "1 minuto"
	}
	return strconv.Itoa(m) + " minuti"
}

// seeOther manda un redirect 303 RELATIVO ("./", "login"): tutte le rotte sono
// al primo livello, quindi il browser lo risolve sotto qualunque prefisso del
// proxy. Niente BasePath qui: nginx con proxy_redirect riscrive già un Location
// che inizia con "/" aggiungendo il prefisso (→ /ext/ext/login). Non si usa
// http.Redirect perché trasforma un percorso relativo in assoluto.
func seeOther(w http.ResponseWriter, target string) {
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusSeeOther)
}

// pbkdf2Iter: iterazioni PBKDF2-HMAC-SHA256 (OWASP 2023: 600.000). Variabile per i test.
var pbkdf2Iter = 600_000

// derivePassword deriva 32 byte da pw con PBKDF2-HMAC-SHA256.
func derivePassword(pw string, salt []byte) []byte {
	k, err := pbkdf2.Key(sha256.New, pw, salt, pbkdf2Iter, 32)
	if err != nil {
		panic("remota: pbkdf2: " + err.Error())
	}
	return k
}
