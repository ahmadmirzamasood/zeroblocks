package server

import (
	"net/http"
)

func (s *Server) handleCheckUpdates(w http.ResponseWriter, r *http.Request) {
	status := s.updater.Check(r.Context())
	writeJSON(w, http.StatusOK, status)
}
