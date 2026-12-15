// Package pbx implementa lo screen-scraping della web console del
// centralino Invidea "ViVo" (nessuna API ufficiale) per estrarre peers SIP
// e call group non presenti nel dominio LDAP. Vedi
// docs/superpowers/specs/2026-09-13-pbx-scraping-design.md per il design
// completo, gli endpoint usati e le regole di merge/override.
package pbx

import (
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Peer è un interno SIP come esposto da
// vivo.index.php?module=monitor&mode=peers (var JS "infopeers").
type Peer struct {
	Extension string `json:"defaultuser"`
	CallerID  string `json:"callerid"`
	Status    string `json:"status"`
}

// CallGroup è una riga della tabella
// vivo.index.php?module=extensions&mode=callgroups.
type CallGroup struct {
	Name      string
	Extension string
	Members   []string // interni destinatari, estratti da "SIP/xxx"
	Strategy  string
	Timeout   string
	Enabled   bool
}

// Client parla con la web console del centralino su una sessione autenticata.
type Client struct {
	baseURL string
	http    *http.Client
	pin     string

	mu   sync.Mutex
	seen string
}

// PinMismatchError: il centralino presenta un certificato diverso da quello fissato.
type PinMismatchError struct{ Want, Got string }

func (e *PinMismatchError) Error() string {
	return fmt.Sprintf("certificato TLS del centralino cambiato (atteso %s, ricevuto %s): se il cambio e' legittimo, in /admin/pbx spuntare \"Accetta di nuovo il certificato\" e salvare", e.Want, e.Got)
}

// Fingerprint e' l'impronta SHA-256 (hex minuscolo) di un certificato DER.
func Fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// NewClient crea un client per il centralino a baseURL (es. "https://192.0.2.10").
// Il certificato TLS del ViVo e' self-signed su IP privato: non c'e' una catena CA da
// verificare. Al suo posto c'e' il pinning: con pin non vuoto (impronta SHA-256 da
// Fingerprint) la connessione e' rifiutata se il certificato e' un altro; con pin vuoto
// la prima connessione lo accetta e SeenFingerprint ne restituisce l'impronta, che il
// sync salva (trust on first use).
func NewClient(baseURL, pin string) *Client {
	jar, _ := cookiejar.New(nil)
	c := &Client{baseURL: strings.TrimRight(baseURL, "/"), pin: strings.ToLower(strings.TrimSpace(pin))}
	c.http = &http.Client{
		Jar: jar,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				// Nessuna catena CA (self-signed): la verifica e' il pinning di VerifyConnection.
				InsecureSkipVerify: true,
				VerifyConnection:   c.verifyPin,
			},
		},
	}
	return c
}

func (c *Client) verifyPin(cs tls.ConnectionState) error {
	if len(cs.PeerCertificates) == 0 {
		return errors.New("il centralino non ha presentato un certificato TLS")
	}
	fp := Fingerprint(cs.PeerCertificates[0].Raw)
	c.mu.Lock()
	c.seen = fp
	c.mu.Unlock()
	if c.pin != "" && fp != c.pin {
		return &PinMismatchError{Want: c.pin, Got: fp}
	}
	return nil
}

// SeenFingerprint e' l'impronta del certificato dell'ultima connessione TLS ("" se il
// centralino e' in HTTP o non e' stato ancora contattato).
func (c *Client) SeenFingerprint() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seen
}

// Login autentica la sessione. Va chiamato prima di FetchPeers/FetchCallGroups.
func (c *Client) Login(user, pass string) error {
	form := url.Values{
		"redirect2": {"5"},
		"username":  {user},
		"password":  {pass},
		"Submit3":   {"Accedi"},
	}
	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/verifica__login.php", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `window.open("header.php"`) {
		return fmt.Errorf("login fallito (status %d) — credenziali errate?", resp.StatusCode)
	}
	return nil
}

