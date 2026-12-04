package config_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/config"
	"github.com/IQVO/amr-fleet-control/internal/domain/fleetmap"
)

// The decoder refuses a maxRobots that is not an integer, whichever way it is
// spelled: infinite, not a number, or beyond what an int can hold. The refusal
// is a parse error, never an ErrInvalidMap from fleetmap.New: an out-of-range
// float reaches int through an implementation-defined conversion.
func TestLoadMapRefusesNonIntegerMaxRobots(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"negative infinite maxRobots", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: -.inf}\n", `maxRobots must be an integer, got "-.inf"`},
		{"positive infinite maxRobots", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: .inf}\n", `maxRobots must be an integer, got ".inf"`},
		{"NaN maxRobots", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: .nan}\n", `maxRobots must be an integer, got ".nan"`},
		{"maxRobots over int32", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: 2147483648}\n", `maxRobots must be an integer, got "2147483648"`},
		{"maxRobots 1e19", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: 1e19}\n", `maxRobots must be an integer, got "1e19"`},
		{"maxRobots beyond float64 precision", "  - {id: A, kind: SHARED, nodes: [P], maxRobots: 9007199254740993}\n", `maxRobots must be an integer, got "9007199254740993"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := config.LoadMap(write(t, ringMap+"areas:\n"+c.body))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("LoadMap = %v, want the decoder's error containing %q", err, c.want)
			}
			if errors.Is(err, fleetmap.ErrInvalidMap) {
				t.Fatalf("LoadMap = %v, want a decoder refusal, not ErrInvalidMap", err)
			}
		})
	}
}

// The integer spellings the decoder accepts, so a later change can neither
// narrow nor widen them silently. null, ~ and an empty value mean 0: no limit.
func TestLoadMapAcceptsEveryIntegerSpellingOfMaxRobots(t *testing.T) {
	want := map[string]int{"2": 2, "2.0": 2, "+2": 2, "-0": 0, "0x2": 2, "1_0": 10, "2e0": 2, "2147483647": 2147483647, "null": 0, "~": 0}
	for v, n := range want {
		t.Run("maxRobots: "+v, func(t *testing.T) {
			m, err := config.LoadMap(write(t, ringMap+"areas:\n  - {id: A, kind: SHARED, nodes: [P], maxRobots: "+v+"}\n"))
			if err != nil {
				t.Fatalf("LoadMap = %v, want accepted", err)
			}
			if a, _ := m.Area("A"); a.MaxRobots != n {
				t.Fatalf("MaxRobots = %d, want %d", a.MaxRobots, n)
			}
		})
	}
}
