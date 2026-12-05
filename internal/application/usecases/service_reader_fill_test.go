package usecases

import "testing"

func TestNewServiceFillsTheClosureReaderFromTheClosures(t *testing.T) {
	h := newZoneH(t, nil)
	if h.svc.d.ClosureReader != h.svc.d.Closures {
		t.Fatalf("ClosureReader = %v, want the Closures %v", h.svc.d.ClosureReader, h.svc.d.Closures)
	}
}
