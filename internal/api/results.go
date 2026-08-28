package api

import (
	"net/http"
	"strconv"

	"coldchain-event-router/internal/domain"
	"coldchain-event-router/internal/store"
)

func (s *Server) getResult(w http.ResponseWriter, r *http.Request) {
	detail, appErr := s.service.GetResult(r.Context(), r.PathValue("event_id"))
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, detail)
}

func (s *Server) listResults(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := store.ResultListFilter{SiteID: query.Get("site_id"), DeviceID: query.Get("device_id"), Outcome: query.Get("outcome"), Cursor: query.Get("cursor")}
	var err error
	if filter.From, err = store.ParseTimeFilter(query.Get("from")); err != nil {
		writeError(w, r, domain.Validation("from", err.Error()))
		return
	}
	if filter.To, err = store.ParseTimeFilter(query.Get("to")); err != nil {
		writeError(w, r, domain.Validation("to", err.Error()))
		return
	}
	if filter.Limit, err = parseLimit(query.Get("limit")); err != nil {
		writeError(w, r, domain.Validation("limit", err.Error()))
		return
	}
	items, next, appErr := s.service.ListResults(r.Context(), filter)
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (s *Server) ruleHistory(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := store.HistoryFilter{RuleID: query.Get("rule_id"), OperatorName: query.Get("operator_name"), Action: query.Get("action")}
	var err error
	if filter.From, err = store.ParseTimeFilter(query.Get("from")); err != nil {
		writeError(w, r, domain.Validation("from", err.Error()))
		return
	}
	if filter.To, err = store.ParseTimeFilter(query.Get("to")); err != nil {
		writeError(w, r, domain.Validation("to", err.Error()))
		return
	}
	if filter.Limit, err = parseLimit(query.Get("limit")); err != nil {
		writeError(w, r, domain.Validation("limit", err.Error()))
		return
	}
	if raw := query.Get("cursor"); raw != "" {
		filter.Cursor, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || filter.Cursor < 1 {
			writeError(w, r, domain.Validation("cursor", "must be a positive integer"))
			return
		}
	}
	items, next, appErr := s.service.RuleHistory(r.Context(), filter)
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (s *Server) duplicateHistory(w http.ResponseWriter, r *http.Request) {
	items, appErr := s.service.DuplicateHistory(r.Context(), r.PathValue("event_id"))
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"items": items})
}

func parseLimit(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 || value > 200 {
		return 0, strconv.ErrSyntax
	}
	return value, nil
}
