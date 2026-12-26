package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/handlers"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	pkgservices "github.com/ZhantaoLi/ytb2bili/pkg/services"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestStorageConfigJSONKeysAndFailClosedOnDBError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmp, "config.toml")
	cfg.FileUpDir = filepath.Join(tmp, "data")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&model.SavedVideo{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.DB = db
	ch := NewConfigHandler(app)
	ch.RegisterRoutes(app)

	// PUT /api/v1/config/storage returns snake_case keys
	req := httptest.NewRequest(http.MethodPut, "/api/v1/config/storage",
		strings.NewReader(`{"auto_clean_temp_audio":true,"auto_clean_uploaded_video":true,"retention_days":7}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT storage status=%d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, key := range []string{`"auto_clean_temp_audio":true`, `"auto_clean_uploaded_video":true`, `"retention_days":7`} {
		if !strings.Contains(body, key) {
			t.Fatalf("PUT storage missing snake_case %s in body=%s", key, body)
		}
	}

	// Fail closed when DB is unavailable
	appNoDB := core.NewServer(cfg, zap.NewNop().Sugar())
	chNoDB := NewConfigHandler(appNoDB)
	chNoDB.RegisterRoutes(appNoDB)

	recFail := httptest.NewRecorder()
	appNoDB.Engine.ServeHTTP(recFail, httptest.NewRequest(http.MethodPost, "/api/v1/config/storage/cleanup", strings.NewReader(`{"scope":"uploaded_videos"}`)))
	if recFail.Code != http.StatusInternalServerError {
		t.Fatalf("cleanup without DB status=%d, want 500 (fail closed)", recFail.Code)
	}
}

func TestWhisperConfigRejectsArbitraryBinaryPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmp, "config.toml")
	app := core.NewServer(cfg, zap.NewNop().Sugar())
	ch := NewConfigHandler(app)
	ch.RegisterRoutes(app)

	req := httptest.NewRequest(http.MethodPut, "/api/v1/config/whisper",
		strings.NewReader(`{"binary_path":"/bin/sh"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("arbitrary binary_path status=%d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestVideoListEmptyReturnsArrayAndResolveDirAvoidsGlob(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.FileUpDir = filepath.Join(tmp, "data")

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.DB = db
	vh := NewVideoHandler(app, services.NewSavedVideoService(db), services.NewTaskStepService(db))
	vh.RegisterRoutes(app.Engine.Group("/api/v1"))

	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/videos", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /videos status=%d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"videos":[]`) {
		t.Fatalf("empty video list must serialize as [], got %s", rec.Body.String())
	}

	// resolveOrCreateVideoDir must never return glob '*'
	sv := &model.SavedVideo{VideoID: "new-video-1"}
	sv.CreatedAt = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	dir := vh.resolveOrCreateVideoDir(sv)
	if strings.ContainsAny(dir, "*?[") {
		t.Fatalf("resolveOrCreateVideoDir returned glob pattern: %q", dir)
	}
}

func TestProbeRejectsLoopbackAndSpoofedDomains(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := types.NewDefaultConfig()
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	_ = db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{})
	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.DB = db
	vh := NewVideoHandler(app, services.NewSavedVideoService(db), services.NewTaskStepService(db))
	vh.RegisterRoutes(app.Engine.Group("/api/v1"))

	for _, badURL := range []string{
		"http://127.0.0.1:8096/api/v1/auth/admin/setup-status",
		"https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ",
		"http://169.254.169.254/latest/meta-data/",
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/videos/probe",
			strings.NewReader(`{"url":"`+badURL+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.Engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("probe(%q) status=%d, want 400 (body=%s)", badURL, rec.Code, rec.Body.String())
		}
	}
}

func TestSubtitleTruncationUTF8SafeAndLargeOverwriteBlocked(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.FileUpDir = filepath.Join(tmp, "data")

	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	_ = db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{})
	sv := &model.SavedVideo{VideoID: "large-sub-vid", Status: "200", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}
	sv.CreatedAt = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	_ = db.Create(sv).Error

	vDir := filepath.Join(cfg.FileUpDir, "2026-12-26", sv.VideoID)
	_ = os.MkdirAll(vDir, 0755)
	// Build >512KB multi-byte Chinese SRT
	largeSRT := "1\n00:00:01,000 --> 00:00:02,000\n" + strings.Repeat("中文字幕测试内容", 25000) + "\n"
	_ = os.WriteFile(filepath.Join(vDir, "zh.srt"), []byte(largeSRT), 0644)

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.DB = db
	vh := NewVideoHandler(app, services.NewSavedVideoService(db), services.NewTaskStepService(db))
	vh.RegisterRoutes(app.Engine.Group("/api/v1"))

	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/videos/large-sub-vid/subtitles", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET subtitles status=%d", rec.Code)
	}
	var resp struct {
		Data struct {
			Files []SubtitlePreviewItem `json:"files"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(resp.Data.Files) != 1 || !resp.Data.Files[0].Truncated {
		t.Fatalf("expected 1 truncated subtitle file, got %+v", resp.Data.Files)
	}
	if !utf8.ValidString(resp.Data.Files[0].Content) {
		t.Fatal("truncated subtitle content contains invalid UTF-8 bytes")
	}

	// Overwriting >512KB file without replace_full_file=true must be rejected
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/videos/large-sub-vid/subtitles",
		strings.NewReader(`{"filename":"zh.srt","content":"1\n00:00:01,000 --> 00:00:02,000\nshort\n"}`))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusBadRequest {
		t.Fatalf("overwrite >512KB without replace_full_file status=%d, want 400", putRec.Code)
	}

	// ADS filename with ':' must be rejected
	adsReq := httptest.NewRequest(http.MethodPut, "/api/v1/videos/large-sub-vid/subtitles",
		strings.NewReader(`{"filename":"zh:ads.srt","content":"1\n00:00:01,000 --> 00:00:02,000\nhi\n"}`))
	adsReq.Header.Set("Content-Type", "application/json")
	adsRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(adsRec, adsReq)
	if adsRec.Code != http.StatusBadRequest {
		t.Fatalf("ADS filename status=%d, want 400", adsRec.Code)
	}
}

func TestStateMachineGuardsAndUploadConfigPreserveTagsAndUpdatedAt(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tmp := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.FileUpDir = filepath.Join(tmp, "data")
	cfg.AutoUpload = false

	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	_ = db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{})
	origUpdated := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	sv := &model.SavedVideo{
		VideoID:       "uploaded-300",
		Status:        "300",
		GeneratedTags: "露营,旅行",
		BiliBVID:      "BV1xx411c7mD",
	}
	sv.CreatedAt = origUpdated
	sv.UpdatedAt = origUpdated
	_ = db.Create(sv).Error

	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.DB = db
	vh := NewVideoHandler(app, services.NewSavedVideoService(db), services.NewTaskStepService(db))
	vh.RegisterRoutes(app.Engine.Group("/api/v1"))

	// 1. retryVideo on status 300 must be rejected (never reset back to 200)
	retryRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(retryRec, httptest.NewRequest(http.MethodPost, "/api/v1/videos/uploaded-300/retry", nil))
	if retryRec.Code != http.StatusBadRequest {
		t.Fatalf("retryVideo on 300 status=%d, want 400", retryRec.Code)
	}

	// 2. Saving empty tags in upload-config must NOT overwrite DB tags or refresh updated_at
	skipSub := true
	vDir := vh.resolveOrCreateVideoDir(sv)
	_ = handlers.MergeVideoUploadConfigOverride(vDir, func(o *handlers.VideoUploadConfigOverride) {
		o.SkipSubtitles = &skipSub
	})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/videos/uploaded-300/upload-config",
		strings.NewReader(`{"title":"新标题","tags":"","tid":122,"copyright":1,"source":"https://old.example"}`))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT upload-config status=%d body=%s", putRec.Code, putRec.Body.String())
	}
	if !strings.Contains(putRec.Body.String(), `"tags":"露营,旅行"`) {
		t.Fatalf("empty tags should preserve existing tags, body=%s", putRec.Body.String())
	}
	var refreshed model.SavedVideo
	_ = db.First(&refreshed, sv.ID).Error
	if refreshed.GeneratedTags != "露营,旅行" {
		t.Fatalf("DB GeneratedTags overwritten: %q", refreshed.GeneratedTags)
	}
	if !refreshed.UpdatedAt.Equal(origUpdated) {
		t.Fatalf("DB UpdatedAt changed from %v to %v (would reset 300 subtitle timer)", origUpdated, refreshed.UpdatedAt)
	}

	// 3. Reset upload-config must preserve skip_subtitles
	delRec := httptest.NewRecorder()
	app.Engine.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/api/v1/videos/uploaded-300/upload-config", nil))
	if delRec.Code != http.StatusOK {
		t.Fatalf("DELETE upload-config status=%d", delRec.Code)
	}
	ov, _ := handlers.LoadVideoUploadConfigOverride(vDir)
	if ov == nil || ov.SkipSubtitles == nil || !*ov.SkipSubtitles {
		t.Fatalf("resetVideoUploadConfig wiped skip_subtitles: %+v", ov)
	}
}

func TestAccountsHandlerRejectsNonNumericIDAndSetPrimaryRollsBack(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	_ = db.AutoMigrate(&model.AccountBinding{})
	t.Setenv("YTB2BILI_ACCOUNT_ENCRYPTION_KEY", "1234567890123456")

	acctSvc := pkgservices.NewBilibiliAccountService(db, zap.NewNop().Sugar())
	_ = acctSvc.SaveBinding(&model.AccountBinding{
		UserID:      "u1",
		Platform:    model.PlatformBilibili,
		PlatformUID: "1001",
		Status:      model.BindingStatusBound,
		IsPrimary:   true,
	})

	// SetPrimaryBinding on nonexistent UID must fail & rollback (preserving existing primary)
	if err := acctSvc.SetPrimaryBinding("u1", model.PlatformBilibili, "9999"); err == nil {
		t.Fatal("SetPrimaryBinding on missing UID should return error")
	}
	primary, err := acctSvc.GetPrimaryBinding("u1", model.PlatformBilibili)
	if err != nil || primary == nil || primary.PlatformUID != "1001" {
		t.Fatalf("primary binding was lost after failed SetPrimaryBinding: %+v err=%v", primary, err)
	}

	// Non-numeric ID on DELETE /api/v1/accounts/:id must return 400
	router := gin.New()
	ah := NewAccountsHandler(db, acctSvc, zap.NewNop().Sugar())
	router.DELETE("/api/v1/accounts/:id", ah.UnbindAccount)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/accounts/1%20OR%201=1", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("non-numeric account id status=%d, want 400", rec.Code)
	}
}
