# Numeri brevi Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rubrica legge i numeri brevi dal centralino ViVo nel sync orario (senza il numero reale), li associa per nome ai contatti a ogni ricerca e li espone a `/api/cerca?gruppi=1&brevi=1`; la rubrica remota li legge come "numero breve" sulla persona e in una sezione "Altri numeri".

**Architecture:** `internal/pbx` (parser + fetch + matching puro), `internal/database` (tabella `short_numbers`), `cmd/server/api_search.go` (parametro `brevi`), `internal/remota` (render). Diagnostica ambigui in `/admin/pbx`.

**Tech Stack:** Go, SQLite, regex screen-scraping come per i call group.

**Spec:** `docs/superpowers/specs/2026-11-30-numeri-brevi-design.md`

## Global Constraints

- Il numero reale (colonna Peer) non entra mai in una struct, nel DB, nei log, nelle fixture: le fixture usano dati inventati.
- `/api/cerca` senza `brevi=1` risponde come oggi; `brevi=1` vale solo con `gruppi=1`.
- Landing verificata sul ViVo reale (2026-11-30): `vivo.index.php?module=extensions&mode=shortnumbers_view` → `vivo.index.php?module=extensions&mode=shortnumbers&hidetitle=yes`. La pagina è ISO-8859-1.
- Errore nel fetch dei numeri brevi: log, sync continua, dati vecchi intatti.
- Solo voci attive salvate. Disattivato con stesso nome → numero escluso del tutto. Ambiguo (≥2 attivi) → né associato né in "Altri numeri".

## Review Focus

- Nome con accento in Latin-1 (`0xD2` per "Ò") → salvato come UTF-8 corretto. Test in Task 1.
- Contatto con lo stesso nome di uno disattivato e uno attivo → associato all'attivo (non escluso). Test in Task 3.
- Codice breve cercato direttamente ("7151") → trovato in "Altri numeri". Test in Task 4.
- Persona con solo breve e niente interno → visibile nella remota (prima veniva scartata). Test in Task 5.
- Sync PBX con fetch numeri brevi in errore → peer e gruppi applicati comunque. Test in Task 3.

---

### Task 1: parser e fetch numeri brevi

**Files:** Create `internal/pbx/testdata/shortnumbers.html` (inventata: 3 righe valide on/on/off, 1 con nome `NICOL\xD2 BIANCHI` in Latin-1, 1 riga senza `snid`, Peer con numeri finti `3330000001`…); Modify `internal/pbx/client.go`; Test `internal/pbx/client_test.go`.

**Interfaces — Produces:** `type ShortNumber struct { PBXID int64; Name, Code string; Enabled bool }`; `func ParseShortNumbers(html string) []ShortNumber`; `func (c *Client) FetchShortNumbers() ([]ShortNumber, error)`.

- [ ] Test `TestParseShortNumbers`: id/nome/codice/enabled attesi, riga senza snid scartata, nome Latin-1 → `"NICOLÒ BIANCHI"`, e per ogni voce `fmt.Sprintf("%+v", sn)` non contiene `"333000000"`.
- [ ] Run → FAIL. Implement: regex riga `snidRe = name="snid\[\]"\s*value="(\d+)"`, celle `editShortNumber\('\d+'\)">(.*?)</td>`, `enabledRe` esistente; testo non UTF-8 valido convertito da Latin-1 (ogni byte → rune). Run → PASS. Commit.

### Task 2: tabella `short_numbers`

**Files:** Modify `internal/database/sqlite.go` (`migrate`), Create `internal/database/short_numbers.go` + `_test.go`.

**Interfaces — Produces:** `type ShortNumber struct { PBXID int64; Name, Code string }`; `func (db *DB) ReplaceShortNumbers(list []ShortNumber) error`; `func (db *DB) ListShortNumbers() ([]ShortNumber, error)` (ordinati per nome); `type ContactName struct { UID, Name string; Disabled bool }`; `func (db *DB) ListContactNames() ([]ContactName, error)` (non cancellati, ogni source).

- [ ] Test: replace due volte → solo il secondo set; list ordinata; ListContactNames esclude `deleted_at` non nullo, include disabled.
- [ ] FAIL → implement (transazione DELETE+INSERT) → PASS → commit.

