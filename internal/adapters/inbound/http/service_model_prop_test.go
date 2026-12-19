package http_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	ahttp "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/http"
	"github.com/IQVO/amr-fleet-control/internal/adapters/kafka/cloudevents"
	evsink "github.com/IQVO/amr-fleet-control/internal/adapters/outbound/events"
	"github.com/IQVO/amr-fleet-control/internal/adapters/outbound/memory"
	"github.com/IQVO/amr-fleet-control/internal/application/outbox"
	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
	"github.com/IQVO/amr-fleet-control/internal/application/vda"
	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// The application-layer model test (fleet rule section 2.8): the REST adapter with its Idempotency-Key
// middleware, the use cases and the in-memory adapters, driven by random requests and checked against
// a model of the legs, the area closures, the stored idempotent answers and the CloudEvents that leave
// through the real encoder. The three robots are online but off the map (no node within the tolerance),
// so no leg is ever assigned: what the model tracks is acceptance, cancellation, closures and replays.

const smProblemBase = "https://errors.amr-fleet-control.warehouse-systems.dev/"

// smAreaOf is the closure map's areas of the handoff points (closures_fixture_test.go).
var smAreaOf = map[string]string{"H1A": "A1", "H1B": "A1", "H2": "A2", "OUT": "", "OUT2": ""}

type smLeg struct{ container, status string }

type smClosure struct {
	id, status, reason string
	reopened           bool // its current id was reopened: a delayed repeat must never close the area again
}

// smAnswer is a stored idempotent answer: what a replay must give back byte for byte.
type smAnswer struct {
	fp   string
	code int
	body []byte
}

// smEvent is a CloudEvent the model expects on the outbox: its type suffix and subject.
type smEvent struct{ typ, subject string }

type smRequest struct{ method, path, body, key string }

type smHarness struct {
	t        *testing.T
	h        http.Handler
	svc      *usecases.Service
	events   *memory.Events
	seen     int // events already checked
	legs     map[string]*smLeg
	legIDs   []string
	closures map[string]*smClosure // by area
	stored   map[string]smAnswer   // by Idempotency-Key
	sent     []smRequest           // every request so far, for replays
	keys     int
	labels   map[string]bool
}

