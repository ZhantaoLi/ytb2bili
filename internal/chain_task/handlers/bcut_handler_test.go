package handlers

import (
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

func TestBcutHandlerExecuteReusesExistingSubtitleBeforeAudio(t *testing.T) {
	tmpDir := t.TempDir()
	enSRT := filepath.Join(tmpDir, "en.srt")
	if err := os.WriteFile(enSRT, []byte("1\n00:00:00,000 --> 00:00:02,000\nGLM 5.2 versus Claude Opus 4.8\n\n"), 0644); err != nil {
		t.Fatalf("write existing subtitle: %v", err)
	}

	task := &BcutHandler{
		BaseTask: base.BaseTask{
			Name: "B站必剪转录",
			StateManager: &manager.StateManager{
				VideoID:     "YObDxucFg4s",
				CurrentDir:  tmpDir,
				OriginalSRT: enSRT,
				OriginalMP3: filepath.Join(tmpDir, "missing.mp3"),
				OriginalWAV: filepath.Join(tmpDir, "missing.wav"),
			},
		},
	}

	context := map[string]interface{}{}
	if ok := task.Execute(context); !ok {
		t.Fatalf("Execute() = false, want true when a source subtitle already exists; context=%v", context)
	}
	if got := context["subtitle_path"]; got != enSRT {
		t.Fatalf("subtitle_path = %v, want %s", got, enSRT)
	}
	if got := context["subtitle_source"]; got != "existing" {
		t.Fatalf("subtitle_source = %v, want existing", got)
	}
}

func TestBuildYouTubeSubtitleCommandIncludesAutoSubtitleFlags(t *testing.T) {
	command := buildYouTubeSubtitleCommand(youtubeSubtitleCommandOptions{
		YtDlpPath:  "yt-dlp",
		VideoURL:   "https://www.youtube.com/watch?v=YObDxucFg4s",
		OutputBase: filepath.Join("tmp", "youtube_captions"),
		Languages:  []string{"en-orig", "en"},
		Format:     "srt",
		ProxyURL:   "http://127.0.0.1:10809",
		AuthAttempt: ytDlpAuthAttempt{
			args: []string{"--cookies", "cookies.txt"},
		},
	})

	joined := strings.Join(command, " ")
	for _, want := range []string{
		"--write-auto-subs",
		"--write-subs",
		"--ignore-no-formats-error",
		"--sub-langs en-orig,en",
		"--sub-format srt",
		"--convert-subs srt",
		"--proxy http://127.0.0.1:10809",
		"--cookies cookies.txt",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("command %q missing %q", joined, want)
		}
	}
}

func TestFindPreferredYouTubeSubtitleFilePrefersOriginalEnglish(t *testing.T) {
	tmpDir := t.TempDir()
	outputBase := filepath.Join(tmpDir, "youtube_captions")
	enPath := outputBase + ".en.srt"
	origPath := outputBase + ".en-orig.srt"
	if err := os.WriteFile(enPath, []byte("translated english"), 0644); err != nil {
		t.Fatalf("write en subtitle: %v", err)
	}
	if err := os.WriteFile(origPath, []byte("original english"), 0644); err != nil {
		t.Fatalf("write en-orig subtitle: %v", err)
	}

	got := findPreferredYouTubeSubtitleFile(outputBase, []string{"en-orig", "en"}, "srt")
	if got != origPath {
		t.Fatalf("preferred subtitle = %q, want %q", got, origPath)
	}
}

func TestBcutQueryResultURLUsesCurrentModelID(t *testing.T) {
	got := bcutQueryResultURL("task-1")
	want := APIQueryResult + "?model_id=8&task_id=task-1"
	if got != want {
		t.Fatalf("bcut query URL = %q, want %q", got, want)
	}
}

func TestBcutDownloadYouTubeSubtitleSkipsDouyinAndBilibili(t *testing.T) {
	app := core.NewServer(types.NewDefaultConfig(), zap.NewNop().Sugar())
	for _, vid := range []string{"dy_7400123456789012345", "BV1xx411c7mD"} {
		task := &BcutHandler{
			BaseTask: base.BaseTask{
				StateManager: &manager.StateManager{
					VideoID:     vid,
					CurrentDir:  t.TempDir(),
					OriginalSRT: filepath.Join(t.TempDir(), "en.srt"),
				},
			},
			App: app,
		}
		ok, err := task.downloadYouTubeSubtitle(map[string]interface{}{})
		if ok || err != nil {
			t.Fatalf("downloadYouTubeSubtitle(%q) = (%v, %v), want (false, nil)", vid, ok, err)
		}
	}
}

func TestPreferredYouTubeSubtitleLanguagesFor(t *testing.T) {
	if got := strings.Join(preferredYouTubeSubtitleLanguagesFor("zh-CN"), ","); !strings.HasPrefix(got, "zh-Hans,zh-CN") {
		t.Fatalf("zh langs = %q", got)
	}
	if got := strings.Join(preferredYouTubeSubtitleLanguagesFor("ja"), ","); !strings.HasPrefix(got, "ja-orig,ja") {
		t.Fatalf("ja langs = %q", got)
	}
	if got := strings.Join(preferredYouTubeSubtitleLanguagesFor("en"), ","); got != "en-orig,en,en-US,en-GB" {
		t.Fatalf("en langs = %q", got)
	}
}

