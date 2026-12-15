#!/usr/bin/env bash
# Commit delle modifiche del working tree su un branch NUOVO via API GraphQL
# createCommitOnBranch, col token della GitHub App in GH_TOKEN: commit verificato da GitHub,
# nessuna chiave di firma nel runner, e la PR aperta col token dell'App fa partire i check
# (con GITHUB_TOKEN no).
# Rifiuta il commit se il working tree tocca file fuori da --allow: un tool di terze parti
# eseguito durante la correzione non puo' modificare workflow, gate o sorgenti.
#
#   GH_TOKEN=... scripts/ci/gh-commit.sh --repo owner/repo --branch b --base <sha> \
#     --message "msg" --allow go.mod --allow go.sum
set -euo pipefail

repo='' branch='' base='' message=''
allow=()
while (($#)); do
  case $1 in
    --repo) repo=$2; shift 2 ;;
    --branch) branch=$2; shift 2 ;;
    --base) base=$2; shift 2 ;;
    --message) message=$2; shift 2 ;;
    --allow) allow+=("$2"); shift 2 ;;
    *) echo "argomento sconosciuto: $1" >&2; exit 2 ;;
  esac
done
[[ -n "$repo" && -n "$branch" && -n "$base" && -n "$message" && ${#allow[@]} -gt 0 ]] ||
  { echo "uso: $0 --repo R --branch B --base SHA --message M --allow FILE..." >&2; exit 2; }

# File modificati, aggiunti (anche non tracciati) e cancellati rispetto a HEAD.
mapfile -t changed < <(git status --porcelain=v1 --untracked-files=all | cut -c4-)
((${#changed[@]})) || { echo "Nessuna modifica da committare." >&2; exit 1; }
for f in "${changed[@]}"; do
  ok=false
  for a in "${allow[@]}"; do [[ "$f" == "$a" ]] && ok=true; done
  $ok || { echo "::error::File fuori dall'elenco consentito: $f" >&2; exit 1; }
done

additions='[]'
deletions='[]'
for f in "${changed[@]}"; do
  if [[ -f "$f" ]]; then
    additions=$(jq -c --arg p "$f" --arg c "$(base64 -w0 "$f")" '. + [{path: $p, contents: $c}]' <<<"$additions")
  else
    deletions=$(jq -c --arg p "$f" '. + [{path: $p}]' <<<"$deletions")
  fi
done

gh api "repos/$repo/git/refs" -f "ref=refs/heads/$branch" -f "sha=$base" >/dev/null

jq -n --arg repo "$repo" --arg branch "$branch" --arg base "$base" --arg msg "$message" \
  --argjson add "$additions" --argjson del "$deletions" '{
  query: "mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid url } } }",
  variables: { input: {
    branch: { repositoryNameWithOwner: $repo, branchName: $branch },
    expectedHeadOid: $base,
    message: { headline: $msg },
    fileChanges: { additions: $add, deletions: $del }
  } }
}' | gh api graphql --input - --jq '.data.createCommitOnBranch.commit.url'
