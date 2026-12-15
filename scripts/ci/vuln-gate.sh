#!/usr/bin/env bash
# Gate differenziale delle vulnerabilita': fallisce solo per quelle presenti nella testa e
# assenti dalla base (stesso binario, stesso DB, stesso run). Un advisory pubblicato dopo il
# merge non blocca le PR non correlate ne' quella che lo corregge: lo stato assoluto lo
# controllano il push su main e il giro giornaliero di security.yml.
#
# In CI si usa la copia di questo script presa dalla BASE quando esiste: una PR non puo'
# indebolire il gate che la giudica.
#
#   vuln-gate.sh --format govulncheck --head head.json --base base.json
#   vuln-gate.sh --format trivy --head head.json --base-empty
#
# Formati:
#   govulncheck  stream JSON di `govulncheck -format json`: contano solo le vulnerabilita'
#                raggiungibili (finding con funzione nel trace), come nel modo testo.
#   trivy        report JSON di `trivy ... --format json`: coppie VulnerabilityID + pacchetto.
# Exit: 0 nessuna nuova, 1 nuove vulnerabilita', 2 input non valido (mai verde per errore).
set -euo pipefail

format='' head='' base='' base_empty=false
while (($#)); do
  case $1 in
    --format) format=$2; shift 2 ;;
    --head) head=$2; shift 2 ;;
    --base) base=$2; shift 2 ;;
    --base-empty) base_empty=true; shift ;;
    *) echo "argomento sconosciuto: $1" >&2; exit 2 ;;
  esac
done
[[ -n "$format" && -n "$head" ]] || { echo "uso: $0 --format govulncheck|trivy --head F (--base F | --base-empty)" >&2; exit 2; }
[[ -n "$base" || "$base_empty" == true ]] || { echo "manca --base o --base-empty" >&2; exit 2; }

# ID ordinati e unici dal report $1; exit 2 se il file non e' un report valido del formato.
ids() {
  local f=$1
  [[ -s "$f" ]] || { echo "report vuoto o assente: $f" >&2; return 2; }
  case $format in
    govulncheck)
      # Ogni run valida emette un oggetto `config` in testa allo stream.
      jq -e -s 'any(.[]; has("config"))' "$f" >/dev/null 2>&1 || { echo "non e' un output govulncheck -format json: $f" >&2; return 2; }
      jq -r 'select(.finding) | .finding | select(.trace[0].function != null) | .osv' "$f" | sort -u
      ;;
    trivy)
      jq -e 'has("SchemaVersion")' "$f" >/dev/null 2>&1 || { echo "non e' un report Trivy JSON: $f" >&2; return 2; }
      jq -r '.Results[]?.Vulnerabilities[]? | "\(.VulnerabilityID) \(.PkgName)"' "$f" | sort -u
      ;;
    *) echo "formato sconosciuto: $format" >&2; return 2 ;;
  esac
}

h=$(ids "$head") || exit 2
if [[ "$base_empty" == true ]]; then
  b=
else
  b=$(ids "$base") || exit 2
fi

new=$(comm -23 <(printf '%s\n' "$h" | sed '/^$/d') <(printf '%s\n' "$b" | sed '/^$/d'))
if [[ -n "$new" ]]; then
  echo "::error::Vulnerabilita' nuove rispetto alla base ($format):"
  sed 's/^/  /' <<<"$new"
  exit 1
fi
echo "Nessuna vulnerabilita' nuova rispetto alla base ($format; testa: $(printf '%s' "$h" | grep -c . || true), base: $(printf '%s' "$b" | grep -c . || true))."
