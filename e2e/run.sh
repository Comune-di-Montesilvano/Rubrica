#!/usr/bin/env bash
# Suite E2E completa sullo stack di PRODUZIONE di prova (docker-compose.yml +
# docker-compose.remota.yml) con il finto AD (e2e/docker-compose.e2e.yml):
#   1. genera e2e/.env.e2e (secret random, LDAP_HOST=fakead, porte libere su loopback) e avvia
#      il progetto compose `e2e` (mai un progetto di produzione);
#   2. avvia Playwright in un container (immagine ufficiale, stessa versione di
#      @playwright/test) sulla rete dello stack, copia SOLO la cartella e2e e installa dal
#      lockfile;
#   3. esegue i test; `down -v` dello stack alla fine (salvo E2E_KEEP_STACK=1).
# Immagini: IMAGE_TAG (default `e2e`, build locale: `docker build -t
# ghcr.io/comune-di-montesilvano/rubrica:e2e .` e lo stesso per Dockerfile.remota) con
# PULL_POLICY=missing. Artefatti in e2e/playwright-report e e2e/test-results.
# Uso: bash e2e/run.sh    (Git Bash su Windows, o Linux/CI)
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

PROJECT="${E2E_PROJECT:-e2e}"
case "$PROJECT" in
  rubrica | smoke) echo "E2E_PROJECT=$PROJECT: rifiutato (non e' un progetto di prova)" >&2; exit 2 ;;
esac
ENV_FILE="e2e/.env.e2e"
# Stessa versione di @playwright/test in e2e/package.json (immagine fissata per digest; test.yml
# fallisce se sono diverse, playwright-version-check.yml propone l'aggiornamento di entrambe).
PW_IMAGE="mcr.microsoft.com/playwright:v1.65.0-noble@sha256:9beb546099e11f52d62e505537914870e01a67e0e6b00ae41da4775324e73dbe"
PW_CONTAINER="${PROJECT}-playwright"
NETWORK="${PROJECT}_default"
# Go del finto AD = `FROM golang` del Dockerfile principale (unica fonte).
GO_IMAGE=$(sed -n 's/^FROM \(golang:[^ ]*\) AS builder.*/\1/p' Dockerfile)
[ -n "$GO_IMAGE" ] || { echo "FROM golang non trovato nel Dockerfile" >&2; exit 1; }

rand_hex() { od -An -tx1 -N"$1" /dev/urandom | tr -d ' \n'; }

# Porte interne = esterne (come in produzione), su loopback e diverse da quelle di un'istanza
# locale gia' avviata.
SERVER_PORT=${E2E_SERVER_PORT:-18080}
REMOTA_PORT=${E2E_REMOTA_PORT:-18090}
REMOTA_PASSWORD=$(rand_hex 16)
cat > "$ENV_FILE" <<ENV
IMAGE_TAG=${IMAGE_TAG:-e2e}
PULL_POLICY=${PULL_POLICY:-missing}
GO_IMAGE=$GO_IMAGE
SERVER_PORT=$SERVER_PORT
LDAP_SERVER_PORT=${E2E_LDAP_SERVER_PORT:-20389}
REMOTA_PORT=$REMOTA_PORT
LDAP_HOST=ldap://fakead:3389
LDAP_START_TLS=false
LDAP_BASE_DN=dc=comune,dc=test
LDAP_USER_DN_TEMPLATE={username}@comune.test
LDAP_BIND_DN=CN=svc-rubrica,OU=Servizi,DC=comune,DC=test
LDAP_BIND_PASSWORD=e2e-servizio-non-segreta
ADMIN_USERS=mario.rossi
# Vuote = default dell'app (dichiarate per non avere avvisi del compose).
LDAP_ADMIN_GROUP=
LDAP_SEARCH_FILTER=
LDAP_ALLOWED_GROUPS=
PRIMARY_NUMBER_PREFIX_TEMPLATE=
SESSION_SECRET=$(rand_hex 32)
REMOTA_RUBRICA_URL=http://rubrica:$SERVER_PORT
REMOTA_PASSWORD=$REMOTA_PASSWORD
REMOTA_SESSION_SECRET=$(rand_hex 32)
REMOTA_COOKIE_SECURE=false
ENV

