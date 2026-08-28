package web

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedAssetsContainAPIIntegrations(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/", "/app.js", "/styles.css"} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		body, _ := io.ReadAll(rec.Result().Body)
		if len(body) == 0 {
			t.Fatalf("%s empty", path)
		}
	}
	req := httptest.NewRequest("GET", "/app.js", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	script := rec.Body.String()
	for _, endpoint := range []string{"/v1/rules", "/v1/events", "/v1/results", "/v1/history/rules"} {
		if !strings.Contains(script, endpoint) {
			t.Fatalf("frontend does not call %s", endpoint)
		}
	}
}
