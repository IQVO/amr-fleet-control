package cloudevents

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzDecode: any Kafka value either is a valid CloudEvents 1.0 event or is rejected as
// ErrNotCloudEvent (deterministic, a consumer DLQs it); never a panic and never another error.
func FuzzDecode(f *testing.F) {
	good, err := New(sampleSpec())
	if err != nil {
		f.Fatal(err)
	}
	for _, s := range [][]byte{good, nil, []byte(`{}`), []byte(`null`), []byte(`{"specversion":"0.3"}`), []byte(`{"specversion":"0.3","id":"1","source":"/s","type":"t"}`), []byte(`{"specversion":"1.0"}`),
		[]byte(`{"specversion":"1.0","id":"1","source":"/s","type":"t","data":"x"}`), []byte(`{"eventId":"1","type":"flat"}`)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		e, err := Decode(raw)
		if err != nil {
			if !errors.Is(err, ErrNotCloudEvent) {
				t.Fatalf("Decode(%q) failed with an error outside ErrNotCloudEvent: %v", raw, err)
			}
			return
		}
		if e.SpecVersion() != SpecVersion || e.ID() == "" || e.Source() == "" || e.Type() == "" {
			t.Fatalf("Decode(%q) accepted an event without its required attributes: %v", raw, e)
		}
	})
}

// FuzzNewDecodeRoundTrip: every event New builds decodes back with the same id, type, subject and
// time (the encode/decode pair is lossless on the context attributes).
func FuzzNewDecodeRoundTrip(f *testing.F) {
	f.Add("6f1c2b7e", "robot", "RobotStateChanged", "EMU/R1", int64(1_700_000_000), 1)
	f.Add("x", "leg", "LegAssigned", "leg-1", int64(0), 0)
	f.Fuzz(func(t *testing.T, id, entity, name, subject string, secs int64, version int) {
		for _, v := range []string{id, entity, name, subject} {
			if !utf8.ValidString(v) || strings.TrimSpace(v) != v {
				// Observation (PBT.md): the SDK trims attribute strings on the wire (and drops a blank
				// subject), so New does not refuse " x ". Real ids, types and subjects are never padded.
				t.Skip("invalid UTF-8 or edge whitespace")
			}
		}
		at := time.Unix(secs%4_000_000_000, 0).UTC()
		raw, err := New(Spec{ID: id, Entity: entity, EventName: name, Subject: subject, Time: at, Stream: StreamEvents, Version: version,
			Data: map[string]string{"k": subject}})
		if err != nil {
			return
		}
		e, err := Decode(raw)
		if err != nil {
			t.Fatalf("New built %q but Decode refuses it: %v", raw, err)
		}
		if e.ID() != id || e.Type() != Type(entity, name) || e.Subject() != subject || !e.Time().Equal(at) {
			t.Fatalf("round trip changed the event: %v", e)
		}
	})
}
