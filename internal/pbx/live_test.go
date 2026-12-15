package pbx

import (
	"os"
	"testing"
)

// TestLiveViVo interroga il centralino reale: login, peer, gruppi di
// chiamata, numeri brevi. Si salta se PBX_LIVE_URL non è impostata (CI,
// sviluppo senza rete del Comune). Stampa solo i conteggi: mai nomi o numeri.
//
//	PBX_LIVE_URL=https://10.0.90.253 PBX_LIVE_USER=... PBX_LIVE_PASS=... \
//	  go test ./internal/pbx/ -run TestLiveViVo -v
func TestLiveViVo(t *testing.T) {
	url := os.Getenv("PBX_LIVE_URL")
	if url == "" {
		t.Skip("PBX_LIVE_URL non impostata: test sul centralino reale saltato")
	}
	c := NewClient(url, "")
	if err := c.Login(os.Getenv("PBX_LIVE_USER"), os.Getenv("PBX_LIVE_PASS")); err != nil {
		t.Fatalf("login: %v", err)
	}

	peers, err := c.FetchPeers()
	if err != nil {
		t.Fatalf("peer: %v", err)
	}
	groups, err := c.FetchCallGroups()
	if err != nil {
		t.Fatalf("gruppi di chiamata: %v", err)
	}
	shorts, err := c.FetchShortNumbers()
	if err != nil {
		t.Fatalf("numeri brevi: %v", err)
	}

	attivi, senzaNome := 0, 0
	for _, s := range shorts {
		if s.Enabled {
			attivi++
		}
		if s.Name == "" {
			senzaNome++
		}
	}
	t.Logf("peer: %d, gruppi di chiamata: %d, numeri brevi: %d (attivi %d, senza nome %d)",
		len(peers), len(groups), len(shorts), attivi, senzaNome)

	if len(peers) == 0 || len(groups) == 0 || len(shorts) == 0 {
		t.Fatal("una delle tabelle è vuota: landing/markup del ViVo cambiato?")
	}
}
