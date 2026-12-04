# Domain model: ubiquitous language, aggregates, events, use cases

## Ubiquitous Language (use these exact names)

- **Robot** — one AMR, identified by VDA 5050 `manufacturer` + `serialNumber` (`robot.ID`, key `<m>/<s>`).
- **Leg** — one transport move requested by material-flow-control: a container from one handoff point to another.
- **Mission** — this context's execution of one leg by one robot (kind LEG), or an internal CHARGE or PARK run.
- **Order** — the VDA 5050 order of one mission (`orderId` = mission id, `orderUpdateId` only increases). Inside
  this context only.
- **Node**, **Edge** — map elements; edges are undirected corridors. **HandoffPoint** — a node's public name
  (an AS/RS port or a station), the only map vocabulary material-flow-control uses.
- **Base**, **Horizon** — the released and the not yet released part of an order (VDA 5050).
- **Reservation** — a node or edge held by exactly one robot. **Wait** — a robot stopped at the end of its base
  because the next element is held by another robot. **Deadlock** — a cycle of waits.
- **ChargingStation** — a CHARGER node. **Parking** — a PARKING node where idle robots stand.
- **Traffic area** — a named, disjoint set of nodes and edges of one map version with a kind (`ROBOT_ONLY`: a person
  enters only under an area restriction; `SHARED`: shared under limits), an optional speed limit and an optional robot
  limit; map data, not a VDA 5050 zone. **Area speed limit** — `maxSpeed` of an area, baked into its edges.
  **Area robot limit** — `maxRobots` of an area (0 = no limit).
- **Safety state** — the VDA 5050 `safetyState` of a state: a **protective field violation** (`fieldViolation`) or an
  **emergency stop** (`activeEmergencyStop` other than `NONE`) is carried into the registry as a CRITICAL robot error of
  type `SAFETY_FIELD_VIOLATION` / `EMERGENCY_STOP`, ahead of the robot's own errors, so HELD, the ROBOT_BLOCKED timeout
  and `error_types` apply unchanged (ADR 0007 decision 8). Not a safety function.
- **Inside** — a robot holds a node or an edge of an area (`FleetMap.Inside`, `FleetMap.HoldsAny`); the fleet view lists
  every area with its limits and the robots inside it.
- **Factsheet** — a robot's published capabilities (subset: series name, max speed, max load mass).

## Aggregates

- **FleetMap** (`internal/domain/fleetmap`): one map version (topology, routing, traffic areas) and its
  reservations — a node or edge is reserved by exactly one robot (inv. 2); waits and deadlock cycles. The map model
  (`Map`, immutable): nodes, undirected edges and traffic areas (ADR 0007) — a named, disjoint set of nodes and edges
  with a kind (`ROBOT_ONLY`, `SHARED`), validated at `fleetmap.New`; an area's speed limit is baked into its edges
  (the lower non-zero of the edge's own `maxSpeed` and the area's, which is what the order carries), and its robot
  limit will be enforced by the admission rule (ADR 0007 decision 5, a later change of this context).
- **Robot** (`internal/domain/robot`): one mission at a time (inv. 1); PackML state STOPPED/HELD/SUSPENDED/
  EXECUTE/IDLE; never assignable below the charge threshold (inv. 4).
- **Mission** (`internal/domain/mission`): QUEUED → ASSIGNED → PICKED_UP → DONE; any open → FAILED; QUEUED →
  CANCELLED; ASSIGNED → CANCEL_REQUESTED → CANCELLED. `orderUpdateId` only increases (inv. 3), pinned to one map
  version (inv. 5), exactly one outcome (inv. 6).
- Pure policies: `capacity` (snapshot), `dispatch` (robot choice, route plan, release window, nearest free node).

## Domain events

- `LegAssigned`, `ContainerPickedUp`, `LegCompleted`, `LegFailed` (mission), `RobotStateChanged` (robot),
  `FleetCapacityChanged` (fleet), `DeadlockDetected` (fleetmap). Internal missions publish nothing.

## Key use cases (internal/application/usecases, one `Service`)

- `RequestLeg`, `CancelLeg` — REST commands; each runs in one fleet unit of work and ends with the scheduler.
- `HandleState`, `HandleConnection`, `HandleFactsheet`, `Tick` — the MQTT link's ordered worker; `Recover` — boot.
- `Leg`, `Fleet`, `Robot` — queries (REST, MCP, A2A).
