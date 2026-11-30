package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Comune-di-Montesilvano/Rubrica/internal/pbx"
)

// apiSearchLimit: voci restituite di default da /api/cerca (la tendina del
// Cruscotto ne mostra poche); apiSearchMaxLimit: tetto del parametro
// `limite` (la rubrica remota ne chiede di più); apiGroupsLimit: uffici
// restituiti con `gruppi=1`.
const (
	apiSearchLimit    = 8
	apiSearchMaxLimit = 25
	apiGroupsLimit    = 10
	apiAltriLimit     = 10
)

// apiContact: voce di /api/cerca, usata dalla ricerca a tendina di CruscottoPA.
type apiContact struct {
	UID     string `json:"uid"`
	Nome    string `json:"nome"`
	Reparto string `json:"reparto"`
	Interno string `json:"interno"`
	Mail    string `json:"mail"`
	Breve   string `json:"breve,omitempty"` // solo con brevi=1 (rubrica remota)
}

// apiAltro: numero breve del centralino non associato a un dipendente
// (scuole, uffici esterni, ditte), solo con brevi=1.
type apiAltro struct {
	Nome  string `json:"nome"`
	Breve string `json:"breve"`
}

// apiGroup: gruppo di chiamata (ufficio) restituito con `gruppi=1`.
type apiGroup struct {
	Nome   string `json:"nome"`
	Numero string `json:"numero"`
}

// parseLimit: parametro `limite` di /api/cerca — assente o non valido →
// apiSearchLimit, oltre il tetto → apiSearchMaxLimit.
func parseLimit(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 {
		return apiSearchLimit
	}
	return min(n, apiSearchMaxLimit)
}

// searchGroups: gruppi di chiamata con almeno un membro attivo (stesso
// perimetro della rubrica pubblica) il cui nome, numero o descrizione
// contiene q, ordinati per nome, al massimo max.
func searchGroups(q string, max int) ([]apiGroup, error) {
	groups, err := pbService.ListGroupsWithMembers()
	if err != nil {
		return nil, err
	}
	lq := strings.ToLower(q)
	out := []apiGroup{}
	for _, g := range groups {
		if len(g.ActiveMembers()) == 0 {
			continue
		}
		gr := g.Group
		if strings.Contains(strings.ToLower(gr.Name), lq) || strings.Contains(strings.ToLower(gr.Number), lq) || strings.Contains(strings.ToLower(gr.Description), lq) {
			out = append(out, apiGroup{Nome: gr.Name, Numero: gr.Number})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Nome) < strings.ToLower(out[j].Nome) })
	if len(out) > max {
		out = out[:max]
	}
	return out, nil
}

