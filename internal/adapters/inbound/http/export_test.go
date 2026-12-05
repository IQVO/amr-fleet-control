package http

import (
	"encoding/json"
	"net/http"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
)

// ProblemEntry exposes the production catalogue to the replay-class test.
type ProblemEntry struct {
	Slug   string
	Status int
	Class  string
}

// allProblems lists every problem type once (two errors share invalid-parameter).
func allProblems() []problem {
	out := []problem{idempotencyKeyRequired, idempotencyKeyReused, internalProblem, dependencyUnavailable}
	seen := map[string]bool{}
	for _, p := range out {
		seen[p.slug] = true
	}
	for _, e := range problemCatalogue {
		if !seen[e.p.slug] {
			seen[e.p.slug] = true
			out = append(out, e.p)
		}
	}
	return out
}

func Catalogue() []ProblemEntry {
	var out []ProblemEntry
	for _, p := range allProblems() {
		out = append(out, ProblemEntry{Slug: p.slug, Status: p.status, Class: string(p.class)})
	}
	return out
}

// Refuse answers slug through the production writer, so the class marking runs.
func Refuse(w http.ResponseWriter, r *http.Request, slug string) {
	for _, p := range allProblems() {
		if p.slug == slug {
			writeProblem(w, r, p, "refused")
			return
		}
	}
	panic("unknown problem slug " + slug)
}

// MaxIDLen is the bound of every identifier, which the OpenAPI Id schema repeats.
const MaxIDLen = maxIDLen

// ClosureJSON is the body the handlers write for a closure view.
func ClosureJSON(v usecases.ClosureView) ([]byte, error) { return json.Marshal(toClosure(v)) }

// WaitingJSON is the body the handlers write for a robot waiting at a closed area.
func WaitingJSON(v *usecases.WaitingView) ([]byte, error) { return json.Marshal(toWaiting(v)) }
