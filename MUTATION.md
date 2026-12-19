# Mutation testing: residual mutants

Gate: `.gremlins.yaml` (`efficacy: 99`, `mutant-coverage: 99`, plain numbers; gremlins fails when the measured value
is <= the threshold, so every package must measure above 99.00%). The `mutation-fast` CI job runs `gremlins unleash`
once per domain package (`./internal/domain/*/`, under `ulimit -v 4000000`); `make mutation` runs
the same per-package loop, `make mutation-full` and the weekly `mutation` job the aggregate `./internal/domain`.

Measured 2026-11-21 (Task 22; gremlins v0.6.0, `workers: 1`, `timeout-coefficient: 30`, cold test cache):

| Package | Killed | Lived | Not covered | Timed out | Efficacy | Mutator coverage |
|---|---|---|---|---|---|---|
| fleetmap | 75 | 0 | 0 | 1 | 100.00% | 100.00% |
| robot | 48 | 0 | 0 | 0 | 100.00% | 100.00% |
| mission | 115 | 1 | 0 | 0 | 99.14% | 100.00% |
| capacity | 8 | 0 | 0 | 0 | 100.00% | 100.00% |
| dispatch | 39 | 0 | 0 | 0 | 100.00% | 100.00% |
| closure | 21 | 0 | 0 | 0 | 100.00% | 100.00% |

fleetmap re-measured 2026-12-03 with the traffic areas (ADR 0007), same tool and settings, on macOS (where the
`route.go:35` loop times out instead of being killed by `ulimit -v`): 75 / 0 / 0, 1 timed out.
fleetmap and dispatch re-measured 2026-12-04 with the admission rule (ADR 0007 decision 5), same tool and
settings, on macOS: fleetmap 85 / 0 / 0, 1 timed out (the same `route.go:35` loop); dispatch 40 / 0 / 0.
The closure package (the area closure, ADR 0008) was measured 2026-12-05 with the same tool and settings: 21 / 0 / 0.
The closure package's rules were written as if-chains from the start, so no rewrite is recorded for it.

Aggregate (`make mutation-full`): 265 killed, 1 lived, 0 not covered, 1 timed out, efficacy 99.62%, mutator coverage
100.00%.

Re-measured 2026-12-19 for wave 2 (the model-based tests of every aggregate; same tool and settings, cold test cache,
per package with the RSS watchdog), before = origin/develop at `9316f99`, after = the wave-2 branch:

| Package | Class | Before (killed / lived / not covered, efficacy, coverage) | After |
|---|---|---|---|
| capacity | B | 8 / 0 / 0, 100.00%, 100.00% | 8 / 0 / 0, 100.00%, 100.00% |
| closure | A | 21 / 0 / 0, 100.00%, 100.00% | 21 / 0 / 0, 100.00%, 100.00% |
| dispatch | B | 40 / 0 / 0, 100.00%, 100.00% | 40 / 0 / 0, 100.00%, 100.00% |
| fleetmap | A | 88 / 0 / 0, 100.00%, 100.00% | 88 / 0 / 0, 100.00%, 100.00% |
| mission | A | 115 / 1 / 0, 99.14%, 100.00% | 115 / 1 / 0, 99.14%, 100.00% |
| robot | A | 48 / 0 / 0, 100.00%, 100.00% | 48 / 0 / 0, 100.00%, 100.00% |

The scores were already at the gate, so wave 2 adds no gremlins kill; what it adds is the 30 hand mutants of PBT.md
("Model-based coverage"), which gremlins v0.6 cannot generate (plain-boolean guards, removed statements, swapped fields, the
application wiring). The `mutation-fast` job and `make mutation` already loop over every domain package, so all four class-A
packages (closure, fleetmap, mission, robot) and both class-B ones are mutated on every PR; no package is left out. The one
living mutant is the equivalent `fits` boundary below; the fleetmap `route.go:35` runaway was killed by the watchdog in both runs.

Before Task 22 (feature branch at `ce33ac7`, gate dormant at 0/0): fleetmap 82.19% / 97.33%, robot 95.65% / 95.83%,
mission 88.03% / 96.69%, capacity 100% / 87.50%, dispatch 75.76% / 80.49%; aggregate 239 killed, 37 lived, 17 not
covered.

## Mutants that cannot be killed

