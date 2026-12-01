package remota

import (
	"strings"
	"testing"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func validEnv() map[string]string {
	return map[string]string{
		"REMOTA_RUBRICA_URL":    "http://rubrica:8080/",
		"REMOTA_PASSWORD":       "una-password-lunga",
		"REMOTA_SESSION_SECRET": strings.Repeat("s", 32),
	}
}

func TestLoadConfigValida(t *testing.T) {
	cfg, err := LoadConfig(envFrom(validEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8090" || cfg.TrustProxy || cfg.RubricaURL != "http://rubrica:8080" || cfg.Password != "una-password-lunga" {
		t.Fatalf("config %#v", cfg)
	}
}

func TestLoadConfigTrustProxy(t *testing.T) {
	e := validEnv()
	e["REMOTA_TRUST_PROXY"] = "true"
	e["REMOTA_PORT"] = "9000"
	cfg, err := LoadConfig(envFrom(e))
	if err != nil || !cfg.TrustProxy || cfg.Port != "9000" {
		t.Fatalf("cfg %#v err %v", cfg, err)
	}
}

func TestLoadConfigErrori(t *testing.T) {
	cases := []struct{ key, val, wantInErr string }{
		{"REMOTA_PASSWORD", strings.Repeat("p", 15), "REMOTA_PASSWORD"},
		{"REMOTA_PASSWORD", "", "REMOTA_PASSWORD"},
		{"REMOTA_SESSION_SECRET", strings.Repeat("s", 31), "REMOTA_SESSION_SECRET"},
		{"REMOTA_RUBRICA_URL", "", "REMOTA_RUBRICA_URL"},
	}
	for _, c := range cases {
		e := validEnv()
		e[c.key] = c.val
		_, err := LoadConfig(envFrom(e))
		if err == nil || !strings.Contains(err.Error(), c.wantInErr) {
			t.Errorf("%s=%q: errore %v, atteso che nomini %s", c.key, c.val, err, c.wantInErr)
		}
	}
}

func TestLoadConfigPasswordAccentata(t *testing.T) {
	e := validEnv()
	e["REMOTA_PASSWORD"] = strings.Repeat("è", 16) // 16 caratteri, 32 byte
	if _, err := LoadConfig(envFrom(e)); err != nil {
		t.Fatal(err)
	}
	e["REMOTA_PASSWORD"] = strings.Repeat("è", 15) // 30 byte ma 15 caratteri
	if _, err := LoadConfig(envFrom(e)); err == nil {
		t.Fatal("15 caratteri accettati")
	}
}

func TestLoadConfigCookieSecure(t *testing.T) {
	cfg, _ := LoadConfig(envFrom(validEnv()))
	if cfg.InsecureCookie {
		t.Fatal("cookie non Secure di default")
	}
	for val, want := range map[string]bool{"false": true, "FALSE": true, " false ": true, "true": false, "no": false, "": false} {
		e := validEnv()
		e["REMOTA_COOKIE_SECURE"] = val
		if cfg, _ := LoadConfig(envFrom(e)); cfg.InsecureCookie != want {
			t.Errorf("REMOTA_COOKIE_SECURE=%q: InsecureCookie=%v", val, cfg.InsecureCookie)
		}
	}
}

func TestLoadConfigBasePath(t *testing.T) {
	for val, want := range map[string]string{"": "", "/": "", "/ext": "/ext", "ext": "/ext", " /ext/ ": "/ext", "/a/b-c_1/": "/a/b-c_1"} {
		e := validEnv()
		e["REMOTA_BASE_PATH"] = val
		cfg, err := LoadConfig(envFrom(e))
		if err != nil || cfg.BasePath != want {
			t.Errorf("REMOTA_BASE_PATH=%q: %q err %v, atteso %q", val, cfg.BasePath, err, want)
		}
	}
	for _, bad := range []string{"/ext?x=1", "/e xt", "//evil.example", "/ext\"><script>", "/../x"} {
		e := validEnv()
		e["REMOTA_BASE_PATH"] = bad
		if _, err := LoadConfig(envFrom(e)); err == nil || !strings.Contains(err.Error(), "REMOTA_BASE_PATH") {
			t.Errorf("REMOTA_BASE_PATH=%q accettato", bad)
		}
	}
}