// get esegue una GET con lo specifico Referer richiesto dal centralino: i
// moduli interni (monitor/peers, extensions/callgroups) rispondono con un
// bounce ("window.open('vivo.php', '_top')", niente contenuto) se il
// Referer non è quello della pagina "_view" che li precede nel frameset
// reale — vedi getWithLanding.
func (c *Client) get(path, referer string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, c.baseURL+"/"+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", referer)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s -> HTTP %d", path, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

// getWithLanding replica la navigazione reale del frameset: il contenuto di
// un modulo (es. "monitor&mode=peers") è servito solo con Referer uguale
// alla pagina "landing" che lo precede nella UI (es.
// "sip&mode=peers_view") — colpire il modulo direttamente con Referer
// vivo.php dà solo un bounce vuoto ("window.open('vivo.php','_top')"),
// nonostante la sessione sia valida. landingPath va quindi visitato prima,
// scartandone il contenuto (serve solo a fissare lo stato lato server /
// fornire il Referer corretto).
func (c *Client) getWithLanding(landingPath, modulePath string) (string, error) {
	if _, err := c.get(landingPath, c.baseURL+"/vivo.php"); err != nil {
		return "", fmt.Errorf("landing page %s failed: %w", landingPath, err)
	}
	return c.get(modulePath, c.baseURL+"/"+landingPath)
}

var infopeersRe = regexp.MustCompile(`var infopeers\s*=\s*(\[.*?\]);`)

// FetchPeers scarica e parsa lo stato dei peers SIP.
func (c *Client) FetchPeers() ([]Peer, error) {
	html, err := c.getWithLanding(
		"vivo.index.php?module=sip&mode=peers_view",
		"vivo.index.php?module=monitor&mode=peers&hidetitle=yes",
	)
	if err != nil {
		return nil, err
	}
	return ParsePeers(html)
}

// ParsePeers estrae l'array JSON dalla var JS "infopeers" incorporata
// nella pagina. Esportata per i test (fixture HTML statiche).
func ParsePeers(html string) ([]Peer, error) {
	m := infopeersRe.FindStringSubmatch(html)
	if m == nil {
		return nil, fmt.Errorf("var infopeers non trovata nella risposta (sessione scaduta o pagina cambiata?)")
	}
	var peers []Peer
	if err := json.Unmarshal([]byte(m[1]), &peers); err != nil {
		return nil, fmt.Errorf("parse infopeers: %w", err)
	}
	return peers, nil
}

// FetchCallGroups scarica e parsa la tabella dei call group.
func (c *Client) FetchCallGroups() ([]CallGroup, error) {
	html, err := c.getWithLanding(
		"vivo.index.php?module=extensions&mode=callgroups_view",
		"vivo.index.php?module=extensions&mode=callgroups&hidetitle=yes",
	)
	if err != nil {
		return nil, err
	}
	return ParseCallGroups(html), nil
}

// Regex sulla struttura HTML della tabella callgroups. Fragile per natura
// (screen-scraping): se il centralino cambia versione/markup va rivista.
var (
	rowRe  = regexp.MustCompile(`(?s)<tr class="vivo_rowColor\d".*?</tr>`)
	cgidRe = regexp.MustCompile(`name="cgid\[\]"\s*\n?\s*value="(\d+)"`)
	// (?s)+non-greedy: il contenuto cella può includere tag innestati (es.
	// "SIP/740<br />SIP/741" per più membri) — sipRe estrae comunque solo
	// gli interni dal testo catturato, ignorando i tag di mezzo.
	cellsRe   = regexp.MustCompile(`(?s)editCallGroup\('\d+'\)">(.*?)</td>`)
	sipRe     = regexp.MustCompile(`SIP/(\d+)`)
	enabledRe = regexp.MustCompile(`/(on|off)\.gif`)
)

// ParseCallGroups estrae la tabella dei call group dall'HTML della pagina.
// Righe non riconosciute (niente checkbox cgid, meno di 5 colonne testuali)
// vengono ignorate silenziosamente. Esportata per i test.
func ParseCallGroups(html string) []CallGroup {
	var groups []CallGroup
	for _, row := range rowRe.FindAllString(html, -1) {
		if cgidRe.FindStringSubmatch(row) == nil {
			continue
		}
		cells := cellsRe.FindAllStringSubmatch(row, -1)
		// colonne attese dopo la checkbox: nome, interno, peers, strategy, timeout
		if len(cells) < 5 {
			continue
		}
		var members []string
		for _, sm := range sipRe.FindAllStringSubmatch(cells[2][1], -1) {
			members = append(members, sm[1])
		}
		enabled := false
		if em := enabledRe.FindStringSubmatch(row); em != nil {
			enabled = em[1] == "on"
		}
		groups = append(groups, CallGroup{
			Name:      strings.TrimSpace(cells[0][1]),
			Extension: strings.TrimSpace(cells[1][1]),
			Members:   members,
			Strategy:  strings.TrimSpace(cells[3][1]),
			Timeout:   strings.TrimSpace(cells[4][1]),
			Enabled:   enabled,
		})
	}
	return groups
}

// ShortNumber: numero breve del centralino (menu "Numeri brevi"). Il numero
// reale chiamato (colonna "Peer", quasi sempre un cellulare personale) NON
// viene letto: al centralinista basta comporre il codice breve.
type ShortNumber struct {
	PBXID   int64
	Name    string
	Code    string
	Enabled bool
}

// FetchShortNumbers scarica e parsa la tabella dei numeri brevi. Landing
// verificata sul ViVo reale: shortnumbers_view → shortnumbers.
func (c *Client) FetchShortNumbers() ([]ShortNumber, error) {
	html, err := c.getWithLanding(
		"vivo.index.php?module=extensions&mode=shortnumbers_view",
		"vivo.index.php?module=extensions&mode=shortnumbers&hidetitle=yes",
	)
	if err != nil {
		return nil, err
	}
	return ParseShortNumbers(html), nil
}

var (
	snidRe    = regexp.MustCompile(`name="snid\[\]"\s*value="(\d+)"`)
	snCellsRe = regexp.MustCompile(`(?s)editShortNumber\('\d+'\)">(.*?)</td>`)
)

// ParseShortNumbers estrae i numeri brevi: celle nome, codice, (peer:
// ignorato), tipo canale, attivo. Righe senza checkbox snid, con meno di 2
// celle o senza codice vengono ignorate. La pagina del ViVo è ISO-8859-1:
// se il testo non è UTF-8 valido lo si converte. Esportata per i test.
func ParseShortNumbers(page string) []ShortNumber {
	if !utf8.ValidString(page) {
		page = latin1ToUTF8(page)
	}
	var out []ShortNumber
	for _, row := range rowRe.FindAllString(page, -1) {
		m := snidRe.FindStringSubmatch(row)
		if m == nil {
			continue
		}
		cells := snCellsRe.FindAllStringSubmatch(row, 2) // solo nome e codice: il peer non si legge
		if len(cells) < 2 {
			continue
		}
		code := strings.TrimSpace(html.UnescapeString(cells[1][1]))
		if code == "" {
			continue
		}
		id, _ := strconv.ParseInt(m[1], 10, 64)
		enabled := false
		if em := enabledRe.FindStringSubmatch(row); em != nil {
			enabled = em[1] == "on"
		}
		out = append(out, ShortNumber{PBXID: id, Name: strings.TrimSpace(html.UnescapeString(cells[0][1])), Code: code, Enabled: enabled})
	}
	return out
}

// latin1ToUTF8: ogni byte ISO-8859-1 corrisponde al code point omonimo.
func latin1ToUTF8(s string) string {
	r := make([]rune, len(s))
	for i := 0; i < len(s); i++ {
		r[i] = rune(s[i])
	}
	return string(r)
}
