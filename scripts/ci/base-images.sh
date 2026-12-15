#!/usr/bin/env bash
# Immagini base fissate per digest (FROM image:tag@sha256:... di Dockerfile e Dockerfile.remota):
# un rebuild con `pull: true` NON le aggiorna, quindi le patch OS della base (distroless) e le
# correzioni della libreria standard Go (golang) arrivano solo con un digest nuovo. Dependabot
# lo propone dopo 30 giorni; qui (security-autofix.yml) il digest dello stesso tag si aggiorna
# subito se serve alla sicurezza:
#   - golang (builder): solo se STDLIB_MIN_GO e' impostata e il digest nuovo ha Go >= quella;
#   - altre (runtime): se il digest nuovo ha meno CVE OS con fix (Trivy) di quello fissato.
# Il digest nuovo deve avere almeno MIN_AGE_HOURS ore (data `created` dell'immagine).
# Output: una riga TSV per immagine da aggiornare `ref_vecchio<TAB>digest_nuovo<TAB>motivo`
# su stdout; righe "attesa:" / "ok:" su stderr. Nessuna modifica ai file.
#   STDLIB_MIN_GO=1.27.6 MIN_AGE_HOURS=48 scripts/ci/base-images.sh Dockerfile Dockerfile.remota
# Un errore su un'immagine (registry, Trivy) la salta con una riga "errore:", mai le altre.
# Richiede docker (buildx imagetools), jq, trivy.
set -euo pipefail

MIN_AGE_HOURS=${MIN_AGE_HOURS:-48}
STDLIB_MIN_GO=${STDLIB_MIN_GO:-}
PLATFORM=${PLATFORM:-linux/amd64}

# 0 se $1 >= $2 (versioni X.Y.Z).
version_ge() { [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n1)" = "$2" ]; }

# CVE OS con fix dell'immagine $1 (numero).
os_vulns() {
  trivy image --quiet --scanners vuln --pkg-types os --ignore-unfixed --format json \
    --platform "$PLATFORM" "$1" | jq '[.Results[]?.Vulnerabilities[]?.VulnerabilityID] | unique | length'
}

seen=()
for f in "$@"; do
  while read -r ref; do
    # Ogni immagine una volta sola (stessa base in piu' Dockerfile).
    [[ " ${seen[*]} " == *" $ref "* ]] && continue
    seen+=("$ref")
    name_tag=${ref%@*}
    pinned=${ref#*@}
    current=$(docker buildx imagetools inspect "$name_tag" --format '{{json .Manifest}}' | jq -r .digest) || current=
    if ! [[ "$current" =~ ^sha256:[0-9a-f]{64}$ ]]; then
      echo "errore: digest di $name_tag non leggibile" >&2
      continue
    fi
    [ "$current" = "$pinned" ] && { echo "ok: $name_tag gia' all'ultimo digest" >&2; continue; }

    config=$(docker buildx imagetools inspect "$name_tag@$current" --format "{{json (index .Image \"$PLATFORM\")}}" 2>/dev/null ||
      docker buildx imagetools inspect "$name_tag@$current" --format '{{json .Image}}') || config='{}'
    created=$(jq -r '.created // empty' <<<"$config" 2>/dev/null) || created=
    if [ -z "$created" ]; then
      echo "attesa: $name_tag@$current senza data di creazione" >&2
      continue
    fi
    age_h=$(( ( $(date -u +%s) - $(date -u -d "$created" +%s) ) / 3600 ))

    reason=
    case "$name_tag" in
      golang:* | */golang:*)
        [ -n "$STDLIB_MIN_GO" ] || { echo "ok: $name_tag digest nuovo, nessun advisory della libreria standard" >&2; continue; }
        go_new=$(jq -r '.config.Env[]? | select(startswith("GOLANG_VERSION=")) | sub("GOLANG_VERSION="; "")' <<<"$config")
        if [ -z "$go_new" ] || ! version_ge "$go_new" "$STDLIB_MIN_GO"; then
          echo "attesa: $name_tag ultimo digest ha Go ${go_new:-?}, serve >= $STDLIB_MIN_GO" >&2
          continue
        fi
        reason="Go $go_new (libreria standard: serve >= $STDLIB_MIN_GO)"
        ;;
      *)
        if ! old_n=$(os_vulns "$name_tag@$pinned") || ! new_n=$(os_vulns "$name_tag@$current"); then
          echo "errore: Trivy su $name_tag non riuscito" >&2
          continue
        fi
        if [ "$new_n" -ge "$old_n" ]; then
          echo "ok: $name_tag digest nuovo senza CVE OS corrette in piu' ($old_n → $new_n)" >&2
          continue
        fi
        reason="CVE OS con fix: $old_n → $new_n"
        ;;
    esac
    if [ "$age_h" -lt "$MIN_AGE_HOURS" ]; then
      echo "attesa: $name_tag@$current pubblicata da ${age_h}h (< ${MIN_AGE_HOURS}h): $reason" >&2
      continue
    fi
    printf '%s\t%s\t%s\n' "$ref" "$current" "$reason"
  done < <(sed -nE 's/^FROM ([^ ]+@sha256:[0-9a-f]{64}).*/\1/p' "$f")
done
