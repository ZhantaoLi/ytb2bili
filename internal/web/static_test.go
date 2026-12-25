package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestStaticHandler_ServesSubpageWithAndWithoutTrailingSlash(t *testing.T) {
	h := StaticFileHandler()

	for _, target := range []string{"/settings", "/settings/"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got=%d location=%s", target, rr.Code, rr.Header().Get("Location"))
		}
		if !strings.Contains(rr.Body.String(), "/app/settings/page-") {
			t.Fatalf("GET %s served wrong HTML (expected settings page chunk)", target)
		}
	}
}
