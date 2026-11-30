package database

import (
	"reflect"
	"testing"
)

func TestReplaceShortNumbers(t *testing.T) {
	db := newTestDB(t)
	if err := db.ReplaceShortNumbers([]ShortNumber{{PBXID: 1, Name: "ZETA", Code: "7001"}, {PBXID: 2, Name: "ALFA", Code: "7002"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceShortNumbers([]ShortNumber{{PBXID: 3, Name: "BETA", Code: "0820"}, {PBXID: 2, Name: "ALFA", Code: "7003"}}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListShortNumbers()
	if err != nil {
		t.Fatal(err)
	}
	want := []ShortNumber{{PBXID: 2, Name: "ALFA", Code: "7003"}, {PBXID: 3, Name: "BETA", Code: "0820"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if err := db.ReplaceShortNumbers(nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.ListShortNumbers(); len(got) != 0 {
		t.Fatalf("dopo replace vuoto: %+v", got)
	}
}

func TestListContactNames(t *testing.T) {
	db := newTestDB(t)
	for _, c := range []Contact{
		{UID: "a", DisplayName: "Anna Attiva", Email: "a@x.it"},
		{UID: "d", DisplayName: "Dario Disattivo", Email: "d@x.it", Disabled: true},
		{UID: "c", DisplayName: "Carlo Cancellato", Email: "c@x.it"},
	} {
		c := c
		if err := db.UpsertContact(&c); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SoftDeleteContact("c"); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListContactNames()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]ContactName{
		"a": {UID: "a", Name: "Anna Attiva"},
		"d": {UID: "d", Name: "Dario Disattivo", Disabled: true},
		// cancellato (uscito da AD): trattato come disattivato, così il suo
		// numero breve non ricompare tra gli "Altri numeri"
		"c": {UID: "c", Name: "Carlo Cancellato", Disabled: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for _, g := range got {
		if want[g.UID] != g {
			t.Errorf("%+v", g)
		}
	}

}
