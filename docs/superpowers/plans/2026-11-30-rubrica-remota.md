# Rubrica remota Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Pagina web accessibile, protetta da password, esposta su internet in un container separato, che permette al centralinista ipovedente di cercare persone (interno) e uffici (numero del gruppo di chiamata) interrogando `/api/cerca` di Rubrica.

**Architecture:** Rubrica guadagna `limite` e `gruppi=1` su `/api/cerca`. Nuovo binario `cmd/remota` (package `internal/remota`, senza cgo, template/CSS/JS embedded) con login a password unica, sessione in cookie, protezione brute force in memoria; client HTTP verso Rubrica in LAN. Deploy con `Dockerfile.remota` + `docker-compose.remota.yml`, immagine pubblicata da `release.yml`.

**Tech Stack:** Go (stdlib `net/http`, `html/template`, `embed`), `gorilla/mux` non necessario, `gorilla/sessions` (già in `go.mod`), Docker distroless.

**Spec:** `docs/superpowers/specs/2026-11-30-rubrica-remota-design.md`

## Global Constraints

- `internal/remota` e `cmd/remota` **non importano** `internal/ldap`, `internal/database`, `internal/config` né nulla che tiri dentro `go-sqlite3`: build con `CGO_ENABLED=0` deve passare.
- `/api/cerca` senza `gruppi=1` risponde esattamente come oggi (array, stessi campi, default 8): CruscottoPA invariato.
- Variabili env tutte con prefisso `REMOTA_`; `REMOTA_PASSWORD` ≥ 16 caratteri, `REMOTA_SESSION_SECRET` ≥ 32, `REMOTA_RUBRICA_URL` obbligatoria, `REMOTA_PORT` default `8090`, `REMOTA_TRUST_PROXY` default `false`. Config non valida → il processo esce con errore.
- Brute force: 1 s di ritardo su ogni fallito; 10 falliti in 15 min → blocco IP 15 min, blocco successivo 1 h, poi 24 h; storico azzerato da login riuscito o 24 h senza errori; durante il blocco la password non si verifica (HTTP 429); oltre 30 falliti globali nell'ultima ora → +5 s per ogni tentativo, mai blocco globale.
- Sessione 7 giorni, cookie `HttpOnly`, `Secure`, `SameSite=Lax`.
- Header su ogni risposta: `Content-Security-Policy: default-src 'self'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`; `Cache-Control: no-store` sulle pagine.
- La query di ricerca e la password non vanno mai nei log.
- Testi UI in italiano; nessuna risorsa esterna (CDN, font).
- Interni/numeri con `aria-label` a cifre separate (`"700"` → `"7 0 0"`, `"700, 701"` → `"7 0 0, 7 0 1"`).

## Review Focus

- Rubrica irraggiungibile o lenta (timeout 5 s) → pagina con "Ricerca non disponibile, riprova tra poco." in `role="alert"`, mai 500 vuoto. Test in Task 5.
- Nome/reparto con caratteri HTML (`<b>`, `&`) → escapati, mai interpretati. Test in Task 5.
- `X-Forwarded-For` falsificato quando `REMOTA_TRUST_PROXY=false` → ignorato, il limiter usa `RemoteAddr`. Test in Task 5.
- Query con spazi/accenti (`"d'annunzio"`, `"nicolò"`) → passata a Rubrica URL-encoded correttamente. Test in Task 4.
- Sessione valida durante un blocco IP → `/cerca` continua a funzionare (il limiter tocca solo `/login`). Test in Task 5.

---

### Task 1: `/api/cerca` — `limite` e `gruppi=1`

**Files:**
- Modify: `cmd/server/api_search.go`
- Test: `cmd/server/api_search_test.go`
- Modify: `CLAUDE.md` (paragrafo `GET /api/cerca`)

**Interfaces:**
- Produces (JSON consumato dal Task 4): con `gruppi=1` → `{"gruppi":[{"nome":string,"numero":string}],"contatti":[apiContact...]}`; `limite` intero 1..25, assente/non valido → 8, >25 → 25.

