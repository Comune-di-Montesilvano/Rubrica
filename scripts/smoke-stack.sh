#!/usr/bin/env bash
# Smoke test dello stack di produzione (docker-compose.yml + docker-compose.remota.yml) gia'
# avviato con le immagini da pubblicare: servizi healthy, versione attesa, pagine e API,
# CardDAV protetto, server LDAP dei telefoni in ascolto, remota (login con password e
# ricerca attraverso Rubrica), filesystem in sola lettura con /data scrivibile.
# Usato da release.yml prima di spostare i tag; in locale:
#   COMPOSE="docker compose -f docker-compose.yml -f docker-compose.remota.yml -p smoke --env-file smoke.env" \
#     EXPECT_VERSION=v1.2.3 REMOTA_PASSWORD=... scripts/smoke-stack.sh
# Nessun AD raggiungibile: il sync fallisce (atteso), l'app resta su.
set -euo pipefail

COMPOSE=${COMPOSE:-docker compose -f docker-compose.yml -f docker-compose.remota.yml}
APP=http://localhost:${SERVER_PORT:-8080}
REMOTA=http://localhost:${REMOTA_PORT:-8090}
TIMEOUT=${SMOKE_TIMEOUT:-120}
: "${REMOTA_PASSWORD:?REMOTA_PASSWORD richiesta (la stessa passata allo stack)}"

fail() {
  echo "::error::$*"
  $COMPOSE ps -a || true
  $COMPOSE logs --no-color --tail 80 || true
  exit 1
}

# Attende che il servizio $1 sia healthy (HEALTHCHECK delle immagini).
wait_healthy() {
  local svc=$1 id state t=0
  id=$($COMPOSE ps -q "$svc")
  [[ -n "$id" ]] || fail "$svc: container non creato"
  while :; do
    state=$(docker inspect --format '{{.State.Health.Status}}' "$id" 2>/dev/null || echo assente)
    [[ "$state" == healthy ]] && { echo "ok   $svc healthy"; return; }
    ((t >= TIMEOUT)) && fail "$svc non healthy dopo ${TIMEOUT}s (stato: $state)"
    sleep 3
    t=$((t + 3))
  done
}

# check <descrizione> <codice HTTP atteso> <curl args...>
check() {
  local desc=$1 want=$2 got
  shift 2
  got=$(curl -s -o /dev/null -w '%{http_code}' "$@") || got=000
  [[ "$got" == "$want" ]] || fail "$desc: HTTP $got, atteso $want"
  echo "ok   $desc ($got)"
}

wait_healthy rubrica
wait_healthy rubrica-remota

# Versione: quella passata al build (ldflags), mai "dev" in un'immagine pubblicata.
version=$(curl -fsS "$APP/version" | jq -r .version)
if [[ -n "${EXPECT_VERSION:-}" ]]; then
  [[ "$version" == "$EXPECT_VERSION" ]] || fail "versione $version, attesa $EXPECT_VERSION"
fi
[[ "$version" != dev && -n "$version" ]] || fail "versione non impostata nel build: '$version'"
echo "ok   versione $version"

check "health" 200 "$APP/health"
check "pagina di login" 200 "$APP/login"
check "rubrica pubblica" 200 "$APP/"
check "admin senza sessione → login" 302 "$APP/admin"
check "CardDAV senza credenziali" 401 -X PROPFIND "$APP/carddav/"
# Login con AD irraggiungibile: rifiutato, mai un 500.
check "login con AD irraggiungibile" 302 -X POST -d 'username=smoke&password=smoke' "$APP/login"

body=$(curl -fsS "$APP/api/cerca?q=zz")
jq -e 'type == "array"' <<<"$body" >/dev/null || fail "/api/cerca non restituisce un array JSON: $body"
echo "ok   /api/cerca JSON"

# Server LDAP dei telefoni: in ascolto. Senza password configurata ogni bind e' rifiutato.
exec 3<>"/dev/tcp/127.0.0.1/${LDAP_SERVER_PORT:-10389}" || fail "server LDAP non in ascolto su ${LDAP_SERVER_PORT:-10389}"
exec 3>&- 3<&-
echo "ok   server LDAP in ascolto"

# Filesystem: immagine in sola lettura, /data e /tmp scrivibili (backup, restore, SQLite).
rid=$($COMPOSE ps -q rubrica)
if docker exec "$rid" sh -c 'touch /app/smoke-ro' 2>/dev/null; then fail "filesystem di rubrica scrivibile (read_only mancante)"; fi
docker exec "$rid" sh -c 'touch /data/smoke-rw && rm /data/smoke-rw && touch /tmp/smoke-rw && rm /tmp/smoke-rw' ||
  fail "/data o /tmp non scrivibili"
echo "ok   filesystem in sola lettura, /data e /tmp scrivibili"

# Remota: login con la password unica, poi ricerca attraverso Rubrica (rete del progetto).
jar=$(mktemp)
trap 'rm -f "$jar"' EXIT
check "remota: health" 200 "$REMOTA/health"
check "remota: senza sessione → login" 303 "$REMOTA/"
csrf=$(curl -fsS -c "$jar" -b "$jar" "$REMOTA/login" | sed -n 's/.*name="csrf" value="\([^"]*\)".*/\1/p' | head -n1)
[[ -n "$csrf" ]] || fail "remota: token CSRF non trovato nella pagina di login"
check "remota: login" 303 -c "$jar" -b "$jar" --data-urlencode "csrf=$csrf" --data-urlencode "password=$REMOTA_PASSWORD" "$REMOTA/login"
page=$(curl -fsS -c "$jar" -b "$jar" "$REMOTA/cerca?q=zz") || fail "remota: ricerca fallita"
grep -q 'name="q"' <<<"$page" || fail "remota: pagina di ricerca inattesa dopo il login"
if grep -q 'Ricerca non disponibile' <<<"$page"; then fail "remota: Rubrica non raggiungibile dalla remota"; fi
echo "ok   remota: login e ricerca"

# Nessun errore di filesystem nei log (read_only, tmpfs, volumi).
if $COMPOSE logs --no-color 2>&1 | grep -Ei 'read-only file system|permission denied'; then
  fail "errori di filesystem nei log"
fi
echo "ok   log senza errori di filesystem"
echo "Smoke test superato."
