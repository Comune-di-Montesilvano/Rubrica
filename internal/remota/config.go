// Package remota è la rubrica remota accessibile: pagina di ricerca protetta
// da password, esposta su internet in un container separato, che interroga
// /api/cerca di Rubrica in LAN. Non importa nulla che tiri dentro go-sqlite3:
// si compila con CGO_ENABLED=0. Vedi
// docs/superpowers/specs/2026-11-30-rubrica-remota-design.md.
package remota

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	minPasswordLen = 16
	minSecretLen   = 32
)

// Config: configurazione da variabili d'ambiente REMOTA_*.
type Config struct {
	Port          string
	RubricaURL    string // senza "/" finale
	Password      string
	SessionSecret string
	TrustProxy    bool // usa X-Forwarded-For per l'IP del client (solo dietro reverse proxy)
	// InsecureCookie: cookie di sessione senza Secure, per provare in LAN su
	// HTTP (REMOTA_COOKIE_SECURE=false). Mai su internet.
	InsecureCookie bool
	// BasePath: prefisso con cui il reverse proxy pubblica la remota (es.
	// "/ext"), "" se alla radice. Il proxy lo toglie prima di inoltrare: le
	// rotte restano senza prefisso, gli URL nelle pagine e nei redirect lo hanno.
	BasePath string
}

// basePathRe: solo segmenti di lettere, cifre, "-" e "_" (finisce in HTML e
// header Location: niente query, spazi, "//" o "..").
var basePathRe = regexp.MustCompile(`^(/[A-Za-z0-9_-]+)*$`)

// LoadConfig legge e valida la configurazione; un errore significa che il
// processo non deve partire.
func LoadConfig(getenv func(string) string) (Config, error) {
	cfg := Config{
		Port:          strings.TrimSpace(getenv("REMOTA_PORT")),
		RubricaURL:    strings.TrimRight(strings.TrimSpace(getenv("REMOTA_RUBRICA_URL")), "/"),
		Password:      getenv("REMOTA_PASSWORD"),
		SessionSecret: getenv("REMOTA_SESSION_SECRET"),
		TrustProxy:    strings.EqualFold(strings.TrimSpace(getenv("REMOTA_TRUST_PROXY")), "true"),
		// solo un "false" esplicito toglie Secure: qualunque altro valore lo tiene
		InsecureCookie: strings.EqualFold(strings.TrimSpace(getenv("REMOTA_COOKIE_SECURE")), "false"),
	}
	cfg.BasePath = strings.TrimRight(strings.TrimSpace(getenv("REMOTA_BASE_PATH")), "/")
	if cfg.BasePath != "" && !strings.HasPrefix(cfg.BasePath, "/") {
		cfg.BasePath = "/" + cfg.BasePath
	}
	if cfg.Port == "" {
		cfg.Port = "8090"
	}
	var errs []error
	if !basePathRe.MatchString(cfg.BasePath) {
		errs = append(errs, errors.New(`REMOTA_BASE_PATH non valido: solo "/segmento" con lettere, cifre, "-" e "_" (es. /ext)`))
	}
	if cfg.RubricaURL == "" {
		errs = append(errs, errors.New("REMOTA_RUBRICA_URL obbligatoria"))
	}
	if utf8.RuneCountInString(cfg.Password) < minPasswordLen {
		errs = append(errs, fmt.Errorf("REMOTA_PASSWORD deve avere almeno %d caratteri", minPasswordLen))
	}
	if utf8.RuneCountInString(cfg.SessionSecret) < minSecretLen {
		errs = append(errs, fmt.Errorf("REMOTA_SESSION_SECRET deve avere almeno %d caratteri", minSecretLen))
	}
	return cfg, errors.Join(errs...)
}
