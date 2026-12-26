package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"go.uber.org/zap"
)

func TestTranscribeWithWhisperAPIReturnsSRT(t *testing.T) {
	var gotModel, gotLang, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("path = %s, want /v1/audio/transcriptions", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotModel = r.FormValue("model")
		gotLang = r.FormValue("language")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("1\n00:00:00,000 --> 00:00:02,500\nHello from Whisper API\n"))
	}))
	defer srv.Close()

	audioPath := filepath.Join(t.TempDir(), "sample.mp3")
	if err := os.WriteFile(audioPath, []byte("fake-mp3-data"), 0644); err != nil {
		t.Fatalf("write fake audio: %v", err)
	}

	srt, err := transcribeWithWhisperAPI(
		context.Background(),
		types.WhisperConfig{
			Provider:   "whisper_api",
			APIBaseURL: srv.URL + "/v1",
			APIKey:     "sk-test-key",
			Model:      "whisper-large-v3-turbo",
		},
		types.ProxyConfig{},
		audioPath,
		"en-US",
	)
	if err != nil {
		t.Fatalf("transcribeWithWhisperAPI() error = %v", err)
	}
	if gotAuth != "Bearer sk-test-key" || gotModel != "whisper-large-v3-turbo" || gotLang != "en" {
		t.Fatalf("unexpected request fields: auth=%q model=%q lang=%q", gotAuth, gotModel, gotLang)
	}
	if !strings.Contains(srt, "Hello from Whisper API") {
		t.Fatalf("unexpected srt: %q", srt)
	}
}

func TestTranscribeWithWhisperAPIConvertsJSONFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"segments":[{"start":1.5,"end":3.25,"text":"こんにちは"}]}`))
	}))
	defer srv.Close()

	audioPath := filepath.Join(t.TempDir(), "sample.mp3")
	_ = os.WriteFile(audioPath, []byte("fake"), 0644)

	srt, err := transcribeWithWhisperAPI(
		context.Background(),
		types.WhisperConfig{APIBaseURL: srv.URL + "/v1/audio/transcriptions"},
		types.ProxyConfig{},
		audioPath,
		"ja",
	)
	if err != nil {
		t.Fatalf("error = %v", err)
	}
	if !strings.Contains(srt, "00:00:01,500 --> 00:00:03,250") || !strings.Contains(srt, "こんにちは") {
		t.Fatalf("expected JSON converted to SRT, got:\n%s", srt)
	}
}

func TestBcutHandlerSkipsWhenPerVideoSkipSubtitlesEnabled(t *testing.T) {
	dir := t.TempDir()
	skip := true
	if err := SaveVideoUploadConfigOverride(dir, &VideoUploadConfigOverride{SkipSubtitles: &skip}); err != nil {
		t.Fatalf("save override: %v", err)
	}

	cfg := types.NewDefaultConfig()
	app := &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()}
	sm := &manager.StateManager{VideoID: "vidSkip00001", CurrentDir: dir, OriginalSRT: filepath.Join(dir, "en.srt")}
	h := NewBcutHandler("B站必剪转录", app, sm, nil, "en")

	taskCtx := map[string]interface{}{}
	if ok := h.Execute(taskCtx); !ok {
		t.Fatalf("expected Execute()=true when SkipSubtitles=true, ctx=%+v", taskCtx)
	}
	if skipped, _ := taskCtx["step_skipped"].(bool); !skipped {
		t.Fatalf("expected step_skipped=true, got %+v", taskCtx)
	}
}

func TestBcutHandlerSkipsWhenProviderNone(t *testing.T) {
	dir := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.WhisperConfig = &types.WhisperConfig{Enabled: true, Provider: "none", Language: "en"}
	app := &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()}
	// 使用 BV 前缀跳过 YouTube 字幕拉取，直接测试 ASR 回退分支
	sm := &manager.StateManager{VideoID: "BV1test12345", CurrentDir: dir, OriginalSRT: filepath.Join(dir, "en.srt")}
	h := NewBcutHandler("B站必剪转录", app, sm, nil, "en")

	taskCtx := map[string]interface{}{}
	if ok := h.Execute(taskCtx); !ok {
		t.Fatalf("expected Execute()=true when provider=none, ctx=%+v", taskCtx)
	}
	if skipped, _ := taskCtx["step_skipped"].(bool); !skipped {
		t.Fatalf("expected step_skipped=true, got %+v", taskCtx)
	}
}
