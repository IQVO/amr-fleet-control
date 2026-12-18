package mqtt

import (
	"context"
	"strings"
	"testing"

	"github.com/IQVO/amr-fleet-control/internal/adapters/vda5050"
)

// FuzzDispatchRawMessage: whatever a robot (or anything on the broker) publishes, the worker's dispatch
// neither panics nor applies a message to another robot than its topic names: every message the uplink
// receives carries the topic's robot, and a topic outside vda5050/v3/<m>/<s>/<name> reaches nothing.
func FuzzDispatchRawMessage(f *testing.F) {
	f.Add("vda5050/v3/EMU/R1/state", []byte(`{`+hdr+`,"lastNodeId":"P1"}`))
	f.Add("vda5050/v3/EMU/R1/connection", []byte(`{`+hdr+`,"connectionState":"ONLINE"}`))
	f.Add("vda5050/v3/EMU/R1/factsheet", []byte(`{`+hdr+`}`))
	f.Add("vda5050/v3/EMU/R2/state", []byte(`{`+hdr+`}`))
	f.Add("vda5050/v3/EMU/R1/order", []byte(`{}`))
	f.Add("", []byte(nil))
	f.Add("vda5050/v3/EMU/R1/state", []byte(`{`))
	f.Fuzz(func(t *testing.T, topic string, payload []byte) {
		up := &recUplink{}
		l := newFleetLink(up, (&logSink{}).logger())
		l.dispatch(context.Background(), topic, payload)
		got := up.all()
		if len(got) == 0 {
			return
		}
		id, _, ok := vda5050.ParseTopic(topic)
		if !ok || len(got) != 1 {
			t.Fatalf("topic %q delivered %v", topic, got)
		}
		// recUplink records "<kind> <manufacturer>/<serial> ..."
		fields := strings.Fields(got[0])
		if len(fields) < 2 || fields[1] != id.Key() {
			t.Fatalf("topic robot %s, but the uplink got %q", id.Key(), got[0])
		}
	})
}
