# Contribuire a Rubrica

Segnalazioni e proposte sono benvenute, anche in inglese (*reports in English are welcome*).

## Segnalare un bug o proporre una modifica

- **Bug e richieste**: apri una [issue](https://github.com/Comune-di-Montesilvano/Rubrica/issues) con versione (footer della pagina o tag dell'immagine), passi per riprodurre, comportamento atteso e ottenuto. Rispondiamo di norma entro pochi giorni lavorativi.
- **Vulnerabilità**: mai in una issue pubblica, vedi [SECURITY.md](SECURITY.md).

## Pull request

1. Branch da `main`, una modifica per PR, messaggi di commit in stile [Conventional Commits](https://www.conventionalcommits.org/) (`fix:`, `feat:`, `ci:`, `docs:` …).
2. Compila il template della PR: cosa cambia, come è stato testato.
3. La PR entra solo dalla merge queue con tutti i controlli verdi: test unitari (`go test -race`), `go vet`, staticcheck, CodeQL, govulncheck, Trivy, dependency review, e2e Playwright. Dettagli in [docs/ci-cd.md](docs/ci-cd.md).

## Test

**Ogni nuova funzionalità e ogni bugfix arriva con test automatici** (per un bugfix, un test di regressione che fallisce senza la correzione). Se un test non è possibile, spiega perché nella PR.

```bash
go vet ./...
go test ./...
go tool -modfile=tools/go.mod staticcheck ./...
go tool -modfile=tools/go.mod govulncheck ./...
bash e2e/run.sh        # e2e: stack Docker + finto Active Directory, vedi e2e/README.md
```

La build richiede CGO (`go-sqlite3`): su Windows senza compilatore C usa il container indicato in [CLAUDE.md](CLAUDE.md#commands).

Modifiche all'interfaccia o ai testi possono rompere i selettori degli e2e (`e2e/tests/`): aggiornali nella stessa PR.

## Requisiti del codice

- Go nella versione del `FROM golang` del `Dockerfile`, formattato con `gofmt`, nessun avviso di `go vet`/staticcheck.
- Valori forniti dall'utente nei log sempre tramite `logsafe` (CodeQL blocca la PR altrimenti).
- Niente segreti nel repository: la configurazione passa da variabili d'ambiente (`.env.example`).

## Licenza

Contribuendo accetti che il tuo codice sia distribuito con la licenza del progetto, [EUPL-1.2](LICENSE).
