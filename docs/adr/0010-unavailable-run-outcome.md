# The unavailable run outcome and per-project model backoff

A run whose model gateway could not be reached or would not answer is **`unavailable`**, not
`stuck`: it is recorded with that outcome, counts no attempt and is retried after a per-project
backoff.

**Status:** accepted

## Context

When the model gateway refused connections, Pi's last assistant message stopped with an error
naming the transport failure. The runner reported `stuck`, so `cards.Complete` counted an
attempt, moved the card against its escalation ladder and could fail it. Nothing was wrong with
the card or its workspace. The same holds when the gateway refuses to serve the attempt for
billing or quota reasons (HTTP 402/429, `insufficient_balance`, exceeded monthly quota): the
gateway "would not answer", which is not a card defect.

The run outcome crosses the runner protocol, the store's `runs` table and the API/UI, so adding a
fourth value is hard to reverse once clients and stored rows depend on it. Retrying also needs a
pace that does not let several cards in one project hammer the same gateway.

## Decision

- The runner classifies a model-gateway failure in one pure function: the last assistant message
  with `stopReason: "error"` and an `errorMessage` naming a transport token, HTTP
  402/429/502/503/504/529, or a billing/quota phrase (`insufficient_balance`,
  `insufficient balance`, `exceeded your monthly quota`) is `unavailable` with the same summary;
  every other error and the agent's own `{"outcome":"stuck"}` stay `stuck`.
- `unavailable` is a first-class run outcome in the runner protocol, `runs.outcome` (migration
  10), OpenAPI run descriptions and the UI run mark.
- An `unavailable` run counts no attempt, does not fail the card, does not climb the escalation
  ladder or rework bound, and leaves the card in `doing` at the same step keeping its workspace
  and agent slot. `cards.Complete` records the run and releases `run_id`; it does not move the
  card.
- The coordinator keeps a **per-project** model backoff: 30s after an unavailable agent result,
  doubling to a 5m cap, reset by any agent result that reaches the model. The loop refuses agent
  dispatches until the deadline while other board moves continue, wakes at the deadline instead
  of busy-waiting, and logs `WARN model unavailable` (`project`, `card`, `run_id`, `model`,
  `err`, `retry_in`). Wake/wake-all resets idle pacing but not the model deadline.

## Considered options

- **Classify in the server hub** — rejected: the runner already tracks Pi's assistant
  messages, and the hub would re-parse payloads.
- **Keep `stuck` and special-case the summary** — rejected: stored runs and clients could not
  tell a gateway outage from a card failure, and the match list would be duplicated.
- **Global backoff** — rejected: one gateway outage would stall projects whose models go
  elsewhere.
- **Release the agent slot while waiting** — rejected: it adds a move-like transition and a
  re-take race for no benefit.
- **A timer per card** — rejected: it duplicates the coordinator's existing pace machinery and
  lets many cards wake together.

## Consequences

- Migration 10 adds the stored outcome; its down step refuses while any `unavailable` row exists.
- The backoff lives in the coordinator process, so a server restart retries from the base delay
  with the card still in place and its workspace and slot intact.
- Command and land failures are unchanged: only agent runs can be `unavailable`.
