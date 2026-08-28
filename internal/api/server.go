package api

import (
	"net/http"
	"time"

	"coldchain-event-router/internal/service"
)

type Server struct {
	service      *service.Service
	maxBodyBytes int64
	assets       http.Handler
}

func New(svc *service.Service, maxBodyBytes int64, assets http.Handler) *Server {
	return &Server{service: svc, maxBodyBytes: maxBodyBytes, assets: assets}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /v1/rules", s.createRule)
	mux.HandleFunc("GET /v1/rules", s.listRules)
	mux.HandleFunc("GET /v1/rules/{rule_id}", s.getRule)
	mux.HandleFunc("PUT /v1/rules/{rule_id}", s.updateRule)
	mux.HandleFunc("POST /v1/rules/{rule_id}/deactivate", s.deactivateRule)
	mux.HandleFunc("GET /v1/rules/{rule_id}/versions", s.ruleVersions)
	mux.HandleFunc("POST /v1/events", s.submitEvent)
	mux.HandleFunc("GET /v1/results", s.listResults)
	mux.HandleFunc("GET /v1/results/{event_id}", s.getResult)
	mux.HandleFunc("GET /v1/history/rules", s.ruleHistory)
	mux.HandleFunc("GET /v1/history/events/{event_id}/duplicates", s.duplicateHistory)
	mux.Handle("GET /", s.assets)
	return s.recoverPanic(s.requestID(s.securityHeaders(s.accessLog(mux))))
}

func NewHTTPServer(address string, handler http.Handler, readTimeout, writeTimeout, idleTimeout time.Duration) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    32 * 1024,
	}
}
