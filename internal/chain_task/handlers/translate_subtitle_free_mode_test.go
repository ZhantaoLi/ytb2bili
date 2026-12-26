package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"go.uber.org/zap"
)

func TestTranslateSubtitleExecuteUsesFreeGoogleGTXWhenCloudTranslationDisabled(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "free-mode-video"

	sourceSRT := filepath.Join(tmpDir, videoID+".srt")
	if err := os.WriteFile(sourceSRT, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello world\n\n2\n00:00:02,000 --> 00:00:03,000\nGood morning\n\n"), 0644); err != nil {
		t.Fatalf("write source srt: %v", err)
	}

	gtxCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gtx":
			gtxCalls++
			if got := r.URL.Query().Get("client"); got != "gtx" {
				t.Fatalf("client = %q, want gtx", got)
			}
			_ = json.NewEncoder(w).Encode([]interface{}{
				[]interface{}{
					[]interface{}{"你好，世界\n", "Hello world\n"},
					[]interface{}{"早上好", "Good morning"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	restoreFreeTranslateEndpoints(t, server.URL+"/gtx", server.URL+"/mymemory", server.URL+"/google")

	cfg := types.NewDefaultConfig()
	cfg.DeepSeekTransConfig.Enabled = false
	cfg.DeepSeekTransConfig.ApiKey = ""
	cfg.DeepLXConfig.Enabled = false
	cfg.OpenAICompatibleConfig.Enabled = false

	task := &TranslateSubtitle{
		BaseTask: base.BaseTask{
			Name: "translate_subtitles",
			StateManager: &manager.StateManager{
				VideoID:    videoID,
				CurrentDir: tmpDir,
			},
		},
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	context := map[string]interface{}{}

	if ok := task.Execute(context); !ok {
		t.Fatalf("expected free mode to succeed via Google GTX batch, context=%v", context)
	}

	if _, exists := context["error"]; exists {
		t.Fatalf("expected no error in free mode, context=%v", context)
	}
	if gtxCalls != 1 {
		t.Fatalf("expected 2 lines to batch into 1 GTX request, got %d", gtxCalls)
	}
	if got := context["translated_count"]; got != 2 {
		t.Fatalf("translated_count = %v, want 2", got)
	}

	zhContent, err := os.ReadFile(filepath.Join(tmpDir, "zh.srt"))
	if err != nil {
		t.Fatalf("expected zh.srt in free mode: %v", err)
	}
	if !strings.Contains(string(zhContent), "你好，世界") || !strings.Contains(string(zhContent), "早上好") {
		t.Fatalf("zh.srt = %q, want translated batch text", string(zhContent))
	}
}

func TestTranslateSubtitleExecutePrefersOriginalSRTOverStaleVideoIDSRT(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "bcut-source-video"

	enSRT := filepath.Join(tmpDir, "en.srt")
	if err := os.WriteFile(enSRT, []byte("1\n00:00:01,000 --> 00:00:02,000\nFresh Bcut source\n\n"), 0644); err != nil {
		t.Fatalf("write en srt: %v", err)
	}
	staleSRT := filepath.Join(tmpDir, videoID+".srt")
	if err := os.WriteFile(staleSRT, []byte("1\n00:00:00,000 --> 00:00:00,000\nstale placeholder\n\n"), 0644); err != nil {
		t.Fatalf("write stale srt: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gtx":
			if got := r.URL.Query().Get("q"); got != "Fresh Bcut source" {
				t.Fatalf("translated source = %q, want en.srt content", got)
			}
			_ = json.NewEncoder(w).Encode([]interface{}{
				[]interface{}{
					[]interface{}{"新的必剪字幕", "Fresh Bcut source"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	restoreFreeTranslateEndpoints(t, server.URL+"/gtx", server.URL+"/mymemory", server.URL+"/google")

	cfg := types.NewDefaultConfig()
	cfg.DeepSeekTransConfig.Enabled = false
	cfg.DeepLXConfig.Enabled = false
	cfg.OpenAICompatibleConfig.Enabled = false

	task := &TranslateSubtitle{
		BaseTask: base.BaseTask{
			Name: "translate_subtitles",
			StateManager: &manager.StateManager{
				VideoID:     videoID,
				CurrentDir:  tmpDir,
				OriginalSRT: enSRT,
			},
		},
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	context := map[string]interface{}{}
	if ok := task.Execute(context); !ok {
		t.Fatalf("Execute() = false, context=%v", context)
	}
	if got := context["en_srt_path"]; got != enSRT {
		t.Fatalf("en_srt_path = %v, want %s", got, enSRT)
	}

	zhContent, err := os.ReadFile(filepath.Join(tmpDir, "zh.srt"))
	if err != nil {
		t.Fatalf("read zh.srt: %v", err)
	}
	if strings.Contains(string(zhContent), "stale") {
		t.Fatalf("zh.srt used stale subtitle: %q", string(zhContent))
	}
	if !strings.Contains(string(zhContent), "新的必剪字幕") {
		t.Fatalf("zh.srt = %q, want translated Bcut subtitle", string(zhContent))
	}
}

func TestTranslateSubtitleFailsWhenSourceSubtitleMissing(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "missing-source-subtitle"

	cfg := types.NewDefaultConfig()
	cfg.DeepSeekTransConfig.Enabled = false

	task := &TranslateSubtitle{
		BaseTask: base.BaseTask{
			Name: "translate_subtitles",
			StateManager: &manager.StateManager{
				VideoID:    videoID,
				CurrentDir: tmpDir,
			},
		},
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	context := map[string]interface{}{}
	if ok := task.Execute(context); ok {
		t.Fatalf("Execute() = true, want false when source subtitle is missing; context=%v", context)
	}
	if _, exists := context["error"]; !exists {
		t.Fatalf("expected context error for missing source subtitle, context=%v", context)
	}
}

func TestTranslateSubtitleUsesDeepLXWhenConfigured(t *testing.T) {
	var requests []map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}

		var req map[string]string
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		requests = append(requests, req)

		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"code": 200,
			"data": "ZH:" + req["text"],
		})
	}))
	defer server.Close()

	cfg := types.NewDefaultConfig()
	cfg.DeepSeekTransConfig.Enabled = false
	cfg.DeepLXConfig = &types.DeepLXConfig{
		Enabled:    true,
		Endpoint:   server.URL,
		SourceLang: "EN",
		TargetLang: "ZH",
		Timeout:    5,
	}

	task := &TranslateSubtitle{
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	got, err := task.translateGroupSimple([]string{"Hello world", "Good night"})
	if err != nil {
		t.Fatalf("translateGroupSimple() returned error: %v", err)
	}

	want := []string{"ZH:Hello world", "ZH:Good night"}
	if len(got) != len(want) {
		t.Fatalf("translated count = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("translated[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	if len(requests) != 2 {
		t.Fatalf("request count = %d, want 2", len(requests))
	}
	if requests[0]["source_lang"] != "EN" || requests[0]["target_lang"] != "ZH" {
		t.Fatalf("unexpected language payload: %#v", requests[0])
	}
}

func TestTranslateSubtitleFreeProviderFallsBackThroughMyMemoryToGoogleMobile(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gtx":
			http.Error(w, "too many requests", http.StatusTooManyRequests)
		case "/mymemory":
			if got := r.URL.Query().Get("langpair"); got != "en|zh-CN" {
				t.Fatalf("langpair = %q, want en|zh-CN", got)
			}
			// Simulate MyMemory quota warning text (must be rejected, not written into subtitle!)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"responseData":   map[string]string{"translatedText": "MYMEMORY WARNING: YOU USED ALL AVAILABLE FREE TRANSLATIONS FOR TODAY."},
				"responseStatus": 200,
			})
		case "/google":
			if got := r.URL.Query().Get("tl"); got != "zh-CN" {
				t.Fatalf("google tl = %q, want zh-CN", got)
			}
			_, _ = w.Write([]byte(`<div class="result-container">晚安</div>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	restoreFreeTranslateEndpoints(t, server.URL+"/gtx", server.URL+"/mymemory", server.URL+"/google")

	cfg := types.NewDefaultConfig()
	cfg.DeepSeekTransConfig.Enabled = false
	cfg.DeepLXConfig.Enabled = false
	cfg.OpenAICompatibleConfig.Enabled = false

	task := &TranslateSubtitle{
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	got, err := task.translateGroupSimple([]string{"Good night"})
	if err != nil {
		t.Fatalf("translateGroupSimple() returned error: %v", err)
	}
	if len(got) != 1 || got[0] != "晚安" {
		t.Fatalf("translated = %#v, want google mobile fallback result", got)
	}
}

func TestTranslateSubtitleFreeProvidersPreserveAllErrorsAndActionableMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gtx":
			http.Error(w, "not found", http.StatusNotFound)
		case "/mymemory":
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		case "/google":
			http.Error(w, "rate limited", http.StatusTooManyRequests)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	restoreFreeTranslateEndpoints(t, server.URL+"/gtx", server.URL+"/mymemory", server.URL+"/google")

	cfg := types.NewDefaultConfig()
	cfg.DeepSeekTransConfig.Enabled = false
	cfg.DeepLXConfig.Enabled = false
	cfg.OpenAICompatibleConfig.Enabled = false

	task := &TranslateSubtitle{
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	_, err := task.translateGroupSimple([]string{"Hello world"})
	if err == nil {
		t.Fatal("expected error when all free providers fail")
	}
	friendly := task.getTranslationError(err)
	for _, want := range []string{"默认免费翻译源暂时不可用", "google_gtx", "mymemory", "google_m", "系统设置"} {
		if !strings.Contains(friendly, want) {
			t.Fatalf("friendly error %q missing %q", friendly, want)
		}
	}
}

func TestTranslateSubtitleUsesOpenAICompatibleWhenConfigured(t *testing.T) {
	var gotAuth string
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path

		var req OpenAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if req.Model != "local-test-model" {
			t.Fatalf("model = %q, want local-test-model", req.Model)
		}

		_ = json.NewEncoder(w).Encode(OpenAIResponse{
			Choices: []OpenAIChoice{
				{Message: OpenAIMessage{Role: "assistant", Content: "你好###SENTENCE_BREAK###晚安"}},
			},
		})
	}))
	defer server.Close()

	cfg := types.NewDefaultConfig()
	cfg.DeepSeekTransConfig.Enabled = false
	cfg.DeepLXConfig.Enabled = false
	cfg.OpenAICompatibleConfig = &types.OpenAICompatibleConfig{
		Enabled:     true,
		APIKey:      "local-test-key",
		BaseURL:     server.URL,
		Model:       "local-test-model",
		Timeout:     5,
		MaxTokens:   1000,
		Temperature: 0.1,
	}

	task := &TranslateSubtitle{
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	got, err := task.translateGroupSimple([]string{"Hello", "Good night"})
	if err != nil {
		t.Fatalf("translateGroupSimple() returned error: %v", err)
	}

	want := []string{"你好", "晚安"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("translated[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	if gotPath != "/v1/chat/completions" {
		t.Fatalf("request path = %q, want /v1/chat/completions", gotPath)
	}
	if gotAuth != "Bearer local-test-key" {
		t.Fatalf("Authorization = %q, want Bearer local-test-key", gotAuth)
	}
}

func restoreFreeTranslateEndpoints(t *testing.T, googleGTX, myMemory, googleMobile string) {
	t.Helper()

	oldGTX := freeGoogleGTXURL
	oldMyMemory := freeMyMemoryURL
	oldGoogle := freeGoogleTranslateURL
	oldDelay := freeTranslateRequestDelay

	freeGoogleGTXURL = googleGTX
	freeMyMemoryURL = myMemory
	freeGoogleTranslateURL = googleMobile
	freeTranslateRequestDelay = 0

	t.Cleanup(func() {
		freeGoogleGTXURL = oldGTX
		freeMyMemoryURL = oldMyMemory
		freeGoogleTranslateURL = oldGoogle
		freeTranslateRequestDelay = oldDelay
	})
}

func TestTranslateSubtitleSkipsWhenSourceIsAlreadyChinese(t *testing.T) {
	tmpDir := t.TempDir()
	enSRT := filepath.Join(tmpDir, "en.srt")
	content := "1\n00:00:01,000 --> 00:00:03,000\n大家好，欢迎收看今天的视频教程\n\n"
	if err := os.WriteFile(enSRT, []byte(content), 0644); err != nil {
		t.Fatalf("write chinese srt: %v", err)
	}

	// Point all free endpoints to failing URLs to prove zero external calls are made
	restoreFreeTranslateEndpoints(t, "http://127.0.0.1:1/gtx", "http://127.0.0.1:1/mm", "http://127.0.0.1:1/g")

	cfg := types.NewDefaultConfig()
	task := &TranslateSubtitle{
		BaseTask: base.BaseTask{
			Name: "translate_subtitles",
			StateManager: &manager.StateManager{
				VideoID:     "already-zh",
				CurrentDir:  tmpDir,
				OriginalSRT: enSRT,
			},
		},
		App:        &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()},
		GroupSize:  25,
		MaxWorkers: 1,
	}

	ctx := map[string]interface{}{}
	if ok := task.Execute(ctx); !ok {
		t.Fatalf("Execute() = false, want true for already-Chinese subtitle, ctx=%v", ctx)
	}
	zhBytes, err := os.ReadFile(filepath.Join(tmpDir, "zh.srt"))
	if err != nil {
		t.Fatalf("read zh.srt: %v", err)
	}
	if !strings.Contains(string(zhBytes), "大家好，欢迎收看今天的视频教程") {
		t.Fatalf("zh.srt = %q, want original Chinese subtitle copied directly", string(zhBytes))
	}
}

func TestDetectSourceLanguageFromTextsForMyMemory(t *testing.T) {
	if got := detectSourceLanguageFromTexts([]string{"안녕하세요 여러분"}, "en"); got != "ko" {
		t.Fatalf("Korean detection = %q, want ko", got)
	}
	if got := detectSourceLanguageFromTexts([]string{"こんにちは、今日はいい天気ですね"}, "en"); got != "ja" {
		t.Fatalf("Japanese detection = %q, want ja", got)
	}
	if got := detectSourceLanguageFromTexts([]string{"Hello everyone"}, "en"); got != "en" {
		t.Fatalf("English fallback = %q, want en", got)
	}
}