- [ ] **Step 1: Scrivi i test che falliscono** in `api_search_test.go`:
  - `TestAPISearchLimit`: 30 contatti `"Rossi N"`; `?q=rossi` → 8; `&limite=20` → 20; `&limite=99` → 25; `&limite=abc` → 8; `&limite=0` → 8.
  - `TestAPISearchGroups`: gruppo `{Number:"600", Name:"Ufficio Tributi"}` con un membro attivo; gruppo `{Number:"601", Name:"Tributi Vecchio"}` con un solo membro `Disabled:true`; contatto "Mario Rossi" reparto Tributi. `?q=tributi&gruppi=1` → `gruppi == [{nome:"Ufficio Tributi", numero:"600"}]`, `contatti` contiene Mario Rossi. `?q=600&gruppi=1` → trova il gruppo per numero.
  - `TestAPISearchGroupsShortQuery`: `?q=a&gruppi=1` → `{"gruppi":[],"contatti":[]}` (array vuoti, non `null`).
  - `TestAPISearchNoGroupsParamUnchanged`: il test esistente `TestAPISearchFields` resta verde (risposta array).
  Usa `db.CreateGroup`, `db.AddGroupMember`, `db.ContactIDAndArea(uid)` per l'id.

- [ ] **Step 2:** `go test ./cmd/server/ -run TestAPISearch` (nel container, vedi `CLAUDE.md`) → FAIL.

- [ ] **Step 3: Implementa** in `api_search.go`: `parseLimit(s string) int` (regole sopra); `type apiGroup struct{ Nome string \`json:"nome"\`; Numero string \`json:"numero"\` }`; `searchGroups(q string, max int) ([]apiGroup, error)` che usa `pbService.ListGroupsWithMembers()`, tiene i gruppi con `len(g.ActiveMembers()) > 0` il cui `Name`, `Number` o `Description` contiene `q` (case-insensitive, `strings.Contains(strings.ToLower(...))`), ordina per `Name`, tronca a 10. Con `gruppi=1` codifica l'oggetto, altrimenti l'array di oggi.

- [ ] **Step 4:** stessi test → PASS; `go test ./...` → PASS.

- [ ] **Step 5:** aggiorna il paragrafo `/api/cerca` di `CLAUDE.md` (parametri `limite` e `gruppi=1`, consumato anche da `rubrica-remota`). Commit `feat(api): limite e gruppi su /api/cerca per la rubrica remota`.

---

### Task 2: `internal/remota` — config

**Files:**
- Create: `internal/remota/config.go`, `internal/remota/config_test.go`

**Interfaces:**
- Produces: `type Config struct { Port, RubricaURL, Password, SessionSecret string; TrustProxy bool }`; `func LoadConfig(getenv func(string) string) (Config, error)`.

- [ ] **Step 1: Test** `TestLoadConfig` table-driven: tutto valido → ok, `Port` default `"8090"`, `TrustProxy` false; password di 15 caratteri → errore che nomina `REMOTA_PASSWORD`; secret di 31 → errore che nomina `REMOTA_SESSION_SECRET`; `REMOTA_RUBRICA_URL` vuota → errore; `REMOTA_TRUST_PROXY=true` → true. `RubricaURL` senza `/` finale (`"http://x:8080/"` → `"http://x:8080"`).
- [ ] **Step 2:** `go test ./internal/remota/` → FAIL.
- [ ] **Step 3:** implementa `LoadConfig`. Lunghezze contate in caratteri (`utf8.RuneCountInString`).
- [ ] **Step 4:** → PASS. **Step 5:** commit `feat(remota): config da env`.

---

### Task 3: `internal/remota` — limiter brute force

**Files:**
- Create: `internal/remota/limiter.go`, `internal/remota/limiter_test.go`

**Interfaces:**
- Produces:
  - `func NewLimiter(now func() time.Time) *Limiter`
  - `func (l *Limiter) Blocked(ip string) time.Duration` — tempo residuo di blocco, 0 se libero.
  - `func (l *Limiter) Fail(ip string) time.Duration` — registra un fallito, ritorna il ritardo da applicare: `1s`, oppure `6s` se i falliti globali dell'ultima ora (questo compreso) sono > 30.
  - `func (l *Limiter) Success(ip string)` — azzera lo storico dell'IP.
  - `func (l *Limiter) Cleanup()` — rimuove IP senza blocco attivo e senza falliti nelle ultime 24 h; elimina timestamp globali più vecchi di 1 h.
- Semantica escalation (decisione del piano): `level` per IP parte da 0; al 10° fallito nella finestra mobile di 15 min l'IP viene bloccato per `[15m, 1h, 24h][min(level,2)]`, poi `level++` e la finestra si svuota. `level` e falliti si azzerano con `Success` o dopo 24 h dall'ultimo fallito.
- Mutex unico; niente goroutine dentro il limiter (la pulizia la lancia il server, Task 5).

