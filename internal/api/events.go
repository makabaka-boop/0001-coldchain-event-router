package api

import (
	"net/http"

	"coldchain-event-router/internal/domain"
	"coldchain-event-router/internal/service"
)

func (s *Server) submitEvent(w http.ResponseWriter, r *http.Request) {
	var event domain.Event
	if appErr := s.decodeJSON(w, r, &event); appErr != nil {
		writeError(w, r, appErr)
		return
	}
	ctx := r.Context()
	resultCh := s.service.SubmitEventAsync(ctx, event, requestIDFrom(ctx))
	var submission service.EventSubmission
	select {
	case <-ctx.Done():
		// Request was cancelled (client disconnect or timeout). Do not close
		// the channel: SubmitEventAsync owns the sender and would panic if it
		// delivered onto a closed channel. The goroutine observes ctx.Done()
		// and abandons its result instead.
		return
	case submission = <-resultCh:
	}
	result, appErr := submission.Result, submission.AppError
	if appErr != nil {
		writeError(w, r, appErr)
		return
	}
	if result.Outcome == "NO_ROUTE" {
		noRoute := domain.NewError(http.StatusUnprocessableEntity, "NO_ROUTE", "valid event was saved but no route matched")
		noRoute.Details = map[string]any{
			"event_id": result.EventID, "outcome": result.Outcome, "duplicate": result.Duplicate,
			"payload_mismatch": result.PayloadMismatch, "reason": result.Reason,
		}
		writeError(w, r, noRoute)
		return
	}
	status := http.StatusCreated
	if result.Duplicate {
		status = http.StatusOK
	}
	writeJSON(w, r, status, result)
}