| Package | File:line | Mutator | Why |
|---|---|---|---|
| mission | mission.go:190:26 (`fits`, leg case) | CONDITIONALS_BOUNDARY (`dr > pick` to `dr >= pick`) | Equivalent. The two differ only at `dr == pick`. `actions` records one index per action and a step carries one `Action`, so the pick and the drop never share an index; `pick >= 0` is checked first, and an absent drop is `-1`, below every `pick >= 0`. No route makes `dr == pick`, so both forms accept and refuse the same routes. The comparison stays: it is the "drop after the pick" rule. |
| fleetmap | admission.go `refusal` (`!in` of `!in \|\| f.HoldsAny(...)`) | CONDITIONALS_NEGATION | Equivalent. An element in no area yields the zero Area, which has no robot limit and no closing entry, so the rule allows it either way; the operand is kept because the rule reads in the contract's order. gremlins v0.6 does not generate it (a plain boolean). |
| usecases | area_planning.go `holders` (the edge function) | (by hand) | Equivalent. An element of an area has both ends in it and the window asks the node first, so the edge answer is never the deciding one. |

## Timed out (counted by neither efficacy nor coverage)

| Package | File:line | Mutator | Note |
|---|---|---|---|
| fleetmap | route.go:35:10 (`Route`) | CONDITIONALS_NEGATION (`cur == to` to `cur != to`) | The search stops at `from`, so `rebuild` walks a missing predecessor chain and appends without bound. macOS cannot apply `ulimit -v`: in the per-package run above an RSS watchdog killed the test binary at 2 GB (the stand-in for CI's cap), so it counts KILLED; in the local aggregate run, without the watchdog, gremlins timed it out. Both CI mutation jobs run under `ulimit -v 4000000`, where it dies "out of memory" and counts KILLED, so CI's counts can exceed the local ones by this mutant. |

## Rewritten so an equivalent mutant cannot exist

Behaviour-preserving rewrites (own `refactor(...)` commits, existing tests unchanged):

| Package | Where | Before | After | Why the old mutant was equivalent |
|---|---|---|---|---|
| fleetmap | map.go `New` adjacency sort | `sort.Slice(..., links[i].to < links[j].to)` | `slices.SortFunc(..., strings.Compare(a.to, b.to))` | No two edges join the same pair, so neighbour ids are unique: `<` and `<=` sort alike. |
| fleetmap | map.go `pairKey` | `if a > b { a, b = b, a }` | `[2]string{min(a, b), max(a, b)}` | `a == b` (a loop) is refused before; the negated swap normalised every pair the other way round, equally unique. |
| fleetmap | route.go `rebuild` | hand-written `reverse` (`i < j`) | `slices.Reverse` | `i <= j` swapped the middle element with itself. |
| fleetmap | route.go `closest` | map-order walk, `... \|\| (abs(d - best) <= eps && n < best)` | ids visited in order; a later id wins only when nearer by more than eps | Map keys are unique, so `n < best` and `n <= best` chose alike. Differential probe over 200000 inputs whose within-eps classes are transitive: identical answers. On a non-transitive chain the old walk depended on Go's map order; the new one is deterministic. |
| fleetmap | area.go `checkArea` | tagless `switch` over the seven area rules | if-chain, same order and messages | Go's cover opens no block on a case's condition: 8 mutants were NOT COVERED although every rule had its own killing test. |
| fleetmap | area.go `bakeSpeed` | `limit > 0 && (e.MaxSpeed == 0 || limit < e.MaxSpeed)` | return on `limit <= 0`, then `min(limit, e.MaxSpeed)` when the edge has a limit | At `limit == e.MaxSpeed` the `<=` mutant stored the same value. |
| fleetmap | deadlock.go `Cycles` order | `sort.Slice(..., out[i][0] < out[j][0])` | `slices.SortFunc(..., strings.Compare(a[0], b[0]))` | A robot waits on one blocker, so it is in one cycle at most: first keys are unique. |
| dispatch | dispatch.go `better` | tagless `switch`, `case c.Battery != best.Battery: return c.Battery > best.Battery`, `c.Robot.Key() < best.Robot.Key()` | if-chain, battery compared both ways, `strings.Compare(...) == -1` | The `!=` guard hid the `>=` mutant; candidate keys are unique. |
| dispatch | dispatch.go `Window` | `if limit > len(route)-1 { limit = len(route) - 1 }` | `min(reached+ahead, len(route)-1)` | At equality the `>=` mutant assigned the same value. |
| mission | transitions.go `Seen`, `Progress` | `if x > cur { cur = x }` | `cur = max(cur, x)` | At equality the `>=` mutant assigned the same value. |

Go's cover tool does not instrument the `case` expressions of a tagless `switch`, so their mutants were NOT COVERED
although every arm is tested. These became if-chains (tests unchanged) and are now covered and killed:
`robot.derive`, `capacity.Compute` (leg counts), `mission.Complete`, `dispatch.better` (15 NOT COVERED mutants
before, 0 after; the other 2 NOT COVERED were the `Cycles` comparator, first called by the two-cycle carry test).

## What gremlins v0.6 does not mutate

`CONDITIONALS_NEGATION` is generated only for a condition that contains a comparison (`==`, `!=`, `<` ...). A guard
on a plain boolean value gets no mutant: `if ok {`, `if !m[key] {`, `if v, ok := m[key]; ok {`, `if in || f(x) {`. Such
a guard is therefore never reported, neither killed nor lived, and its test has to be proven by hand (mutate the
condition locally, run the package, restore). The admission rule has four of them (the closing-area lookup, its
insiders, the unknown-area guard of `SetClosing`, and the "in no area or already inside" guard of `refusal`) and
`dispatch.avoidSet` one (its nil `avoidFor`); each was mutated by hand for its change and every mutation failed a
test.

gremlins is not run on `internal/application/usecases`. The area wiring there is proven by hand mutants, each of which fails
a named test: `reroute` ignoring `avoidFor`; `serve` ranking, planning or giving up without the robot's avoid set or on the
first robot that cannot plan; `serve` working on a clone of the candidates (not the caller's slice); `chargeAll` and `parkAll` choosing a target or planning a route without the avoid set; `hold`
reserving by asking again instead of `Occupy`.

The closure loading and saving of the unit of work (`unit_closures.go`, the call in `fleet.go`) is proven the same way: a swallowed
`List` or `Save` error, the flush skipped when the unit raised no event, a flush that stops after the first closure or runs
in map order, and a `List` or `Save` called with another context than the unit's each fail a named test.

The area closures of the unit of work (`unit_closures.go`, `closures.go`, `area_clearance.go`, the closing hold in `traffic.go`,
the refusal in `legs.go`, `closureView`) are proven by 62 hand mutants, each failing a named test (`closures_*_test.go`,
`area_clearance_test.go`, and the config tests of `cmd/api`): the apply step (a CLOSED row ignored, an OPEN row applied,
only the first row, no insiders, every inside robot as insider, no application at load, a missing-area report on every
unit), the reopening (without the apply, without the schedule, the fact after the schedule's, matching by area id, an
unknown id answering a view, an OPEN closure touched, no state change), the request (touching on every call, ignoring the
id, no area check, another area's handoffs or a constant map version, a swallowed aggregate error, no other-area id check,
no empty-id guard, the replay view without the robots), who is inside (holders only, node only, reversed), the stall (`>=`,
a fixed timeout, Stall before Cleared, counted from the request), the touch rules (Cleared not saved, a no-op saved), the
robots named by a revert (another area's), the loop (stops at the first closure, reverse order, handles OPEN rows, skips the
area-in-map check, never or always reverts), the drain (a parked robot of a closing area kept, every parked robot or charger
moved, the charger case alone), the hold (pickup only, drop only, `break` for `continue`, the hold after the assignment),
the refusal (pickup only, drop only, after the insert, after the fleet-unavailable check, without `%w`), the config
(default, variable name, `Validate`), the view (`RobotsInside` nil when OPEN), the rows of the fleet (listed for another
fleet, a closure built for another fleet) and the flush order (after the append, before the fleet row). The tick's
one-change-per-closure rule has no mutant: the three transitions have exclusive preconditions and one dispatch, so a
second change in one tick cannot be written. The hold sits in the loop guard of `assignAll` and `serve` has no side
effect, so a hold after `serve` is the same program.

The closure package's reopened-id refusal and its `ClearingSince` are proven by gremlins (21 killed, 0 lived). The refusal
sits after the status checks, so it needs no status condition of its own and no equivalent mutant exists.

## Boundary tests with exact floats

`fleetmap` and `dispatch` treat distances within `1e-9` as equal. Their boundary mutants (`<` vs `<=` at exactly
`x - 1e-9`) are killed by tests that place nodes on axis-aligned edges, where `math.Hypot(x, 0)` is exact, and compute
the boundary with the tolerance held in a `float64` variable: Go evaluates constant expressions exactly, so a
constant `2 - 1e-9` can round differently from the code's run-time `bestLen - eps`.
