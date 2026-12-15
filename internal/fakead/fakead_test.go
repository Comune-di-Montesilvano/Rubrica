package fakead

import (
	"fmt"
	"net"
	"sort"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// Fixture reale degli e2e: il test garantisce che il finto AD la serva come
// se l'aspetta il sync di internal/ldap.
const fixture = "../../e2e/fakead/directory.json"

func start(t *testing.T) string {
	t.Helper()
	d, err := Load(fixture)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	go func() { _ = s.Run(addr) }()
	t.Cleanup(func() { _ = s.Stop() })
	for i := 0; i < 100 && !s.Ready(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	return "ldap://" + addr
}

func dial(t *testing.T, url string) *ldap.Conn {
	t.Helper()
	c, err := ldap.DialURL(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func names(t *testing.T, c *ldap.Conn, filter string) []string {
	t.Helper()
	sr, err := c.Search(ldap.NewSearchRequest("dc=comune,dc=test", ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		0, 0, false, filter, []string{"cn"}, nil))
	if err != nil {
		t.Fatalf("%s: %v", filter, err)
	}
	var out []string
	for _, e := range sr.Entries {
		out = append(out, e.GetAttributeValue("cn"))
	}
	sort.Strings(out)
	return out
}

func TestBind(t *testing.T) {
	url := start(t)
	for _, tc := range []struct {
		name, pass string
		ok         bool
	}{
		{"CN=svc-rubrica,OU=Servizi,DC=comune,DC=test", "e2e-servizio-non-segreta", true},
		{"cn=svc-rubrica,ou=servizi,dc=comune,dc=test", "e2e-servizio-non-segreta", true},
		{"mario.rossi@comune.test", "e2e-mario-non-segreta", true},
		{`COMUNE\mario.rossi`, "e2e-mario-non-segreta", true},
		{"CN=Mario Rossi,OU=Tecnico,OU=Utenti,DC=comune,DC=test", "e2e-mario-non-segreta", true},
		{"mario.rossi@comune.test", "sbagliata", false},
		{"mario.rossi@comune.test", "e2e-giulia-non-segreta", false},
		{"nessuno@comune.test", "x", false},
	} {
		err := dial(t, url).Bind(tc.name, tc.pass)
		if (err == nil) != tc.ok {
			t.Errorf("bind %q: err=%v, atteso ok=%v", tc.name, err, tc.ok)
		}
		if err != nil && !ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials) {
			t.Errorf("bind %q: codice %v, atteso invalidCredentials", tc.name, err)
		}
	}
}

func TestSearchRichiedeBind(t *testing.T) {
	c := dial(t, start(t))
	_, err := c.Search(ldap.NewSearchRequest("dc=comune,dc=test", ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		0, 0, false, "(objectClass=*)", nil, nil))
	if !ldap.IsErrorWithCode(err, ldap.LDAPResultOperationsError) {
		t.Fatalf("search senza bind: %v, atteso operationsError come AD", err)
	}
}

func TestSearch(t *testing.T) {
	c := dial(t, start(t))
	if err := c.Bind("CN=svc-rubrica,OU=Servizi,DC=comune,DC=test", "e2e-servizio-non-segreta"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ filter, want string }{
		// Filtro di default del sync.
		{"(|(objectClass=inetOrgPerson)(&(objectCategory=person)(objectClass=user)))",
			"[Anna D'Alessandro Giulia Bianchi Luca Verdi Mario Rossi]"},
		// Membri annidati (regola adgroup): Anna e' in GG_Tecnici tramite GG_ProtezioneCivile.
		{"(memberOf:1.2.840.113556.1.4.1941:=CN=GG_Tecnici,OU=Gruppi,DC=comune,DC=test)",
			"[Anna D'Alessandro GG_ProtezioneCivile Mario Rossi]"},
		// memberOf semplice: solo diretti.
		{"(memberOf=CN=GG_Tecnici,OU=Gruppi,DC=comune,DC=test)", "[GG_ProtezioneCivile Mario Rossi]"},
		{"(&(objectClass=group)(cn=GG_*))", "[GG_ProtezioneCivile GG_Ragioneria GG_Tecnici]"},
		// Altre regole extensible: nessun risultato.
		{"(memberOf:1.2.3:=CN=GG_Tecnici,OU=Gruppi,DC=comune,DC=test)", "[]"},
	} {
		if got := fmt.Sprint(names(t, c, tc.filter)); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.filter, got, tc.want)
		}
	}
}

func TestNoSuchObject(t *testing.T) {
	c := dial(t, start(t))
	if err := c.Bind("CN=svc-rubrica,OU=Servizi,DC=comune,DC=test", "e2e-servizio-non-segreta"); err != nil {
		t.Fatal(err)
	}
	_, err := c.Search(ldap.NewSearchRequest("dc=altro,dc=test", ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		0, 0, false, "(objectClass=*)", nil, nil))
	if !ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		t.Fatalf("base inesistente: %v", err)
	}
}
