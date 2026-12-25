package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"go.uber.org/zap"
)

func TestOpenAICompatibleClient_TemperatureZeroAndCustomPath(t *testing.T) {
	zero := 0.0
	client := NewOpenAICompatibleClient(&OpenAIClientConfig{
		BaseURL:        "https://generativelanguage.googleapis.com/v1beta/openai",
		Model:          "gemini-2.5-flash",
		TemperaturePtr: &zero,
		Timeout:        15,
	})
	if client.Temperature != 0 {
		t.Fatalf("Temperature = %v, want 0", client.Temperature)
	}
	if client.BaseURL != "https://generativelanguage.googleapis.com/v1beta/openai" {
		t.Fatalf("BaseURL = %q, should not append /v1 to custom path", client.BaseURL)
	}

	local := NewOpenAICompatibleClient(&OpenAIClientConfig{
		BaseURL: "http://127.0.0.1:11434",
		Model:   "qwen2.5:7b",
	})
	if local.BaseURL != "http://127.0.0.1:11434/v1" {
		t.Fatalf("local BaseURL = %q, want http://127.0.0.1:11434/v1", local.BaseURL)
	}
}

func TestProxyAwareHTTPClient_SkipsLoopback(t *testing.T) {
	proxyCfg := types.ProxyConfig{
		UseProxy:  true,
		ProxyHost: "http://127.0.0.1:7890",
	}

	localClient := newProxyAwareHTTPClient(proxyCfg, "http://127.0.0.1:11434/v1", 5*time.Second)
	if localClient.Transport != nil {
		t.Fatalf("expected nil transport (direct) for loopback target, got %T", localClient.Transport)
	}

	remoteClient := newProxyAwareHTTPClient(proxyCfg, "https://api.openai.com/v1", 5*time.Second)
	tr, ok := remoteClient.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		t.Fatalf("expected *http.Transport with Proxy set for remote target, got %T", remoteClient.Transport)
	}
}

func TestTranslateSubtitle_ProviderOrderAllowsKeylessOllama(t *testing.T) {
	cfg := types.NewDefaultConfig()
	cfg.DeepLXConfig = &types.DeepLXConfig{Enabled: true, Endpoint: "http://127.0.0.1:1188/translate"}
	cfg.OpenAICompatibleConfig = &types.OpenAICompatibleConfig{
		Enabled: true,
		BaseURL: "http://127.0.0.1:11434/v1",
		APIKey:  "",
		Model:   "qwen2.5:7b",
	}
	cfg.DeepSeekTransConfig = &types.DeepSeekTransConfig{
		Enabled: true,
		ApiKey:  "sk-test",
	}

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	task := &TranslateSubtitle{App: app}

	providers := task.getTranslationProviders()
	want := []string{"deeplx", "openai_compatible", "deepseek", "free"}
	if len(providers) != len(want) {
		t.Fatalf("providers = %v, want %v", providers, want)
	}
	for i := range want {
		if providers[i] != want[i] {
			t.Fatalf("providers[%d] = %q, want %q (all=%v)", i, providers[i], want[i], providers)
		}
	}
}

func TestOpenAICompatibleClient_SerializesZeroTemperatureAndOmitsEmptyAuth(t *testing.T) {
	var gotAuth string
	var gotBody map[string]interface{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer srv.Close()

	zero := 0.0
	client := NewOpenAICompatibleClient(&OpenAIClientConfig{
		APIKey:         "",
		BaseURL:        srv.URL + "/v1",
		Model:          "qwen2.5:7b",
		TemperaturePtr: &zero,
		Timeout:        5,
	})

	resp, err := client.ChatCompletion("sys", "hi")
	if err != nil {
		t.Fatalf("ChatCompletion failed: %v", err)
	}
	if resp != "ok" {
		t.Fatalf("resp = %q, want ok", resp)
	}
	if gotAuth != "" {
		t.Fatalf("expected empty Authorization header for keyless client, got %q", gotAuth)
	}
	tempVal, exists := gotBody["temperature"]
	if !exists {
		t.Fatalf("expected temperature field in JSON body, got %v", gotBody)
	}
	if num, ok := tempVal.(float64); !ok || num != 0 {
		t.Fatalf("temperature = %#v, want 0", tempVal)
	}
}
