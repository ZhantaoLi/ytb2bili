package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestRunningStatusProtectsActiveExecutionStatuses(t *testing.T) {
	activeStatuses := []string{"002", "201", "301"}
	for _, status := range activeStatuses {
		if !isRunningStatus(status) {
			t.Fatalf("status %s is not protected from deletion", status)
		}
	}

	for _, deletable := range []string{"001", "200", "299", "300", "399", "400", "999"} {
		if isRunningStatus(deletable) {
			t.Fatalf("status %s should not be treated as actively running", deletable)
		}
	}
}

func TestGetVideoDirectoryResolvesDateScopedDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "video-1"
	want := filepath.Join(tmpDir, "2026-06-09", videoID)
	if err := os.MkdirAll(want, 0755); err != nil {
		t.Fatalf("create video directory: %v", err)
	}

	handler := &VideoHandler{
		BaseHandler: BaseHandler{
			App: &core.AppServer{
				Config: &types.AppConfig{FileUpDir: tmpDir},
				Logger: zap.NewNop().Sugar(),
			},
		},
	}

	got := handler.getVideoDirectory(videoID)
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("getVideoDirectory() = %q, want %q", got, want)
	}
}

func TestGetVideoDirectoryChoosesLatestDateScopedDirectory(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "rerun-video"
	oldDir := filepath.Join(tmpDir, "2026-06-09", videoID)
	newDir := filepath.Join(tmpDir, "2026-06-23", videoID)
	for _, dir := range []string{oldDir, newDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("create video directory %s: %v", dir, err)
		}
	}

	handler := &VideoHandler{
		BaseHandler: BaseHandler{
			App: &core.AppServer{
				Config: &types.AppConfig{FileUpDir: tmpDir},
				Logger: zap.NewNop().Sugar(),
			},
		},
	}

	got := handler.getVideoDirectory(videoID)
	if filepath.Clean(got) != filepath.Clean(newDir) {
		t.Fatalf("getVideoDirectory() = %q, want latest directory %q", got, newDir)
	}
}

