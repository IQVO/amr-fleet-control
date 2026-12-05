package http

import (
	"net/http"
	"net/url"

	"github.com/IQVO/amr-fleet-control/internal/application/usecases"
)

func (s *Server) handleRequestAreaClosure(w http.ResponseWriter, r *http.Request) {
	p, err := params(r, "fleetId")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var body closureRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, r, err)
		return
	}
	if err := body.validate(); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.RequestClosure(r.Context(), usecases.ClosureRequest{FleetID: p["fleetId"], ClosureID: body.ClosureID,
		AreaID: body.AreaID, Reason: body.Reason})
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Location", "/fleets/"+url.PathEscape(p["fleetId"])+"/area-closures/"+url.PathEscape(v.ClosureID))
	writeJSON(w, http.StatusAccepted, toClosure(v))
}

func (s *Server) handleListAreaClosures(w http.ResponseWriter, r *http.Request) {
	p, err := params(r, "fleetId")
	if err != nil {
		writeError(w, r, err)
		return
	}
	vs, err := s.Service.Closures(r.Context(), p["fleetId"])
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toClosureList(vs))
}

func (s *Server) handleGetAreaClosure(w http.ResponseWriter, r *http.Request) {
	p, err := params(r, "fleetId", "closureId")
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.Closure(r.Context(), p["fleetId"], p["closureId"])
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toClosure(v))
}

// handleReopenAreaClosure answers 200 with the closure OPEN, also for one that already was. The request has no body
// and a body sent anyway is not read.
func (s *Server) handleReopenAreaClosure(w http.ResponseWriter, r *http.Request) {
	p, err := params(r, "fleetId", "closureId")
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.ReopenClosure(r.Context(), p["fleetId"], p["closureId"])
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toClosure(v))
}
