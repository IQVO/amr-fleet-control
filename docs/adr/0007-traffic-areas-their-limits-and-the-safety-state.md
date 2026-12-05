# 7. Traffic areas, their limits and the safety state

Status: Accepted (2026-12-03). This ADR lands with the map model (decisions 1, 3 and 4: the areas, their
limits and the file decoder); the safety state (decision 8) and the fleet view's areas landed with the change
that listed them. The admission rule (decisions 5 to 7) landed with the change after that: `FleetMap.Reserve`
enforces it, and the advisory window, route planning and target selection consult it. The area closures are
ADR 0008.

## Decisions

1. **Traffic areas are map data, not robot data.** A traffic area is a named, disjoint set of nodes and edges
   of one map version with a kind (`ROBOT_ONLY`: a person enters only under an area restriction; `SHARED`:
   people and robots share it under limits), an optional speed limit and an optional robot limit. It is not
   called a zone: Zone is facility-layout's word, and a VDA 5050 zone is a different thing.
2. **Enforcement is by reservation, not by VDA 5050 zone sets.** VDA 5050 v3 sends zones on the `zoneSet`
   topic for freely navigating robots (spec §6.4, §7.6); this context guides robots by nodes and edges, and
   equipment-emulator implements no `zoneSet` (its `docs/vda5050-subset.md` lists zones under "Not
   implemented"), so no robot side could honour one. An area binds the fleet controller's own
   reservations; a robot only ever sees a released base and an edge `maxSpeed`.
3. **The map file carries areas.** An `areas:` block lists each area with its `id`, `kind`, `nodes`,
   optional `edges`, optional `maxSpeed` (m/s) and optional `maxRobots`. Areas are versioned with the map and
   pinned to every mission like every other map element (canvas decision D14). `fleetmap.New` validates them at load, each
   rule a distinct error wrapped with `ErrInvalidMap` and naming the area and the offending id: an empty or a
   duplicate id; an id outside `[A-Z0-9_]+`; an unknown kind; no nodes; an unknown node id; an unknown edge id;
   an edge of the area with an end node outside the area; a node or an edge in two areas (areas are disjoint);
   a negative or a non-finite `maxSpeed`; a negative `maxRobots`. `maxSpeed` 0 or absent means no limit, and so
   does `maxRobots` 0 or absent. The file decoder refuses a `maxRobots` that is not an integer (a fractional
   part, not a number, infinite or beyond int32) as a parse error, before `fleetmap.New` runs.
4. **An area's speed limit is baked into its edges.** After validation, every edge of an area with a non-zero
   `maxSpeed` stores `min(non-zero(edge.MaxSpeed), area.MaxSpeed)`: an edge's own 0 means "no limit", so the
   area's limit applies alone, and an edge slower than its area keeps its own. The stored value is what the
   VDA 5050 order carries (`usecases.buildOrder` reads `Map.Edge`); the codec does not change. The emulator's
   robots obey an edge `maxSpeed` (equipment-emulator `internal/domain/robot/robot.go:84-87`), so no
   robot-side change is needed.
5. **An area's robot limit and a closing area are enforced by FleetMap's admission rule**, the same rule the
   advisory window (`dispatch.Window`) consults, and route planning and target selection with it. The
   rule, in this order: (1) the element is in a closing area (CLEARING or CLOSED): allowed only if the robot
   holds an element of that area or is in that area's insiders, otherwise refused with `ErrAreaClosed` and
   blocker `area:<areaId>`; (2) else the element is in an area with `MaxRobots > 0`: allowed only if the robot
   holds an element of that area or fewer than `MaxRobots` robots do, otherwise refused with `ErrAreaFull` and
   blocker the first robot inside; (3) else allowed. `FleetMap.Reserve` wraps both errors with the area id;
   `State()` and its JSON keys do not change. `FleetMap.Reserve` enforces the rule, and the advisory window,
   route planning and target selection consult the same answer; the closure entity is ADR 0008.
6. **Draining is "inside".** A robot that is inside an area (it holds an element of the area or reports
   standing on a node of it) may keep moving inside a closing area until it is outside. No permit is
   stored: the predicate is recomputed from the reservations and the robot's reported node on every reserve.
7. **The blocker of a full area is the first robot inside by key.** No "entered at" is recorded: a
   robot refused by a full area waits for the lowest-keyed robot inside, and a robot refused by a closing area
   waits for `area:<areaId>`, which is not a robot, so no wait-for cycle can pass through it.
8. **The robot's safety state is a fact.** `DecodeState` maps `safetyState.fieldViolation: true` to a CRITICAL
   robot error of type `SAFETY_FIELD_VIOLATION`, and `activeEmergencyStop` other than `NONE` to
   `EMERGENCY_STOP`. `Report.Blocking`, the HELD state and `ROBOT_BLOCKED_TIMEOUT_SECONDS` apply
   unchanged; the robot `Report` struct does not change; `error_types` is an open string array in the
   AsyncAPI, the OpenAPI, the MCP tools and the A2A skills, so no contract changes.
9. **Non-goal.** None of this is a safety function. A person is protected by the robot's own safety-rated
   scanner and stop circuit. "Area cleared" means the fleet controller holds no reservation there and sends
   no robot there.

## Known limits

- The example floor (`config/map.example.yaml`) carries no area until the release after this one: ArgoCD
  renders the chart on develop, so an `areas:` block there would reach the OLD image deployed on k3s, which
  refuses an unknown map key and cannot boot. Tests use their own maps.
- `FleetMap.State` does not record areas: they are immutable map data, pinned to the map version like the
  nodes and the edges. Only closures are runtime state.
- A map version change drops every closure whose area id no longer exists. ADR 0008 fixes the rule.
- The admission rule stops a robot at an area's boundary; it does not decide whether a leg should exist. A leg
  whose pickup or drop lies in a closing area is not refused at request time: when a robot can plan it, the leg is
  assigned and the robot waits at the area's boundary for `area:<areaId>` until the area reopens; otherwise it
  stays `QUEUED`. The refusal of such a leg at request time belongs to the closures.
- Assignment chooses the robot with the shortest route to the pickup and then plans the whole leg. When that
  robot cannot plan from the pickup to the drop because the route crosses an area it may not enter, the next
  nearest robot that can plan it takes the leg; the leg stays `QUEUED` only when no robot can plan it. A leg whose
  pickup is the first node of a full area is assigned with an empty base: the robot waits outside until the area
  has room.
- Where a robot stands is a fact, not a request: a robot reported on a node of a full or a closing area holds that
  node (`FleetMap.Occupy`) although the rule would not have let it reserve it. The area then holds more robots
  than its limit until one leaves, and nobody else is sent onto that node.
- A robot listed as an insider of a closing area is admitted even when the area is also full: the closing step of
  the rule answers first.
- A robot refused at a full area waits for the first robot inside by key. The wait graph over-approximates: if that
  robot itself waits for a node the outsider holds while another robot inside is free to leave, the cycle is
  reported as a deadlock, and after `DEADLOCK_TIMEOUT` the youngest mission can be failed. No cycle passes through
  `area:<areaId>`, which is not a robot.
