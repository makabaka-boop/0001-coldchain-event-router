package api

import (
	"net/http"
	"strconv"

	"coldchain-event-router/internal/domain"
	"coldchain-event-router/internal/store"
)

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) {
	var input domain.RuleInput
	if appErr := s.decodeJSON(w, r, &input); appErr != nil {
		writeError(w, r, appErr)
		return
	}
	rule, appErr := s.service.CreateRule(r.Context(), input)
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusCreated, rule)
}

func (s *Server) updateRule(w http.ResponseWriter, r *http.Request) {
	var input domain.RuleUpdate
	if appErr := s.decodeJSON(w, r, &input); appErr != nil {
		writeError(w, r, appErr)
		return
	}
	rule, appErr := s.service.UpdateRule(r.Context(), r.PathValue("rule_id"), input)
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, rule)
}

func (s *Server) deactivateRule(w http.ResponseWriter, r *http.Request) {
	var input domain.DeactivateInput
	if appErr := s.decodeJSON(w, r, &input); appErr != nil {
		writeError(w, r, appErr)
		return
	}
	rule, appErr := s.service.DeactivateRule(r.Context(), r.PathValue("rule_id"), input)
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, rule)
}

func (s *Server) getRule(w http.ResponseWriter, r *http.Request) {
	rule, appErr := s.service.GetRule(r.Context(), r.PathValue("rule_id"))
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, rule)
}

func (s *Server) ruleVersions(w http.ResponseWriter, r *http.Request) {
	rules, appErr := s.service.RuleVersions(r.Context(), r.PathValue("rule_id"))
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"items": rules})
}

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	filter := store.RuleListFilter{Kind: r.URL.Query().Get("kind"), Site: r.URL.Query().Get("site"), Metric: r.URL.Query().Get("metric"), Cursor: r.URL.Query().Get("cursor")}
	if raw := r.URL.Query().Get("enabled"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, r, domain.Validation("enabled", "must be true or false"))
			return
		}
		filter.Enabled = &value
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			writeError(w, r, domain.Validation("limit", "must be between 1 and 200"))
			return
		}
		filter.Limit = value
	}
	rules, next, appErr := s.service.ListRules(r.Context(), filter)
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	writeJSON(w, r, http.StatusOK, map[string]any{"items": rules, "next_cursor": next})
}
