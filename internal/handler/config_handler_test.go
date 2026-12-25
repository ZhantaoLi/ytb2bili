package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"go.uber.org/zap"
)

func TestConfigDebugRouteIsNotRegistered(t *testing.T) {
	app := core.NewServer(types.NewDefaultConfig(), zap.NewNop().Sugar())
	app.Init(nil)
	NewConfigHandler(app).RegisterRoutes(app)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/config/debug", nil)
	rec := httptest.NewRecorder()

	app.Engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestNormalizeCookiesToNetscape_HeaderConversion(t *testing.T) {
	now := time.Unix(1700000000, 0)
	raw := "Cookie: SID=secret_sid; __Secure-1PSID=secret_1psid; PREF=tz=Asia.Shanghai"
	normalized, count, format, authNames, err := normalizeCookiesToNetscape(raw, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if format != "header" {
		t.Fatalf("format = %q, want header", format)
	}
	if count != 3 {
		t.Fatalf("count = %d, want 3", count)
	}
	if !strings.HasPrefix(normalized, "# Netscape HTTP Cookie File\n") {
		t.Fatalf("missing netscape header: %q", normalized)
	}
	if len(authNames) != 2 || authNames[0] != "SID" || authNames[1] != "__Secure-1PSID" {
		t.Fatalf("authNames = %v, want [SID __Secure-1PSID]", authNames)
	}
}

func TestYouTubeCookiesEndpointsDoNotLeakValues(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmpDir, "config.toml")
	cfg.DataPath = filepath.Join(tmpDir, "data")

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.Init(nil)
	NewConfigHandler(app).RegisterRoutes(app)

	secretVal := "SUPER_SECRET_COOKIE_VALUE_12345"
	body, _ := json.Marshal(map[string]string{
		"content": "SID=" + secretVal + "; LOGIN_INFO=ANOTHER_SECRET",
	})

	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/config/youtube-cookies", bytes.NewReader(body))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", putRec.Code, putRec.Body.String())
	}
	if strings.Contains(putRec.Body.String(), secretVal) {
		t.Fatal("PUT response leaked cookie value")
	}

	cookiePath := filepath.Join(tmpDir, "cookies.txt")
	info, err := os.Stat(cookiePath)
	if err != nil {
		t.Fatalf("cookies.txt not written: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("cookies.txt perm = %o, want 0600", info.Mode().Perm())
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/config/youtube-cookies", nil)
	getRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status = %d, body = %s", getRec.Code, getRec.Body.String())
	}
	if strings.Contains(getRec.Body.String(), secretVal) {
		t.Fatal("GET response leaked cookie value")
	}
}

func TestValidateProxyURL(t *testing.T) {
	if err := validateProxyURL("http://127.0.0.1:7890"); err != nil {
		t.Fatalf("expected valid http proxy, got %v", err)
	}
	if err := validateProxyURL("socks5://127.0.0.1:10808"); err != nil {
		t.Fatalf("expected valid socks5 proxy, got %v", err)
	}
	if err := validateProxyURL("ftp://127.0.0.1:21"); err == nil {
		t.Fatal("expected invalid scheme error")
	}
	if err := validateProxyURL("http://"); err == nil {
		t.Fatal("expected missing host error")
	}
}
