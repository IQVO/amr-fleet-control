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
  because the next element is held by another robot or lies in an area it may not enter; the blocker is that
  robot, the first robot inside a full area by key, or `area:<areaId>` for a closing area (not a robot, so it
  closes no wait-for cycle). **Deadlock** — a cycle of waits.
- **ChargingStation** — a CHARGER node. **Parking** — a PARKING node where idle robots stand.
- **Traffic area** — a named, disjoint set of nodes and edges of one map version with a kind (`ROBOT_ONLY`: a person
  enters only under an area restriction; `SHARED`: shared under limits), an optional speed limit and an optional robot
  limit; map data, not a VDA 5050 zone. **Area speed limit** — `maxSpeed` of an area, baked into its edges.
  **Area robot limit** — `maxRobots` of an area (0 = no limit).
- **Safety state** — the VDA 5050 `safetyState` of a state: a **protective field violation** (`fieldViolation`) or an
  **emergency stop** (`activeEmergencyStop` other than `NONE`) is carried into the registry as a CRITICAL robot error of
  type `SAFETY_FIELD_VIOLATION` / `EMERGENCY_STOP`, ahead of the robot's own errors, so HELD, the ROBOT_BLOCKED timeout
  and `error_types` apply unchanged (ADR 0007 decision 8). Not a safety function.
- **Inside** — a robot holds a node or an edge of an area (`FleetMap.Inside`, `FleetMap.HoldsAny`), or reports standing
  on a node of it (`usecases.inside`, the area's insiders); the fleet view lists every area with its limits and the robots
  inside it.
- **Admission rule** — one rule decides whether a robot may reserve a map element (`FleetMap.Refused`, enforced by
  `FleetMap.Reserve` with `ErrAreaClosed` / `ErrAreaFull`): an element of a closing area is allowed only to a robot
  inside it; else an element of an area with a robot limit is allowed only to a robot inside it, or while fewer than
  the limit are; else it is allowed. A robot found standing in an area holds its node anyway (`FleetMap.Occupy`), so
  an area can hold more robots than its limit until one leaves. The advisory window, route planning and target selection consult the same answer.
- **Closing area** — an area no robot may enter (`FleetMap.SetClosing`, `SetOpen`, `Closing`): only a robot inside it may
  still reserve an element of it, until it is out. Runtime state, never persisted with the reservations: the closure
  rows tell it to the fleet map at the start of every unit of work. Not a safety function.
- **Factsheet** — a robot's published capabilities (subset: series name, max speed, max load mass).

## Aggregates

- **FleetMap** (`internal/domain/fleetmap`): one map version (topology, routing, traffic areas) and its
  reservations — a node or edge is reserved by exactly one robot (inv. 2); waits and deadlock cycles. The map model
  (`Map`, immutable): nodes, undirected edges and traffic areas (ADR 0007) — a named, disjoint set of nodes and edges
  with a kind (`ROBOT_ONLY`, `SHARED`), validated at `fleetmap.New`; an area's speed limit is baked into its edges
  (the lower non-zero of the edge's own `maxSpeed` and the area's, which is what the order carries), and its robot
  limit and a closing area are enforced by the admission rule (ADR 0007 decision 5), the same answer the advisory
  window (`dispatch.Window`, through `usecases.holders`), route planning (`usecases.avoidFor`) and target selection
  consult. The closing areas are not part of the aggregate's persisted `State`.
- **Robot** (`internal/domain/robot`): one mission at a time (inv. 1); PackML state STOPPED/HELD/SUSPENDED/
  EXECUTE/IDLE; never assignable below the charge threshold (inv. 4).
- **Mission** (`internal/domain/mission`): QUEUED → ASSIGNED → PICKED_UP → DONE; any open → FAILED; QUEUED →
  CANCELLED; ASSIGNED → CANCEL_REQUESTED → CANCELLED. `orderUpdateId` only increases (inv. 3), pinned to one map
  version (inv. 5), exactly one outcome (inv. 6).
- **AreaClosure** (`internal/domain/closure`, ADR 0008): one closure per fleet and area, status OPEN → CLEARING →
  CLOSED → OPEN (`Request`, `Cleared`, `Revert`, `Reopen`, `Stall`); the same closure id requested again is a no-op,
  another id while closing is `ErrAlreadyClosing`; the id of a reopened closure, or of another area's closure, is refused. `ClearingSince` is the start of the current CLEARING period (the stall counts from it). Table `area_closures` (migration 0002), one row per fleet and
  area, loaded and saved in the fleet unit of work (only for a map with areas) before the outbox append. The robots
  inside are computed live, never stored. The aggregate returns its four facts; `RequestClosure`, `ReopenClosure` and the tick's clearance step drive it
  (`usecases`, ADR 0008 decision 10).
- Pure policies: `capacity` (snapshot), `dispatch` (robot choice, route plan, release window, nearest free node).

## Domain events

- `LegAssigned`, `ContainerPickedUp`, `LegCompleted`, `LegFailed` (mission), `RobotStateChanged` (robot),
  `FleetCapacityChanged` (fleet), `DeadlockDetected` (fleetmap); the area closure's `TrafficAreaClosed`,
  `TrafficAreaClosureReverted`, `TrafficAreaReopened`, `TrafficAreaClearanceStalled` (closure). Internal missions publish nothing.

## Key use cases (internal/application/usecases, one `Service`)

- `RequestLeg`, `CancelLeg` — REST commands; each runs in one fleet unit of work and ends with the scheduler.
- `HandleState`, `HandleConnection`, `HandleFactsheet`, `Tick` — the MQTT link's ordered worker; `Recover` — boot.
- `Leg`, `Fleet`, `Robot` — queries (REST, MCP, A2A).
