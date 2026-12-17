# CI/CD e sicurezza della supply chain

Rubrica segue la baseline di ComunicaPA
([`docs/ci-cd-security-baseline.md`](https://github.com/Comune-di-Montesilvano/ComunicaPA/blob/main/docs/ci-cd-security-baseline.md):
principi, checklist, motivazioni). Qui solo cosa c'è in questo repo e cosa manca.
Aggiornare questo file quando cambia un workflow, il ruleset o un'impostazione di sicurezza.

## Pipeline

```
PR ──► test (build, vet, staticcheck, test -race), e2e (Playwright + finto AD), dependency-review,
        │   govulncheck (differenziale),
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
   e2e:        stessi digest + finto AD → e2e/run.sh (Playwright), in parallelo a smoke
   publish:    solo se smoke ed e2e verdi → vX.Y.Z / latest / latest-YYYYMMDD
   github-release: release con note generate e digest firmati (solo tag)
        ▼
deploy (Portainer) ──► verify-images (VERIFY_IMAGES=true) → rubrica parte solo se firmata
        ▼
runtime ──► non-root · cap_drop ALL · no-new-privileges · read_only + tmpfs /tmp, volume /data
```

**Immagini base fissate per digest**: il rebuild (`pull: true`) non le aggiorna, e
Dependabot propone un digest nuovo solo dopo 30 giorni. `security-autofix.yml` lo aggiorna
subito quando serve alla sicurezza (Go della libreria standard, CVE OS della base).

**Patch di sicurezza automatiche**: Dependabot (giornaliero, attesa 30 giorni, 60 per le
major; security updates subito) apre le PR → `dependabot-automerge.yml` attiva l'auto-merge (non le major) →
merge queue con tutti i check → il merge su main è causa a del rebuild delle 04:30 → nuova
`latest` firmata e provata. Le patch di Alpine e le CVE della libreria standard Go (che si
correggono solo ricompilando) sono cause b/c dello stesso rebuild, anche senza commit.

## Workflow

| Workflow | Trigger | Ruolo |
|---|---|---|
| `test.yml` | PR, coda, dispatch | check `test`: Go dalla riga `FROM golang` del Dockerfile (unica fonte, la aggiorna Dependabot), build, vet, staticcheck, test `-race` con copertura (summary; artifact in coda), test dei gate (`scripts/ci/test/gates.sh`), versione Playwright allineata. Check `e2e`: immagini del commit + `e2e/run.sh` ([e2e/README.md](../e2e/README.md)) |
| `security.yml` | PR, coda, push main, 05:00 | `dependency-review` (solo PR, HIGH+), `govulncheck` (vulnerabilità raggiungibili, differenziali su PR/coda con `scripts/ci/vuln-gate.sh` preso dalla base), `trivy-fs` (secret + misconfig sempre, vuln solo su main/giornaliero), `trivy-image (<app>)` (build senza push, solo coda/main/giornaliero; in coda differenziale rispetto a `latest`) |
| `release.yml` | tag `v*`, 04:30, dispatch (`rebuild_latest`, `dry_run`) | vedi pipeline. Si collauda solo con dispatch su `main` dopo il merge: `gh workflow run release.yml --ref main -f dry_run=true`, poi `-f rebuild_latest=true` |
| `dependabot-automerge.yml` | PR Dependabot | auto-merge minor/patch/digest con token della GitHub App; major manuali |
| `security-alerts.yml` | 06:00, push main | issue con gli alert code scanning high/critical aperti su main; non è un required check |
| `scorecard.yml` | push main, settimanale | OpenSSF Scorecard |
| `trivy-version-check.yml` | lunedì | PR di aggiornamento di Trivy (fissato a `v0.77.0`), dopo 30 giorni, mai auto-merge |
| `playwright-version-check.yml` | lunedì | PR che aggiorna insieme `@playwright/test` e l'immagine Playwright (digest da MCR), dopo 30 giorni, auto-merge |
| `security-autofix.yml` | 02:30 UTC, Sicurezza fallita su main, dispatch (`dry_run`) | PR unica con auto-merge: moduli Go di govulncheck alla versione corretta più bassa (≥ 48h, `scripts/ci/autofix`), digest di `golang` se la libreria standard ha advisory, digest delle basi runtime se riduce le CVE OS con fix (`scripts/ci/base-images.sh`) |
| `requeue-green-prs.yml` | fine di Test/Sicurezza su PR, ogni ora, dispatch | accoda le PR con auto-merge attivo, check verdi, `CLEAN` ma fuori coda (disattiva + riattiva l'auto-merge, token App); selezione in `scripts/ci/requeue-select.jq` |
| `ghcr-cleanup.yml` | domenica | rimuove digest orfani e firme di immagini cancellate; tiene 30 `latest-YYYYMMDD` |

## Versioni fissate

Regola (da ComunicaPA #541): **ogni versione fissata ha un aggiornamento automatico o almeno
una segnalazione**.

| Cosa | Dove | Chi la aggiorna |
|---|---|---|
| Moduli Go dell'app | `go.mod` / `go.sum` | Dependabot `gomod /` |
| govulncheck, staticcheck | direttiva `tool` di [`tools/go.mod`](../tools/go.mod) (modulo separato: non sporca `go.mod`) | Dependabot `gomod /tools` |
| golang, alpine, distroless (tag + digest) | `Dockerfile`, `Dockerfile.remota`; il `FROM golang` è anche la Go della CI | Dependabot `docker /` |
| cosign (`verify-images`) | `docker-compose.yml`; `scripts/verify-images.sh` lo legge da lì (`COSIGN_IMAGE` per usarlo senza checkout) | Dependabot `docker-compose /` |
| Action | `uses: …@<sha> # vX` | Dependabot `github-actions` |
| Trivy | `version:` in `release.yml`, `security.yml`, `security-autofix.yml` | `trivy-version-check.yml` (PR, mai auto-merge) |
| Playwright (`@playwright/test` + `PW_IMAGE` di `e2e/run.sh`) | `e2e/package.json`, `e2e/run.sh` | `playwright-version-check.yml` (PR con i due allineati, auto-merge: la PR passa dal job `e2e`) |
| Pacchetti e2e (axe-core) | `e2e/package.json` / lockfile | Dependabot `npm /e2e` |
| Go del finto AD | nessuna: `GO_IMAGE` = `FROM golang` del `Dockerfile` | — |

Attesa: 30 giorni, 60 per le major `gomod` (docker, compose e Actions supportano solo
`default-days`; le loro major restano manuali). In locale:
`go tool -modfile=tools/go.mod govulncheck ./...` (stesso per `staticcheck`).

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

- `GITHUB_TOKEN` in sola lettura e senza approvazione PR; secret scanning + push protection;
  Dependabot alerts + security updates; private vulnerability reporting; CodeQL default setup
  `extended`; solo squash, branch cancellati dopo il merge, auto-merge.
- Action: `sha_pinning_required` e solo GitHub + elenco esplicito di terze parti
  (`aquasecurity/setup-trivy`, `aquasecurity/trivy-action`, `dependabot/fetch-metadata`,
  `docker/{build-push,login,metadata,setup-buildx}-action`, `ossf/scorecard-action`,
  `sigstore/cosign-installer`, `step-security/harden-runner`). **Una nuova action di terze
  parti va aggiunta all'elenco** (`PUT repos/<repo>/actions/permissions/selected-actions`),
  comprese quelle annidate nelle composite, altrimenti il workflow fallisce.
- GitHub App `comune-montesilvano-bot` installata (Contents, Pull requests, Workflows RW);
  secret `BOT_CLIENT_ID`/`BOT_PRIVATE_KEY` sia Actions sia Dependabot.
- Ruleset `main` (sostituisce la branch protection classica): niente cancellazione né
  force-push, PR obbligatoria (0 approvazioni, thread risolti, solo squash), merge queue
  (squash, ALLGREEN, 5/5, timeout 60 min), required check `test`, `e2e`, `dependency-review`,
  `govulncheck`, `trivy-fs`, `trivy-image (rubrica)`, `trivy-image (rubrica-remota)` (non
  strict: la coda rimette in pari), regola code scanning CodeQL (errori, sicurezza ≥ high),
  **nessun bypass**. Ruleset `release-tags` su `refs/tags/v*`: creazione, modifica e
  cancellazione solo agli admin.
- `release.yml` collaudato il 2026-12-15: dry run (cause trovate su entrambe le immagini),
  poi rebuild reale con firma, provenance e SBOM verificati da `scripts/verify-images.sh latest`.

## Badge OpenSSF Best Practices

Progetto [18286](https://www.bestpractices.dev/projects/18286) su bestpractices.dev (livello
passing, letto da Scorecard `CIIBestPractices`). Le risposte poggiano su `LICENSE` (EUPL-1.2),
`CONTRIBUTING.md`, `SECURITY.md`, le GitHub Release e i check richiesti del ruleset: se uno di
questi cambia, aggiornare la scheda.

## Gap residui

1. `VERIFY_IMAGES=true` nello stack Portainer di produzione.
2. **Review da una seconda persona** (0 approvazioni: chi controlla l'account del maintainer
   porta codice in produzione, firmato). Mitigazione: passkey/chiave hardware, secondo
   maintainer appena possibile. Scorecard `CodeReview` resta basso finché è così.
3. SLSA livello 3 (build in un workflow riutilizzabile isolato dalla firma), come ComunicaPA.