- [ ] **Step 1: Test** con orologio finto (`now` che legge una variabile):
  - `TestLimiterBlocksAfterTen`: 9 `Fail` → `Blocked==0`; 10° → `Blocked==15m`; avanti 15m → 0.
  - `TestLimiterEscalates`: 10 falliti → 15m; scaduto, altri 10 → 1h; scaduto, altri 10 → 24h; scaduto, altri 10 → ancora 24h.
  - `TestLimiterWindow`: 9 falliti, avanti 16m, 1 fallito → non bloccato.
  - `TestLimiterSuccessResets`: 10 falliti, scade il blocco, `Success`, altri 10 → 15m (non 1h).
  - `TestLimiterDecay`: 10 falliti, avanti 24h+15m, altri 10 → 15m.
  - `TestLimiterGlobalSlowdown`: 30 `Fail` da 30 IP diversi → ognuno ritorna 1s; il 31° (IP nuovo) → 6s; avanti 61m → 1s.
  - `TestLimiterCleanup`: dopo 25h senza attività e `Cleanup`, la mappa interna è vuota (`len(l.ips)==0`).
- [ ] **Step 2:** → FAIL. **Step 3:** implementa. **Step 4:** → PASS (anche con `-race`). **Step 5:** commit `feat(remota): limiter brute force`.

---

### Task 4: `internal/remota` — client Rubrica

**Files:**
- Create: `internal/remota/rubrica.go`, `internal/remota/rubrica_test.go`

**Interfaces:**
- Produces:
  - `type Persona struct { Nome, Reparto, Interno, Mail string }` (tag JSON `nome`, `reparto`, `interno`, `mail`)
  - `type Ufficio struct { Nome, Numero string }` (tag `nome`, `numero`)
  - `type Risultati struct { Uffici []Ufficio \`json:"gruppi"\`; Persone []Persona \`json:"contatti"\` }`
  - `type Cercatore interface { Cerca(ctx context.Context, q string) (Risultati, error) }`
  - `func NewClient(baseURL string) *Client` (timeout `http.Client` 5 s); `Client` implementa `Cercatore` chiamando `GET {base}/api/cerca?q=<q>&limite=25&gruppi=1`.

- [ ] **Step 1: Test** con `httptest.Server`:
  - `TestClientCerca`: il server finto verifica `q`, `limite=25`, `gruppi=1` e risponde un JSON con 1 gruppo e 1 contatto → struct attese.
  - `TestClientCercaEncoding`: `q="d'annunzio nicolò"` → il server riceve esattamente quella stringa in `r.URL.Query().Get("q")`.
  - `TestClientCercaErrore`: server che risponde 500 → errore; server chiuso → errore; server che dorme oltre il timeout (usa un ctx con timeout 50 ms nel test) → errore.
- [ ] **Step 2:** → FAIL. **Step 3:** implementa (`url.Values` per la query). **Step 4:** → PASS. **Step 5:** commit `feat(remota): client /api/cerca`.

---

### Task 5: `internal/remota` — server HTTP, sessione, pagine accessibili

**Files:**
- Create: `internal/remota/server.go`, `internal/remota/server_test.go`
- Create: `internal/remota/assets/pagina.html`, `internal/remota/assets/login.html`, `internal/remota/assets/stile.css`, `internal/remota/assets/tastiera.js` (embedded con `//go:embed assets`)

**Interfaces:**
- Consumes: `Config` (Task 2), `*Limiter` (Task 3), `Cercatore`, `Risultati` (Task 4).
- Produces: `func NewServer(cfg Config, c Cercatore, l *Limiter) *Server`; campi esportati sostituibili nei test: `Sleep func(time.Duration)` (default `time.Sleep`); `func (s *Server) Handler() http.Handler`; `func (s *Server) StartCleanup(ctx context.Context)` (ticker 10 min → `Limiter.Cleanup`).

Rotte (stdlib `http.ServeMux` con pattern `GET /`, `POST /login` ecc.):
- `GET /health` → 200 `ok`, senza sessione.
- `GET /static/stile.css`, `GET /static/tastiera.js` → dagli asset embedded.
- `GET /` e `GET /cerca` → senza sessione autenticata: 303 a `/login`. Con sessione: pagina; `/cerca` con `q` ≥ 2 caratteri chiama `Cerca`.
- `GET /login` → form (crea sessione non autenticata con token CSRF).
- `POST /login` → se `Blocked(ip)>0`: 429 + messaggio "Troppi tentativi, riprova tra N minuti." (minuti arrotondati per eccesso), password non verificata. CSRF non valido → 403. Password giusta (`subtle.ConstantTimeCompare` su `sha256` di entrambe) → `Success`, sessione `auth=true`, nuovo token CSRF, 303 a `/`. Sbagliata → `s.Sleep(l.Fail(ip))`, 401 con form e "Password non corretta." (`role="alert"`), log `login fallito ip=...`.
- `POST /logout` → CSRF valido → sessione invalidata (`MaxAge -1`), 303 `/login`.

