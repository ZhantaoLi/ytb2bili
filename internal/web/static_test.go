package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStaticHandler_SPAFallbackRewritesPath(t *testing.T) {
	h := StaticFileHandler()

	req := httptest.NewRequest(http.MethodGet, "/videos/nonexistent-route", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for SPA fallback route, got=%d body=%s", rr.Code, rr.Body.String())
	}
	if ct := rr.Header().Get("Content-Type"); ct == "" {
		t.Fatalf("expected Content-Type header to be set")
	}
}
