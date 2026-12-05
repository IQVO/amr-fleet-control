package usecases

import (
	"reflect"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/dispatch"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
	"github.com/IQVO/amr-fleet-control/internal/domain/mission"
)

// serve must not reorder or zero the caller's candidate slice: assignAll keeps using it for the next queued leg.
func TestServeLeavesTheCallersCandidatesAlone(t *testing.T) {
	s := hallSpec()
	for i := range s.Nodes {
		if s.Nodes[i].ID == "B1" || s.Nodes[i].ID == "B2" {
			s.Nodes[i].Kind = fleetmap.Parking
		}
	}
	h := newUnitH(t, s, nil)
	h.online("R1", "B1", 15) // below the charge threshold: no candidate, so the leg stays queued
	h.online("R2", "B2", 15)
	h.online("R0", "S1", 15)
	h.leg("C1", "S1", "S2")
	h.closing(func(u *unit) error {
		var cands []dispatch.Candidate
		for _, k := range u.keys {
			r := u.robots[k]
			cands = append(cands, dispatch.Candidate{Robot: r.ID(), Node: r.Node(), Battery: 90})
		}
		want := append([]dispatch.Candidate(nil), cands...)
		var ms *mission.Mission
		for _, m := range u.missions {
			ms = m
		}
		c, _, ok := u.serve(ms, cands)
		if !ok || c.Robot == h.key("R0") {
			t.Fatalf("serve = %v %v: fixture must make the outsider unable to plan", c.Robot, ok)
		}
		if !reflect.DeepEqual(cands, want) {
			t.Fatalf("serve changed the caller's candidates:\n got  %v\n want %v", cands, want)
		}
		return nil
	}, nil)
}
