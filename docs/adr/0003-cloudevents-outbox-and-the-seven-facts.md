# 0003. CloudEvents through a transactional outbox: the seven facts

Date: 2026-11-20

## Status

Accepted

## Context

material-flow-control drives every leg from amr-fleet-control's facts (WCS context map relationship 4,
"progress on events"), exception-management opens cases from `DeadlockDetected` and `LegFailed` with reason
`ROBOT_BLOCKED` (context page, Outbound), and the fleet's Event Standard fixes the envelope.

## Decision

1. Seven facts, entity = the raising aggregate: `mission` (LegAssigned, ContainerPickedUp, LegCompleted,
   LegFailed; subject = leg id), `robot` (RobotStateChanged; subject `<manufacturer>/<serialNumber>`), `fleet`
   (FleetCapacityChanged; subject = fleet id), `fleetmap` (DeadlockDetected; subject = fleet id).
   `ContainerPickedUp` is added to the context page's outbound list (plan 03 Q3).
2. Every event is written in the use case's unit of work to `outbox_events`, twice: `warehouse.amr-fleet-control.events`
   and `.analytics`, one CloudEvents `id`. The relay (copied from asrs-control) sends with kafka-go `BatchTimeout`
   10 ms; the default 1 s was paid per row and stalled asrs-control's relay.
3. `time` and `*_at` are this context's clock; `robot_timestamp` is the robot's VDA 5050 header time.
4. No VDA 5050 vocabulary leaves the WCS except node ids in DeadlockDetected (subdomains rule 3).
5. amr-fleet-control consumes no Kafka topic.

### Published types

The type catalogue other contexts read (`apis/asyncapi.yaml` is the contract; the architecture sensor keeps the two equal):

| `type` | `subject` | Consumers |
| --- | --- | --- |
| `com.warehouse.wes.amr-fleet-control.mission.LegAssigned` | leg id | material-flow-control |
| `com.warehouse.wes.amr-fleet-control.mission.ContainerPickedUp` | leg id | material-flow-control |
| `com.warehouse.wes.amr-fleet-control.mission.LegCompleted` | leg id | material-flow-control |
| `com.warehouse.wes.amr-fleet-control.mission.LegFailed` | leg id | material-flow-control; exception-management (reason `ROBOT_BLOCKED`) |
| `com.warehouse.wes.amr-fleet-control.robot.RobotStateChanged` | `<manufacturer>/<serialNumber>` | none yet (material-flow-control, plan 04, skips it; designed for its capacity view) |
| `com.warehouse.wes.amr-fleet-control.fleet.FleetCapacityChanged` | fleet id | material-flow-control (capacity loop) |
| `com.warehouse.wes.amr-fleet-control.fleetmap.DeadlockDetected` | fleet id | exception-management |
| `com.warehouse.wes.amr-fleet-control.trafficarea.TrafficAreaClosed` | area id | none yet (material-flow-control area restrictions) |
| `com.warehouse.wes.amr-fleet-control.trafficarea.TrafficAreaClosureReverted` | area id | none yet (material-flow-control area restrictions) |
| `com.warehouse.wes.amr-fleet-control.trafficarea.TrafficAreaReopened` | area id | none yet (material-flow-control area restrictions) |
| `com.warehouse.wes.amr-fleet-control.trafficarea.TrafficAreaClearanceStalled` | area id | none yet (exception-management opens a case) |

## Consequences

Facts are never lost between a commit and Kafka; consumers dedupe on `id`. A new fact is a new AsyncAPI message
and golden case.

## Amendment (2026-12-03): four traffic-area facts

The area closure (ADR 0008) raises four more facts, encoded by the same outbox path and written twice (events and
analytics) under one id, so the catalogue above holds eleven types.

1. Entity `trafficarea`, raised by the area closure aggregate. The subject and the Kafka key are the area id, so every
   fact of one area lands on one partition in order: a consumer reads `TrafficAreaClosed` before
   `TrafficAreaReopened`.
2. `TrafficAreaClosed` (CLEARING to CLOSED), `TrafficAreaClosureReverted` (CLOSED to CLEARING, with the robots inside),
   `TrafficAreaReopened` (CLEARING or CLOSED to OPEN, by command) and `TrafficAreaClearanceStalled` (a CLEARING
   area still holds robots after the clearance timeout, with the robots inside). Each carries `fleet_id`, `area_id`,
   `closure_id`, `map_version` and `handoff_point_ids`, plus its own `*_at` on this context's clock. Both lists are
   arrays, never null: empty when there is nothing to list. A robot is `{manufacturer, serial_number}`, as everywhere
   else.
3. No consumer declares these types yet. Each message carries `x-no-consumer-reason`: material-flow-control's area
   restrictions are the intended consumer of the three closure facts, exception-management of
   `TrafficAreaClearanceStalled`. The reason is deleted when the consumer declares the type.
4. Decision 4 (no VDA 5050 vocabulary leaves the WCS) is unchanged: the payloads name areas, handoff points and
   robots, no node or edge.
