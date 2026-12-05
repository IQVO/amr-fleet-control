package http

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
)

// closureRequest is the body of POST /fleets/{fleetId}/area-closures. Nothing is trimmed here: the use case and
// the aggregate decide what an empty or blank value is.
type closureRequest struct {
	ClosureID string `json:"closure_id"`
	AreaID    string `json:"area_id"`
	Reason    string `json:"reason"`
}

// validate refuses what could not be stored or logged: the ids by the rule of every id (1 to 128 characters, no
// control character), the reason for a control character only (its own bound, 200 characters, is the aggregate's).
func (b closureRequest) validate() error {
	for _, f := range []struct{ name, v string }{{"closure_id", b.ClosureID}, {"area_id", b.AreaID}} {
		if err := rejectNUL(f.name, f.v); err != nil {
			return err
		}
	}
	if strings.ContainsFunc(b.Reason, unicode.IsControl) {
		return fmt.Errorf("%w: reason must not contain control characters", errInvalidParameter)
	}
	return nil
}

// closureResponse is the closure view: it never carries a node, an edge or an order.
type closureResponse struct {
	ClosureID    string     `json:"closure_id"`
	AreaID       string     `json:"area_id"`
	Status       string     `json:"status"`
	Reason       string     `json:"reason"`
	RequestedAt  time.Time  `json:"requested_at"`
	ClearedAt    *time.Time `json:"cleared_at,omitempty"`
	Stalled      bool       `json:"stalled"`
	RobotsInside []robotRef `json:"robots_inside"`
}

func toClosure(v usecases.ClosureView) closureResponse {
	out := closureResponse{ClosureID: v.ClosureID, AreaID: v.AreaID, Status: v.Status, Reason: v.Reason, RequestedAt: v.RequestedAt.UTC(),
		ClearedAt: opt(v.ClearedAt), Stalled: v.Stalled, RobotsInside: []robotRef{}}
	for _, id := range v.RobotsInside {
		out.RobotsInside = append(out.RobotsInside, robotRef{Manufacturer: id.Manufacturer, SerialNumber: id.SerialNumber})
	}
	return out
}

// closureListResponse is the list view: every row of the fleet, not paginated.
type closureListResponse struct {
	Items []closureResponse `json:"items"`
}

func toClosureList(vs []usecases.ClosureView) closureListResponse {
	out := closureListResponse{Items: []closureResponse{}}
	for _, v := range vs {
		out.Items = append(out.Items, toClosure(v))
	}
	return out
}

// waitingResponse is the operator signal of a robot waiting at a closed area.
type waitingResponse struct {
	AreaID        string    `json:"area_id"`
	NodeID        string    `json:"node_id"`
	Since         time.Time `json:"since"`
	ClosureID     string    `json:"closure_id"`
	ClosureStatus string    `json:"closure_status"`
}

func toWaiting(v *usecases.WaitingView) *waitingResponse {
	if v == nil {
		return nil
	}
	return &waitingResponse{AreaID: v.AreaID, NodeID: v.NodeID, Since: v.Since.UTC(), ClosureID: v.ClosureID, ClosureStatus: v.ClosureStatus}
}
