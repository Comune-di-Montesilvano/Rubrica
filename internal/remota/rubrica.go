package remota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Persona: contatto restituito da /api/cerca.
type Persona struct {
	Nome    string `json:"nome"`
	Reparto string `json:"reparto"`
	Interno string `json:"interno"`
	Mail    string `json:"mail"`
	Breve   string `json:"breve"` // numero breve del centralino (mai il numero reale)
}

// Altro: numero breve del centralino non associato a un dipendente.
type Altro struct {
	Nome  string `json:"nome"`
	Breve string `json:"breve"`
}

// Ufficio: gruppo di chiamata restituito da /api/cerca con gruppi=1.
type Ufficio struct {
	Nome   string `json:"nome"`
	Numero string `json:"numero"`
}

// Risultati: risposta di /api/cerca?gruppi=1.
type Risultati struct {
	Uffici  []Ufficio `json:"gruppi"`
	Persone []Persona `json:"contatti"`
	Altri   []Altro   `json:"altri"`
}

// Cercatore: sorgente dei risultati (il Client verso Rubrica, o un finto nei test).
type Cercatore interface {
	Cerca(ctx context.Context, q string) (Risultati, error)
}

// Client interroga /api/cerca di Rubrica in LAN.
type Client struct {
	base string
	http *http.Client
}

// NewClient: baseURL senza "/" finale (es. http://rubrica:8080).
func NewClient(baseURL string) *Client {
	return &Client{base: baseURL, http: &http.Client{Timeout: 5 * time.Second}}
}

func (c *Client) Cerca(ctx context.Context, q string) (Risultati, error) {
	var out Risultati
	v := url.Values{"q": {q}, "limite": {"25"}, "gruppi": {"1"}, "brevi": {"1"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/cerca?"+v.Encode(), nil)
	if err != nil {
		return out, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// *url.Error riporta l'URL con la query: la si toglie, la ricerca
		// non deve finire nei log.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = fmt.Errorf("rubrica: %s %s: %w", ue.Op, c.base, ue.Err)
		}
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return out, fmt.Errorf("rubrica: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return out, fmt.Errorf("rubrica: risposta non valida: %w", err)
	}
	return out, nil
}
