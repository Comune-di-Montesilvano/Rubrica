package pbx

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Comune-di-Montesilvano/Rubrica/internal/database"
)

func TestNameKey(t *testing.T) {
	same := [][2]string{
		{"Gianni D'Amico", "GIANNI DAMICO"},
		{"Rossi Mario", "MARIO ROSSI"},
		{"Nicolò Bianchi", "NICOLO BIANCHI"},
		{"O.F. ROSSI", "O F ROSSI"},
		{"Anna  Maria   Verdi", "VERDI ANNA MARIA"},
		{"Gianni D’Amico", "GIANNI DAMICO"},
	}
	for _, p := range same {
		if NameKey(p[0]) != NameKey(p[1]) {
			t.Errorf("%q (%q) != %q (%q)", p[0], NameKey(p[0]), p[1], NameKey(p[1]))
		}
	}
	if NameKey("Mario Rossi") == NameKey("Maria Rossi") {
		t.Error("Mario e Maria non devono coincidere")
	}
}

func TestMatchShortNumbers(t *testing.T) {
	shorts := []database.ShortNumber{
		{PBXID: 1, Name: "GIANNI DAMICO", Code: "0820"},
		{PBXID: 2, Name: "GIANNI DAMICO", Code: "7020"}, // secondo codice stesso contatto
		{PBXID: 3, Name: "DARIO DISATTIVO", Code: "0700"},
		{PBXID: 4, Name: "PAOLO OMONIMO", Code: "0701"},
		{PBXID: 5, Name: "BIBLIOTECA CENTRALE", Code: "7151"},
		{PBXID: 6, Name: "LUCA DOPPIO", Code: "0702"}, // un disattivato + un attivo
	}
	contacts := []database.ContactName{
		{UID: "gdamico", Name: "Gianni D'Amico"},
		{UID: "ddis", Name: "Dario Disattivo", Disabled: true},
		{UID: "p1", Name: "Paolo Omonimo"},
		{UID: "p2", Name: "Omonimo Paolo"},
		{UID: "lold", Name: "Luca Doppio", Disabled: true},
		{UID: "lnew", Name: "Luca Doppio"},
	}
	m := MatchShortNumbers(shorts, contacts)

	wantBy := map[string][]string{"gdamico": {"0820", "7020"}, "lnew": {"0702"}}
	if !reflect.DeepEqual(m.ByUID, wantBy) {
		t.Errorf("ByUID = %v", m.ByUID)
	}
	if len(m.Others) != 1 || m.Others[0].Code != "7151" {
		t.Errorf("Others = %+v (disattivato e ambiguo non devono esserci)", m.Others)
	}
	if len(m.Ambiguous) != 1 || m.Ambiguous[0] != (AmbiguousShort{Name: "PAOLO OMONIMO", Code: "0701", Count: 2}) {
		t.Errorf("Ambiguous = %+v", m.Ambiguous)
	}
}

func TestSyncShortNumbersSalvaSoloAttivi(t *testing.T) {
	db := newShortTestDB(t)
	syncShortNumbers(db, func() ([]ShortNumber, error) {
		return []ShortNumber{{PBXID: 1, Name: "A", Code: "7001", Enabled: true}, {PBXID: 2, Name: "B", Code: "7002"}}, nil
	})
	got, _ := db.ListShortNumbers()
	if len(got) != 1 || got[0].Code != "7001" {
		t.Fatalf("%+v", got)
	}
}

func TestSyncShortNumbersErroreNonTocca(t *testing.T) {
	db := newShortTestDB(t)
	if err := db.ReplaceShortNumbers([]database.ShortNumber{{PBXID: 9, Name: "VECCHIO", Code: "7009"}}); err != nil {
		t.Fatal(err)
	}
	syncShortNumbers(db, func() ([]ShortNumber, error) { return nil, errors.New("timeout") })
	if got, _ := db.ListShortNumbers(); len(got) != 1 || got[0].Code != "7009" {
		t.Fatalf("dati vecchi persi: %+v", got)
	}
	// lista vuota dal centralino (pagina cambiata?) non deve svuotare la tabella
	syncShortNumbers(db, func() ([]ShortNumber, error) { return nil, nil })
	if got, _ := db.ListShortNumbers(); len(got) != 1 {
		t.Fatalf("tabella svuotata da una lettura vuota: %+v", got)
	}
}

func newShortTestDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.InitDB(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
