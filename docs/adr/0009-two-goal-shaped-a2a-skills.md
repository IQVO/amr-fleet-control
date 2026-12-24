# 0009. Two goal-shaped A2A skills

Date: 2026-12-20

## Status

Accepted. Supersedes the A2A half of decision 2 of ADR 0006 (six skills "of the same names" as the MCP tools); the rest
of ADR 0006 (read-only, authority L1, the envelope, the guards) and ADR 0008's closure read stand.

## Context

The fleet A2A rule (`.claude/rules/fleet/a2a.md`) asks for curated, goal-shaped skills: at most two per context, never
one per endpoint. A write skill exists only when MCP offers that exact write; a read-only MCP charter means a read-only
agent. The agent card declared six L1 skills, one per MCP tool (`get_fleet`, `list_open_legs`, `get_leg`, `get_robot`,
`get_area_closure`, `list_area_closures`), and Assets Control flags that as `A2A_TOO_MANY_SKILLS`.

Considered:

- **Keep six, record an exception.** Rejected: nothing about this context needs more than two goals.
- **One skill for everything.** Rejected: closures are a separate goal (what is closed or closing, and is the clearance
  stalled) and one argument grammar for both would make every optional argument depend on another.
- **Pick the two most useful skills and drop the rest.** Rejected: it removes capability an agent has today.

## Decision

1. The card offers two skills, both tagged `authority:L1` and nothing else (a pure read, no new capability):
   - `read_fleet_state`: arguments `fleetId` and `view`, both required; `view` is the enum `fleet`, `robot`, `leg` or
     `open_legs`. `robot` also takes `manufacturer` and `serialNumber`, `leg` also `legId`.
   - `read_area_closures`: argument `fleetId`; `closureId` optional. With it the skill reads that closure, without it
     the list (OPEN closures included).
2. Each view calls the use case its old skill called, so `data`, the one-line summary and every problem (`fleet-not-found`,
   `leg-not-found`, `robot-not-found`, `closure-not-found`, `internal-error`) are unchanged. Only the envelope's `skill`
   is the new id.
3. Arguments are still decoded strictly, now per skill: an unknown or case-folded key, a missing or unknown `view`, a
   `view`, `legId`, `manufacturer` or `serialNumber` sent to `read_area_closures`, a `closureId` sent to
   `read_fleet_state` and an empty `closureId` are `invalid-argument`. Before, the six skills shared one argument set
   and ignored the arguments they did not use.
4. The six former ids are not offered: they answer `unknown-skill`. The span is `a2a.skill <id>` for the two new ids
   (the view is not recorded: the name stays low-cardinality).
5. The MCP surface is untouched: it keeps its six tools, the resource and the prompt.

## Consequences

- **Breaking for A2A callers that name the old ids.** Callers: warehouse-ops-agent and warehouse-console (read-only
  consumers, ADR 0006). The fleet card index of the architecture section of warehouse-docs follows the live card and is
  refreshed with it (`a2a-cards.py --write`).
- A new read goal is a new view or a new optional argument only while it stays one goal; a third goal needs another ADR
  and, under the fleet rule, replaces one of these.
- `internal/adapters/inbound/a2a` keeps the read-only sensor (ADR 0006): the allowlist of read identifiers is unchanged.
- The released bundle `system/0.1.1/a2a/agent-card.json` is a snapshot of that release and is not edited; the next
  release bundle carries the two-skill card.
