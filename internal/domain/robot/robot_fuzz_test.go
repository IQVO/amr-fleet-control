package robot_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/domain/robot"
)

// FuzzParseKey: a key that parses is "<manufacturer>/<serialNumber>" exactly (Key(ParseKey(k)) == k,
// no slash inside either part); everything else is ErrInvalidRobot; never a panic.
func FuzzParseKey(f *testing.F) {
	for _, s := range []string{"", "EMU/R1", "EMU/", "/R1", "EMU/R1/x", "EMU", "//", "a/b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, key string) {
		id, err := robot.ParseKey(key)
		if err != nil {
			if !errors.Is(err, robot.ErrInvalidRobot) {
				t.Fatalf("ParseKey(%q) = %v, want ErrInvalidRobot", key, err)
			}
			return
		}
		if id.Key() != key || id.Manufacturer == "" || id.SerialNumber == "" || strings.Contains(id.Manufacturer+id.SerialNumber, "/") {
			t.Fatalf("ParseKey(%q) = %+v does not round-trip", key, id)
		}
	})
}

// FuzzKeyParseRoundTrip: Parse(Key(id)) == id for every id robot.New accepts (the key is injective
// because a slash is refused in both parts).
func FuzzKeyParseRoundTrip(f *testing.F) {
	f.Add("EMU", "R1")
	f.Add("a/b", "c")
	f.Fuzz(func(t *testing.T, manufacturer, serial string) {
		id := robot.ID{Manufacturer: manufacturer, SerialNumber: serial}
		if _, err := robot.New(id, t0); err != nil {
			return
		}
		back, err := robot.ParseKey(id.Key())
		if err != nil || back != id {
			t.Fatalf("ParseKey(Key(%+v)) = %+v, %v", id, back, err)
		}
	})
}

// FuzzParseConnection: exactly the three VDA 5050 values are accepted, and an accepted value is returned unchanged.
func FuzzParseConnection(f *testing.F) {
	for _, s := range []string{"", "ONLINE", "OFFLINE", "CONNECTION_BROKEN", "online", "ONLINE "} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := robot.ParseConnection(s)
		want := s == "ONLINE" || s == "OFFLINE" || s == "CONNECTION_BROKEN"
		if (err == nil) != want || (err == nil && string(c) != s) || (err != nil && !errors.Is(err, robot.ErrInvalidRobot)) {
			t.Fatalf("ParseConnection(%q) = %q, %v", s, c, err)
		}
	})
}
