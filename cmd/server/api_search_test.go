package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/Comune-di-Montesilvano/Rubrica/internal/database"
	"github.com/Comune-di-Montesilvano/Rubrica/internal/phonebook"
)

func apiSearch(t *testing.T, q string) []apiContact {
	t.Helper()
	rec := httptest.NewRecorder()
	handleAPISearch(rec, httptest.NewRequest("GET", "/api/cerca?q="+q, nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type %q", ct)
	}
	var out []apiContact
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("json: %v\n%s", err, rec.Body)
	}
	return out
}

func setupAPI(t *testing.T) {
	t.Helper()
	setupHandlerEnv(t)
	pbService = phonebook.NewService(db)
}

func addContact(t *testing.T, c database.Contact) {
	t.Helper()
	if err := db.UpsertContact(&c); err != nil {
		t.Fatal(err)
	}
}

func TestAPISearchShortQuery(t *testing.T) {
	setupAPI(t)
	addContact(t, database.Contact{UID: "arossi", DisplayName: "Anna Rossi", Email: "arossi@example.it"})
	if got := apiSearch(t, "a"); got == nil || len(got) != 0 {
		t.Fatalf("atteso [], ottenuto %#v", got)
	}
}

func TestAPISearchFields(t *testing.T) {
	setupAPI(t)
	addContact(t, database.Contact{UID: "mrossi", DisplayName: "Mario Rossi", Email: "mrossi@example.it", LDAPExt: "123;124", Department: "Tributi"})
	addContact(t, database.Contact{UID: "lbianchi", DisplayName: "Luca Bianchi", PrimaryNumber: "0850000000", Department: "Anagrafe"})
	got := apiSearch(t, "rossi")
	if len(got) != 1 || got[0] != (apiContact{UID: "mrossi", Nome: "Mario Rossi", Reparto: "Tributi", Interno: "123, 124", Mail: "mrossi@example.it"}) {
		t.Fatalf("rossi: %#v", got)
	}
	got = apiSearch(t, "bianchi")
	if len(got) != 1 || got[0].Interno != "0850000000" {
		t.Fatalf("bianchi: %#v", got)
	}
}

func TestAPISearchLimit(t *testing.T) {
	setupAPI(t)
	for i := 0; i < 10; i++ {
		addContact(t, database.Contact{UID: fmt.Sprintf("prova%d", i), DisplayName: fmt.Sprintf("Prova %d", i), Email: fmt.Sprintf("prova%d@example.it", i)})
	}
	if got := apiSearch(t, "prova"); len(got) != 8 {
		t.Fatalf("attese 8 voci, ottenute %d", len(got))
	}
}

func TestAPISearchDisabled(t *testing.T) {
	setupAPI(t)
	addContact(t, database.Contact{UID: "vverdi", DisplayName: "Vera Verdi", Email: "vverdi@example.it", Disabled: true})
	addContact(t, database.Contact{UID: "uverdi", DisplayName: "Ugo Verdi", Email: "uverdi@example.it"})
	if got := apiSearch(t, "verdi"); len(got) != 1 || got[0].UID != "uverdi" {
		t.Fatalf("disattivato in elenco: %#v", got)
	}
}

func apiSearchRaw(t *testing.T, query string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	handleAPISearch(rec, httptest.NewRequest("GET", "/api/cerca?"+query, nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return rec.Body.Bytes()
}

func TestAPISearchLimitParam(t *testing.T) {
	setupAPI(t)
	for i := 0; i < 30; i++ {
		addContact(t, database.Contact{UID: fmt.Sprintf("r%d", i), DisplayName: fmt.Sprintf("Rossi %d", i), Email: fmt.Sprintf("r%d@example.it", i)})
	}
	cases := map[string]int{"": 8, "&limite=20": 20, "&limite=99": 25, "&limite=abc": 8, "&limite=0": 8, "&limite=-3": 8}
	for extra, want := range cases {
		var out []apiContact
		if err := json.Unmarshal(apiSearchRaw(t, "q=rossi"+extra), &out); err != nil {
			t.Fatal(err)
		}
		if len(out) != want {
			t.Errorf("%q: attese %d voci, ottenute %d", extra, want, len(out))
		}
	}
}

type apiSearchGroupsResp struct {
	Gruppi   []apiGroup   `json:"gruppi"`
	Contatti []apiContact `json:"contatti"`
}

func addGroup(t *testing.T, number, name string, members ...string) {
	t.Helper()
	g := &database.GroupNumber{Number: number, Name: name}
	if err := db.CreateGroup(g); err != nil {
		t.Fatal(err)
	}
	for _, uid := range members {
		id, _, err := db.ContactIDAndArea(uid)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.AddGroupMember(g.ID, id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAPISearchGroups(t *testing.T) {
	setupAPI(t)
	addContact(t, database.Contact{UID: "mrossi", DisplayName: "Mario Rossi", Email: "mrossi@example.it", Department: "Tributi"})
	addContact(t, database.Contact{UID: "old", DisplayName: "Vecchio Utente", Email: "old@example.it", Disabled: true})
	addGroup(t, "600", "Ufficio Tributi", "mrossi")
	addGroup(t, "601", "Tributi Vecchio", "old")

	var out apiSearchGroupsResp
	if err := json.Unmarshal(apiSearchRaw(t, "q=tributi&gruppi=1"), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Gruppi) != 1 || out.Gruppi[0] != (apiGroup{Nome: "Ufficio Tributi", Numero: "600"}) {
		t.Fatalf("gruppi: %#v", out.Gruppi)
	}
	if len(out.Contatti) != 1 || out.Contatti[0].UID != "mrossi" {
		t.Fatalf("contatti: %#v", out.Contatti)
	}

	out = apiSearchGroupsResp{}
	if err := json.Unmarshal(apiSearchRaw(t, "q=600&gruppi=1"), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Gruppi) != 1 || out.Gruppi[0].Numero != "600" {
		t.Fatalf("per numero: %#v", out.Gruppi)
	}
}

func TestAPISearchGroupsShortQuery(t *testing.T) {
	setupAPI(t)
	if got := string(apiSearchRaw(t, "q=a&gruppi=1")); got != "{\"gruppi\":[],\"contatti\":[]}\n" {
		t.Fatalf("risposta %q", got)
	}
}
