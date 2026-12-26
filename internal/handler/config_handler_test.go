package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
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
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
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

func TestNormalizeCookiesToNetscape_HostPrefix(t *testing.T) {
	now := time.Unix(1700000000, 0)
	normalized, count, _, _, err := normalizeCookiesToNetscape("__Host-GAPS=abc; SID=xyz", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}
	if !strings.Contains(normalized, "www.youtube.com\tFALSE\t/\tTRUE\t") {
		t.Fatalf("__Host- cookie should use host-only domain www.youtube.com and FALSE subdomain flag, got:\n%s", normalized)
	}
	if !strings.Contains(normalized, ".youtube.com\tTRUE\t/\tFALSE\t") {
		t.Fatalf("regular SID cookie should keep .youtube.com and TRUE subdomain flag, got:\n%s", normalized)
	}
}

func TestYouTubeCookiesPriorityOverrideStatus(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmpDir, "config.toml")
	cfg.DataPath = filepath.Join(tmpDir, "data")

	overrideDir := filepath.Join(cfg.DataPath, "cookies")
	if err := os.MkdirAll(overrideDir, 0755); err != nil {
		t.Fatalf("mkdir override dir: %v", err)
	}
	overrideFile := filepath.Join(overrideDir, "cookies_override.txt")
	overrideContent := "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1900000000\tSID\toverride_sid\n"
	if err := os.WriteFile(overrideFile, []byte(overrideContent), 0600); err != nil {
		t.Fatalf("write override file: %v", err)
	}

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.Init(nil)
	NewConfigHandler(app).RegisterRoutes(app)

	body, _ := json.Marshal(map[string]string{
		"content": "SID=s1; LOGIN_INFO=l1; APISID=a1",
	})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/config/youtube-cookies", bytes.NewReader(body))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d, body = %s", putRec.Code, putRec.Body.String())
	}

	var putEnv struct {
		Data YouTubeCookiesStatusResponse `json:"data"`
	}
	if err := json.Unmarshal(putRec.Body.Bytes(), &putEnv); err != nil {
		t.Fatalf("decode PUT response: %v", err)
	}
	if !putEnv.Data.PriorityOverride || putEnv.Data.Path != overrideFile {
		t.Fatalf("unexpected override status: %+v", putEnv.Data)
	}
	if putEnv.Data.CookieCount != 1 {
		t.Fatalf("PUT cookie_count = %d, want 1 (from active override file)", putEnv.Data.CookieCount)
	}

	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/config/youtube-cookies", nil)
	delRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE status = %d, body = %s", delRec.Code, delRec.Body.String())
	}
	var delEnv struct {
		Data YouTubeCookiesStatusResponse `json:"data"`
	}
	if err := json.Unmarshal(delRec.Body.Bytes(), &delEnv); err != nil {
		t.Fatalf("decode DELETE response: %v", err)
	}
	if !delEnv.Data.Exists || delEnv.Data.Format != "netscape" || delEnv.Data.CookieCount != 1 {
		t.Fatalf("DELETE status should reflect remaining active override file, got %+v", delEnv.Data)
	}
}

func TestProxyTestParsesChunkedBody(t *testing.T) {
	app := core.NewServer(types.NewDefaultConfig(), zap.NewNop().Sugar())
	app.Init(nil)
	NewConfigHandler(app).RegisterRoutes(app)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/config/proxy/test", strings.NewReader(`{"proxyHost":"ftp://127.0.0.1:21"}`))
	req.Header.Set("Content-Type", "application/json")
	req.ContentLength = -1 // simulate chunked transfer encoding
	rec := httptest.NewRecorder()

	app.Engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "代理协议") {
		t.Fatalf("expected invalid scheme message from chunked body, got %s", rec.Body.String())
	}
}