func TestGetVideoCoverImageFindsDownloadedYoutubeThumbnail(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "video-1"
	videoDir := filepath.Join(tmpDir, "2026-06-22", videoID)
	if err := os.MkdirAll(videoDir, 0755); err != nil {
		t.Fatalf("create video directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(videoDir, "maxresdefault.jpg"), []byte("jpg"), 0644); err != nil {
		t.Fatalf("write thumbnail: %v", err)
	}

	handler := newTestVideoHandler(t, tmpDir)

	got := handler.getVideoCoverImage(videoID)
	want := "/api/v1/videos/video-1/files/maxresdefault.jpg"
	if got != want {
		t.Fatalf("getVideoCoverImage() = %q, want %q", got, want)
	}
}

func TestListVideoFilesIncludesDownloadPathAndTypes(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "video-1"
	videoDir := filepath.Join(tmpDir, "2026-06-22", videoID)
	if err := os.MkdirAll(videoDir, 0755); err != nil {
		t.Fatalf("create video directory: %v", err)
	}
	files := map[string][]byte{
		"video-1.mp4":       []byte("mp4"),
		"video-1.srt":       []byte("srt"),
		"maxresdefault.jpg": []byte("jpg"),
		"meta.json":         []byte("{}"),
		"audio.mp3":         []byte("mp3"),
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(videoDir, name), content, 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	handler := newTestVideoHandler(t, tmpDir)

	got := handler.listVideoFiles(videoDir)
	if len(got) != len(files) {
		t.Fatalf("listVideoFiles() returned %d files, want %d", len(got), len(files))
	}

	byName := make(map[string]map[string]interface{}, len(got))
	for _, file := range got {
		byName[file["name"].(string)] = file
	}

	assertFile := func(name, wantType string) {
		t.Helper()
		file, ok := byName[name]
		if !ok {
			t.Fatalf("missing file %s in %#v", name, got)
		}
		if file["type"] != wantType {
			t.Fatalf("%s type = %q, want %q", name, file["type"], wantType)
		}
		wantPath := "/api/v1/videos/video-1/files/" + name
		if file["path"] != wantPath {
			t.Fatalf("%s path = %q, want %q", name, file["path"], wantPath)
		}
		if file["created_at"] == "" {
			t.Fatalf("%s missing created_at", name)
		}
	}

	assertFile("video-1.mp4", "video")
	assertFile("video-1.srt", "subtitle")
	assertFile("maxresdefault.jpg", "image")
	assertFile("meta.json", "metadata")
	assertFile("audio.mp3", "audio")
}

func TestServeVideoFileRejectsPathTraversal(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tmpDir := t.TempDir()
	handler := newTestVideoHandler(t, tmpDir)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/videos/video-1/files/secret.txt", nil)
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = req
	ctx.Params = gin.Params{
		{Key: "id", Value: "video-1"},
		{Key: "filename", Value: `..\secret.txt`},
	}

	handler.serveVideoFile(ctx)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("serveVideoFile traversal status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestServeVideoFileRejectsUnsafeVideoID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tmpDir := t.TempDir()
	videoDir := filepath.Join(tmpDir, "2026-06-22", "video-1")
	if err := os.MkdirAll(videoDir, 0755); err != nil {
		t.Fatalf("create video directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(videoDir, "meta.json"), []byte(`{"ok":true}`), 0644); err != nil {
		t.Fatalf("write meta.json: %v", err)
	}

	handler := newTestVideoHandler(t, tmpDir)
	for _, badID := range []string{"*", "..", "../video-1", "video-?"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/videos/bad/files/meta.json", nil)
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = req
		ctx.Params = gin.Params{
			{Key: "id", Value: badID},
			{Key: "filename", Value: "meta.json"},
		}

		handler.serveVideoFile(ctx)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("serveVideoFile(videoID=%q) status = %d, want %d", badID, rec.Code, http.StatusBadRequest)
		}
	}
}

func newTestVideoHandler(t *testing.T, fileUpDir string) *VideoHandler {
	t.Helper()

	return &VideoHandler{
		BaseHandler: BaseHandler{
			App: &core.AppServer{
				Config: &types.AppConfig{FileUpDir: fileUpDir},
				Logger: zap.NewNop().Sugar(),
			},
		},
	}
}

func TestRetryVideoEndpointResumesFailedPreparationAndAdvancesCompleted(t *testing.T) {
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cfg := types.NewDefaultConfig()
	cfg.FileUpDir = t.TempDir()
	cfg.WhisperConfig = &types.WhisperConfig{Enabled: true}
	app := core.NewServer(cfg, zap.NewNop().Sugar())
	app.Init(db)

	savedSvc := services.NewSavedVideoService(db)
	stepSvc := services.NewTaskStepService(db)
	vh := NewVideoHandler(app, savedSvc, stepSvc)
	vh.RegisterRoutes(app.Engine.Group("/api/v1"))

	video := &model.SavedVideo{
		VideoID: "retry-ep-1",
		URL:     "https://www.youtube.com/watch?v=retry-ep-1",
		Status:  "999",
	}
	if err := db.Create(video).Error; err != nil {
		t.Fatalf("create video: %v", err)
	}
	_ = stepSvc.InitTaskSteps(video.VideoID)
	for _, s := range []string{"下载视频", "分离音频", "B站必剪转录", "下载封面"} {
		_ = stepSvc.UpdateTaskStepStatus(video.VideoID, s, model.TaskStepStatusCompleted)
	}
	_ = stepSvc.UpdateTaskStepStatus(video.VideoID, "翻译字幕", model.TaskStepStatusFailed, "mock fail")

	// 1. Retry failed video -> resumes from 翻译字幕 and moves status to 002
	rec := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/videos/retry-ep-1/retry", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /retry status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Code int                    `json:"code"`
		Data map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Data["step_name"] != "翻译字幕" || resp.Data["status"] != "002" {
		t.Fatalf("unexpected retry response: %+v", resp.Data)
	}

	// 2. If all preparation steps are already completed while status=999 -> advances directly to 200
	_ = savedSvc.UpdateStatus(video.ID, "999")
	_ = stepSvc.UpdateTaskStepStatus(video.VideoID, "翻译字幕", model.TaskStepStatusCompleted)
	_ = stepSvc.UpdateTaskStepStatus(video.VideoID, "生成视频元数据", model.TaskStepStatusCompleted)

	rec2 := httptest.NewRecorder()
	app.Engine.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/v1/videos/retry-ep-1/retry", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("POST /retry (all done) status = %d, body = %s", rec2.Code, rec2.Body.String())
	}
	var refreshed model.SavedVideo
	_ = db.First(&refreshed, video.ID).Error
	if refreshed.Status != "200" {
		t.Fatalf("refreshed status = %q, want 200", refreshed.Status)
	}
}
