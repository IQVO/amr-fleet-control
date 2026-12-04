package fleetmap

import (
	"fmt"
	"regexp"
	"sort"
)

// AreaKind is what a traffic area is for (ADR 0007): AreaRobotOnly admits a person only under an area
// restriction; AreaShared is used by people and robots under limits.
type AreaKind string

const (
	AreaRobotOnly AreaKind = "ROBOT_ONLY"
	AreaShared    AreaKind = "SHARED"
)

// AreaSpec describes one traffic area of a map version: a disjoint set of nodes and edges with an
// optional speed limit (m/s) and an optional robot limit; 0 means no limit.
type AreaSpec struct {
	ID        string
	Kind      AreaKind
	Nodes     []string
	Edges     []string
	MaxSpeed  float64
	MaxRobots int
}

// Area is one traffic area of a Map: an immutable value (every accessor returns a copy).
type Area struct {
	ID        string
	Kind      AreaKind
	MaxSpeed  float64
	MaxRobots int
	nodes     map[string]bool
	edges     map[string]bool
	handoffs  []string
}

var areaIDPattern = regexp.MustCompile(`^[A-Z0-9_]+$`)

// addAreas validates every area (ADR 0007 decision 3), then bakes each area's speed limit into its edges.
func (m *Map) addAreas(specs []AreaSpec) error {
	for _, s := range specs {
		if err := m.addArea(s); err != nil {
			return err
		}
	}
	return nil
}

func (m *Map) addArea(s AreaSpec) error {
	if err := checkArea(s); err != nil {
		return err
	}
	if _, dup := m.areas[s.ID]; dup {
		return fmt.Errorf("%w: area %s is declared twice", ErrInvalidMap, s.ID)
	}
	a := Area{ID: s.ID, Kind: s.Kind, MaxSpeed: s.MaxSpeed, MaxRobots: s.MaxRobots,
		nodes: map[string]bool{}, edges: map[string]bool{}, handoffs: []string{}}
	for _, id := range s.Nodes {
		if err := m.addAreaNode(&a, id); err != nil {
			return err
		}
	}
	for _, id := range s.Edges {
		if err := m.addAreaEdge(&a, id); err != nil {
			return err
		}
	}
	sort.Strings(a.handoffs)
	m.areas[a.ID] = a
	for id := range a.nodes {
		m.nodeArea[id] = a.ID
	}
	for id := range a.edges {
		m.edgeArea[id] = a.ID
		m.bakeSpeed(id, a.MaxSpeed)
	}
	return nil
}

// checkArea refuses an AreaSpec the map cannot carry, each rule its own message. An if chain, not a
// switch: the cover profile opens no block on a switch case's condition, so a mutation tool reports
// every case as not covered (MUTATION.md).
func checkArea(s AreaSpec) error {
	if s.ID == "" {
		return fmt.Errorf("%w: an area has no id", ErrInvalidMap)
	}
	if !areaIDPattern.MatchString(s.ID) {
		return fmt.Errorf("%w: area id %q must match [A-Z0-9_]+", ErrInvalidMap, s.ID)
	}
	if s.Kind != AreaRobotOnly && s.Kind != AreaShared {
		return fmt.Errorf("%w: area %s has kind %q", ErrInvalidMap, s.ID, s.Kind)
	}
	if len(s.Nodes) == 0 {
		return fmt.Errorf("%w: area %s has no node", ErrInvalidMap, s.ID)
	}
	if s.MaxSpeed < 0 {
		return fmt.Errorf("%w: area %s has a negative maxSpeed", ErrInvalidMap, s.ID)
	}
	if !finite(s.MaxSpeed) {
		return fmt.Errorf("%w: area %s has a non-finite maxSpeed", ErrInvalidMap, s.ID)
	}
	if s.MaxRobots < 0 {
		return fmt.Errorf("%w: area %s has a negative maxRobots", ErrInvalidMap, s.ID)
	}
	return nil
}

// addAreaNode adds a known node no other area holds.
func (m *Map) addAreaNode(a *Area, id string) error {
	if _, ok := m.nodes[id]; !ok {
		return fmt.Errorf("%w: area %s names the unknown node %s", ErrInvalidMap, a.ID, id)
	}
	if owner, in := m.nodeArea[id]; in {
		return fmt.Errorf("%w: node %s is in areas %s and %s", ErrInvalidMap, id, owner, a.ID)
	}
	if a.nodes[id] {
		return nil // listed twice inside the same area: the same node, not a second handoff point
	}
	a.nodes[id] = true
	if h := m.nodes[id].HandoffPoint; h != "" {
		a.handoffs = append(a.handoffs, h)
	}
	return nil
}

// addAreaEdge adds a known edge no other area holds whose both ends are nodes of the area.
func (m *Map) addAreaEdge(a *Area, id string) error {
	e, ok := m.edges[id]
	if !ok {
		return fmt.Errorf("%w: area %s names the unknown edge %s", ErrInvalidMap, a.ID, id)
	}
	if owner, in := m.edgeArea[id]; in {
		return fmt.Errorf("%w: edge %s is in areas %s and %s", ErrInvalidMap, id, owner, a.ID)
	}
	if !a.nodes[e.A] || !a.nodes[e.B] {
		outside := e.A
		if a.nodes[e.A] {
			outside = e.B
		}
		return fmt.Errorf("%w: edge %s of area %s ends at node %s outside the area", ErrInvalidMap, id, a.ID, outside)
	}
	a.edges[id] = true
	return nil
}

// bakeSpeed stores the lower non-zero of the edge's own limit and its area's (ADR 0007 decision 4): 0
// means no limit, so an edge without one takes the area's, and an edge slower than its area keeps its
// own. Written with min so that no `<` vs `<=` boundary mutant is equivalent (MUTATION.md).
func (m *Map) bakeSpeed(id string, limit float64) {
	if limit <= 0 {
		return // the area has no speed limit: the edge keeps its own
	}
	e := m.edges[id]
	if e.MaxSpeed > 0 {
		limit = min(limit, e.MaxSpeed)
	}
	e.MaxSpeed = limit
	m.edges[id] = e
}

// Area returns the area with id.
func (m *Map) Area(id string) (Area, bool) {
	a, ok := m.areas[id]
	return a, ok
}

// Areas returns every area, sorted by id; never nil.
func (m *Map) Areas() []Area {
	out := make([]Area, 0, len(m.areas))
	for _, id := range sortedKeys(m.areas) {
		out = append(out, m.areas[id])
	}
	return out
}

// AreaOfNode returns the area the node is in.
func (m *Map) AreaOfNode(nodeID string) (Area, bool) {
	return m.areaOf(m.nodeArea[nodeID])
}

// AreaOfEdge returns the area the edge is in.
func (m *Map) AreaOfEdge(edgeID string) (Area, bool) {
	return m.areaOf(m.edgeArea[edgeID])
}

func (m *Map) areaOf(id string) (Area, bool) {
	a, ok := m.areas[id]
	return a, ok
}

// ContainsNode reports whether the node is one of the area's nodes.
func (a Area) ContainsNode(id string) bool { return a.nodes[id] }

// ContainsEdge reports whether the edge is one of the area's edges.
func (a Area) ContainsEdge(id string) bool { return a.edges[id] }

// NodeIDs returns the area's node ids, sorted; never nil.
func (a Area) NodeIDs() []string { return sortedKeys(a.nodes) }

// HandoffPoints returns the handoff point names of the area's nodes, sorted; never nil.
func (a Area) HandoffPoints() []string { return append([]string{}, a.handoffs...) }