### Task 3: matching, sync, diagnostica

**Files:** Create `internal/pbx/shortnumbers.go` + `_test.go`; Modify `internal/pbx/sync.go` (`SyncPBX`, `SyncResult`); Modify `cmd/server/main.go` `pbxData` + `web/templates/admin_pbx*.html` (diagnostica).

**Interfaces — Produces:** `func NameKey(s string) string`; `type ShortMatch struct { ByUID map[string][]string; Others []database.ShortNumber; Ambiguous []AmbiguousShort }`; `type AmbiguousShort struct { Name, Code string; Count int }`; `func MatchShortNumbers(shorts []database.ShortNumber, contacts []database.ContactName) ShortMatch`; `SyncResult.AmbiguousShortNumbers []AmbiguousShort`; `func applyShortNumbers(db *database.DB, list []ShortNumber) error` (solo Enabled).

- [ ] Test `TestNameKey`: `"Gianni D'Amico"` == `"GIANNI DAMICO"`; `"Rossi Mario"` == `"MARIO ROSSI"`; `"Nicolò"` == `"NICOLO"`; `"O.F. ROSSI"` == `"O F ROSSI"`.
- [ ] Test `TestMatchShortNumbers`: unico attivo → ByUID; solo disabled → né ByUID né Others; disabled+attivo stesso nome → attivo; due attivi → Ambiguous (Count 2), non in Others; nessuno → Others; due codici stesso contatto → entrambi in ByUID ordinati.
- [ ] Test `TestSyncShortNumbersErrorDoesNotFail` su una funzione estratta `syncShortNumbers(db, fetch func() ([]ShortNumber, error))` che su errore logga e lascia i dati: dati preesistenti invariati.
- [ ] FAIL → implement → PASS. Diagnostica in `/admin/pbx` (lista nome/codice/omonimi) se non vuota. `go test ./...` → PASS → commit.

### Task 4: `/api/cerca?brevi=1`

**Files:** Modify `cmd/server/api_search.go` + test; `CLAUDE.md`.

**Interfaces — Produces:** `apiContact.Breve string \`json:"breve,omitempty"\``; `type apiAltro struct { Nome string \`json:"nome"\`; Breve string \`json:"breve"\` }`; con `gruppi=1&brevi=1` risposta `{gruppi, contatti, altri}` (`altri` sempre array).

- [ ] Test `TestAPISearchBrevi`: contatto "Gianni D'Amico" + breve `GIANNI DAMICO`/`0820` → `contatti[0].breve=="0820"`; breve `BIBLIOTECA CENTRALE`/`7151` → `?q=biblio` e `?q=7151` lo trovano in `altri`; breve di un contatto disabled non compare; senza `brevi` nessun campo `breve`/`altri` (JSON grezzo).
- [ ] FAIL → implement (match calcolato da `ListShortNumbers`+`ListContactNames`; `altri` filtrato con `NameKey` contenente `NameKey(q)` o codice contenente `q`, max 10, per nome) → PASS → CLAUDE.md → commit.

### Task 5: rubrica remota

**Files:** Modify `internal/remota/rubrica.go`, `server.go`, `assets/pagina.html` + tests.

**Interfaces — Produces:** `Persona.Breve` (`json:"breve"`); `type Altro struct { Nome, Breve string }` (`json:"nome"`, `json:"breve"`); `Risultati.Altri []Altro` (`json:"altri"`); client chiede `brevi=1`.

- [ ] Test client: query contiene `brevi=1`, `altri` decodificato.
- [ ] Test render: persona interno+breve → `<h4>… interno <span class="num">…820…</span>, numero breve <span class="num">…0820…</span></h4>` con `.sr` `0 8 2 0`; solo breve → visibile, `numero breve` senza `interno`; la parola `cellulare` non compare mai; `<h3>Altri numeri</h3>` dopo Persone con `numero breve`; conteggio include altri; altri con codice vuoto esclusi.
- [ ] FAIL → implement → PASS (`-race`) → rebuild stack locale, verifica su dati reali → commit, push.