// attachShortNumbers associa i numeri brevi ai contatti trovati (campo
// Breve), aggiunge (fino a limit) i dipendenti con numero breve che la
// ricerca normale non trova — cercati per codice, o senza mail/interno/numero
// — e ritorna gli "altri": numeri brevi non associati a nessun dipendente il
// cui nome (normalizzato, vedi pbx.NameKey) contiene ogni parola di q, o il
// cui codice contiene q. Associazione calcolata a ogni richiesta: sempre
// allineata ad AD e ai disattivati.
func attachShortNumbers(q string, contacts []apiContact, limit int) ([]apiContact, []apiAltro, error) {
	shorts, err := db.ListShortNumbers()
	if err != nil {
		return nil, nil, err
	}
	names, err := db.ListContactNames()
	if err != nil {
		return nil, nil, err
	}
	m := pbx.MatchShortNumbers(shorts, names)
	found := map[string]bool{}
	for i := range contacts {
		contacts[i].Breve = strings.Join(m.ByUID[contacts[i].UID], ", ")
		found[contacts[i].UID] = true
	}
	qWords := strings.Fields(pbx.NameKey(q))

	// dipendenti con numero breve non trovati dalla ricerca normale
	nameOf := map[string]string{}
	for _, n := range names {
		nameOf[n.UID] = n.Name
	}
	var extra []string
	for uid, codes := range m.ByUID {
		if found[uid] {
			continue
		}
		hit := containsAll(pbx.NameKey(nameOf[uid]), qWords)
		for _, c := range codes {
			hit = hit || strings.Contains(c, q)
		}
		if hit {
			extra = append(extra, uid)
		}
	}
	sort.Slice(extra, func(i, j int) bool { return strings.ToLower(nameOf[extra[i]]) < strings.ToLower(nameOf[extra[j]]) })
	for _, uid := range extra {
		if len(contacts) >= limit {
			break
		}
		c, err := db.GetContact(uid) // nil se disattivato o cancellato
		if err != nil {
			return nil, nil, err
		}
		if c == nil {
			continue
		}
		interno := formatExt(c.LDAPExt)
		if interno == "" {
			interno = c.PrimaryNumber
		}
		contacts = append(contacts, apiContact{UID: c.UID, Nome: c.DisplayName, Reparto: c.Department, Interno: interno, Mail: c.Email, Breve: strings.Join(m.ByUID[uid], ", ")})
	}

	altri := []apiAltro{}
	for _, s := range m.Others {
		if strings.Contains(s.Code, q) || containsAll(pbx.NameKey(s.Name), qWords) {
			altri = append(altri, apiAltro{Nome: s.Name, Breve: s.Code})
		}
	}
	sort.SliceStable(altri, func(i, j int) bool { return altri[i].Nome < altri[j].Nome })
	if len(altri) > apiAltriLimit {
		altri = altri[:apiAltriLimit]
	}
	return contacts, altri, nil
}

func containsAll(s string, words []string) bool {
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

// formatExt: più interni in AD sono separati da ";" — mostrati "700, 701".
func formatExt(s string) string {
	return strings.ReplaceAll(s, ";", ", ")
}

// handleAPISearch: GET /api/cerca?q=[&limite=N][&gruppi=1] — stessa ricerca
// della pagina pubblica (disattivati esclusi), in JSON. Senza `gruppi=1` la
// risposta è l'array di contatti (forma usata da CruscottoPA); con `gruppi=1`
// è {"gruppi":[...],"contatti":[...]} (rubrica remota).
func handleAPISearch(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	withGroups := r.URL.Query().Get("gruppi") == "1"
	// brevi=1 vale solo nella forma oggetto (gruppi=1): numeri brevi del
	// centralino, usati solo dalla rubrica remota.
	withShort := withGroups && r.URL.Query().Get("brevi") == "1"
	altri := []apiAltro{}
	out := []apiContact{}
	groups := []apiGroup{}
	fail := func(err error) {
		log.Printf("[API] ricerca non riuscita: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"errore":"ricerca non riuscita"}`))
	}
	if utf8.RuneCountInString(q) >= 2 {
		limit := parseLimit(r.URL.Query().Get("limite"))
		results, err := pbService.SearchContactsWithGroups(q, limit)
		if err != nil {
			fail(err)
			return
		}
		for _, res := range results {
			c := res.Contact
			interno := formatExt(c.LDAPExt)
			if interno == "" {
				interno = c.PrimaryNumber
			}
			out = append(out, apiContact{UID: c.UID, Nome: c.DisplayName, Reparto: c.Department, Interno: interno, Mail: c.Email})
		}
		if withGroups {
			if groups, err = searchGroups(q, apiGroupsLimit); err != nil {
				fail(err)
				return
			}
		}
		if withShort {
			if out, altri, err = attachShortNumbers(q, out, limit); err != nil {
				fail(err)
				return
			}
		}
	}
	if withShort {
		json.NewEncoder(w).Encode(struct {
			Gruppi   []apiGroup   `json:"gruppi"`
			Contatti []apiContact `json:"contatti"`
			Altri    []apiAltro   `json:"altri"`
		}{groups, out, altri})
		return
	}
	if withGroups {
		json.NewEncoder(w).Encode(struct {
			Gruppi   []apiGroup   `json:"gruppi"`
			Contatti []apiContact `json:"contatti"`
		}{groups, out})
		return
	}
	json.NewEncoder(w).Encode(out)
}
