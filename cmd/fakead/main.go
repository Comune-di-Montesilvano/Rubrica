// Comando fakead: finto Active Directory per gli e2e (vedi internal/fakead e
// e2e/README.md). Mai in produzione.
//
//	fakead -addr :3389 -dir e2e/fakead/directory.json
//	fakead -healthcheck -addr 127.0.0.1:3389   (healthcheck del container)
package main

import (
	"flag"
	"log"
	"net"
	"os"
	"time"

	"github.com/Comune-di-Montesilvano/Rubrica/internal/fakead"
)

func main() {
	addr := flag.String("addr", ":3389", "indirizzo di ascolto")
	dir := flag.String("dir", "/etc/fakead/directory.json", "file JSON della directory")
	health := flag.Bool("healthcheck", false, "verifica che la porta risponda ed esce")
	flag.Parse()

	if *health {
		c, err := net.DialTimeout("tcp", *addr, 2*time.Second)
		if err != nil {
			os.Exit(1)
		}
		c.Close()
		return
	}

	d, err := fakead.Load(*dir)
	if err != nil {
		log.Fatal(err)
	}
	s, err := fakead.New(d)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("[FAKEAD] %d utenti, %d gruppi, base %s, in ascolto su %s", len(d.Users), len(d.Groups), d.BaseDN, *addr)
	log.Fatal(s.Run(*addr))
}