func TestBcutSaveSubtitleRejectsForeignLanguageChineseGibberish(t *testing.T) {
	tmpDir := t.TempDir()
	enSRT := filepath.Join(tmpDir, "en.srt")
	task := &BcutHandler{
		BaseTask: base.BaseTask{
			StateManager: &manager.StateManager{
				VideoID:     "dQw4w9WgXcQ",
				CurrentDir:  tmpDir,
				OriginalSRT: enSRT,
			},
		},
		Language: "en",
	}

	result := map[string]interface{}{
		"result": `{"language":"zh","utterances":[{"transcript":"哈喽我的朋友今天我们来看这个视频","start_time":0,"end_time":2000}]}`,
	}
	err := task.saveSubtitle(result)
	if err == nil {
		t.Fatal("expected saveSubtitle to reject Chinese Bcut output when expected language is en")
	}
	if !strings.Contains(err.Error(), "仅支持中文语音识别") {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, statErr := os.Stat(enSRT); !os.IsNotExist(statErr) {
		t.Fatalf("en.srt should not be written on language mismatch, statErr=%v", statErr)
	}
}

func TestBcutSaveSubtitleAllowsChineseForZhOrDouyin(t *testing.T) {
	cases := []struct {
		name    string
		videoID string
		lang    string
	}{
		{"zh_youtube", "dQw4w9WgXcQ", "zh"},
		{"auto_youtube", "dQw4w9WgXcQ", "auto"},
		{"douyin_default_en", "dy_7400123456789012345", "en"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			outSRT := filepath.Join(tmpDir, "en.srt")
			task := &BcutHandler{
				BaseTask: base.BaseTask{
					StateManager: &manager.StateManager{
						VideoID:     tc.videoID,
						CurrentDir:  tmpDir,
						OriginalSRT: outSRT,
					},
				},
				Language: tc.lang,
			}
			result := map[string]interface{}{
				"result": `{"language":"zh","utterances":[{"transcript":"今天给大家分享一个实用技巧","start_time":0,"end_time":2000}]}`,
			}
			if err := task.saveSubtitle(result); err != nil {
				t.Fatalf("saveSubtitle(%s) error = %v", tc.name, err)
			}
			data, err := os.ReadFile(outSRT)
			if err != nil || !strings.Contains(string(data), "今天给大家分享一个实用技巧") {
				t.Fatalf("expected subtitle written, err=%v data=%q", err, string(data))
			}
		})
	}
}

func TestBcutMakeRequestHandles412HTMLAndNonJSONErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/waf412":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusPreconditionFailed)
			_, _ = w.Write([]byte("<html><head><title>412 Precondition Failed</title></head><body>openresty</body></html>"))
		case "/bad502":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>502 Bad Gateway</html>"))
		case "/bad400":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"code":-400,"message":"bad request"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	oldClient := bcutHTTPClient
	bcutHTTPClient = server.Client()
	defer func() { bcutHTTPClient = oldClient }()

	h := &BcutHandler{}

	_, err412 := h.makeRequest(http.MethodGet, server.URL+"/waf412", nil)
	if err412 == nil || !isBcutRetryableError(err412) || !isBcut412Error(err412) {
		t.Fatalf("expected retryable 412 error, got %v", err412)
	}
	if strings.Contains(err412.Error(), "invalid character '<'") || !strings.Contains(err412.Error(), "HTTP 412") {
		t.Fatalf("412 error should mention HTTP 412 instead of JSON parse error, got %q", err412.Error())
	}

	_, err502 := h.makeRequest(http.MethodGet, server.URL+"/bad502", nil)
	if err502 == nil || !isBcutRetryableError(err502) || !strings.Contains(err502.Error(), "HTTP 502") {
		t.Fatalf("expected retryable 502 error, got %v", err502)
	}

	_, err400 := h.makeRequest(http.MethodGet, server.URL+"/bad400", nil)
	if err400 == nil || isBcutRetryableError(err400) {
		t.Fatalf("expected non-retryable 400 error, got %v", err400)
	}
}

