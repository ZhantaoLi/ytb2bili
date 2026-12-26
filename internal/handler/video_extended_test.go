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
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func setupExtendedVideoHandlerTest(t *testing.T) (*gin.Engine, *core.AppServer, *model.SavedVideo, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	tmpDir := t.TempDir()
	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmpDir, "config.toml")
	cfg.FileUpDir = filepath.Join(tmpDir, "files")
	cfg.DataPath = filepath.Join(tmpDir, "data")
	cfg.WhisperConfig = &types.WhisperConfig{Enabled: true, Language: "en"}

	engine := gin.New()
	app := &core.AppServer{
		Config: cfg,
		Engine: engine,
		DB:     db,
		Logger: zap.NewNop().Sugar(),
	}

	savedSvc := services.NewSavedVideoService(db)
	stepSvc := services.NewTaskStepService(db)

	now := time.Now()
	video := &model.SavedVideo{
		VideoID:        "vidExt00001",
		URL:            "https://www.youtube.com/watch?v=vidExt00001",
		Title:          "Original Video Title",
		GeneratedTitle: "生成的标题",
		GeneratedDesc:  "生成的简介",
		GeneratedTags:  "科技,编程",
		Status:         "200",
	}
	video.CreatedAt = now
	video.UpdatedAt = now
	if err := db.Create(video).Error; err != nil {
		t.Fatalf("create video: %v", err)
	}
	if err := stepSvc.InitTaskSteps(video.VideoID); err != nil {
		t.Fatalf("init steps: %v", err)
	}

	videoDir := filepath.Join(cfg.FileUpDir, now.Format("2006-01-02"), video.VideoID)
	if err := os.MkdirAll(videoDir, 0755); err != nil {
		t.Fatalf("mkdir video dir: %v", err)
	}

	vh := NewVideoHandler(app, savedSvc, stepSvc)
	vh.RegisterRoutes(engine.Group("/api/v1"))

	ch := NewConfigHandler(app)
	ch.RegisterRoutes(app)

	return engine, app, video, videoDir
}

func TestVideoUploadConfigEndpoints(t *testing.T) {
	engine, _, video, _ := setupExtendedVideoHandlerTest(t)

	// 1. GET returns global defaults
	req := httptest.NewRequest(http.MethodGet, "/api/v1/videos/"+video.VideoID+"/upload-config", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET upload-config status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. PUT saves per-video override
	payload := `{"title":"自定义标题","tid":21,"copyright":1,"skip_subtitle_upload":true}`
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/videos/"+video.VideoID+"/upload-config", strings.NewReader(payload))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	engine.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT upload-config status=%d body=%s", putRec.Code, putRec.Body.String())
	}
	if !strings.Contains(putRec.Body.String(), `"tid":21`) || !strings.Contains(putRec.Body.String(), `"customized":true`) {
		t.Fatalf("unexpected PUT response: %s", putRec.Body.String())
	}

	// 3. DELETE resets to global defaults
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/videos/"+video.VideoID+"/upload-config", nil)
	delRec := httptest.NewRecorder()
	engine.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"customized":false`) {
		t.Fatalf("DELETE upload-config status=%d body=%s", delRec.Code, delRec.Body.String())
	}
}

func TestVideoSubtitlesPreviewAndReplaceEndpoints(t *testing.T) {
	engine, _, video, videoDir := setupExtendedVideoHandlerTest(t)

	initialSRT := "1\n00:00:00,000 --> 00:00:02,000\n原始中文字幕\n"
	if err := os.WriteFile(filepath.Join(videoDir, "zh.srt"), []byte(initialSRT), 0644); err != nil {
		t.Fatalf("write zh.srt: %v", err)
	}

	// GET subtitles
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/videos/"+video.VideoID+"/subtitles", nil)
	getRec := httptest.NewRecorder()
	engine.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), "原始中文字幕") {
		t.Fatalf("GET subtitles status=%d body=%s", getRec.Code, getRec.Body.String())
	}

	// PUT replace subtitle + toggle skip_subtitle_upload
	body, _ := json.Marshal(map[string]interface{}{
		"filename":             "zh.srt",
		"content":              "1\n00:00:00,000 --> 00:00:03,000\n人工校对后的字幕\n",
		"skip_subtitle_upload": true,
	})
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/videos/"+video.VideoID+"/subtitles", bytes.NewReader(body))
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	engine.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK || !strings.Contains(putRec.Body.String(), "人工校对后的字幕") || !strings.Contains(putRec.Body.String(), `"skip_subtitle_upload":true`) {
		t.Fatalf("PUT subtitles status=%d body=%s", putRec.Code, putRec.Body.String())
	}
}

func TestSkipTaskStepAdvancesPreparation(t *testing.T) {
	engine, app, video, _ := setupExtendedVideoHandlerTest(t)

	// 模拟下载/音频已完成，必剪转录失败导致视频处于 999
	app.DB.Model(&model.SavedVideo{}).Where("id = ?", video.ID).Update("status", "999")
	app.DB.Model(&model.TaskStep{}).Where("video_id = ? AND step_name IN ?", video.VideoID, []string{"下载视频", "分离音频"}).Update("status", "completed")
	app.DB.Model(&model.TaskStep{}).Where("video_id = ? AND step_name = ?", video.VideoID, "B站必剪转录").Updates(map[string]interface{}{"status": "failed", "error_msg": "HTTP 412"})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/videos/"+video.VideoID+"/steps/B站必剪转录/skip", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST skip step status=%d body=%s", rec.Code, rec.Body.String())
	}

	var updated model.SavedVideo
	app.DB.First(&updated, video.ID)
	if updated.Status != "002" {
		t.Fatalf("expected video status to resume to 002, got %s", updated.Status)
	}
}

func TestStorageConfigAndCleanupEndpoints(t *testing.T) {
	engine, _, video, videoDir := setupExtendedVideoHandlerTest(t)

	_ = os.WriteFile(filepath.Join(videoDir, "temp.mp3"), make([]byte, 2048), 0644)
	_ = os.WriteFile(filepath.Join(videoDir, video.VideoID+".mp4"), make([]byte, 4096), 0644)

	// GET storage usage
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/config/storage", nil)
	getRec := httptest.NewRecorder()
	engine.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"temp_bytes":2048`) {
		t.Fatalf("GET /config/storage status=%d body=%s", getRec.Code, getRec.Body.String())
	}

	// POST cleanup temp
	cleanReq := httptest.NewRequest(http.MethodPost, "/api/v1/config/storage/cleanup", strings.NewReader(`{"scope":"temp"}`))
	cleanReq.Header.Set("Content-Type", "application/json")
	cleanRec := httptest.NewRecorder()
	engine.ServeHTTP(cleanRec, cleanReq)
	if cleanRec.Code != http.StatusOK || !strings.Contains(cleanRec.Body.String(), `"freed_bytes":2048`) {
		t.Fatalf("POST /config/storage/cleanup status=%d body=%s", cleanRec.Code, cleanRec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(videoDir, video.VideoID+".mp4")); err != nil {
		t.Fatal("mp4 should remain after temp cleanup")
	}
}