COMPOSE=(docker compose -f docker-compose.yml -f docker-compose.remota.yml -f e2e/docker-compose.e2e.yml
  -p "$PROJECT" --env-file "$ENV_FILE")

cleanup() {
  docker rm -f "$PW_CONTAINER" >/dev/null 2>&1 || true
  if [ "${E2E_KEEP_STACK:-0}" != "1" ]; then
    "${COMPOSE[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
    rm -f "$ENV_FILE"
  fi
}
trap cleanup EXIT

# Stack sempre da zero (DB e sessioni di un run precedente falserebbero i test).
docker rm -f "$PW_CONTAINER" >/dev/null 2>&1 || true
"${COMPOSE[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
# Si costruisce solo il finto AD: rubrica ha anche una sezione build (sviluppo) e `up --build`
# rimpiazzerebbe l'immagine da provare con un build locale.
"${COMPOSE[@]}" build fakead
"${COMPOSE[@]}" up -d

dump() {
  "${COMPOSE[@]}" ps -a || true
  "${COMPOSE[@]}" logs --no-color --tail 80 || true
}
# Niente `up --wait`: verify-images e' un one-shot che esce e --wait lo conterebbe come errore.
for svc in rubrica rubrica-remota; do
  id=$("${COMPOSE[@]}" ps -q "$svc")
  for _ in $(seq 1 60); do
    state=$(docker inspect --format '{{.State.Health.Status}}' "$id" 2>/dev/null || echo assente)
    [ "$state" = healthy ] && break
    sleep 3
  done
  [ "$state" = healthy ] || { echo "$svc non healthy (stato: $state)" >&2; dump; exit 1; }
  echo "ok   $svc healthy"
done

rm -rf e2e/test-results e2e/playwright-report
mkdir -p e2e/test-results e2e/playwright-report
# MSYS_NO_PATHCONV: Git Bash su Windows non deve riscrivere i path unix passati al container.
MSYS_NO_PATHCONV=1 docker run -d --name "$PW_CONTAINER" --init --ipc=host \
  --network "$NETWORK" \
  -e CI="${CI:-}" \
  -e RUBRICA_URL="http://rubrica:$SERVER_PORT" \
  -e REMOTA_URL="http://rubrica-remota:$REMOTA_PORT" \
  -e REMOTA_PASSWORD="$REMOTA_PASSWORD" \
  -v "$ROOT/e2e/test-results:/work/test-results" \
  -v "$ROOT/e2e/playwright-report:/work/playwright-report" \
  "$PW_IMAGE" sleep infinity >/dev/null

# Nel container entra SOLO la cartella e2e (mai il resto del repo, es. un .env con credenziali
# reali): tar via stdin, niente bind mount. Poi install dal lockfile, senza script.
tar -C e2e -cf - --exclude=node_modules --exclude=test-results --exclude=playwright-report \
  --exclude=.env.e2e --exclude=fakead --exclude=Dockerfile.fakead . \
  | MSYS_NO_PATHCONV=1 docker exec -i "$PW_CONTAINER" tar -C /work -xf -
MSYS_NO_PATHCONV=1 docker exec -w /work "$PW_CONTAINER" npm ci --ignore-scripts --no-audit --no-fund --loglevel=error

rc=0
MSYS_NO_PATHCONV=1 docker exec -w /work "$PW_CONTAINER" npx playwright test || rc=$?
if [ "$rc" -ne 0 ]; then
  echo "--- log dello stack (ultimi 60 per servizio) ---" >&2
  "${COMPOSE[@]}" logs --no-color --tail 60 >&2 || true
fi
exit "$rc"
