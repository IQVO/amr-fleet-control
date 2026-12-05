# 8. Area closures

Status: Accepted (2026-12-05). The closure aggregate and its storage land with this ADR; the four facts are on the
wire (ADR 0003, amendment of 2026-12-03). The REST routes and the use cases that drive the aggregate are the next
changes of this context. The admission
rule that keeps robots out of a closing area is ADR 0007 decision 5.

## Decisions

1. **An area closure is identified by its area.** There is one closure per fleet and area. Its status is `OPEN`,
   `CLEARING` or `CLOSED`. Closing an area again after it was reopened replaces the closure id. There are no
   history rows and no purge policy: the facts on Kafka are the audit trail.
2. **Request: `OPEN` -> `CLEARING`.** Requesting again with the current closure id is a no-op; requesting with
   another id while `CLEARING` or `CLOSED` is refused (`ErrAlreadyClosing`). Entering `CLEARING` publishes nothing
   by itself.
3. **Cleared: `CLEARING` -> `CLOSED`**, only when no robot is inside the area (it holds an element of it or
   reports standing on a node of it, ADR 0007 decision 6). It publishes `TrafficAreaClosed`.
4. **Revert: `CLOSED` -> `CLEARING`** when a robot is inside again (pushed by hand, or a stale report). It
   publishes `TrafficAreaClosureReverted`, naming the robots: a person who was told the area is clear must be told
   it no longer is.
5. **Reopen: `CLEARING` or `CLOSED` -> `OPEN`, by command.** It publishes `TrafficAreaReopened`. Reopening an
   `OPEN` area is a no-op.
6. **Stall.** A `CLEARING` area older than `AREA_CLEARANCE_TIMEOUT_SECONDS` (default 60, at least 1) publishes
   `TrafficAreaClearanceStalled` once per `CLEARING` period, naming the robots inside. A `HELD` or `STOPPED` robot
   cannot leave; the stall makes that visible and software does not solve it.
7. **The admission rule is what keeps robots out.** `FleetMap` is told which areas are closing at the start of
   every unit of work, from the closure rows, with the robots inside as insiders. `FleetMap.State` does not record
   closing areas.
8. **Storage.** One `area_closures` row per fleet and area (migration 0002), loaded and saved inside the fleet unit
   of work, before the outbox append, in the same transaction. The robots inside are computed live, never stored.
   The migration only adds a table, so the image deployed before it keeps running on the migrated database.
9. **Non-goal.** None of this is a safety function. A person is protected by the robot's own safety-rated scanner
   and stop circuit. "Area cleared" means the fleet controller holds no reservation there and sends no robot
   there.

## Known limits

- The REST routes and the use cases that drive the aggregate are the next changes of this context. The four facts
  are encoded and published as contract, but until then nothing closes an area and nothing raises them.
- `AREA_CLEARANCE_TIMEOUT_SECONDS` of decision 6 is read by no code yet; the setting and its default arrive with
  the change that drives the stall.
- A closure whose area id or map version no longer exists at boot is handled by the use cases of the next change;
  the loader keeps such a row as read.
- The example floor (`config/map.example.yaml`) carries no area yet (see ADR 0007's known limits), so no
  closure can name an area of it.
