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
| `TestLegLifecycleMatchesTheModelProp` | `internal/domain/mission` | TestLegLifecycleMatchesTheModelProp: random commands against a freshly accepted leg follow the documented lifecycle (QUEUED -> ASSIGNED -> PICKED_UP -> DONE, FAILED or CANCELLED via CANCEL_REQUESTED), refuse everything else withou |
| `TestNextPublishesExactlyOnChangeProp` | `internal/domain/capacity` | TestNextPublishesExactlyOnChangeProp: the first snapshot is always published; a later one is published iff a count differs (the time alone never publishes), and a published event carries the new snapshot. |
| `TestRouteIsAShortestWalkProp` | `internal/domain/fleetmap` | TestRouteIsAShortestWalkProp: on any connected map the route is a walk of the map whose length is the minimum (checked against Floyd-Warshall), is the same length both ways, and an avoided node is never crossed while the route is  |
| `TestFleetMapReservationsMatchTheModelProp` | `internal/domain/fleetmap` | TestFleetMapReservationsMatchTheModelProp: random Reserve / Retain / ReleaseRobot / Occupy / wait / closing commands (valid and invalid arguments) keep the aggregate equal to a two-map reference model; a refused Reserve changes no |

## Not covered, and why

- No Kafka consumer exists in this context (it only publishes through the outbox), so there is no `FuzzConsumers...` target; the inbound
  message path is MQTT and is covered by `FuzzDispatchRawMessage` plus the three VDA 5050 decoders.
- MCP tool arguments are decoded by the go-sdk from the declared input structs (no hand-written decoder here); the fuzzable hand-written
  MCP parser, `parseFleetURI`, is covered. The A2A skill path is fuzzed end to end through the executor.
- `robot`, `closure` and the rest of the use cases keep their example and BDD tests; the richest aggregate (`mission`) and the reservation
  aggregate (`fleetmap`) have model tests. Postgres, MQTT broker and Kafka behaviour: integration tests (testcontainers).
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
- Admission order (`admission.go`): a closing area admits its listed insiders regardless of `MaxRobots`, and `Occupy` bypasses admission by
  design; the model test therefore only asserts the robot limit while neither has happened.
