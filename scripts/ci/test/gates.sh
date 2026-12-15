#!/usr/bin/env bash
# Test di scripts/ci/vuln-gate.sh su copie fisse dei report (fixtures/): mai sui file vivi.
#   bash scripts/ci/test/gates.sh
set -uo pipefail
cd "$(dirname "$0")" || exit 2
GATE=../vuln-gate.sh
F=fixtures
fail=0

# expect <exit atteso> <descrizione> <argomenti del gate...>
expect() {
  local want=$1 desc=$2
  shift 2
  out=$(bash "$GATE" "$@" 2>&1)
  got=$?
  if [[ "$got" == "$want" ]]; then
    echo "ok   $desc"
  else
    echo "FAIL $desc: exit $got, atteso $want"
    printf '%s\n' "$out" | sed 's/^/     /'
    fail=1
  fi
  LAST_OUT=$out
}

expect 1 "govulncheck: nuova raggiungibile blocca" --format govulncheck --head $F/govuln-head.json --base $F/govuln-base.json
grep -q GO-2026-0002 <<<"$LAST_OUT" || { echo "FAIL GO-2026-0002 non riportata"; fail=1; }
grep -q GO-2026-0003 <<<"$LAST_OUT" && { echo "FAIL GO-2026-0003 non raggiungibile riportata"; fail=1; }
grep -q GO-2026-0001 <<<"$LAST_OUT" && { echo "FAIL GO-2026-0001 gia' nella base riportata"; fail=1; }
expect 0 "govulncheck: stessa vulnerabilita' della base passa" --format govulncheck --head $F/govuln-base.json --base $F/govuln-base.json
expect 1 "govulncheck: base vuota, tutto conta" --format govulncheck --head $F/govuln-base.json --base-empty
expect 1 "trivy: nuova CVE blocca" --format trivy --head $F/trivy-head.json --base $F/trivy-base.json
grep -q "CVE-2026-2 libssl3" <<<"$LAST_OUT" || { echo "FAIL CVE-2026-2 non riportata"; fail=1; }
expect 0 "trivy: correzione (meno CVE della base) passa" --format trivy --head $F/trivy-clean.json --base $F/trivy-head.json
expect 0 "trivy: pulito con base vuota passa" --format trivy --head $F/trivy-clean.json --base-empty
expect 2 "report non valido: errore, mai verde" --format trivy --head $F/invalid.json --base $F/trivy-base.json
expect 2 "base non valida: errore, mai verde" --format govulncheck --head $F/govuln-head.json --base $F/invalid.json
expect 2 "file assente: errore" --format trivy --head $F/nessuno.json --base-empty
expect 2 "formato sconosciuto: errore" --format npm --head $F/trivy-clean.json --base-empty

# Selettore del requeue (scripts/ci/requeue-select.jq): accoda 1 e 7, tiene 2 come gia' in coda;
# scarta senza auto-merge (3), non CLEAN (4), check non verdi (5), 2 uscite per check falliti (6).
got=$(jq -c -f ../requeue-select.jq $F/requeue-prs.json)
if [[ "$got" == '{"queued":[2],"requeue":[1,7]}' ]]; then
  echo "ok   requeue: selezione PR da accodare"
else
  echo "FAIL requeue: $got"
  fail=1
fi

exit $fail
