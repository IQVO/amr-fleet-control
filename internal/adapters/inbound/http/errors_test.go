package http_test

import (
	"testing"

	ahttp "github.com/IQVO/amr-fleet-control/internal/adapters/inbound/http"
)

// The catalogue is the relationship-4 table of plan 03 (plan 04 is written against it).
func TestTheProblemCatalogueIsTheRelationship4Table(t *testing.T) {
	want := map[string]struct {
		status int
		class  string
	}{
		"idempotency-key-required": {400, "FINAL"}, "idempotency-key-reused": {409, "FINAL"},
		"internal-error": {500, "RETRYABLE"}, "dependency-unavailable": {503, "RETRYABLE"},
		"bad-request": {400, "FINAL"}, "invalid-parameter": {400, "FINAL"},
		// ruling P3-R13: fleet-not-found, robot-not-found and unknown-handoff-point are RETRYABLE (the map
		// file and the robot registry change inside the 24 h window); leg-not-found stays FINAL.
		"fleet-not-found": {404, "RETRYABLE"}, "leg-not-found": {404, "FINAL"}, "robot-not-found": {404, "RETRYABLE"},
		"unknown-handoff-point": {422, "RETRYABLE"}, "handoff-unreachable": {422, "RETRYABLE"},
		"container-busy": {422, "RETRYABLE"}, "fleet-unavailable": {422, "RETRYABLE"},
		"leg-not-cancellable": {409, "RETRYABLE"}, "leg-ended": {409, "RETRYABLE"},
		// Area closures: each refusal names state that changes (a new map version, another closure reopened, an area
		// reopening), so none is replayed for 24 hours. invalid-parameter stays FINAL: a request that can never succeed.
		"area-not-found": {422, "RETRYABLE"}, "area-already-closing": {409, "RETRYABLE"}, "closure-not-found": {404, "RETRYABLE"},
		"area-closed": {422, "RETRYABLE"},
	}
	got := ahttp.Catalogue()
	if len(got) != len(want) {
		t.Fatalf("catalogue has %d entries, want %d: %+v", len(got), len(want), got)
	}
	for _, e := range got {
		w, ok := want[e.Slug]
		if !ok || w.status != e.Status || w.class != e.Class {
			t.Errorf("%s = %d %s, want %+v", e.Slug, e.Status, e.Class, w)
		}
	}
}
