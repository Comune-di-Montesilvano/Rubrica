package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// apiSearchLimit: voci restituite di default da /api/cerca (la tendina del
// Cruscotto ne mostra poche); apiSearchMaxLimit: tetto del parametro
// `limite` (la rubrica remota ne chiede di più); apiGroupsLimit: uffici
// restituiti con `gruppi=1`.
const (
	apiSearchLimit    = 8
	apiSearchMaxLimit = 25
	apiGroupsLimit    = 10
)

// apiContact: voce di /api/cerca, usata dalla ricerca a tendina di CruscottoPA.
type apiContact struct {
	UID     string `json:"uid"`
	Nome    string `json:"nome"`
	Reparto string `json:"reparto"`
	Interno string `json:"interno"`
	Mail    string `json:"mail"`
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
	out := []apiContact{}
	groups := []apiGroup{}
	fail := func(err error) {
		log.Printf("[API] ricerca non riuscita: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"errore":"ricerca non riuscita"}`))
	}
	if utf8.RuneCountInString(q) >= 2 {
		results, err := pbService.SearchContactsWithGroups(q, parseLimit(r.URL.Query().Get("limite")))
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
