// Rubrica remota: pagina di ricerca accessibile, protetta da password, per il
// centralinista che lavora da remoto. Vedi
// docs/superpowers/specs/2026-11-30-rubrica-remota-design.md.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Comune-di-Montesilvano/Rubrica/internal/remota"
)

// AppVersion è impostata in build con -ldflags "-X main.AppVersion=...".
var AppVersion = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "verifica /health e esce (per il HEALTHCHECK dell'immagine)")
	flag.Parse()
	if *healthcheck {
		os.Exit(runHealthcheck())
	}

	cfg, err := remota.LoadConfig(os.Getenv)
	if err != nil {
		log.Fatalf("[remota] configurazione non valida:\n%v", err)
	}
	lim := remota.NewLimiter(time.Now)
	srv := remota.NewServer(cfg, remota.NewClient(cfg.RubricaURL), lim)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv.StartCleanup(ctx)

	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// WriteTimeout deve superare il ritardo massimo di un login fallito (6 s).
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		httpSrv.Shutdown(shutdownCtx)
	}()

	log.Printf("[remota] versione %s in ascolto su :%s, rubrica %s", AppVersion, cfg.Port, cfg.RubricaURL)
	if cfg.InsecureCookie {
		log.Printf("[remota] ATTENZIONE: REMOTA_COOKIE_SECURE=false, cookie di sessione anche su HTTP: solo per prove in LAN, mai su internet")
	}
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("[remota] server: %v", err)
	}
}

func runHealthcheck() int {
	port := os.Getenv("REMOTA_PORT")
	if port == "" {
		port = "8090"
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
