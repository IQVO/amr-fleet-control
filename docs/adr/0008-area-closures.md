# 8. Area closures

Status: Accepted (2026-12-05). The closure aggregate and its storage, the four facts on the wire (ADR 0003,
amendment of 2026-12-03) and the use cases that drive the aggregate are in place; the REST routes and the closure
read are the next change of this context. The admission rule that keeps robots out of a closing area is ADR 0007
decision 5.

## Decisions

1. **An area closure is identified by its area.** There is one closure per fleet and area. Its status is `OPEN`,
   `CLEARING` or `CLOSED`. Closing an area again after it was reopened replaces the closure id; an id is never used for two closures
   (another area's closure id, or the id of the area's own reopened closure, is refused, so a delayed repeat of an
   old request cannot close a floor again). There are no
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
6. **Stall.** A `CLEARING` area whose `CLEARING` period (`ClearingSince`: the request, or the last revert) is older
   than `AREA_CLEARANCE_TIMEOUT_SECONDS` (default 60, at least 1; exactly the timeout does not stall) publishes
   `TrafficAreaClearanceStalled` once per `CLEARING` period, naming the robots inside, so a reverted area does not
   stall on the very next tick. A `HELD` or `STOPPED` robot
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

10. **The use cases.** `RequestClosure` records the request (`CLEARING`, nothing raised) and the next unit applies
    it; `ReopenClosure` opens the area and runs the schedule in the same unit, so the queued legs and the parked
    robots move at once and `TrafficAreaReopened` precedes the leg facts. The tick closes, reverts and stalls after
    its schedule, at most one change per closure per tick, in area-id order, so a quiet tick writes nothing. A closure
    row is saved only when a command changed it. A closing area is drained, not forced: a robot inside keeps its
    reservations and may leave by any route, a robot standing on a parking or charger of the area is sent to a
    parking outside it, a queued leg whose pickup or drop is in the area waits `QUEUED` and a new leg into it is
    refused (`area-closed`) before anything is stored.

## Known limits

- A robot that holds an edge into the area when the closure starts counts as inside and may finish crossing it.
- Every registered robot counts, online or not: a robot of unknown whereabouts is never assumed gone, so an offline
  robot inside keeps the area `CLEARING` and the stall makes it visible.
- A robot charging inside a closing area is evacuated only when its charge ends; the stall names it while it stays. A
  robot with no free parking outside the area stays too, and the stall names it.
- A leg already `ASSIGNED` or `PICKED_UP` toward the area is never failed: its robot waits at the boundary
  (`area:<id>`), tries a detour, and goes on when the area reopens. A picked-up container waits on its robot until then.
- A closure row whose area is not in the map is ignored by the fleet map and the tick, kept as it is, and reported once
  per area id and process at warning level. Whether the map version of the row is older does not matter.
- The REST routes and the closure read are the next change of this context; until then the use cases are reachable
  only from the service.
- `AREA_CLEARANCE_TIMEOUT_SECONDS` is read by `cmd/api` (unset means 60 s) and is not set by the chart.
- The example floor (`config/map.example.yaml`) carries no area yet (see ADR 0007's known limits), so no
  closure can name an area of it.
