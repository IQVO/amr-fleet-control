package vda5050_test

import (
	"errors"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/adapters/vda5050"
)

const fuzzHdr = `"headerId":0,"timestamp":"2026-11-20T09:00:00.000Z","version":"3.0.0","manufacturer":"EMU","serialNumber":"R1"`

func fuzzSeeds(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `null`, `[]`, `{"a":`, `{` + fuzzHdr + `}`,
		`{` + fuzzHdr + `,"lastNodeId":"P1","driving":true,"powerSupply":{"stateOfCharge":250,"charging":true}}`,
		`{` + fuzzHdr + `,"connectionState":"ONLINE"}`, `{` + fuzzHdr + `,"connectionState":"nope"}`,
		`{` + fuzzHdr + `,"nodeStates":[{}],"errors":[{"errorType":"x","errorLevel":"FATAL"}],"safetyState":{"activeEmergencyStop":"MANUAL"}}`,
		`{` + fuzzHdr + `,"typeSpecification":{"seriesName":"s"},"physicalParameters":{"maximumSpeed":1.5}}`,
	} {
		f.Add([]byte(s))
	}
}

func fuzzDecodeErr(t *testing.T, what string, raw []byte, err error) {
	t.Helper()
	if err != nil && !errors.Is(err, vda5050.ErrInvalidMessage) {
		t.Fatalf("%s(%q) failed with an error outside ErrInvalidMessage: %v", what, raw, err)
	}
}

// FuzzDecodeState: any bytes on the state topic either decode into a report of a valid robot (version
// 3.0.0, non-empty id, battery clamped to 0-100) or are rejected as ErrInvalidMessage; never a panic.
func FuzzDecodeState(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		s, err := vda5050.DecodeState(raw)
		fuzzDecodeErr(t, "DecodeState", raw, err)
		if err != nil {
			return
		}
		if s.Robot.Manufacturer == "" || s.Robot.SerialNumber == "" {
			t.Fatalf("accepted a state of the robot %+v", s.Robot)
		}
		if b := s.Report.Battery; b < 0 || b > 100 {
			t.Fatalf("battery %v escaped 0-100", b)
		}
		if s.Report.At.IsZero() {
			t.Fatal("accepted a state without a timestamp")
		}
	})
}

// FuzzDecodeConnection: accepted only with one of the three VDA 5050 connection states.
func FuzzDecodeConnection(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		c, err := vda5050.DecodeConnection(raw)
		fuzzDecodeErr(t, "DecodeConnection", raw, err)
		if err != nil {
			return
		}
		switch string(c.State) {
		case vda5050.ConnectionOnline, vda5050.ConnectionOffline, vda5050.ConnectionBroken:
		default:
			t.Fatalf("accepted connection state %q", c.State)
		}
		if c.Robot.IsZero() {
			t.Fatal("accepted a connection of no robot")
		}
	})
}

// FuzzDecodeFactsheet: any bytes decode or are rejected as ErrInvalidMessage; never a panic.
func FuzzDecodeFactsheet(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		fs, err := vda5050.DecodeFactsheet(raw)
		fuzzDecodeErr(t, "DecodeFactsheet", raw, err)
		if err == nil && fs.Robot.IsZero() {
			t.Fatal("accepted a factsheet of no robot")
		}
	})
}

// FuzzParseTopic: a topic that parses is exactly the one Topic builds back (Parse(Build(x)) == x),
// with no empty segment; everything else is refused without a panic.
func FuzzParseTopic(f *testing.F) {
	for _, s := range []string{"", "vda5050/v3/EMU/R1/state", "vda5050/v3/EMU/R1/", "vda5050/v2/EMU/R1/state", "a/b/c/d/e", "vda5050/v3/EMU/R1/state/x", "vda5050/v3//R1/state"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, topic string) {
		id, name, ok := vda5050.ParseTopic(topic)
		if !ok {
			return
		}
		if got := vda5050.Topic(id.Manufacturer, id.SerialNumber, name); got != topic {
			t.Fatalf("ParseTopic(%q) = %v, %q but Topic builds %q", topic, id, name, got)
		}
		if id.Manufacturer == "" || id.SerialNumber == "" || name == "" {
			t.Fatalf("ParseTopic(%q) accepted an empty segment: %v %q", topic, id, name)
		}
	})
}