func newSMHarness(t *testing.T) *smHarness {
	m := closureMap(t)
	s := memory.NewStore()
	clock := memory.NewClock(t0)
	ev := memory.NewEvents(s)
	svc, err := usecases.NewService(m, usecases.DefaultConfig(), usecases.Deps{UoW: memory.NewUnitOfWork(s), Fleets: memory.NewFleets(s),
		Robots: memory.NewRobots(s), Missions: memory.NewMissions(s), Closures: memory.NewClosures(s), Sink: ev, Downlink: memory.NewDownlink(),
		Clock: clock, IDs: memory.NewIDs("u"), Metrics: memory.NewMetrics(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	for _, serial := range []string{"R1", "R2", "R3"} { // online, 100 m away from every node: on no node of the map
		id := robot.ID{Manufacturer: "EMU", SerialNumber: serial}
		if err := svc.HandleConnection(context.Background(), vda.Connection{Robot: id, State: robot.ConnectionOnline, At: t0}); err != nil {
			t.Fatal(err)
		}
		if err := svc.HandleState(context.Background(), vda.State{Robot: id, Report: robot.Report{At: t0, X: 100, Y: 100, MapID: m.MapID(), Battery: 90}}); err != nil {
			t.Fatal(err)
		}
	}
	idem := ahttp.NewIdempotency(memory.NewIdempotency(s), svc, clock)
	h := &smHarness{t: t, h: ahttp.NewRouter(&ahttp.Server{Service: svc, Idempotency: idem.Middleware}, discardLogger), svc: svc, events: ev,
		legs: map[string]*smLeg{}, closures: map[string]*smClosure{}, stored: map[string]smAnswer{}, labels: map[string]bool{}}
	h.seen = len(ev.All())
	return h
}

func (h *smHarness) queued() int {
	n := 0
	for _, l := range h.legs {
		if l.status == "QUEUED" {
			n++
		}
	}
	return n
}

func (h *smHarness) do(r smRequest) *httptest.ResponseRecorder {
	req := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	if r.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if r.key != "" {
		req.Header.Set("Idempotency-Key", r.key)
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	return rec
}

// smOutcome is the model's answer to one fresh request: the status, the problem slug of a refusal and
// whether the middleware stores it (2xx and FINAL refusals), the events, and the model update.
type smOutcome struct {
	code   int
	slug   string
	final  bool
	events []smEvent
	check  func(t *rapid.T, body map[string]any)
	apply  func(body map[string]any)
}

func smRefuse(code int, slug string, final bool) smOutcome {
	return smOutcome{code: code, slug: slug, final: final}
}

func (h *smHarness) capacityEvent(queued int) []smEvent {
	if queued == h.queued() {
		return nil
	}
	return []smEvent{{"fleet.FleetCapacityChanged", "AMR1"}}
}

// requestLeg predicts POST /legs: handler validation, then the use case (decision D5), then the area
// closure refusal (ADR 0008) and the one-open-leg-per-container rule.
func (h *smHarness) requestLeg(container, from, to string) smOutcome {
	_, fromKnown := smAreaOf[from]
	_, toKnown := smAreaOf[to]
	switch {
	case from == to:
		return smRefuse(http.StatusBadRequest, "invalid-parameter", true)
	case container == "":
		return smRefuse(http.StatusBadRequest, "invalid-parameter", true)
	case !fromKnown || !toKnown:
		return smRefuse(http.StatusUnprocessableEntity, "unknown-handoff-point", false)
	case h.closing(smAreaOf[from]) || h.closing(smAreaOf[to]):
		return smRefuse(http.StatusUnprocessableEntity, "area-closed", false)
	case h.busy(container):
		return smRefuse(http.StatusUnprocessableEntity, "container-busy", false)
	}
	return smOutcome{code: http.StatusAccepted, final: true, events: h.capacityEvent(h.queued() + 1), check: h.legBody(container, from, to),
		apply: func(b map[string]any) {
			id := b["leg_id"].(string)
			h.legs[id] = &smLeg{container: container, status: "QUEUED"}
			h.legIDs = append(h.legIDs, id)
		}}
}

// busy: an open (here: queued) leg already moves the container.
func (h *smHarness) busy(container string) bool {
	for _, l := range h.legs {
		if l.container == container && l.status == "QUEUED" {
			return true
		}
	}
	return false
}

func (h *smHarness) legBody(container, from, to string) func(*rapid.T, map[string]any) {
	return func(t *rapid.T, b map[string]any) {
		id, _ := b["leg_id"].(string)
		if _, known := h.legs[id]; known || id == "" || b["status"] != "QUEUED" || b["container_id"] != container ||
			b["from_handoff_point_id"] != from || b["to_handoff_point_id"] != to {
			t.Fatalf("accepted leg %v: want a fresh QUEUED leg of %s %s -> %s", b, container, from, to)
		}
	}
}

func (h *smHarness) closing(area string) bool {
	c := h.closures[area]
	return area != "" && c != nil && c.status != "OPEN"
}

// cancelLeg predicts POST /legs/{id}/cancellation (decision D17): a queued leg ends at once.
func (h *smHarness) cancelLeg(id string) smOutcome {
	l := h.legs[id]
	switch {
	case l == nil:
		return smRefuse(http.StatusNotFound, "leg-not-found", true)
	case l.status != "QUEUED":
		return smRefuse(http.StatusConflict, "leg-ended", false)
	}
	return smOutcome{code: http.StatusOK, final: true, events: append([]smEvent{{"mission.LegFailed", id}}, h.capacityEvent(h.queued()-1)...),
		check: func(t *rapid.T, b map[string]any) {
			if b["leg_id"] != id || b["status"] != "CANCELLED" || b["reason"] != "CANCELLED" {
				t.Fatalf("cancelled leg %v, want %s CANCELLED", b, id)
			}
		},
		apply: func(map[string]any) { l.status = "CANCELLED" }}
}

func smReasonInvalid(reason string) bool {
	return strings.TrimSpace(reason) == "" || len([]rune(reason)) > 200
}

// requestClosure predicts POST /area-closures (ADR 0008).
func (h *smHarness) requestClosure(id, area, reason string) smOutcome {
	_, known := map[string]bool{"A1": true, "A2": true}[area]
	switch {
	case id == "", area == "", strings.ContainsFunc(reason, func(r rune) bool { return r < 0x20 }): // the ids are 1-128 characters
		return smRefuse(http.StatusBadRequest, "invalid-parameter", true)
	case !known:
		return smRefuse(http.StatusUnprocessableEntity, "area-not-found", false)
	case h.holder(id) != "" && h.holder(id) != area, smReasonInvalid(reason):
		return smRefuse(http.StatusBadRequest, "invalid-parameter", true)
	}
	c := h.closures[area]
	switch {
	case c != nil && c.status != "OPEN" && c.id == id: // the same request again: a no-op
		return smOutcome{code: http.StatusAccepted, final: true, check: h.closureBody(id, area, c.status, c.reason), apply: func(map[string]any) {}}
	case c != nil && c.status != "OPEN":
		return smRefuse(http.StatusConflict, "area-already-closing", false)
	case c != nil && c.id == id && c.reopened:
		return smRefuse(http.StatusBadRequest, "invalid-parameter", true)
	}
	return smOutcome{code: http.StatusAccepted, final: true, check: h.closureBody(id, area, "CLEARING", reason),
		apply: func(map[string]any) { h.closures[area] = &smClosure{id: id, status: "CLEARING", reason: reason} }}
}

// holder is the area whose closure carries the id ("" for none).
func (h *smHarness) holder(id string) string {
	for _, area := range []string{"A1", "A2"} {
		if c := h.closures[area]; c != nil && id != "" && c.id == id {
			return area
		}
	}
	return ""
}

func (h *smHarness) closureBody(id, area, status, reason string) func(*rapid.T, map[string]any) {
	return func(t *rapid.T, b map[string]any) {
		if b["closure_id"] != id || b["area_id"] != area || b["status"] != status || b["reason"] != reason {
			t.Fatalf("closure %v, want %s of %s %s (%q)", b, id, area, status, reason)
		}
	}
}

// reopen predicts POST /area-closures/{id}/reopening.
func (h *smHarness) reopen(id string) smOutcome {
	area := h.holder(id)
	if area == "" {
		return smRefuse(http.StatusNotFound, "closure-not-found", false)
	}
	c := h.closures[area]
	var evs []smEvent
	if c.status != "OPEN" {
		evs = []smEvent{{"trafficarea.TrafficAreaReopened", area}}
	}
	return smOutcome{code: http.StatusOK, final: true, events: evs, check: h.closureBody(id, area, "OPEN", c.reason),
		apply: func(map[string]any) {
			if c.status != "OPEN" {
				c.status, c.reopened = "OPEN", true
			}
		}}
}

// send runs one request: a key already stored replays (or is refused for another request), a fresh one
// runs the model's outcome; the answer, the events and the stored answers must be the model's.
func (h *smHarness) send(t *rapid.T, r smRequest, fresh func() smOutcome) {
	h.sent = append(h.sent, r)
	fp := r.method + "\n" + r.path + "\n" + r.body
	rec := h.do(r)
	if prev, ok := h.stored[r.key]; ok {
		switch {
		case prev.fp != fp:
			h.expectProblem(t, rec, http.StatusConflict, "idempotency-key-reused")
			h.labels["KEY_REUSED"] = true
		case rec.Code != prev.code || !slices.Equal(rec.Body.Bytes(), prev.body) || rec.Header().Get("Idempotency-Replayed") != "true":
			t.Fatalf("replay of %s %s = %d %s, stored %d %s", r.method, r.path, rec.Code, rec.Body, prev.code, prev.body)
		default:
			h.labels["REPLAYED"] = true
		}
		h.expectEvents(t, nil)
		return
	}
	o := fresh()
	if o.slug != "" {
		h.expectProblem(t, rec, o.code, o.slug)
		h.labels["REFUSED_"+o.slug] = true
	} else {
		body := smJSON(t, rec, o.code)
		o.check(t, body)
		o.apply(body)
	}
	if rec.Header().Get("Idempotency-Replayed") != "" {
		t.Fatalf("a fresh answer is marked replayed")
	}
	if o.final {
		h.stored[r.key] = smAnswer{fp: fp, code: rec.Code, body: slices.Clone(rec.Body.Bytes())}
	}
	h.expectEvents(t, o.events)
}

func smJSON(t *rapid.T, rec *httptest.ResponseRecorder, want int) map[string]any {
	var b map[string]any
	if rec.Code != want || json.Unmarshal(rec.Body.Bytes(), &b) != nil {
		t.Fatalf("answer %d %s, want %d", rec.Code, rec.Body, want)
	}
	return b
}

func (h *smHarness) expectProblem(t *rapid.T, rec *httptest.ResponseRecorder, code int, slug string) {
	b := smJSON(t, rec, code)
	if b["code"] != slug || b["type"] != smProblemBase+slug {
		t.Fatalf("problem %v, want %d %s", b, code, slug)
	}
}

// smInserter keeps the outbox rows the real events sink writes.
type smInserter struct{ rows []outbox.Message }

func (i *smInserter) Insert(_ context.Context, msgs ...outbox.Message) error {
	i.rows = append(i.rows, msgs...)
	return nil
}

// expectEvents takes the events committed since the last check, writes them through the production sink
// (CloudEvents 1.0 on both topics) and compares the decoded wire events with the model's.
func (h *smHarness) expectEvents(t *rapid.T, want []smEvent) {
	all := h.events.All()
	fresh := all[h.seen:]
	h.seen = len(all)
	out := &smInserter{}
	n := 0
	if err := evsink.NewSink(out, func() string { n++; return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }, "AMR1").Append(context.Background(), fresh...); err != nil {
		t.Fatalf("the sink refused %v: %v", fresh, err)
	}
	var got []smEvent
	for i, row := range out.rows {
		ev, err := cloudevents.Decode(row.Value)
		if err != nil || ev.Type() != row.EventType || ev.ID() != out.rows[i-i%2].EventID {
			t.Fatalf("outbox row %d is not the CloudEvent it names: %v %+v", i, err, row)
		}
		wantTopic := []string{evsink.TopicEvents, evsink.TopicAnalytics}[i%2]
		if row.Topic != wantTopic {
			t.Fatalf("row %d on %s, want %s", i, row.Topic, wantTopic)
		}
		if i%2 == 0 {
			got = append(got, smEvent{strings.TrimPrefix(ev.Type(), "com.warehouse.wes.amr-fleet-control."), ev.Subject()})
		}
		if strings.HasSuffix(ev.Type(), ".FleetCapacityChanged") {
			h.expectQueued(t, ev.Data())
		}
	}
	if !reflect.DeepEqual(got, want) && (len(got) > 0 || len(want) > 0) {
		t.Fatalf("published %v, the model expects %v", got, want)
	}
}

func (h *smHarness) expectQueued(t *rapid.T, data []byte) {
	var d struct {
		LegsQueued int `json:"legs_queued"`
		LegsActive int `json:"legs_active"`
	}
	if err := json.Unmarshal(data, &d); err != nil || d.LegsQueued != h.queued() || d.LegsActive != 0 {
		t.Fatalf("FleetCapacityChanged %s, the model has %d queued legs", data, h.queued())
	}
}

func (h *smHarness) key() string {
	h.keys++
	return fmt.Sprintf("key-%d", h.keys)
}

func (h *smHarness) actLeg(t *rapid.T) {
	container := rapid.SampledFrom([]string{"C1", "C2", "C3", ""}).Draw(t, "container")
	points := []string{"OUT", "OUT", "OUT2", "H1A", "H1B", "H2", "NOPE"}
	from, to := rapid.SampledFrom(points).Draw(t, "from"), rapid.SampledFrom(points).Draw(t, "to")
	body := fmt.Sprintf(`{"container_id":%q,"from_handoff_point_id":%q,"to_handoff_point_id":%q}`, container, from, to)
	h.send(t, smRequest{http.MethodPost, "/fleets/AMR1/legs", body, h.key()}, func() smOutcome { return h.requestLeg(container, from, to) })
}

func (h *smHarness) actCancel(t *rapid.T) {
	id := rapid.SampledFrom(append(slices.Clone(h.legIDs), "leg-nope")).Draw(t, "leg")
	h.send(t, smRequest{http.MethodPost, "/fleets/AMR1/legs/" + id + "/cancellation", "", h.key()}, func() smOutcome { return h.cancelLeg(id) })
}

func (h *smHarness) actClosure(t *rapid.T) {
	id := rapid.SampledFrom([]string{"cl-1", "cl-1", "cl-2", "cl-3", ""}).Draw(t, "closureID")
	area := rapid.SampledFrom([]string{"A1", "A1", "A2", "", "NOPE"}).Draw(t, "area")
	reason := rapid.SampledFrom([]string{"maintenance", "maintenance", "spill", " ", "bad\nline", strings.Repeat("x", 201)}).Draw(t, "reason")
	body := fmt.Sprintf(`{"closure_id":%q,"area_id":%q,"reason":%q}`, id, area, reason)
	h.send(t, smRequest{http.MethodPost, "/fleets/AMR1/area-closures", body, h.key()}, func() smOutcome { return h.requestClosure(id, area, reason) })
}

func (h *smHarness) actReopen(t *rapid.T) {
	id := rapid.SampledFrom([]string{"cl-1", "cl-2", "cl-3"}).Draw(t, "closureID")
	h.send(t, smRequest{http.MethodPost, "/fleets/AMR1/area-closures/" + id + "/reopening", "", h.key()}, func() smOutcome { return h.reopen(id) })
}

// actReplay sends an earlier request again, same key and body: a stored answer replays byte for byte with
// no new event; a released (RETRYABLE) key runs the request again against today's state.
func (h *smHarness) actReplay(t *rapid.T) {
	if len(h.sent) == 0 {
		t.Skip("nothing sent yet")
	}
	r := rapid.SampledFrom(h.sent).Draw(t, "earlier")
	h.send(t, r, func() smOutcome { return h.outcomeOf(r) })
}

// actReuse sends another request under an earlier key.
func (h *smHarness) actReuse(t *rapid.T) {
	if len(h.sent) == 0 {
		t.Skip("nothing sent yet")
	}
	r := rapid.SampledFrom(h.sent).Draw(t, "earlier")
	other := smRequest{http.MethodPost, "/fleets/AMR1/legs", `{"container_id":"C9","from_handoff_point_id":"OUT","to_handoff_point_id":"OUT2"}`, r.key}
	if other.path == r.path && other.body == r.body {
		other.body = `{"container_id":"C8","from_handoff_point_id":"OUT","to_handoff_point_id":"OUT2"}`
	}
	h.send(t, other, func() smOutcome { return h.outcomeOf(other) })
}

// outcomeOf re-derives the model's outcome of a request from its path and body.
func (h *smHarness) outcomeOf(r smRequest) smOutcome {
	var b map[string]string
	_ = json.Unmarshal([]byte(r.body), &b)
	switch parts := strings.Split(r.path, "/"); {
	case strings.HasSuffix(r.path, "/cancellation"):
		return h.cancelLeg(parts[4])
	case strings.HasSuffix(r.path, "/reopening"):
		return h.reopen(parts[4])
	case strings.HasSuffix(r.path, "/area-closures"):
		return h.requestClosure(b["closure_id"], b["area_id"], b["reason"])
	default:
		return h.requestLeg(b["container_id"], b["from_handoff_point_id"], b["to_handoff_point_id"])
	}
}

func (h *smHarness) actNoKey(t *rapid.T) {
	rec := h.do(smRequest{http.MethodPost, "/fleets/AMR1/legs", `{"container_id":"C1","from_handoff_point_id":"OUT","to_handoff_point_id":"OUT2"}`, ""})
	h.expectProblem(t, rec, http.StatusBadRequest, "idempotency-key-required")
	h.expectEvents(t, nil)
}

// actTick runs the fleet's tick: with nobody inside, every CLEARING area closes (ADR 0008).
func (h *smHarness) actTick(t *rapid.T) {
	if err := h.svc.Tick(context.Background()); err != nil {
		t.Fatalf("Tick = %v", err)
	}
	var want []smEvent
	for _, area := range []string{"A1", "A2"} {
		if c := h.closures[area]; c != nil && c.status == "CLEARING" {
			c.status = "CLOSED"
			want = append(want, smEvent{"trafficarea.TrafficAreaClosed", area})
		}
	}
	h.expectEvents(t, want)
}

// check reads the model back through the GET routes: every leg's status and every area's closure.
func (h *smHarness) check(t *rapid.T) {
	for id, l := range h.legs {
		b := smJSON(t, h.do(smRequest{http.MethodGet, "/fleets/AMR1/legs/" + id, "", ""}), http.StatusOK)
		if b["status"] != l.status {
			t.Fatalf("GET leg %s = %v, model %s", id, b["status"], l.status)
		}
	}
	b := smJSON(t, h.do(smRequest{http.MethodGet, "/fleets/AMR1/area-closures", "", ""}), http.StatusOK)
	got := map[string]string{}
	items, _ := b["items"].([]any)
	for _, it := range items {
		c, _ := it.(map[string]any)
		got[fmt.Sprint(c["area_id"])] = fmt.Sprint(c["closure_id"], " ", c["status"])
	}
	want := map[string]string{}
	for area, c := range h.closures {
		want[area] = c.id + " " + c.status
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("GET area-closures = %v, model %v", got, want)
	}
}

func (h *smHarness) stateLabels() []string {
	out := slices.Collect(func(yield func(string) bool) {
		for l := range h.labels {
			if !yield(l) {
				return
			}
		}
	})
	for _, l := range h.legs {
		out = append(out, "LEG_"+l.status)
	}
	for _, c := range h.closures {
		out = append(out, "CLOSURE_"+c.status)
	}
	return out
}

func runServiceModel(t *testing.T, cov *modelCoverage) {
	rapid.Check(t, func(rt *rapid.T) {
		h := newSMHarness(t)
		cov.repeat(rt, map[string]func(*rapid.T){
			"leg": h.actLeg, "cancel": h.actCancel, "closure": h.actClosure, "reopen": h.actReopen, "tick": h.actTick,
			"replay": h.actReplay, "reuse": h.actReuse, "noKey": h.actNoKey,
		}, h.check, h.stateLabels)
	})
}

// TestServiceModelProp: random leg, cancellation, area-closure, reopening and tick commands, fresh or
// replayed under their Idempotency-Key, keep the service equal to the model: every answer has the
// model's status and body, a stored answer (2xx or FINAL) replays byte for byte with Idempotency-Replayed
// and no new event, another request under a stored key is idempotency-key-reused, a RETRYABLE refusal
// releases its key, and the outbox carries exactly the model's CloudEvents (type, subject, count, on both
// topics, FleetCapacityChanged with the model's queued count).
func TestServiceModelProp(t *testing.T) { runServiceModel(t, nil) }

// TestServiceModelPropCoverage: every command runs and the interesting outcomes are reached at rapid's
// default 100 checks.
func TestServiceModelPropCoverage(t *testing.T) {
	cov := newModelCoverage()
	runServiceModel(t, cov)
	cov.require(t, "LEG_QUEUED", "LEG_CANCELLED", "CLOSURE_CLEARING", "CLOSURE_CLOSED", "CLOSURE_OPEN", "REPLAYED", "KEY_REUSED",
		"REFUSED_area-closed", "REFUSED_container-busy", "REFUSED_leg-ended", "REFUSED_area-already-closing", "REFUSED_invalid-parameter")
}
