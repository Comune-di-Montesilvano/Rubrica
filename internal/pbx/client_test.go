package pbx

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestParsePeers(t *testing.T) {
	html, err := os.ReadFile("testdata/peers.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	peers, err := ParsePeers(string(html))
	if err != nil {
		t.Fatalf("ParsePeers failed: %v", err)
	}
	if len(peers) != 2 {
		t.Fatalf("got %d peers, want 2", len(peers))
	}
	if peers[0].Extension != "100" || peers[0].CallerID != "MARIO ROSSI" {
		t.Errorf("peers[0] = %+v, unexpected", peers[0])
	}
	if peers[1].Extension != "200" || peers[1].Status != "1" {
		t.Errorf("peers[1] = %+v, unexpected", peers[1])
	}
}

func TestParsePeersMissingVar(t *testing.T) {
	_, err := ParsePeers("<html><body>nothing here</body></html>")
	if err == nil {
		t.Fatal("expected error when infopeers var is missing")
	}
}

func TestParseCallGroups(t *testing.T) {
	html, err := os.ReadFile("testdata/callgroups.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	groups := ParseCallGroups(string(html))
	if len(groups) != 2 {
		t.Fatalf("got %d call groups, want 2", len(groups))
	}

	g0 := groups[0]
	if g0.Name != "Ufficio Test" || g0.Extension != "495" {
		t.Errorf("groups[0] = %+v, unexpected", g0)
	}
	if len(g0.Members) != 2 || g0.Members[0] != "740" || g0.Members[1] != "741" {
		t.Errorf("groups[0].Members = %v, want [740 741]", g0.Members)
	}
	if !g0.Enabled {
		t.Error("groups[0].Enabled = false, want true")
	}

	g1 := groups[1]
	if g1.Enabled {
		t.Error("groups[1].Enabled = true, want false (off.gif)")
	}
	if len(g1.Members) != 1 || g1.Members[0] != "742" {
		t.Errorf("groups[1].Members = %v, want [742]", g1.Members)
	}
}

func TestParseShortNumbers(t *testing.T) {
	html, err := os.ReadFile("testdata/shortnumbers.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	got := ParseShortNumbers(string(html))
	want := []ShortNumber{
		{PBXID: 37, Name: "MARIO ROSSI", Code: "0820", Enabled: true},
		{PBXID: 38, Name: "BIBLIOTECA CENTRALE", Code: "7151", Enabled: true},
		{PBXID: 39, Name: "DITTA SPENTA", Code: "7999", Enabled: false},
		{PBXID: 40, Name: "NICOLÒ BIANCHI", Code: "0731", Enabled: true}, // Latin-1 → UTF-8
	}
	if len(got) != len(want) {
		t.Fatalf("got %d numeri brevi, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %+v, want %+v", i, got[i], want[i])
		}
		// il numero reale (colonna Peer) non deve finire da nessuna parte
		if s := fmt.Sprintf("%+v", got[i]); strings.Contains(s, "333000000") || strings.Contains(s, "085000000") {
			t.Errorf("[%d] contiene il numero reale: %s", i, s)
		}
	}
}

func TestParseShortNumbersUTF8Invariato(t *testing.T) {
	html := `<tr class="vivo_rowColor1"><td><input type="checkbox" id="snid[]" name="snid[]" value="1"></td>` +
		`<td onclick="editShortNumber('1')">NICOLÒ</td><td onclick="editShortNumber('1')">0700</td>` +
		`<td onclick="editShortNumber('1')">x</td><td onclick="editShortNumber('1')">PSTN</td>` +
		`<td onclick="editShortNumber('1')"><img src="/vivo_images/on.gif"></td></tr>`
	if got := ParseShortNumbers(html); len(got) != 1 || got[0].Name != "NICOLÒ" {
		t.Fatalf("%+v", got)
	}
}

func TestParseShortNumbersEntitaHTML(t *testing.T) {
	html := `<tr class="vivo_rowColor1"><td><input type="checkbox" id="snid[]" name="snid[]" value="1"></td>` +
		`<td onclick="editShortNumber('1')">F.LLI ROSSI &amp; C. D&#39;ANGELO</td><td onclick="editShortNumber('1')">7100</td>` +
		`<td onclick="editShortNumber('1')">x</td><td onclick="editShortNumber('1')">PSTN</td>` +
		`<td onclick="editShortNumber('1')"><img src="/vivo_images/on.gif"></td></tr>`
	if got := ParseShortNumbers(html); len(got) != 1 || got[0].Name != "F.LLI ROSSI & C. D'ANGELO" {
		t.Fatalf("%+v", got)
	}
}
