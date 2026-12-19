# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzLoadMap` | `internal/config` | FuzzLoadMap: any bytes in AMR_MAP_FILE either load into a map the fleet can drive or are refused with an error; never a panic. An accepted map has nodes, every node is reachable from every other (the map is connected, ADR 0002 / p |
| `FuzzDecodeState` | `internal/adapters/vda5050` | FuzzDecodeState: any bytes on the state topic either decode into a report of a valid robot (version 3.0.0, non-empty id, battery clamped to 0-100) or are rejected as ErrInvalidMessage; never a panic. |
| `FuzzDecodeConnection` | `internal/adapters/vda5050` | FuzzDecodeConnection: accepted only with one of the three VDA 5050 connection states. |
| `FuzzDecodeFactsheet` | `internal/adapters/vda5050` | FuzzDecodeFactsheet: any bytes decode or are rejected as ErrInvalidMessage; never a panic. |
| `FuzzParseTopic` | `internal/adapters/vda5050` | FuzzParseTopic: a topic that parses is exactly the one Topic builds back (Parse(Build(x)) == x), with no empty segment; everything else is refused without a panic. |
| `FuzzDecode` | `internal/adapters/kafka/cloudevents` | FuzzDecode: any Kafka value either is a valid CloudEvents 1.0 event or is rejected as ErrNotCloudEvent (deterministic, a consumer DLQs it); never a panic and never another error. |
| `FuzzNewDecodeRoundTrip` | `internal/adapters/kafka/cloudevents` | FuzzNewDecodeRoundTrip: every event New builds decodes back with the same id, type, subject and time (the encode/decode pair is lossless on the context attributes). |
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/a2a` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzSkillRequestText` | `internal/adapters/inbound/a2a` | FuzzSkillRequestText: any text a caller sends as the skill request yields exactly one agent message with a well-formed envelope (a problem with a slug and a 4xx/5xx status, or data); never a panic, never an error event. |
| `FuzzSkillRequestFields` | `internal/adapters/inbound/a2a` | FuzzSkillRequestFields: an id the card does not offer is unknown-skill whatever the arguments; an offered skill without a fleetId is invalid-argument; the answer's skill echoes the request. |
| `FuzzParseFleetURI` | `internal/adapters/inbound/mcp` | FuzzParseFleetURI: a URI that parses is the prefix plus exactly one non-empty segment (so the id round-trips: prefix + id == uri); anything else is refused; never a panic. |
| `FuzzDecodeJSONAcceptsOnlyOneJSONValue` | `internal/adapters/inbound/http` | FuzzDecodeJSONAcceptsOnlyOneJSONValue: any request body either decodes or is rejected; an accepted body is exactly one JSON value (trailing data, including a stray closing bracket, is never accepted). |
| `FuzzDispatchRawMessage` | `internal/adapters/mqtt` | FuzzDispatchRawMessage: whatever a robot (or anything on the broker) publishes, the worker's dispatch neither panics nor applies a message to another robot than its topic names: every message the uplink receives carries the topic' |
| `FuzzParseKey` | `internal/domain/robot` | FuzzParseKey: a key that parses is "<manufacturer>/<serialNumber>" exactly (Key(ParseKey(k)) == k, no slash inside either part); everything else is ErrInvalidRobot; never a panic. |
| `FuzzKeyParseRoundTrip` | `internal/domain/robot` | FuzzKeyParseRoundTrip: Parse(Key(id)) == id for every id robot.New accepts (the key is injective because a slash is refused in both parts). |
| `FuzzParseConnection` | `internal/domain/robot` | FuzzParseConnection: exactly the three VDA 5050 values are accepted, and an accepted value is returned unchanged. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestPlanChainsTargetsInOrderProp` | `internal/domain/dispatch` | TestPlanChainsTargetsInOrderProp: for any start and targets on the floor, the plan starts at start, every step is joined to the previous one by an edge of the map, each target's action sits on a step at its node, the targets are r |
| `TestWindowReleasesOnlyFreeElementsProp` | `internal/domain/dispatch` | TestWindowReleasesOnlyFreeElementsProp: the released end never moves back or past reached+ahead / the last step; every step it releases is free or the robot's own; and when it stops early it names the robot that holds the next nod |
| `TestMissionModelProp` (+`Coverage`) | `internal/domain/mission` | Random commands, valid and invalid, against a leg or an internal CHARGE / PARK run follow the documented lifecycle; refusals name their error and change nothing; every event carries the model's fields; the order bookkeeping follows the model's own counters (wave 2: replaces `TestLegLifecycleMatchesTheModelProp`). |
| `TestNextPublishesExactlyOnChangeProp` | `internal/domain/capacity` | TestNextPublishesExactlyOnChangeProp: the first snapshot is always published; a later one is published iff a count differs (the time alone never publishes), and a published event carries the new snapshot. |
| `TestRouteIsAShortestWalkProp` | `internal/domain/fleetmap` | TestRouteIsAShortestWalkProp: on any connected map the route is a walk of the map whose length is the minimum (checked against Floyd-Warshall), is the same length both ways, and an avoided node is never crossed while the route is  |
| `TestFleetMapReservationsMatchTheModelProp` | `internal/domain/fleetmap` | TestFleetMapReservationsMatchTheModelProp: random Reserve / Retain / ReleaseRobot / Occupy / wait / closing commands (valid and invalid arguments) keep the aggregate equal to a two-map reference model; a refused Reserve changes no |
| `TestAreaClosureModelProp` (+`Coverage`) | `internal/domain/closure` | Request / Cleared / Revert / Reopen / Stall with invalid arguments, zero times and every status keep the AreaClosure equal to a record model (ADR 0008); every fact carries the model's fields; `Rehydrate(State())` is the same closure. |
| `TestRobotModelProp` (+`Coverage`) | `internal/domain/robot` | Connection, state, factsheet, stale, assign, release, await and stopCharging commands keep the Robot equal to a model of decision D12; ErrBusy / ErrInvalidRobot leave it unchanged; RobotStateChanged exactly when the state or the connection moves; the fleet policies answer like the model. |
| `TestComputeCountsAreAdditiveAndBoundedProp` | `internal/domain/capacity` | Compute is a bounded, additive (`Compute(a++b) = Compute(a) + Compute(b)`), order-independent count; internal runs are never capacity. |
| `TestChooseIsTheLinearScanOracleProp` | `internal/domain/dispatch` | Choose equals a naive scan of decision D6 (shortest, fullest, lowest key) with per-robot avoid sets, and ignores the candidate order. |
| `TestNearestFreeIsTheLinearScanOracleProp` | `internal/domain/dispatch` | NearestFree is the lowest id among the shortest free nodes of the kind that avoid the set (D10, D11). |
| `TestServiceModelProp` (+`Coverage`) | `internal/adapters/inbound/http` | The REST adapter, its Idempotency-Key middleware, the use cases and the memory adapters against a model of legs, closures, stored answers and CloudEvents (see "Model-based coverage"). |

## Model-based coverage (wave 2)

Fleet rule `property-and-fuzz-testing.md` section 1 classes. Every class-A package has a model-based rapid test with an
independent model, illegal commands (`errors.Is` plus unchanged state and no event), postconditions on every return, error and
event, an invariant action (`Rehydrate(State())` round trip where the aggregate has one) and a generator-coverage twin
(`TestXxxPropCoverage`: every action ran and every non-initial state was reached at rapid's default 100 checks, which is what
gremlins runs; each twin was run 200 to 2000 times with `-count`). Helper: `model_coverage_test.go` in each package.

| Package | Class | Tests |
|---|---|---|
| `internal/domain/mission` | A: `Mission` (leg QUEUED -> ASSIGNED -> PICKED_UP -> DONE / FAILED, CANCEL_REQUESTED -> CANCELLED; internal CHARGE / PARK ASSIGNED -> DONE / FAILED) | `TestMissionModelProp` (+`Coverage`), upgraded |
| `internal/domain/fleetmap` | A: `FleetMap` (reservations, waits, closing areas, deadlocks); B: `Map` (`New`, `Route`, `Nearest`) | `TestFleetMapReservationsMatchTheModelProp` (+`Coverage`), upgraded; `TestRouteIsAShortestWalkProp` |
| `internal/domain/robot` | A: `Robot` (PackML STOPPED / IDLE / EXECUTE / SUSPENDED / HELD); D: `ParseKey`, `ParseConnection` | `TestRobotModelProp` (+`Coverage`), new; the three fuzz targets |
| `internal/domain/closure` | A: `AreaClosure` (OPEN -> CLEARING -> CLOSED -> CLEARING, reopen to OPEN, stall) | `TestAreaClosureModelProp` (+`Coverage`), new |
| `internal/domain/capacity` | B: `Compute`, `Next` (pure) | `TestNextPublishesExactlyOnChangeProp`; `TestComputeCountsAreAdditiveAndBoundedProp`, new |
| `internal/domain/dispatch` | B: `Choose`, `Plan`, `Window`, `NearestFree` (pure policies) | `TestPlanChainsTargetsInOrderProp`, `TestWindowReleasesOnlyFreeElementsProp`; `TestChooseIsTheLinearScanOracleProp`, `TestNearestFreeIsTheLinearScanOracleProp`, new |
| `internal/application/usecases` (`Service`) | application layer | `TestServiceModelProp` (+`Coverage`) in `internal/adapters/inbound/http`, new |

No class C: the read side (`queries.go`) builds its views from the repositories on every read and no projector consumes events,
so there is no replay to test. No class E package.

What wave 2 added to the wave-1 model tests:
- `mission`: the model keeps its own route, released base, orderStart, orderUpdateId, sent / resend / seen counters, times and
  reason (wave 1 read them back from `State()`); every event is compared field by field (wave 1 checked the type only); the
  internal CHARGE / PARK runs (refused Assign / PickUp / RequestCancel / ConfirmCancel, silent Complete and Fail); `AssignSeq`,
  `Targets`, `ActionID`, `CancelActionID`; the caller's route copy. The harness is an explicit 5-80 step loop over a weighted
  menu with an `advance` command that runs the real next happy-path command: under `t.Repeat` over 14 uniform commands a cancel
  or a failure ended most legs before the pick-up, so PICKED_UP and CANCEL_REQUESTED were rarely reached.
- `fleetmap`: `DetectDeadlocks` against an independent cycle model (follow the blockers until the walk returns), with the
  events' robots, nodes and minted ids, and a dissolved cycle reported again; `CycleSince`; the persisted deadlock keys; an
  observe command for `Refused`, `HoldsAny`, `Held` and `Closing`; the coverage twin.

`TestServiceModelProp`: the Idempotency-Key guard lives in the REST middleware, so the application model test drives the real
router with `httptest.NewRecorder`. Commands: legs (accepted, `container-busy`, `area-closed`, `unknown-handoff-point`,
`invalid-parameter`), cancellations (`leg-not-found`, `leg-ended`), area closures (no-op repeat, `area-already-closing`, a
reopened id, an id of another area, `area-not-found`), reopenings, the tick (CLEARING -> CLOSED with nobody inside), a replay of
any earlier request, another request under an earlier key, and a missing key. A stored answer (2xx or FINAL) replays byte for
byte with `Idempotency-Replayed: true` and no new event; a RETRYABLE refusal releases its key, so its replay runs again against
the current state; another request under a stored key is `idempotency-key-reused`. The committed events go through the
production `events.Sink` and `cloudevents.Decode`: type, subject and count match the model on both topics, the two rows of an
event share one id, and `FleetCapacityChanged` carries the model's queued-leg count. The three robots are online but off the
map, so no leg is ever assigned: assignment, driving and the robot side stay with the use-case example tests and BDD.

Hand mutations (fleet rule section 6; `go test -overlay`, the worktree untouched): 30 mutants, each a guard or a field gremlins
does not generate or a wiring step outside the gremlins packages, each failing its property with a shrunk counterexample. The
reopened-id refusal, the revert's new CLEARING period, the once-per-period stall, a non-UTC event time, unsorted robots inside
(closure); HELD before SUSPENDED, the stopCharging reset, FAILED clearing an awaited action, the HELD period start, duplicate
error types (robot); the kept base step of a re-route, the cancel's send time, the container on the robot of a failure, the
resend reset of an extension, LegCompleted's robot time, a leg completed from ASSIGNED (mission); deadlocks never forgotten, a
cycle reported twice, a closing area admitting outsiders, `CycleSince` taking the first wait, an unknown area closing
(fleetmap); internal runs counted as capacity; the avoid set and the key tie of Choose, a busy node chosen by NearestFree; the
`Idempotency-Replayed` header, the RETRYABLE key release, the closing-area check of the drop point, the LegFailed of a
cancellation and the TrafficAreaReopened of a reopening (application). One more was equivalent: `since` keeping a non-zero time
whatever the previous state (`case !kept.IsZero()`), because a HELD / STOPPED time is zero outside its state (the robot model's
invariant asserts it), so no command can tell.

Model finding (test side, no product change): a CHARGE run whose released base already ends on the charger cannot take a detour
(the charge must stay on the last step); the model now predicts that refusal.

## Not covered, and why

- No Kafka consumer exists in this context (it only publishes through the outbox), so there is no `FuzzConsumers...` target; the inbound
  message path is MQTT and is covered by `FuzzDispatchRawMessage` plus the three VDA 5050 decoders.
- MCP tool arguments are decoded by the go-sdk from the declared input structs (no hand-written decoder here); the fuzzable hand-written
  MCP parser, `parseFleetURI`, is covered. The A2A skill path is fuzzed end to end through the executor.
- Every stateful aggregate has a model test since wave 2 ("Model-based coverage"). Postgres, MQTT broker and Kafka behaviour:
  integration tests (testcontainers).
- No validation of `HTTP` pagination or idempotency-key helpers: this repo has no `page` package and no `validIdempotencyKey`.

## Mutation checks

Each property was verified by breaking the code under test (25 mutants on the domain, 9 on the decoders/parsers), seeing it fail, and
reverting: e.g. `Extend` accepting the same end, `Reroute` not bumping the update id, `Fail` accepting any reason, `Progress` moving back,
`Reserve` committing before it checks, `Retain`/`ReleaseRobot` keeping state, the area limit off by one, a closing area admitting everyone,
`Route` ignoring `avoid` or taking a longer path, `Plan` dropping actions, `Window` ignoring holders, `SameCounts` comparing the time, the
VDA 5050 battery clamp, `ParseTopic` accepting extra segments, the CloudEvents specversion check, the topic/header robot check in the MQTT link
and the map connectivity check.

## Findings

- `decodeJSON` (REST) accepted a body with a stray closing bracket (`{}}`): `dec.More()` is false before `}` and `]`. Fixed (second token must be
  EOF); the seed is in `FuzzDecodeJSONAcceptsOnlyOneJSONValue`. The A2A `decodeStrict` of this repo already used the EOF form.

## Observations (no behaviour changed; for the owner)

- `a2a.decodeStrict` panics when `dst` is not a pointer to a struct (`exactKeys` calls `reflect.Type.NumField`). Unreachable today: both callers
  pass `*args` / `*skillRequest`. The generated fuzz target therefore decodes into `args`, not `map[string]any`.
- `cloudevents.New` accepts attribute strings with edge whitespace (id, entity, event name, subject) and a whitespace-only subject; the SDK
  trims them on the wire (a blank subject disappears), so `Decode(New(x))` is not identical for such input. Real ids, types and subjects are
  never padded (leg ids, robot keys), so `FuzzNewDecodeRoundTrip` skips padded/invalid-UTF-8 strings.
- `mission.Assign` does not reset `Resends` (`setRoute` resets the order fields, not the resend count), so a queued leg on which
  `Resent` was called keeps the count once assigned. Unreachable today (the tick resends only sent orders of active missions);
  the model pins the current behaviour.
- Admission order (`admission.go`): a closing area admits its listed insiders regardless of `MaxRobots`, and `Occupy` bypasses admission by
  design; the model test therefore only asserts the robot limit while neither has happened.

- cloudevents.Decode tolerates member order and numbers beyond float64 inside `data` (harness-template decision 0003): the SDK failed the envelope, dropped the members after `data` or cut `data` short, so a valid event was rejected as not-a-CloudEvent. `cloudevents_order_test.go` pins it.
