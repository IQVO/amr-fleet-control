package mcp

import (
	"strings"
	"testing"
)

// FuzzParseFleetURI: a URI that parses is the prefix plus exactly one non-empty segment (so the id
// round-trips: prefix + id == uri); anything else is refused; never a panic.
func FuzzParseFleetURI(f *testing.F) {
	for _, s := range []string{"", fleetURIPrefix, fleetURIPrefix + "AMR1", fleetURIPrefix + "AMR1/robots", fleetURIPrefix + "/", "warehouse://asrs-control/fleets/AMR1", "AMR1"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, uri string) {
		id, ok := parseFleetURI(uri)
		if !ok {
			if id != "" {
				t.Fatalf("parseFleetURI(%q) refused but returned %q", uri, id)
			}
			return
		}
		if id == "" || strings.Contains(id, "/") || fleetURIPrefix+id != uri {
			t.Fatalf("parseFleetURI(%q) = %q does not round-trip", uri, id)
		}
	})
}
