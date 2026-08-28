package api

import (
	"net/http"
)

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	version, appErr := s.service.Health(r.Context())
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{
		"status": "ok", "database": "ok", "schema_version": version,
	})
}
