# Test end-to-end

Playwright sullo **stack di produzione** (`docker-compose.yml` + `docker-compose.remota.yml`,
stesse immagini, stesso hardening) con un **finto Active Directory** al posto di quello del
Comune (`cmd/fakead`, `internal/fakead`, overlay `docker-compose.e2e.yml`).

```bash
# immagini da provare (in CI: build del commit in test.yml, digest firmati in release.yml)
docker build --build-arg VERSION=e2e -t ghcr.io/comune-di-montesilvano/rubrica:e2e .
docker build --build-arg VERSION=e2e -f Dockerfile.remota -t ghcr.io/comune-di-montesilvano/rubrica-remota:e2e .
bash e2e/run.sh            # da Git Bash su Windows o Linux; E2E_KEEP_STACK=1 lascia su lo stack
```

`run.sh` genera `e2e/.env.e2e` (secret casuali, porte su loopback 18080/18090/20389), avvia il
progetto compose `e2e`, attende `healthy`, esegue Playwright in un container (immagine
ufficiale per digest, sulla rete dello stack, solo la cartella `e2e` copiata dentro) e chiude
con `down -v`. Report e trace dei test falliti in `e2e/playwright-report` e
`e2e/test-results` (`npx playwright show-trace <zip>`).

## Finto AD

`fakead/directory.json`: 4 utenti (uno disattivato, `userAccountControl=514`), gruppi annidati
(`GG_ProtezioneCivile` dentro `GG_Tecnici`), account di servizio. Password di sola prova, in
chiaro. Il server risponde come AD a quello che usa Rubrica: bind con DN, `userPrincipalName`
o `DOMINIO\sAMAccountName`; ricerca solo dopo il bind (`operationsError` come AD 000004DC);
filtri di `internal/ldapserver` più `memberOf:1.2.840.113556.1.4.1941:=` (membri annidati,
regole `adgroup`); `memberOf` calcolato dai gruppi. Niente StartTLS (`LDAP_START_TLS=false`).

`mario.rossi` è admin (`ADMIN_USERS`), `giulia.bianchi` utente AD normale (CardDAV sì, admin no).

## Cosa coprono

| Spec | Flusso |
|---|---|
| `pubblica` | ricerca, apostrofi, disattivati esclusi, scheda e vCard, contratto di `/api/cerca` |
| `accesso` | login errato/non admin con messaggio, admin, redirect; CardDAV 401, vCard e PROPFIND |
| `aree` | area con regola Gruppo AD → sync → membri annidati in admin e nella rubrica pubblica |
| `remota` | password errata (avviso, mai 4xx), ricerca attraverso Rubrica, **axe WCAG 2.1 AA** |

Un test nuovo crea dati propri (nomi con suffisso casuale): lo stack è condiviso da tutti i test.

## Versioni

`@playwright/test` e `PW_IMAGE` di `run.sh` devono coincidere (`test.yml` lo controlla):
li aggiorna insieme `playwright-version-check.yml`, Dependabot ignora `@playwright/test` e
aggiorna il resto (`npm /e2e`). Il Go del finto AD è quello del `FROM golang` del
`Dockerfile` (`GO_IMAGE`, nessuna versione propria).
