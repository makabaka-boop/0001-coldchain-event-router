package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"coldchain-event-router/internal/domain"
)

type successEnvelope struct {
	Data      any    `json:"data"`
	RequestID string `json:"request_id"`
}

type errorEnvelope struct {
	Error errorPayload `json:"error"`
}

type errorPayload struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Field     string         `json:"field,omitempty"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"request_id"`
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(successEnvelope{Data: data, RequestID: requestIDFrom(r.Context())}); err != nil {
		slog.Error("encode success response", "request_id", requestIDFrom(r.Context()), "error", err)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, appErr *domain.AppError) {
	status := appErr.Status
	if status == 0 {
		status = http.StatusInternalServerError
	}
	if status >= 500 && appErr.Cause != nil {
		slog.Error("request failed", "request_id", requestIDFrom(r.Context()), "code", appErr.Code, "error", appErr.Cause)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	payload := errorPayload{Code: appErr.Code, Message: appErr.Message, Field: appErr.Field, Details: appErr.Details, RequestID: requestIDFrom(r.Context())}
	if err := json.NewEncoder(w).Encode(errorEnvelope{Error: payload}); err != nil {
		slog.Error("encode error response", "request_id", requestIDFrom(r.Context()), "error", err)
	}
}

func (s *Server) decodeJSON(w http.ResponseWriter, r *http.Request, target any) *domain.AppError {
	if contentType := r.Header.Get("Content-Type"); contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || (mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json")) {
			return domain.NewError(http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Content-Type must be application/json")
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.maxBodyBytes)
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return domain.NewError(http.StatusRequestEntityTooLarge, "REQUEST_TOO_LARGE", "request body exceeds 64 KiB")
		}
		return domain.NewError(http.StatusBadRequest, "INVALID_JSON", "request body could not be read")
	}
	if len(bytes.TrimSpace(payload)) == 0 {
		return domain.NewError(http.StatusBadRequest, "INVALID_JSON", "request body is required")
	}
	if !utf8.Valid(payload) {
		return domain.NewError(http.StatusBadRequest, "INVALID_UTF8", "request body must be valid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return domain.NewError(http.StatusBadRequest, "INVALID_JSON", "request body is required")
		}
		message := "request body must be valid JSON"
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			message = err.Error()
		}
		return domain.NewError(http.StatusBadRequest, "INVALID_JSON", message)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return domain.NewError(http.StatusBadRequest, "INVALID_JSON", "request body must contain a single JSON object")
	}
	return nil
}

func internalHTTPError() *domain.AppError {
	return domain.NewError(http.StatusInternalServerError, "INTERNAL_ERROR", "an internal error occurred")
}
