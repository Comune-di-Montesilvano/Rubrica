# Seleziona le PR da rimettere nella merge queue (requeue-green-prs.yml), dall'elenco
# GraphQL delle PR aperte: auto-merge attivo, fuori coda, mergeStateStatus CLEAN, check
# dell'ultimo commit SUCCESS, al massimo 1 uscita dalla coda per check falliti (poi serve una
# persona). PR senza auto-merge (major Dependabot da rivedere) mai toccate.
# Output: {queued: [numeri gia' in coda], requeue: [numeri da accodare]}.
#   jq -f scripts/ci/requeue-select.jq prs.json
def max_queue_failures: 1;
map(select(.autoMergeRequest != null)) as $auto
| {
    queued: [$auto[] | select(.mergeQueueEntry != null) | .number],
    requeue: [$auto[]
      | select(.mergeQueueEntry == null and .mergeStateStatus == "CLEAN")
      | select(.commits.nodes[0].commit.statusCheckRollup.state == "SUCCESS")
      | select(([.timelineItems.nodes[]? | select(.reason == "failed_checks")] | length) <= max_queue_failures)
      | .number]
  }
