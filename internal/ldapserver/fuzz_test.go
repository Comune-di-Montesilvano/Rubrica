package ldapserver

import "testing"

// Filtri di ricerca dai telefoni VoIP: input non fidato dalla rete. Nessun panic, ne' in
// parsing ne' nella valutazione su una voce reale; i DN con escape tornano confrontabili.
func FuzzParseFilter(f *testing.F) {
	for _, s := range []string{
		"(telephoneNumber=759)", "(cn=*addiego*)", "(|(cn=a*)(sn=b*))", "(&(objectClass=person)(!(cn=x)))",
		"(sn=*d\\27add*)", "(cn=nicolò d'addiego)", "(cn=", "((", "", "(cn=*\\", "(telephoneNumber>=1)",
	} {
		f.Add(s)
	}
	e := filterTestEntry()
	f.Fuzz(func(t *testing.T, s string) {
		flt, err := ParseFilter(s)
		if err != nil {
			return
		}
		flt(e)
	})
}

func FuzzEscapeDNValue(f *testing.F) {
	for _, s := range []string{"D'ADDIEGO", "a,b", "nul\x00", "+=\"<>;\\", " lead", "trail ", "#x", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		dn := "cn=" + escapeDNValue(v) + ",dc=rubrica,dc=local"
		if !dnEqual(dn, dn) {
			t.Fatalf("DN con valore %q non confrontabile: %q", v, dn)
		}
	})
}