Sessione: `sessions.NewCookieStore(hashKey, blockKey)`, chiavi = `sha256(secret+"|auth")` e `sha256(secret+"|enc")`; nome cookie `rubrica_remota`; `MaxAge` 7 giorni; `Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`. Token CSRF 32 byte `crypto/rand`, base64url.

IP client: `net.SplitHostPort(r.RemoteAddr)`; se `TrustProxy`, ultimo elemento non vuoto di `X-Forwarded-For` (trim).

Pagina (`pagina.html`), testi esatti:
- `<html lang="it">`, `<title>Rubrica</title>`, `<h1>Rubrica del Comune</h1>`, pulsante "Esci" (form POST `/logout`).
- Form `GET /cerca`: `<label for="q">Cerca una persona o un ufficio</label>`, `<input id="q" name="q" type="search" autocomplete="off" value="{q}">`, `<button>Cerca</button>`; `autofocus` sul campo solo quando non ci sono risultati da mostrare.
- Con risultati: `<h2 id="esito" tabindex="-1">N risultati per «q»</h2>` (1 → "1 risultato per «q»"); poi, se presenti, `<h3>Uffici</h3>` con lista `Nome — numero <span aria-label="6 0 0">600</span>` e `<h3>Persone</h3>` con per ognuno `<h4>Nome</h4>` + lista: "Reparto: …", "Interno: …" (con `aria-label` a cifre), "Email: <a href="mailto:…">…</a>" (righe con valore vuoto omesse).
- Zero risultati: `<h2 id="esito" tabindex="-1">Nessun risultato per «q». Prova con il solo cognome.</h2>`. Query < 2 caratteri non vuota: "Scrivi almeno 2 lettere." Errore Rubrica: `<p role="alert">Ricerca non disponibile, riprova tra poco.</p>`.
- `tastiera.js`: se esiste `#esito` gli dà il focus al caricamento; Esc nel campo lo svuota e ci rimette il focus. Nessuno script inline (CSP).
- `stile.css`: testo base 20px (`1.25rem`), interlinea 1.5, contrasto ≥ 7:1 in chiaro e in scuro (`prefers-color-scheme`), `:focus-visible { outline: 3px solid … ; outline-offset: 2px }`, colonna singola `max-width: 50rem`, nessuna animazione.
- `login.html`: `<h1>Rubrica del Comune</h1>`, `<label for="pw">Password</label>`, `<input id="pw" name="password" type="password" autocomplete="current-password" autofocus required>`, hidden `csrf`, `<button>Entra</button>`, area messaggi `role="alert"`.

- [ ] **Step 1: Test** (`httptest`, `Cercatore` finto, `Sleep` che registra le durate invece di dormire, limiter con orologio finto). Helper `login(t, srv) *http.Cookie`.
  - `TestRedirectSenzaSessione`: `GET /` e `GET /cerca?q=ro` → 303 `/login`; `GET /health` → 200.
  - `TestLoginOK` / `TestLoginPasswordErrata`: errata → 401, corpo contiene "Password non corretta.", `Sleep` chiamato con 1s; giusta → 303 `/`, cookie impostato con `Secure` e `HttpOnly`.
  - `TestLoginCSRF`: POST senza token o con token sbagliato → 403, password non verificata (`Fail` non chiamato).
  - `TestLoginBloccato`: 10 POST errati dallo stesso IP → l'11° con password **giusta** → 429 e corpo "Troppi tentativi, riprova tra 15 minuti."
  - `TestXForwardedForIgnorato`: `TrustProxy=false`, 10 errati con XFF diversi ma stesso `RemoteAddr` → bloccato. `TestXForwardedForFidato`: `TrustProxy=true`, 10 errati con XFF `1.1.1.1` → un POST da XFF `2.2.2.2` non è bloccato.
  - `TestSessioneValidaDuranteBlocco`: login, poi 10 errati dallo stesso IP, poi `GET /cerca?q=ro` col cookie → 200 con risultati.
  - `TestCercaRender`: finto ritorna 1 ufficio `{Ufficio Tributi, 600}` e 1 persona `{"Mario <b>Rossi</b>", "Tributi & Co", "700, 701", "m@x.it"}` → corpo contiene `2 risultati per «ro»`, `<h3>Uffici</h3>` prima di `<h3>Persone</h3>`, `aria-label="7 0 0, 7 0 1"`, `Mario &lt;b&gt;Rossi&lt;/b&gt;`, `Tributi &amp; Co`, `href="mailto:m@x.it"`.
  - `TestCercaZeroEcorta`: zero risultati → "Nessun risultato per «xx». Prova con il solo cognome."; `q=a` → "Scrivi almeno 2 lettere." e `Cerca` non chiamato.
  - `TestCercaRubricaGiu`: finto ritorna errore → 200 con `role="alert"` e "Ricerca non disponibile, riprova tra poco."
  - `TestHeaderSicurezza`: su `/login` e `/cerca` tutti gli header di Global Constraints presenti.
  - `TestLogout`: POST con CSRF valido → poi `GET /` → 303 `/login`.
