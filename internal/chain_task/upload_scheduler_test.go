package chain_task

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/handlers"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/glebarez/sqlite"
	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func TestUploadSchedulerRegistersCronEntryWithSecondsParser(t *testing.T) {
	task := cron.New(cron.WithSeconds())
	app := &core.AppServer{
		Config: &types.AppConfig{AutoUpload: false},
		Logger: zap.NewNop().Sugar(),
	}

	scheduler := NewUploadScheduler(app, task, nil, nil, nil)
	scheduler.SetUp()

	entries := task.Entries()
	if got := len(entries); got != 1 {
		t.Fatalf("registered upload scheduler cron entries = %d, want 1", got)
	}

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if got, want := entries[0].Schedule.Next(now), now.Add(5*time.Minute); !got.Equal(want) {
		t.Fatalf("next upload scheduler run = %s, want %s", got, want)
	}
}

func TestUploadSchedulerEmptyQueueDoesNotReportUpload(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	app := &core.AppServer{
		Config: &types.AppConfig{AutoUpload: true},
		Logger: zap.NewNop().Sugar(),
	}
	scheduler := NewUploadScheduler(
		app,
		cron.New(cron.WithSeconds()),
		db,
		services.NewSavedVideoService(db),
		services.NewTaskStepService(db),
	)

	uploaded, err := scheduler.uploadNextVideo()
	if err != nil {
		t.Fatalf("uploadNextVideo() error = %v", err)
	}
	if uploaded {
		t.Fatal("uploadNextVideo() uploaded = true on empty queue, want false")
	}

	uploaded, err = scheduler.uploadNextSubtitle()
	if err != nil {
		t.Fatalf("uploadNextSubtitle() error = %v", err)
	}
	if uploaded {
		t.Fatal("uploadNextSubtitle() uploaded = true on empty queue, want false")
	}
}

func TestUploadSchedulerSubtitleUploadDelayConfigurable(t *testing.T) {
	// BilibiliConfig == nil -> 兼容默认 60 分钟
	sDefault := NewUploadScheduler(&core.AppServer{Config: &types.AppConfig{}, Logger: zap.NewNop().Sugar()}, cron.New(cron.WithSeconds()), nil, nil, nil)
	if got := sDefault.subtitleUploadDelay(); got != time.Hour {
		t.Fatalf("default subtitleUploadDelay() = %v, want 1h", got)
	}

	// 显式配置 0 分钟 -> 立即调度
	biliZero := types.DefaultBilibiliConfig()
	biliZero.SubtitleUploadDelayMinutes = 0
	sZero := NewUploadScheduler(&core.AppServer{Config: &types.AppConfig{BilibiliConfig: &biliZero}, Logger: zap.NewNop().Sugar()}, cron.New(cron.WithSeconds()), nil, nil, nil)
	if got := sZero.subtitleUploadDelay(); got != 0 {
		t.Fatalf("zero subtitleUploadDelay() = %v, want 0", got)
	}

	// 自定义 15 分钟
	bili15 := types.DefaultBilibiliConfig()
	bili15.SubtitleUploadDelayMinutes = 15
	s15 := NewUploadScheduler(&core.AppServer{Config: &types.AppConfig{BilibiliConfig: &bili15}, Logger: zap.NewNop().Sugar()}, cron.New(cron.WithSeconds()), nil, nil, nil)
	if got := s15.subtitleUploadDelay(); got != 15*time.Minute {
		t.Fatalf("15m subtitleUploadDelay() = %v, want 15m", got)
	}
}

func TestShouldSkipSubtitleAfterVideoUploadDetectsConfigAndSkippedStep(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.SavedVideo{}, &model.TaskStep{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	root := t.TempDir()
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	stepSvc := services.NewTaskStepService(db)
	scheduler := NewUploadScheduler(
		&core.AppServer{Config: &types.AppConfig{FileUpDir: root}, Logger: zap.NewNop().Sugar()},
		cron.New(cron.WithSeconds()),
		db,
		services.NewSavedVideoService(db),
		stepSvc,
	)

	// 1. 通过 upload_config.json skip_subtitle_upload=true 命中
	vidCfg := "vidSkipCfg01"
	dirCfg := filepath.Join(root, now.Format("2006-01-02"), vidCfg)
	_ = os.MkdirAll(dirCfg, 0755)
	skipTrue := true
	if err := handlers.SaveVideoUploadConfigOverride(dirCfg, &handlers.VideoUploadConfigOverride{SkipSubtitleUpload: &skipTrue}); err != nil {
		t.Fatalf("save upload config: %v", err)
	}
	if !scheduler.shouldSkipSubtitleAfterVideoUpload(vidCfg, now) {
		t.Fatal("expected shouldSkipSubtitleAfterVideoUpload=true for upload_config.json skip_subtitle_upload=true")
	}

	// 2. 通过步骤 9 已为 skipped 命中
	vidStep := "vidSkipStp01"
	if err := stepSvc.InitTaskSteps(vidStep); err != nil {
		t.Fatalf("init steps: %v", err)
	}
	if err := stepSvc.SkipTaskStepIfPending(vidStep, "上传字幕到Bilibili", "用户手动跳过"); err != nil {
		t.Fatalf("skip step: %v", err)
	}
	if !scheduler.shouldSkipSubtitleAfterVideoUpload(vidStep, now) {
		t.Fatal("expected shouldSkipSubtitleAfterVideoUpload=true when step 9 is already skipped")
	}
}
