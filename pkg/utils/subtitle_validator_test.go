package utils

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSubtitleValidatorUsesTopLevelOpenAIParamsAndCustomEndpoint(t *testing.T) {
	var gotPath string
	var gotBody map[string]interface{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"你好"}}]}`))
	}))
	defer srv.Close()

	validator := NewSubtitleValidatorWithConfig(nil, SubtitleValidatorConfig{
		APIKey:    "sk-test",
		Endpoint:  srv.URL + "/v1",
		Model:     "deepseek-reasoner",
		Timeout:   10,
		MaxTokens: 2048,
		ProxyURL:  "http://127.0.0.1:7890", // loopback endpoint should bypass proxy
	})

	got, err := validator.doRequest("sys", "hello")
	if err != nil {
		t.Fatalf("doRequest failed: %v", err)
	}
	if got != "你好" {
		t.Fatalf("got %q, want 你好", got)
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q, want /v1/chat/completions", gotPath)
	}
	if _, hasSettings := gotBody["settings"]; hasSettings {
		t.Fatalf("unexpected legacy settings object in request body: %v", gotBody)
	}
	if gotBody["model"] != "deepseek-reasoner" {
		t.Fatalf("model = %v, want deepseek-reasoner", gotBody["model"])
	}
	if maxTok, ok := gotBody["max_tokens"].(float64); !ok || int(maxTok) != 2048 {
		t.Fatalf("max_tokens = %#v, want 2048", gotBody["max_tokens"])
	}
}
