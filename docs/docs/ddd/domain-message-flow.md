---
id: domain-message-flow
title: Domain Message Flow
sidebar_label: Domain Message Flow
description: "A leg end to end, from the REST request to LegCompleted, the wait at an area, and the failure path."
---

# Domain Message Flow

## A leg end to end

```mermaid
sequenceDiagram
  autonumber
  participant MFC as material-flow-control
  participant API as amr-fleet-control (cmd/api)
  participant DB as Postgres (outbox)
  participant K as Kafka
  participant R as robot EMU/R1
  MFC->>API: POST /fleets/AMR1/legs (Idempotency-Key) C-0001 ST1 to ASRS1-IN1
  API->>DB: one unit: leg QUEUED, schedule assigns R1, reserve base, LegAssigned row
  API-->>MFC: 202 Leg (ASSIGNED), Location
  API->>R: order leg-... (base + horizon), after commit
  DB-->>K: relay: LegAssigned
  K-->>MFC: LegAssigned
  R->>API: state (orderId, orderUpdateId shown: acknowledged)
  API->>R: order update (base extended, orderUpdateId + 1)
  R->>API: state (pick FINISHED at ST1)
  API->>DB: leg PICKED_UP, ContainerPickedUp row
  DB-->>K: ContainerPickedUp
  K-->>MFC: ContainerPickedUp
  R->>API: state (drop FINISHED at ASRS1-IN1)
  API->>DB: leg DONE, release, LegCompleted row (+ FleetCapacityChanged on a count change)
  DB-->>K: LegCompleted
  K-->>MFC: LegCompleted
  API->>R: order PARK mission to the nearest free parking node (the robot stands on a port)
```

Each arrow into the API is one fleet unit of work; each arrow to the robot is sent from the after-commit hook of the
unit that queued it, so a rolled-back write sends nothing.

## The wait at an area

A traffic area with a robot limit admits a robot only while fewer than the limit hold an element of it, and a
closing area admits nobody from outside (ADR 0007 decision 5). The same admission rule answers
`FleetMap.Reserve` and the advisory window, so the window stops a base before the area's first element and the
robot waits at the end of its base, as it does for a node held by another robot:

```mermaid
sequenceDiagram
  autonumber
  participant R as robot EMU/R3 (outside the area)
  participant API as amr-fleet-control (cmd/api)
  participant FM as FleetMap (reservations)
  R->>API: state (reached N0, the node before the area)
  API->>FM: window: next node M1 lies in the area; Refused(R3, M1)?
  FM-->>API: refused: blocker = first robot inside by key (full area) or area:<areaId> (closing)
  API->>DB: wait of R3: node M1, blocker, since now (the base is not extended)
  Note over R,API: no order: the robot keeps its base; a wait for an area closes no wait-for cycle
  R->>API: state of a robot that left the area (or the area reopened)
  API->>FM: window: M1 admitted; Reserve the stretch
  API->>R: order update (base extended into the area, orderUpdateId + 1); the wait clears
```

Routes and targets consult the rule too: a robot never plans through an area it may not enter (unless it is
inside it, on its way out), and no parking node and no charger inside a closing area is offered as a target.

## An area closes

A closure request only records the closure as `CLEARING`; every later unit of work applies it to the fleet map, so
the tick that follows keeps outsiders out and drains the robots inside:

```mermaid
sequenceDiagram
  autonumber
  participant M as material-flow-control
  participant API as amr-fleet-control (cmd/api)
  participant DB as database (area_closures, fleet row, outbox)
  M->>API: RequestClosure(closure id, area, reason)
  API->>DB: closure CLEARING (nothing raised)
  Note over API: every next unit loads the rows and tells the fleet map: the area is closing
  API->>API: tick: schedule (a robot parked in the area is sent to a parking outside; queued legs touching it wait)
  API->>API: tick: clearance (nobody inside: CLOSED; robots inside after the timeout: stall, once)
  API->>DB: closure row, then the fact in the outbox (TrafficAreaClosed / TrafficAreaClearanceStalled)
  M->>API: ReopenClosure(closure id)
  API->>DB: TrafficAreaReopened first, then the schedule releases the waiting legs in the same unit
```

## The failure path

| Failure | Detected | Outcome |
| --- | --- | --- |
| Robot refuses the order | a rise of `VALIDATION_FAILURE` / `INVALID_ORDER` in its `state` while unacknowledged, or `ORDER_RESEND_LIMIT` resends without acknowledgement | `LegFailed` `ORDER_REJECTED`, `robot_error` = the rejection type |
| Nothing to pick / drop | the `pick` / `drop` action FAILED | `LegFailed` `PICK_FAILED` / `DROP_FAILED`, `robot_error` (e.g. `LOAD_NOT_AVAILABLE`); `cancelOrder` |
| Fatal robot error | a `FATAL` error in its `state` | `LegFailed` `ROBOT_FAULT`; `cancelOrder` |
| Blocked robot | `HELD` longer than `ROBOT_BLOCKED_TIMEOUT_SECONDS` (tick) | `LegFailed` `ROBOT_BLOCKED`, `robot_error` = the blocking error; `cancelOrder` |
| Deadlock | a wait-for cycle older than `DEADLOCK_TIMEOUT_SECONDS` (after `DeadlockDetected` and a re-route attempt) | the youngest leg `LegFailed` `ROBOT_BLOCKED`; `cancelOrder` frees its base |
| Robot gone | `STOPPED` longer than `ROBOT_OFFLINE_TIMEOUT_SECONDS` (tick) | `LegFailed` `ROBOT_OFFLINE` |
| Map retired | at boot, the leg's map version is not the loaded one | `LegFailed` `MAP_VERSION_RETIRED` |

`container_on_robot` tells material-flow-control whether the container was already on the robot (it failed after
`PICKED_UP`). amr-fleet-control never retries a failed leg with another robot (decision D4): material-flow-control
decides whether to request a new leg.