- [ ] **Step 2:** → FAIL. **Step 3:** implementa server e asset. **Step 4:** → PASS con `-race`. **Step 5:** commit `feat(remota): server, login e pagina accessibile`.

---

### Task 6: binario, immagine, compose, release

**Files:**
- Create: `cmd/remota/main.go`, `Dockerfile.remota`, `docker-compose.remota.yml`
- Modify: `.github/workflows/release.yml`, `.env.example`, `CLAUDE.md`

**Interfaces:**
- Consumes: `LoadConfig`, `NewLimiter`, `NewClient`, `NewServer`, `StartCleanup`.

- [ ] **Step 1: `cmd/remota/main.go`**: flag `-healthcheck` → GET `http://127.0.0.1:{REMOTA_PORT|8090}/health`, exit 0/1 (serve all'immagine distroless, niente `wget`). Altrimenti `LoadConfig(os.Getenv)` (errore → `log.Fatal`), server su `:{Port}` con `ReadHeaderTimeout` 10 s, shutdown pulito su SIGTERM. Variabile `AppVersion` via ldflags, loggata all'avvio.
- [ ] **Step 2: `Dockerfile.remota`**: builder `golang:1.27-alpine`, `CGO_ENABLED=0 go build -ldflags="-X main.AppVersion=${VERSION} -s -w" -o rubrica-remota ./cmd/remota`; runtime `gcr.io/distroless/static-debian12:nonroot`, `EXPOSE 8090`, `HEALTHCHECK CMD ["/rubrica-remota","-healthcheck"]`.
- [ ] **Step 3: `docker-compose.remota.yml`**: servizio `rubrica-remota`, `image: ghcr.io/comune-di-montesilvano/rubrica-remota:latest`, `pull_policy: always`, `build` con `dockerfile: Dockerfile.remota`, `restart: unless-stopped`, `ports: "${REMOTA_PORT:-8090}:${REMOTA_PORT:-8090}"`, `environment` con tutte le `REMOTA_*` come `${VAR}` (niente `env_file`), nessun volume.
- [ ] **Step 4: `release.yml`**: trasforma il job in matrix `{image: rubrica, dockerfile: Dockerfile}` / `{image: rubrica-remota, dockerfile: Dockerfile.remota}`; `IMAGE_NAME`, `file:` e Trivy (`image-ref`, nome file sarif e `category` dell'upload distinti per immagine) presi dalla matrix.
- [ ] **Step 5: `.env.example`**: sezione "Rubrica remota" con le 5 variabili e commento (password ≥ 16 caratteri, secret ≥ 32, TLS dal reverse proxy, `REMOTA_TRUST_PROXY=true` solo dietro proxy). **`CLAUDE.md`**: paragrafo architettura su `cmd/remota`/`internal/remota` (perché senza cgo, perché password e non AD, compose separato, limiter in memoria).
- [ ] **Step 6: Verifica**: `go vet ./...` e `go test -race ./...` nel container → PASS; `docker run --rm -v "$(pwd):/app" -w //app golang:1.27-alpine sh -c "CGO_ENABLED=0 go build ./cmd/remota"` → build OK senza gcc; `docker build -f Dockerfile.remota -t rubrica-remota:dev .` → OK; avvio con env di prova e `REMOTA_RUBRICA_URL` verso un Rubrica locale (`docker compose up -d`), login dal browser, ricerca, 10 password errate → messaggio di blocco.
- [ ] **Step 7:** commit `feat(remota): binario, immagine e compose`.

---

### Task 7: verifica accessibilità (manuale, con l'utente)

- [ ] Con NVDA (o l'utente stesso): apertura → focus sul campo; ricerca → annuncia "N risultati per «q»"; tasto H naviga Uffici/Persone/nomi; interni letti cifra per cifra; Esc svuota.
- [ ] Zoom browser 400%: nessuno scroll orizzontale. Solo tastiera: login, ricerca, esci raggiungibili con Tab, focus sempre visibile.
- [ ] Annota correzioni; eventuali fix in commit `fix(remota): …`.
