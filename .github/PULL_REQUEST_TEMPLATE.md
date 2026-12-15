## Cosa cambia

<!-- Descrizione breve del cambiamento e perché serve -->

## Come è stato testato

<!-- Comandi eseguiti, ambiente (locale/CI), esito -->

## Checklist

- [ ] `go build ./...`, `go vet ./...` e `go test ./...` passano (o CI verde su questa PR)
- [ ] Nuova funzionalità o bugfix coperti da test automatici (bugfix: test di regressione), oppure motivato sopra perché no
- [ ] Se ho toccato `docker-compose*.yml`: ogni variabile è listata come `${VAR}` (niente `env_file`) e regge `read_only`/`cap_drop` (smoke test di `release.yml`)
- [ ] Se ho cambiato il formato vCard: aggiornati sia `internal/carddav` sia `generateVCard` in `main.go`
- [ ] Se ho cambiato i campi di `/api/cerca`: aggiornato anche `internal/rubrica` di CruscottoPA