func TestConfigValidationReturns400AndDeepSeekHasApiKey(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmpDir, "config.toml")
	cfg.DeepSeekTransConfig = &types.DeepSeekTransConfig{
		Enabled:   true,
		ApiKey:    "sk-test-123456",
		Model:     "deepseek-chat",
		Endpoint:  "https://api.deepseek.com",
		Timeout:   60,
		MaxTokens: 4000,
	}

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.Init(nil)
	NewConfigHandler(app).RegisterRoutes(app)

	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPut, "/api/v1/config/deepseek", `{"endpoint":"ftp://bad.host"}`},
		{http.MethodPut, "/api/v1/config/openai", `{"temperature":3}`},
		{http.MethodPut, "/api/v1/config/openai", `{"base_url":"file:///etc/passwd"}`},
		{http.MethodPut, "/api/v1/config/deeplx", `{"timeout":0}`},
		{http.MethodPut, "/api/v1/config/gemini", `{"max_tokens":-1}`},
		{http.MethodPut, "/api/v1/config/whisper", `{"threads":-2}`},
		{http.MethodPut, "/api/v1/config/bilibili", `{"copyright":9}`},
		{http.MethodPut, "/api/v1/config/bilibili", `{"tid":0}`},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.Engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s %s: status = %d, want 400 (body=%s)", tc.method, tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/config/deepseek", nil)
	getRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET deepseek status = %d", getRec.Code)
	}
	var env struct {
		Data DeepSeekConfigResponse `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode deepseek GET: %v", err)
	}
	if !env.Data.HasApiKey {
		t.Fatalf("expected has_api_key=true, got %+v", env.Data)
	}

	// Verify whitespace trimming on DeepSeek and Proxy updates
	trimReq := httptest.NewRequest(http.MethodPut, "/api/v1/config/deepseek", strings.NewReader(`{"model":"  deepseek-reasoner  ","endpoint":"  https://api.deepseek.com/v1  "}`))
	trimReq.Header.Set("Content-Type", "application/json")
	trimRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(trimRec, trimReq)
	if trimRec.Code != http.StatusOK {
		t.Fatalf("PUT deepseek trim status = %d, body = %s", trimRec.Code, trimRec.Body.String())
	}
	dsCfg := cfg.GetDeepSeekConfig()
	if dsCfg.Model != "deepseek-reasoner" || dsCfg.Endpoint != "https://api.deepseek.com/v1" {
		t.Fatalf("expected trimmed deepseek config, got model=%q endpoint=%q", dsCfg.Model, dsCfg.Endpoint)
	}

	proxyTrimReq := httptest.NewRequest(http.MethodPut, "/api/v1/config/proxy", strings.NewReader(`{"proxyHost":"  http://127.0.0.1:7890  "}`))
	proxyTrimReq.Header.Set("Content-Type", "application/json")
	proxyTrimRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(proxyTrimRec, proxyTrimReq)
	if proxyTrimRec.Code != http.StatusOK {
		t.Fatalf("PUT proxy trim status = %d, body = %s", proxyTrimRec.Code, proxyTrimRec.Body.String())
	}
	if got := cfg.GetProxyConfig().ProxyHost; got != "http://127.0.0.1:7890" {
		t.Fatalf("expected trimmed proxy host, got %q", got)
	}
}

func TestGetRuntimeStatusEndpoint(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmpDir, "config.toml")
	cfg.DataPath = filepath.Join(tmpDir, "data")
	cfg.ProxyConfig.UseProxy = true
	cfg.ProxyConfig.ProxyHost = "http://127.0.0.1:7890"
	cfg.AutoUpload = false

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.Init(nil)
	NewConfigHandler(app).RegisterRoutes(app)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/config/runtime-status", nil)
	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	var env struct {
		Code int                   `json:"code"`
		Data RuntimeStatusResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal runtime-status: %v", err)
	}
	if env.Code != 200 {
		t.Fatalf("code = %d, want 200", env.Code)
	}
	if !env.Data.Proxy.UseProxy || env.Data.Proxy.ProxyHost != "http://127.0.0.1:7890" {
		t.Fatalf("unexpected proxy status: %+v", env.Data.Proxy)
	}
	if env.Data.AutoUpload {
		t.Fatalf("expected auto_upload=false")
	}
}