func TestBcutQueryResultWithRetryRecoversFromTransient412And503(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if got := r.URL.Query().Get("task_id"); got != "task-same-id" {
			t.Fatalf("task_id = %q, want task-same-id", got)
		}
		switch calls {
		case 1:
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusPreconditionFailed)
			_, _ = w.Write([]byte("<html>412 Precondition Failed</html>"))
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("<html>503</html>"))
		case 3:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"state":1}}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":{"state":4,"result":"{\"utterances\":[]}"}}`))
		}
	}))
	defer server.Close()

	oldClient, oldEndpoint, oldBackoff := bcutHTTPClient, bcutQueryResultEndpoint, bcutBaseBackoff
	bcutHTTPClient = server.Client()
	bcutQueryResultEndpoint = server.URL
	bcutBaseBackoff = 0
	defer func() {
		bcutHTTPClient = oldClient
		bcutQueryResultEndpoint = oldEndpoint
		bcutBaseBackoff = oldBackoff
	}()

	h := &BcutHandler{taskID: "task-same-id"}
	res, err := h.queryResultWithRetry(10, 0)
	if err != nil {
		t.Fatalf("queryResultWithRetry() error = %v", err)
	}
	if calls != 4 {
		t.Fatalf("calls = %d, want 4", calls)
	}
	if res["result"] != `{"utterances":[]}` {
		t.Fatalf("unexpected result: %#v", res)
	}
}

func TestBcutQueryResultWithRetryStopsAfterPersistent412(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = w.Write([]byte("<html>412 WAF</html>"))
	}))
	defer server.Close()

	oldClient, oldEndpoint, oldBackoff, oldMax := bcutHTTPClient, bcutQueryResultEndpoint, bcutBaseBackoff, bcutMaxTransientQueryErrors
	bcutHTTPClient = server.Client()
	bcutQueryResultEndpoint = server.URL
	bcutBaseBackoff = 0
	bcutMaxTransientQueryErrors = 2
	defer func() {
		bcutHTTPClient = oldClient
		bcutQueryResultEndpoint = oldEndpoint
		bcutBaseBackoff = oldBackoff
		bcutMaxTransientQueryErrors = oldMax
	}()

	h := &BcutHandler{taskID: "task-412"}
	_, err := h.queryResultWithRetry(10, 0)
	if err == nil {
		t.Fatal("expected error on persistent 412")
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3 (initial + 2 retries before stopping)", calls)
	}
	if !strings.Contains(err.Error(), "风控") || !strings.Contains(err.Error(), "HTTP 412") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBcutQueryResultWithRetryFailsFastOnBusinessError(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":-400,"message":"invalid task_id"}`))
	}))
	defer server.Close()

	oldClient, oldEndpoint, oldBackoff := bcutHTTPClient, bcutQueryResultEndpoint, bcutBaseBackoff
	bcutHTTPClient = server.Client()
	bcutQueryResultEndpoint = server.URL
	bcutBaseBackoff = 0
	defer func() {
		bcutHTTPClient = oldClient
		bcutQueryResultEndpoint = oldEndpoint
		bcutBaseBackoff = oldBackoff
	}()

	h := &BcutHandler{taskID: "task-bad"}
	_, err := h.queryResultWithRetry(5, 0)
	if err == nil {
		t.Fatal("expected business error")
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (fail fast on business error)", calls)
	}
}

func TestSelectYouTubeSubtitleLanguagesAutoAndFallback(t *testing.T) {
	// 1. auto on Korean video with auto ko-orig -> selects ko-orig
	gotKo := selectYouTubeSubtitleLanguages("auto", "ko", nil, map[string]interface{}{
		"ko-orig": []interface{}{},
		"en":      []interface{}{},
	})
	if len(gotKo) == 0 || gotKo[0] != "ko-orig" {
		t.Fatalf("auto Korean langs = %v, want ko-orig first", gotKo)
	}

	// 2. default en misses on Japanese video -> falls back to manual ja / auto ja-orig
	gotJa := selectYouTubeSubtitleLanguages("en", "ja", map[string]interface{}{
		"ja": []interface{}{},
	}, map[string]interface{}{
		"ja-orig": []interface{}{},
	})
	if len(gotJa) == 0 || gotJa[0] != "ja" {
		t.Fatalf("default en fallback on Japanese video = %v, want ja first", gotJa)
	}

	// 3. auto prefers manual Chinese over auto ko-orig
	gotZh := selectYouTubeSubtitleLanguages("auto", "ko", map[string]interface{}{
		"zh-Hans": []interface{}{},
	}, map[string]interface{}{
		"ko-orig": []interface{}{},
	})
	if len(gotZh) == 0 || gotZh[0] != "zh-Hans" {
		t.Fatalf("auto manual Chinese priority = %v, want zh-Hans first", gotZh)
	}

	// 4. explicit en matches en-orig when available
	gotEn := selectYouTubeSubtitleLanguages("en", "en", nil, map[string]interface{}{
		"en-orig": []interface{}{},
		"en":      []interface{}{},
	})
	if len(gotEn) == 0 || gotEn[0] != "en-orig" {
		t.Fatalf("explicit en match = %v, want en-orig first", gotEn)
	}
}

func TestExtractSubtitleLanguageFromFilename(t *testing.T) {
	base := "/tmp/video/youtube_captions"
	if got := extractSubtitleLanguageFromFilename(base, "/tmp/video/youtube_captions.ko-orig.srt"); got != "ko-orig" {
		t.Fatalf("got %q, want ko-orig", got)
	}
	if got := extractSubtitleLanguageFromFilename(base, "/tmp/video/youtube_captions.zh-Hans.srt"); got != "zh-Hans" {
		t.Fatalf("got %q, want zh-Hans", got)
	}
}