func TestStorageCleanupAllowsStatus300UploadedVideo(t *testing.T) {
	engine, app, video, videoDir := setupExtendedVideoHandlerTest(t)

	app.DB.Model(&model.SavedVideo{}).Where("id = ?", video.ID).Update("status", "300")
	_ = os.WriteFile(filepath.Join(videoDir, video.VideoID+".mp4"), make([]byte, 4096), 0644)
	_ = os.WriteFile(filepath.Join(videoDir, "zh.srt"), []byte("1\n00:00:00,000 --> 00:00:01,000\nhello\n"), 0644)

	cleanReq := httptest.NewRequest(http.MethodPost, "/api/v1/config/storage/cleanup", strings.NewReader(`{"scope":"uploaded_videos"}`))
	cleanReq.Header.Set("Content-Type", "application/json")
	cleanRec := httptest.NewRecorder()
	engine.ServeHTTP(cleanRec, cleanReq)
	if cleanRec.Code != http.StatusOK || !strings.Contains(cleanRec.Body.String(), `"freed_bytes":4096`) {
		t.Fatalf("POST /config/storage/cleanup for 300 status=%d body=%s", cleanRec.Code, cleanRec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(videoDir, video.VideoID+".mp4")); !os.IsNotExist(err) {
		t.Fatal("status 300 mp4 should be removed by uploaded_videos cleanup")
	}
	if _, err := os.Stat(filepath.Join(videoDir, "zh.srt")); err != nil {
		t.Fatal("zh.srt should be preserved when cleaning mp4 on status 300")
	}
}

func TestSkipSubtitleToggleOnStatus300AdvancesTo400(t *testing.T) {
	engine, app, video, _ := setupExtendedVideoHandlerTest(t)
	app.DB.Model(&model.SavedVideo{}).Where("id = ?", video.ID).Update("status", "300")

	body := `{"skip_subtitle_upload":true}`
	req := httptest.NewRequest(http.MethodPut, "/api/v1/videos/"+video.VideoID+"/subtitles", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT subtitles status=%d body=%s", rec.Code, rec.Body.String())
	}

	var updated model.SavedVideo
	app.DB.First(&updated, video.ID)
	if updated.Status != "400" {
		t.Fatalf("expected status 300 with skip_subtitle_upload=true to advance to 400, got %s", updated.Status)
	}
}

type mockFinalizingUploadScheduler struct {
	savedSvc *services.SavedVideoService
	videoID  uint
}

func (m *mockFinalizingUploadScheduler) ExecuteManualUpload(_ string, _ string) error {
	return m.savedSvc.UpdateStatus(m.videoID, "400")
}

func TestManualUploadVideoPreservesStatus400WhenSubtitleSkipped(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	_ = db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{})

	engine := gin.New()
	app := &core.AppServer{Config: types.NewDefaultConfig(), Engine: engine, DB: db, Logger: zap.NewNop().Sugar()}
	savedSvc := services.NewSavedVideoService(db)
	stepSvc := services.NewTaskStepService(db)

	video := &model.SavedVideo{VideoID: "vidManual400", Status: "200"}
	db.Create(video)

	vh := NewVideoHandler(app, savedSvc, stepSvc)
	vh.SetUploadScheduler(&mockFinalizingUploadScheduler{savedSvc: savedSvc, videoID: video.ID})
	vh.RegisterRoutes(engine.Group("/api/v1"))

	req := httptest.NewRequest(http.MethodPost, "/api/v1/videos/"+video.VideoID+"/upload/video", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST manualUploadVideo status=%d body=%s", rec.Code, rec.Body.String())
	}
	vh.WaitManualUploads()

	var updated model.SavedVideo
	db.First(&updated, video.ID)
	if updated.Status != "400" {
		t.Fatalf("expected manualUploadVideo to preserve status 400 set by UploadScheduler, got %s", updated.Status)
	}
}
