package dispatch_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/IQVO/amr-fleet-control/internal/domain/dispatch"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// dpSerials are the robots a candidate list draws from (unique keys, as the use cases pass them).
var dpSerials = []string{"R1", "R2", "R3", "R4", "R5"}

// dpDrawCandidates draws up to five candidates with distinct robots, standing anywhere on the floor
// (including the far ISLE), with batteries that tie often.
func dpDrawCandidates(rt *rapid.T, nodes []string) []dispatch.Candidate {
	serials := rapid.SliceOfNDistinct(rapid.SampledFrom(dpSerials), 0, len(dpSerials), func(s string) string { return s }).Draw(rt, "robots")
	out := make([]dispatch.Candidate, len(serials))
	for i, s := range serials {
		out[i] = dispatch.Candidate{Robot: id(s), Node: rapid.SampledFrom(nodes).Draw(rt, "node"),
			Battery: rapid.SampledFrom([]float64{20, 50, 50, 90}).Draw(rt, "battery")}
	}
	return out
}

// dpAvoid draws an avoid set per robot (nil for some).
func dpAvoid(rt *rapid.T, nodes []string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, s := range dpSerials {
		if rapid.Bool().Draw(rt, "avoids") {
			set := map[string]bool{}
			for _, n := range rapid.SliceOfN(rapid.SampledFrom(nodes), 0, 3).Draw(rt, "avoid") {
				set[n] = true
			}
			out[id(s).Key()] = set
		}
	}
	return out
}

// dpBest is a linear-scan oracle of decision D6: among the candidates with a route that respects their
// own avoid set, the shortest route (lengths within 1e-9 are equal), then the fuller battery, then the
// lower robot key.
func dpBest(m *fleetmap.Map, pickup string, cands []dispatch.Candidate, avoid map[string]map[string]bool) (dispatch.Candidate, bool) {
	type scored struct {
		c   dispatch.Candidate
		len float64
	}
	var ok []scored
	for _, c := range cands {
		if p, found := m.Route(c.Node, pickup, avoid[c.Robot.Key()]); found {
			ok = append(ok, scored{c, p.Length})
		}
	}
	if len(ok) == 0 {
		return dispatch.Candidate{}, false
	}
	shortest := slices.MinFunc(ok, func(a, b scored) int { return cmpFloat(a.len, b.len) }).len
	var near []dispatch.Candidate
	for _, s := range ok {
		if s.len <= shortest+1e-9 {
			near = append(near, s.c)
		}
	}
	slices.SortFunc(near, func(a, b dispatch.Candidate) int {
		if a.Battery != b.Battery {
			return cmpFloat(b.Battery, a.Battery)
		}
		return strings.Compare(a.Robot.Key(), b.Robot.Key())
	})
	return near[0], true
}

func cmpFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// TestChooseIsTheLinearScanOracleProp: for any pickup and candidates on the floor, with per-robot avoid
// sets, Choose answers what a naive scan of every candidate answers (decision D6), and the answer does
// not depend on the order of the candidates (metamorphic: a permutation changes nothing).
func TestChooseIsTheLinearScanOracleProp(t *testing.T) {
	m := floor(t)
	nodes := m.NodeIDs()
	rapid.Check(t, func(rt *rapid.T) {
		pickup := rapid.SampledFrom(nodes).Draw(rt, "pickup")
		cands := dpDrawCandidates(rt, nodes)
		avoid := dpAvoid(rt, nodes)
		avoidFor := func(k string) map[string]bool { return avoid[k] }
		got, ok := dispatch.Choose(m, pickup, cands, avoidFor)
		want, wantOK := dpBest(m, pickup, cands, avoid)
		if ok != wantOK || got != want {
			rt.Fatalf("Choose(%s, %+v) = %+v/%v, the scan says %+v/%v", pickup, cands, got, ok, want, wantOK)
		}
		perm := rapid.Permutation(cands).Draw(rt, "order")
		if again, ok2 := dispatch.Choose(m, pickup, perm, avoidFor); again != got || ok2 != ok {
			rt.Fatalf("Choose depends on the candidate order: %+v vs %+v", again, got)
		}
		if len(avoid) == 0 {
			if plain, ok3 := dispatch.Choose(m, pickup, cands, nil); plain != got || ok3 != ok {
				rt.Fatalf("a nil avoidFor differs from avoiding nothing: %+v vs %+v", plain, got)
			}
		}
	})
}

func dpSet(rt *rapid.T, name string, nodes []string, n int) map[string]bool {
	out := map[string]bool{}
	for _, id := range rapid.SliceOfN(rapid.SampledFrom(nodes), 0, n).Draw(rt, name) {
		out[id] = true
	}
	return out
}

// dpNearest is the oracle of decisions D10/D11: of every free node of the kind with a route that avoids
// the set, the lowest id among the shortest; "" when there is none.
func dpNearest(m *fleetmap.Map, from string, kind fleetmap.NodeKind, busy, avoid map[string]bool) string {
	reach := map[string]float64{}
	for _, n := range m.NodeIDs() {
		if node, _ := m.Node(n); node.Kind == kind && !busy[n] {
			if p, ok := m.Route(from, n, avoid); ok {
				reach[n] = p.Length
			}
		}
	}
	shortest := math.Inf(1)
	for _, l := range reach {
		shortest = math.Min(shortest, l)
	}
	want := ""
	for n, l := range reach {
		if l <= shortest+1e-9 && (want == "" || n < want) {
			want = n
		}
	}
	return want
}

// TestNearestFreeIsTheLinearScanOracleProp: for any start, kind, free set and avoid set, NearestFree is the
// free node of the kind with the shortest route that avoids the set, equal lengths going to the lower id
// (decisions D10, D11); nothing when no such node is reachable.
func TestNearestFreeIsTheLinearScanOracleProp(t *testing.T) {
	m := floor(t)
	nodes := m.NodeIDs()
	rapid.Check(t, func(rt *rapid.T) {
		from := rapid.SampledFrom(nodes).Draw(rt, "from")
		kind := rapid.SampledFrom([]fleetmap.NodeKind{fleetmap.Parking, fleetmap.Charger, fleetmap.Station, fleetmap.Port}).Draw(rt, "kind")
		busy, avoid := dpSet(rt, "busy", nodes, 4), dpSet(rt, "avoid", nodes, 3)
		want := dpNearest(m, from, kind, busy, avoid)
		got, ok := dispatch.NearestFree(m, from, kind, avoid, func(n string) bool { return !busy[n] })
		if got != want || ok != (want != "") {
			rt.Fatalf("NearestFree(%s, %s, busy %v, avoid %v) = %q/%v, the scan says %q", from, kind, busy, avoid, got, ok, want)
		}
	})
}
