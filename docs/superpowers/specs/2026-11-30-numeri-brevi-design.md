# Numeri brevi del centralino nella rubrica remota — design

Data: 2026-11-30 · Estende `2026-11-30-rubrica-remota-design.md` (stessa PR #41)

> Tutti i nomi e i numeri in questo documento sono **inventati**: i dati reali
> del centralino (nomi, cellulari personali) non vanno nel repository.

## Intento

Il centralinista deve poter trasferire una chiamata sul **cellulare** di un
dipendente, o raggiungere un numero esterno frequente (scuole, uffici postali,
ditte, operai), componendo il **numero breve** configurato sul centralino
ViVo — senza mai vedere il numero vero. I numeri brevi servono **solo** alla
rubrica remota: la rubrica interna, CardDAV e il server LDAP per i telefoni
non li mostrano.

## Cosa c'è sul centralino

Modulo `vivo.index.php?module=extensions&mode=shortnumbers` (menu "Numeri
brevi"): una tabella (~110 voci a fine 2026), colonne Nome, Numero Breve,
Peer (numero reale, quasi sempre cellulare personale), Tipo canale (PSTN),
Attivo (`on.gif`/`off.gif`). Struttura di una riga (valori inventati):

```html
<tr class="vivo_rowColor1" ...>
  <td align="center"><input type="checkbox" id="snid[]" name="snid[]" value="37"></td>
  <td onclick="editShortNumber('37')">MARIO ROSSI</td>
  <td onclick="editShortNumber('37')">7001</td>
  <td onclick="editShortNumber('37')">3330000000</td>
  <td onclick="editShortNumber('37')">PSTN</td>
  <td align="center" onclick="editShortNumber('37')"><img src=".../vivo_images/on.gif"></td>
</tr>
```

Dipendenti: per lo più codice `0` + interno (interno 820 → `0820`), alcuni
`7xxx`. Esterni: `7xxx`. Nomi in maiuscolo senza apostrofi ("GIANNI DAMICO"
per "Gianni D'Amico"), a volte con prefissi ("O.F.", "DITTA - ").

## Obiettivi

- Persona con numero breve: "Gianni D'Amico, interno 820, numero breve 0820".
  Una persona senza interno ma con numero breve ora ha un numero da comporre
  e compare ("Luca Verdi, numero breve 0731").
- Sezione **"Altri numeri"** dopo Persone: numeri brevi non associati a un
  dipendente, cercati per nome o codice ("Biblioteca Centrale, numero breve
  7151").
- Il numero reale (colonna Peer) **non viene mai messo in una struttura dati,
  salvato, né esposto**.

## Non obiettivi / anti-obiettivi

- Nessuna gestione (aggiunta/modifica) dei numeri brevi da Rubrica: la fonte
  è il centralino.
- Mai il numero reale in DB, API, log, pagina o fixture di test.
- Il numero breve di un dipendente **disattivato** non deve ricomparire in
  "Altri numeri" (il suo cellulare personale resterebbe raggiungibile da
  chiunque conosca il nome).
- Un'associazione sbagliata (codice di Mario sotto Maria) è peggio di
  nessuna associazione.

## Approcci considerati

- **A. Rubrica li legge nel sync orario del centralino** — scelto. Credenziali
  già in `app_config`, il container remoto non tocca il ViVo.
- B. Il container remoto legge il ViVo — scartato: credenziali del centralino
  e accesso al ViVo dalla DMZ.
- C. Lista manuale in `/admin` — scartato: si disallinea.

## Design

### Scraping (`internal/pbx`)

- `type ShortNumber struct { PBXID int64; Name, Code string; Enabled bool }`
  — **nessun campo per il Peer**.
- `func ParseShortNumbers(html string) []ShortNumber`: righe
  `vivo_rowColor\d` con checkbox `snid[]` (id dal `value`), celle
  `editShortNumber('<id>')">…</td>`: cella 1 nome, cella 2 codice; cella 3
  (Peer) **ignorata**; `on|off.gif` → Enabled. Righe senza `snid`, con meno di
  2 celle o con codice vuoto ignorate. Nome e codice `TrimSpace`.
- `func (c *Client) FetchShortNumbers() ([]ShortNumber, error)` con
  `getWithLanding`, come i call group. Landing presunto
  `extensions&mode=shortnumbers_view` → modulo
  `extensions&mode=shortnumbers&hidetitle=yes` (stesso schema dei callgroups);
  **da verificare contro il ViVo reale** prima del merge: se la pagina torna
  vuota/frame-buster, provare altre landing (il menu chiama
  `moduleMode('extensions','shortnumbers')`).
- In `SyncPBX`, dopo i call group: fetch + salvataggio. **Un errore qui non
  fa fallire il sync** (peer e gruppi sono già applicati): log e dati vecchi
  lasciati intatti.

### DB (`internal/database`)

Tabella nuova in `migrate()`:

```sql
CREATE TABLE IF NOT EXISTS short_numbers (
  pbx_id INTEGER PRIMARY KEY,
  name   TEXT NOT NULL DEFAULT '',
  code   TEXT NOT NULL DEFAULT '',
  updated_at DATETIME
);
```

- Solo le voci **attive** vengono salvate. `ReplaceShortNumbers(...)` in una
  transazione: cancella tutto e reinserisce (il centralino è fonte di verità;
  100-200 righe).
- `ListShortNumbers()`.

### Associazione persona ↔ numero breve

Calcolata **a ogni richiesta** (sempre allineata ad AD e ai `disabled`,
nessuna colonna da tenere sincronizzata), in una funzione pura testabile:

- `nameKey(s)`: maiuscolo, accenti rimossi (`À`→`A`), apostrofi rimossi senza
  spazio (`D'AMICO`→`DAMICO`), ogni altro carattere non lettera → spazio,
  parole ordinate e unite. "Gianni D'Amico" e "GIANNI DAMICO" → stessa
  chiave; "Rossi Mario" = "Mario Rossi".
- `MatchShortNumbers(shorts, contacts)`: per ogni numero breve, i contatti
  non cancellati con la stessa chiave:
  - esattamente 1 attivo → associato a quel contatto;
  - nessuno attivo ma almeno uno `disabled` → **escluso del tutto**;
  - più di uno attivo → ambiguo: non associato, **non** in "Altri numeri",
    segnalato in `/admin/pbx`;
  - nessuno → "Altri numeri".
  - Più numeri brevi sullo stesso contatto → tutti, separati da ", ".

### API `/api/cerca`

Nuovo parametro `brevi=1`, valido solo insieme a `gruppi=1` (forma oggetto);
senza, risposta invariata (CruscottoPA, test esistenti).

```json
{"gruppi":[...],
 "contatti":[{"uid":"…","nome":"…","reparto":"…","interno":"820","mail":"…","breve":"0820"}],
 "altri":[{"nome":"BIBLIOTECA CENTRALE","breve":"7151"}]}
```

- `breve` (campo nuovo, `omitempty`) sui contatti trovati dalla ricerca.
- `altri`: numeri brevi non associati (né esclusi né ambigui) il cui nome
  contiene `q` (confronto sulla chiave normalizzata, così "damic" trova
  "D'Amico") o il cui codice contiene `q`; ordinati per nome, max 10.
- Dipendenti con numero breve non trovati dalla ricerca contatti (cercati per
  codice, es. "0820", o senza mail/interno/numero) vengono aggiunti a
  `contatti` (entro `limite`, disattivati e cancellati mai), con interno e
  reparto se presenti.

### Rubrica remota

- `Persona` + `Breve` (`json:"breve"`); `Risultati` + `Altri` (`Nome`,
  `Breve`); il client chiede `brevi=1`.
- `conNumero`: una persona resta se ha interno **o** breve.
- Titolo persona: "Nome, interno 8 2 0, numero breve 0 8 2 0"; solo breve:
  "Nome, numero breve 0 7 3 1". Si legge sempre "numero breve", mai
  "cellulare" (richiesta dell'utente). Stessa resa a cifre (testo `.sr`).
- Sezione `<h3>Altri numeri</h3>` dopo Persone: `<h4>Nome, numero breve 7 1 5 1</h4>`
  con `leggibile` sul nome. Contata nel totale.

### Admin

`/admin/pbx`: nuova diagnostica "Numeri brevi con nome ambiguo" (nome, codice,
numero di contatti omonimi), accanto alle altre.

## Test

- `ParseShortNumbers` su fixture HTML **con dati inventati** in
  `internal/pbx/testdata`: id, nome, codice, enabled on/off, riga senza snid,
  e verifica che nessun campo contenga il numero della colonna Peer.
- `nameKey` / `MatchShortNumbers`: apostrofi, accenti, ordine parole, ambiguo,
  disattivato escluso, più brevi per contatto, nessuna corrispondenza.
- `ReplaceShortNumbers`: sostituisce, salva solo attivi.
- `/api/cerca`: `brevi=1` (breve sul contatto, altri per nome e codice,
  disattivato escluso, ambiguo escluso), senza `brevi` invariata.
- Remota: render persona con interno+breve, solo breve, sezione Altri numeri,
  conteggio.
- Verifica manuale: sync contro il ViVo reale, conteggio coerente con la
  pagina del centralino.

## Lasciato a chi implementa

Nomi interni, struttura della diagnostica admin, ordine dei numeri brevi
multipli.
