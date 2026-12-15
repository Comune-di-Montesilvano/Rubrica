# CI/CD e sicurezza della supply chain

Rubrica segue la baseline di ComunicaPA
([`docs/ci-cd-security-baseline.md`](https://github.com/Comune-di-Montesilvano/ComunicaPA/blob/main/docs/ci-cd-security-baseline.md):
principi, checklist, motivazioni). Qui solo cosa c'è in questo repo e cosa manca.
Aggiornare questo file quando cambia un workflow, il ruleset o un'impostazione di sicurezza.

## Pipeline

```
PR ──► test (build, vet, staticcheck, test -race), dependency-review, govulncheck (differenziale),
        │   trivy-fs (secret + misconfig), CodeQL
        ▼
merge queue ──► stessi check + trivy-image (rubrica, rubrica-remota) differenziale su latest
        ▼
main ──► security.yml (giornaliero 05:00, assoluto) · CodeQL · Scorecard · security-alerts (06:00)
        ▼
release.yml (tag v* · controllo giornaliero 04:30 · dispatch)
   setup:      schedule/dry_run → scripts/rebuild-check.sh su rubrica:latest e rubrica-remota:latest
               (a commit su main · b patch Alpine/OS · c Trivy HIGH/CRITICAL con fix) → nessuna causa = skip
   build-push: build → push SOLO per digest → Trivy (tag: bloccante; rebuild: non regressione)
               → SBOM → attestazioni provenance + SBOM → firma cosign keyless
   smoke:      i due compose di produzione con i digest della run → scripts/smoke-stack.sh
   publish:    solo se smoke verde → vX.Y.Z / latest / latest-YYYYMMDD
   github-release: release con note generate e digest firmati (solo tag)
        ▼
deploy (Portainer) ──► verify-images (VERIFY_IMAGES=true) → rubrica parte solo se firmata
        ▼
runtime ──► non-root · cap_drop ALL · no-new-privileges · read_only + tmpfs /tmp, volume /data
```

**Patch di sicurezza automatiche**: Dependabot (giornaliero, cooldown 7 giorni, security
updates subito) apre le PR → `dependabot-automerge.yml` attiva l'auto-merge (non le major) →
merge queue con tutti i check → il merge su main è causa a del rebuild delle 04:30 → nuova
`latest` firmata e provata. Le patch di Alpine e le CVE della libreria standard Go (che si
correggono solo ricompilando) sono cause b/c dello stesso rebuild, anche senza commit.

## Workflow

| Workflow | Trigger | Ruolo |
|---|---|---|
| `test.yml` | PR, coda, dispatch | check `test`: Go dalla riga `FROM golang` del Dockerfile (unica fonte, la aggiorna Dependabot), build, vet, staticcheck, test `-race` con copertura (summary; artifact in coda), test dei gate (`scripts/ci/test/gates.sh`) |
| `security.yml` | PR, coda, push main, 05:00 | `dependency-review` (solo PR, HIGH+), `govulncheck` (vulnerabilità raggiungibili, differenziali su PR/coda con `scripts/ci/vuln-gate.sh` preso dalla base), `trivy-fs` (secret + misconfig sempre, vuln solo su main/giornaliero), `trivy-image (<app>)` (build senza push, solo coda/main/giornaliero; in coda differenziale rispetto a `latest`) |
| `release.yml` | tag `v*`, 04:30, dispatch (`rebuild_latest`, `dry_run`) | vedi pipeline. Si collauda solo con dispatch su `main` dopo il merge: `gh workflow run release.yml --ref main -f dry_run=true`, poi `-f rebuild_latest=true` |
| `dependabot-automerge.yml` | PR Dependabot | auto-merge minor/patch/digest con token della GitHub App; major manuali |
| `security-alerts.yml` | 06:00, push main | issue con gli alert code scanning high/critical aperti su main; non è un required check |
| `scorecard.yml` | push main, settimanale | OpenSSF Scorecard |
| `trivy-version-check.yml` | lunedì | PR di aggiornamento di Trivy (fissato a `v0.77.0`), dopo 3 giorni, mai auto-merge |
| `ghcr-cleanup.yml` | domenica | rimuove digest orfani e firme di immagini cancellate; tiene 30 `latest-YYYYMMDD` |

## Tool fissati

- Trivy: `version:` nei workflow (`trivy-version-check.yml` propone gli aggiornamenti).
- govulncheck e staticcheck: direttiva `tool` di [`tools/go.mod`](../tools/go.mod), modulo
  separato per non sporcare `go.mod` dell'app; Dependabot li aggiorna (`/tools`).
  In locale: `go tool -modfile=tools/go.mod govulncheck ./...` (stesso per `staticcheck`).
- Immagini base per digest (`FROM image:tag@sha256:…`), Action per SHA.

## Fuzzing

Fuzz test Go nativi sulle funzioni che trattano input non fidato: `FuzzParseFilter` e
`FuzzEscapeDNValue` (`internal/ldapserver`, richieste dei telefoni), `FuzzS`
(`internal/logsafe`). In CI girano come test normali sui seed e sul corpus di
`testdata/fuzz/`; per cercare casi nuovi:
`go test ./internal/ldapserver/ -run XXX -fuzz '^FuzzParseFilter$' -fuzztime 60s`.
Un caso trovato va lasciato in `testdata/fuzz/` come regressione.

## Eccezioni

- `.trivyignore.yaml`: per ID e limitate per percorso, con `statement`. Oggi vuoto.

## Impostazioni del repo (applicate il 2026-12-15)

`GITHUB_TOKEN` in sola lettura e senza approvazione PR; secret scanning + push protection;
Dependabot alerts + security updates; private vulnerability reporting; CodeQL default setup
`extended`; `sha_pinning_required`; solo squash, branch cancellati dopo il merge, auto-merge.
GitHub App `comune-montesilvano-bot` installata (Contents, Pull requests, Workflows RW);
secret `BOT_CLIENT_ID`/`BOT_PRIVATE_KEY` sia Actions sia Dependabot (chiave del 2026-10-21).

## Da completare

1. **Ruleset `main`** al posto della branch protection classica (dopo il merge di questa
   pipeline, quando i check esistono): PR obbligatoria, solo squash, thread risolti, merge
   queue (squash, ALLGREEN), required check `test`, `dependency-review`, `govulncheck`,
   `trivy-fs`, `trivy-image (rubrica)`, `trivy-image (rubrica-remota)`, regola code scanning
   CodeQL, nessun bypass. **Ruleset `release-tags`** su `refs/tags/v*` (bypass solo admin).
2. **Action consentite**: da `all` all'elenco esplicito delle action di terze parti usate.
3. `build-push` di `release.yml` con `egress-policy: block` dopo il primo run (elenco host
   dal log del post-step harden-runner).
4. **E2E** (fake AD in Go + Playwright) nel job `e2e` di `release.yml`.
5. **Autofix** delle vulnerabilità con versione corretta quando Dependabot non apre la PR
   (govulncheck → `go get` del modulo alla versione corretta più bassa pubblicata da ≥48h).
6. `VERIFY_IMAGES=true` nello stack Portainer di produzione.
