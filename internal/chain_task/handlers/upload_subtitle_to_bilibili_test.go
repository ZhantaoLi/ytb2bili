package handlers

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/storage"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"go.uber.org/zap"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestFindSubtitleFilesPrefersTranslatedChineseSRT(t *testing.T) {
	tmpDir := t.TempDir()
	zhPath := filepath.Join(tmpDir, "zh.srt")
	if err := os.WriteFile(zhPath, []byte("1\n00:00:00,000 --> 00:00:01,000\nhello\n\n"), 0644); err != nil {
		t.Fatalf("write zh.srt: %v", err)
	}

	task := &UploadSubtitleToBilibili{
		BaseTask: base.BaseTask{
			StateManager: &manager.StateManager{CurrentDir: tmpDir},
		},
		App: &core.AppServer{Logger: zap.NewNop().Sugar()},
	}

	files := task.findSubtitleFiles()
	if len(files) == 0 {
		t.Fatal("findSubtitleFiles() returned no files, want zh.srt")
	}
	if filepath.Base(files[0].Path) != "zh.srt" {
		t.Fatalf("first subtitle = %s, want zh.srt", filepath.Base(files[0].Path))
	}
	if files[0].Language != "zh-Hans" {
		t.Fatalf("language = %q, want zh-Hans", files[0].Language)
	}
}

func TestExtractAudioFailsWhenSourceVideoIsMissing(t *testing.T) {
	tmpDir := t.TempDir()
	task := NewExtractAudio("extract", &core.AppServer{}, &manager.StateManager{
		InputVideoPath: filepath.Join(tmpDir, "missing.mp4"),
		OriginalMP3:    filepath.Join(tmpDir, "out.mp3"),
	}, nil)

	context := map[string]interface{}{}
	if task.Execute(context) {
		t.Fatal("ExtractAudio.Execute() = true, want false for missing source video")
	}
	if context["error"] == nil {
		t.Fatal("context[error] missing for missing source video")
	}
}

func TestUploadSubtitleFailsWhenBVIDIsMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	db := newUploadSubtitleTestDB(t)
	if err := db.Create(&model.SavedVideo{
		VideoID: "video-without-bvid",
		URL:     "https://www.youtube.com/watch?v=video-without-bvid",
		Status:  "300",
	}).Error; err != nil {
		t.Fatalf("create video: %v", err)
	}

	task := NewUploadSubtitleToBilibili(
		"upload-subtitle",
		&core.AppServer{Logger: zap.NewNop().Sugar()},
		&manager.StateManager{VideoID: "video-without-bvid", CurrentDir: t.TempDir()},
		nil,
		services.NewSavedVideoService(db),
	)
	task.LoginStore = storage.NewLoginStore(filepath.Join(home, "login.json"))

	context := map[string]interface{}{}
	if task.Execute(context) {
		t.Fatal("UploadSubtitleToBilibili.Execute() = true, want false when BVID is missing")
	}
	assertContextErrorContains(t, context, "BVID")
}

func TestUploadSubtitleFailsWhenSubtitleFilesAreMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	db := newUploadSubtitleTestDB(t)
	if err := db.Create(&model.SavedVideo{
		VideoID:  "video-without-subtitles",
		URL:      "https://www.youtube.com/watch?v=video-without-subtitles",
		Status:   "300",
		BiliBVID: "BV1missingSubtitle",
	}).Error; err != nil {
		t.Fatalf("create video: %v", err)
	}

	task := NewUploadSubtitleToBilibili(
		"upload-subtitle",
		&core.AppServer{Logger: zap.NewNop().Sugar()},
		&manager.StateManager{VideoID: "video-without-subtitles", CurrentDir: t.TempDir()},
		nil,
		services.NewSavedVideoService(db),
	)
	task.LoginStore = storage.NewLoginStore(filepath.Join(home, "login.json"))

	context := map[string]interface{}{}
	if task.Execute(context) {
		t.Fatal("UploadSubtitleToBilibili.Execute() = true, want false when subtitle files are missing")
	}
	assertContextErrorContains(t, context, "字幕文件")
}

func newUploadSubtitleTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SavedVideo{}); err != nil {
		t.Fatalf("migrate saved videos: %v", err)
	}
	return db
}

func assertContextErrorContains(t *testing.T, context map[string]interface{}, want string) {
	t.Helper()

	got, ok := context["error"].(string)
	if !ok || got == "" {
		t.Fatalf("context[error] = %#v, want non-empty string containing %q", context["error"], want)
	}
	if !strings.Contains(got, want) {
		t.Fatalf("context[error] = %q, want substring %q", got, want)
	}
}

func TestMapSubtitleUploadLanguage(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"zh-CN", "zh"},
		{"zh-Hans", "zh"},
		{"zh", "zh"},
		{"zh-TW", "zh-TW"},
		{"en-US", "en"},
		{"en", "en"},
	}
	for _, tc := range tests {
		if got := mapSubtitleUploadLanguage(tc.input); got != tc.want {
			t.Fatalf("mapSubtitleUploadLanguage(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

type stubSubtitleUploader struct {
	calls     []string
	errByLang map[string]error
}

func (s *stubSubtitleUploader) UploadSubtitle(_ string, _ string, language string) error {
	s.calls = append(s.calls, language)
	if s.errByLang == nil {
		return nil
	}
	return s.errByLang[language]
}

func TestUploadSubtitleWithFallbackRetriesInvalidLanguage(t *testing.T) {
	task := &UploadSubtitleToBilibili{App: &core.AppServer{Logger: zap.NewNop().Sugar()}}
	uploader := &stubSubtitleUploader{
		errByLang: map[string]error{
			"zh-CN": errors.New("save subtitle info failed: code=79011, message=不合法的语言"),
		},
	}

	usedLang, err := task.uploadSubtitleWithFallback(uploader, "BV1test123", "/tmp/test.srt", "zh-CN")
	if err != nil {
		t.Fatalf("expected fallback retry to succeed, got %v", err)
	}
	if usedLang != "zh" {
		t.Fatalf("usedLang = %q, want zh", usedLang)
	}
	if len(uploader.calls) != 2 || uploader.calls[0] != "zh-CN" || uploader.calls[1] != "zh" {
		t.Fatalf("unexpected upload call sequence: %+v", uploader.calls)
	}
}

func TestUploadSubtitleWithFallbackDoesNotRetryOtherErrors(t *testing.T) {
	task := &UploadSubtitleToBilibili{App: &core.AppServer{Logger: zap.NewNop().Sugar()}}
	wantErr := errors.New("network timeout")
	uploader := &stubSubtitleUploader{
		errByLang: map[string]error{
			"zh": wantErr,
		},
	}

	_, err := task.uploadSubtitleWithFallback(uploader, "BV1test123", "/tmp/test.srt", "zh")
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected original error, got %v", err)
	}
	if len(uploader.calls) != 1 || uploader.calls[0] != "zh" {
		t.Fatalf("unexpected upload call sequence: %+v", uploader.calls)
	}
}
