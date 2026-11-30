# Rubrica remota (accessibile) — design

Data: 2026-11-30

## Intento

Il centralinista del Comune è ipovedente e lavora da remoto, con un telefono
VoIP in VPN: cerca chi o quale ufficio vuole chi chiama e trasferisce la
chiamata componendo l'interno o il numero del gruppo di chiamata. Cerca con la
chiamata in linea, quindi conta la velocità. Serve una pagina web **minima** — un campo di ricerca e i risultati —
pensata prima di tutto per l'accessibilità (screen reader, ingrandimento,
tastiera), raggiungibile da internet.

Rubrica resta in LAN: su internet va un container separato, protetto da una
password, che interroga `/api/cerca` di Rubrica lato server.

```
browser (internet) ──HTTPS──▶ [rubrica-remota] ──HTTP LAN──▶ [rubrica] /api/cerca
```

## Obiettivi

- Ricerca per nome, reparto, interno o nome ufficio; risultati leggibili da screen reader.
- **Gruppi di chiamata** (uffici: Reception, Anagrafe…) nei risultati, prima delle persone,
  con il solo numero da comporre (nessun elenco membri).
- **Interno** in evidenza: il collega chiama dal telefono VoIP in VPN, compone l'interno
  (nessun numero completo necessario).
- Accesso con una sola password (niente nome utente, niente dominio: il centralinista non usa l'account AD).
- Deploy indipendente: un secondo stack Portainer, eventualmente su un altro host (DMZ).

## Non obiettivi

- Nessuna funzione admin, CardDAV, gruppi di chiamata, aree, dettaglio contatto, export vCard.
- Nessun database nel container remoto (stateless, a parte la sessione in cookie).
- Non sostituisce la rubrica interna.

## Anti-obiettivi (fallimento anche se "funziona")

- Rubrica (l'app intera) raggiungibile da internet.
- Pagina usabile senza login o elenco completo scaricabile da chi non ha la password.
- Interfaccia "carina" ma non navigabile con NVDA/JAWS o solo da tastiera.
- Password indovinabile a forza di tentativi (nessun freno ai login falliti).

## Approcci considerati

- **A. Nuovo binario nello stesso repo, compose separato** — scelto. `cmd/remota/`,
  immagine propria, `docker-compose.remota.yml`. Stessa CI, codice vicino all'API
  che consuma, nessun codice admin nell'immagine esposta.
- B. Repo separato — isolamento massimo ma doppia CI/versioning per un'app minuscola.
- C. Stesso binario Rubrica con flag di modalità — scartato: l'immagine esposta
  conterrebbe tutto il codice admin/CardDAV, un errore di config lo espone.

## Design

### Modifica a Rubrica: `/api/cerca`

- Parametro opzionale **`limite`** (default 8 = comportamento attuale, max 25):
  la tendina del Cruscotto resta a 8, la pagina remota chiede 25 così un cognome
  comune non nasconde risultati.
- Parametro opzionale **`gruppi=1`**: la risposta diventa
  `{"gruppi":[{"nome","numero"}...],"contatti":[...stessi campi di oggi]}`.
  Senza il parametro la risposta resta l'array attuale (CruscottoPA invariato).
  Gruppi = `group_numbers` che corrispondono a `q` su nome (override compreso),
  numero o descrizione, **solo quelli con `ActiveMembers()` non vuoto** (stesso
  perimetro della rubrica pubblica e del server LDAP telefoni), max 10, ordinati per nome.
- Aggiornare la nota su `/api/cerca` in `CLAUDE.md`.

### Nuovo binario `cmd/remota`

Package nuovo `internal/remota` (handler, auth, client API), **non** importa
`internal/ldap` né `internal/database` (tirerebbero dentro `go-sqlite3`/cgo):
il binario remoto si compila con `CGO_ENABLED=0`, immagine piccola e statica.

Rotte:

| Rotta | Cosa fa |
|---|---|
| `GET /` | se non loggato → redirect `/login`; altrimenti pagina di ricerca |
| `GET /cerca?q=` | stessa pagina con risultati renderizzati **lato server** |
| `GET/POST /login` | form utente/password |
| `POST /logout` | chiude la sessione |
| `GET /health` | per healthcheck |

**Niente JavaScript necessario**: il form fa `GET /cerca?q=…` e la pagina torna
con i risultati. È il modo più robusto per gli screen reader (nessun contenuto
che appare/cambia sotto il cursore) e funziona anche con JS disattivato.
Un'eventuale ricerca mentre scrivi è esclusa di proposito: con lo screen reader
gli aggiornamenti continui disturbano.

### Login

- Form con il **solo campo password** (label "Password", `autocomplete="current-password"`
  così il browser/gestore password può ricordarla). Nessun nome utente, nessun AD.
- Password in `REMOTA_PASSWORD` (testo in chiaro nell'env dello stack Portainer;
  un hash bcrypt è scartato perché i `$` dell'hash vanno raddoppiati nel compose,
  errore facile). Confronto a tempo costante (`subtle.ConstantTimeCompare` su
  SHA-256 delle due stringhe). **Minimo 16 caratteri**, altrimenti il container
  non parte. Cambiare password = cambiare la variabile e ridistribuire lo stack
  (le sessioni aperte restano valide fino a scadenza; per buttarle fuori tutte si
  cambia anche `REMOTA_SESSION_SECRET`).
- Sessione: cookie firmato e cifrato (`gorilla/sessions`, già nel `go.mod`),
  `HttpOnly`, `Secure`, `SameSite=Lax`, scadenza **7 giorni**: ridigitare la password
  ogni mattina è un peso per un utente ipovedente e il PC è il suo.
  `REMOTA_SESSION_SECRET` obbligatorio (vuoto o < 32 caratteri → non parte).
- **Protezione brute force** (stato in memoria, si azzera al riavvio: accettato).
  IP del client = `RemoteAddr`; `X-Forwarded-For` (ultimo hop aggiunto dal proxy)
  solo se `REMOTA_TRUST_PROXY=true`.
  1. **Ritardo fisso** di 1 secondo su ogni tentativo fallito, prima della risposta.
  2. **Blocco per IP progressivo**: 10 falliti in 15 minuti → IP bloccato 15 minuti;
     se ricomincia a sbagliare dopo lo sblocco → 1 ora; poi → 24 ore. Lo storico
     di un IP si azzera dopo 24 ore senza errori o con un login riuscito.
     Durante il blocco la password **non viene nemmeno verificata** (risposta
     "Troppi tentativi, riprova tra N minuti", HTTP 429).
  3. **Freno globale contro attacchi da molti IP**: se i falliti totali superano
     30 nell'ultima ora, ogni tentativo (da qualsiasi IP) attende 5 secondi in più
     e il log segnala l'attacco. Solo rallentamento, **mai blocco globale**: un
     attaccante non deve poter chiudere fuori il centralinista, e a 5 s a tentativo
     una password di 16+ caratteri non si indovina.
  4. **Un IP già autenticato non subisce i limiti**: la sessione valida (7 giorni)
     non passa dal login, quindi anche sotto attacco lui continua a lavorare.
  Mappa degli IP con pulizia periodica delle voci scadute (niente crescita senza
  limite). Soglie come costanti nel codice, non configurabili.
- CSRF sul form di login e logout (token in sessione, campo hidden).
- Errore: "Password non corretta" (annunciato con `role="alert"`, focus resta sul campo).
- Log: login riusciti/falliti con IP, mai la password.

### Client verso Rubrica

- `REMOTA_RUBRICA_URL` (es. `http://rubrica:8080` o IP LAN). Chiamata
  `GET {url}/api/cerca?q=…&limite=25`, timeout 5 s.
- Rubrica irraggiungibile/errore → pagina con messaggio "Ricerca non disponibile,
  riprova tra poco" (annunciato, vedi sotto), log dettagliato lato server.

### Pagina e accessibilità (WCAG 2.1 AA come minimo)

Sketch:

```
┌──────────────────────────────────────────────┐
│ Rubrica del Comune                [Esci]     │
│                                              │
│ Cerca una persona o un ufficio               │
│ ┌──────────────────────────────┐ ┌────────┐  │
│ │ rossi                        │ │ Cerca  │  │
│ └──────────────────────────────┘ └────────┘  │
│                                              │
│ 4 risultati per «rossi»                      │
│                                              │
│ Uffici                                       │
│ Ufficio Rossi Tributi — numero 600           │
│                                              │
│ Persone                                      │
│ Mario Rossi                                  │
│   Ufficio Tributi                            │
│   Interno: 700                               │
│   Email: m.rossi@…         (link mailto:)    │
│ ──────────────────────────────────────────── │
│ …                                            │
└──────────────────────────────────────────────┘
```

- `<html lang="it">`, un solo `<h1>`, landmark `<main>`, label visibile e
  associata al campo, campo con `autofocus` sulla pagina vuota, `type="search"`.
- Dopo una ricerca il focus va al titolo dei risultati (`<h2 tabindex="-1">`,
  "N risultati per «q»", N = uffici + persone), così lo screen reader annuncia subito l'esito;
  il campo resta precompilato per correggere la ricerca.
- Prima la sezione "Uffici", poi "Persone" (`<h3>`), sezione vuota non mostrata.
  **Nome e numero subito**: ogni voce è un `<h4>` "Nome, interno 700" /
  "Ufficio, numero 600" (con il tasto H lo screen reader legge nome e numero
  insieme); per la persona il reparto segue **per ultimo** in un paragrafo.
  Niente mail (non serve al centralinista) e niente elenchi puntati ("elenco
  di N elementi" è rumore con la chiamata in linea). Le voci senza numero
  (persone senza interno, uffici senza numero) non vengono mostrate né contate:
  al centralinista non servono.
- Numeri letti cifra per cifra ("7 0 0"): testo nascosto per lo screen reader,
  numero visivo `aria-hidden`.
- Nomi e reparti tutti maiuscoli (centralino, AD) mostrati con l'iniziale
  maiuscola per parola ("Alfredo Capogrosso", "D'Annunzio"): alcune voci
  leggono le parole maiuscole lettera per lettera.
- Zero risultati: messaggio esplicito ("Nessun risultato per «q». Prova con il
  solo cognome."). Meno di 2 caratteri: "Scrivi almeno 2 lettere".
- Testo base ≥ 20px, interlinea 1.5, contrasto ≥ 7:1 (AAA per il testo), focus
  visibile spesso (outline 3px), layout a colonna singola che regge lo zoom al
  400% senza scroll orizzontale, nessuna informazione affidata solo al colore.
- Tastiera: campo sempre a fuoco all'apertura, Esc svuota il campo e ci
  rimette il focus. Unico JavaScript della pagina (file statico, compatibile
  con la CSP); senza JS tutto funziona comunque.
- Rispetta `prefers-color-scheme` (tema scuro ad alto contrasto) e
  `prefers-reduced-motion` (nessuna animazione comunque).
- Nessuna dipendenza esterna (CDN, font web): tutto servito dal container.

### Sicurezza HTTP

- Header: `Content-Security-Policy: default-src 'self'` (niente inline script),
  `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
  `X-Frame-Options: DENY`, `Cache-Control: no-store` sulle pagine con dati.
- TLS terminato dal reverse proxy davanti (nginx/Traefik del Comune); il container
  ascolta HTTP sulla porta `REMOTA_PORT` (default 8090). Cookie `Secure` sempre:
  senza HTTPS il login non funziona, voluto.
- La query di ricerca non va nei log (privacy); si loggano login riusciti/falliti
  con IP.

### Deploy

- `Dockerfile.remota`: build `CGO_ENABLED=0 go build ./cmd/remota`, runtime
  minimale non root, `web/remota/` (template + css) copiato nell'immagine.
- `docker-compose.remota.yml`: un servizio `rubrica-remota`, immagine
  `ghcr.io/comune-di-montesilvano/rubrica-remota:latest`, `pull_policy: always`,
  ogni variabile listata esplicitamente in `environment:` come `${VAR}`
  (niente `env_file`, stessi vincoli Portainer di `docker-compose.yml`),
  healthcheck su `/health`. Nessun volume.
- `release.yml`: secondo job (o matrix) che builda e pusha anche
  `rubrica-remota` con lo stesso tag; Trivy anche sulla seconda immagine.
  `test.yml` invariato (`go build ./...` e `go test ./...` coprono già il nuovo binario).
- `.env.example`: sezione `REMOTA_*`.

### Config (env)

| Variabile | Note |
|---|---|
| `REMOTA_PORT` | default 8090 |
| `REMOTA_RUBRICA_URL` | obbligatoria |
| `REMOTA_PASSWORD` | obbligatoria, ≥ 16 caratteri |
| `REMOTA_SESSION_SECRET` | obbligatoria, ≥ 32 caratteri |
| `REMOTA_TRUST_PROXY` | default false |

Prefisso `REMOTA_` così le due configurazioni non si confondono se condividono un `.env` in dev.

## Test

- Brute force: blocco dopo 10 falliti, escalation 15m→1h→24h, reset dopo login riuscito, freno globale oltre 30/ora, nessuna verifica password durante il blocco — con orologio iniettabile, niente sleep reali nei test.
- `internal/remota`: handler con `httptest` e un client API finto (redirect senza
  sessione, rendering risultati, zero risultati, Rubrica giù, escaping HTML del nome),
  rate limiter (finestra, reset dopo successo), validazione config all'avvio.
- Login: password giusta/sbagliata, CSRF mancante, config non valida (password corta, secret corto) → avvio rifiutato.
- `api_search.go`: test per `limite` e `gruppi=1` (forma risposta, esclusione gruppi senza membri attivi, senza parametro risposta invariata) (default, max, valore non valido → default).
- Accessibilità: verifica manuale con NVDA + zoom 400% + solo tastiera prima del rilascio.

## Lasciato a chi implementa

- Struttura interna dei file in `internal/remota`, nomi dei template.
- Immagine runtime (distroless static o alpine) purché non root e con `wget` o
  equivalente per l'healthcheck (oppure flag `-healthcheck` del binario stesso).
