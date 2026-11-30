package pbx

import (
	"log"
	"sort"
	"strings"
	"unicode"

	"github.com/Comune-di-Montesilvano/Rubrica/internal/database"
)

// accentFree: vocali accentate italiane (e poche altre comuni) → senza accento.
var accentFree = strings.NewReplacer(
	"À", "A", "Á", "A", "Â", "A", "Ä", "A",
	"È", "E", "É", "E", "Ê", "E", "Ë", "E",
	"Ì", "I", "Í", "I", "Î", "I", "Ï", "I",
	"Ò", "O", "Ó", "O", "Ô", "O", "Ö", "O",
	"Ù", "U", "Ú", "U", "Û", "U", "Ü", "U",
	"Ç", "C", "Ñ", "N",
)

// NameKey normalizza un nome per associare il numero breve del centralino
// ("GIANNI DAMICO") al contatto ("Gianni D'Amico"): maiuscolo, senza accenti,
// apostrofi tolti senza spazio, ogni altro carattere non lettera/cifra →
// separatore, parole ordinate (l'ordine nome/cognome non conta).
func NameKey(s string) string {
	s = accentFree.Replace(strings.ToUpper(s))
	s = strings.NewReplacer("'", "", "’", "", "`", "").Replace(s)
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	sort.Strings(words)
	return strings.Join(words, " ")
}

// AmbiguousShort: numero breve il cui nome corrisponde a più contatti attivi.
type AmbiguousShort struct {
	Name  string
	Code  string
	Count int
}

// ShortMatch: esito dell'associazione numeri brevi ↔ contatti.
type ShortMatch struct {
	ByUID     map[string][]string    // uid → codici brevi (ordinati)
	Others    []database.ShortNumber // non associati a nessun contatto: "Altri numeri"
	Ambiguous []AmbiguousShort       // più contatti attivi con lo stesso nome: non mostrati
}

// MatchShortNumbers associa i numeri brevi ai contatti per nome (NameKey).
// Un solo contatto attivo → associato; solo disattivati → escluso del tutto
// (il cellulare di chi non lavora più qui non resta raggiungibile); più
// attivi → ambiguo, né associato né tra gli altri; nessuno → Others.
func MatchShortNumbers(shorts []database.ShortNumber, contacts []database.ContactName) ShortMatch {
	type bucket struct {
		active   []string
		disabled int
	}
	byKey := map[string]*bucket{}
	for _, c := range contacts {
		k := NameKey(c.Name)
		if k == "" {
			continue
		}
		b := byKey[k]
		if b == nil {
			b = &bucket{}
			byKey[k] = b
		}
		if c.Disabled {
			b.disabled++
		} else {
			b.active = append(b.active, c.UID)
		}
	}
	m := ShortMatch{ByUID: map[string][]string{}}
	for _, s := range shorts {
		b := byKey[NameKey(s.Name)]
		switch {
		case b == nil:
			m.Others = append(m.Others, s)
		case len(b.active) == 1:
			m.ByUID[b.active[0]] = append(m.ByUID[b.active[0]], s.Code)
		case len(b.active) > 1:
			m.Ambiguous = append(m.Ambiguous, AmbiguousShort{Name: s.Name, Code: s.Code, Count: len(b.active)})
		}
		// solo disattivati: escluso
	}
	for uid := range m.ByUID {
		sort.Strings(m.ByUID[uid])
	}
	return m
}

// syncShortNumbers aggiorna short_numbers con le voci attive lette dal
// centralino. Un errore, o una lettura vuota (pagina cambiata?), lascia i
// dati vecchi: i numeri brevi non devono mai far fallire il sync PBX.
func syncShortNumbers(db *database.DB, fetch func() ([]ShortNumber, error)) {
	list, err := fetch()
	if err != nil {
		log.Printf("[PBX] Numeri brevi non letti, tengo i precedenti: %v", err)
		return
	}
	var active []database.ShortNumber
	for _, s := range list {
		if s.Enabled {
			active = append(active, database.ShortNumber{PBXID: s.PBXID, Name: s.Name, Code: s.Code})
		}
	}
	if len(active) == 0 {
		log.Printf("[PBX] Nessun numero breve attivo letto dal centralino, tengo i precedenti")
		return
	}
	if err := db.ReplaceShortNumbers(active); err != nil {
		log.Printf("[PBX] Salvataggio numeri brevi non riuscito: %v", err)
		return
	}
	log.Printf("[PBX] Numeri brevi: %d attivi", len(active))
}

// FindAmbiguousShortNumbers: diagnostica per /admin/pbx.
func FindAmbiguousShortNumbers(db *database.DB) ([]AmbiguousShort, error) {
	shorts, err := db.ListShortNumbers()
	if err != nil {
		return nil, err
	}
	contacts, err := db.ListContactNames()
	if err != nil {
		return nil, err
	}
	return MatchShortNumbers(shorts, contacts).Ambiguous, nil
}
