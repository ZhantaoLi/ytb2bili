package chain_task

import (
	"fmt"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/handlers"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"path/filepath"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// UploadScheduler 上传调度器
// 负责定时上传视频和字幕到Bilibili
type UploadScheduler struct {
	App               *core.AppServer
	SavedVideoService *services.SavedVideoService
	TaskStepService   *services.TaskStepService
	Db                *gorm.DB
	Task              *cron.Cron
	mutex             sync.Mutex
	logger            *zap.SugaredLogger

	// 上传队列跟踪
	lastVideoUploadTime    time.Time // 最后一次视频上传时间
	lastSubtitleUploadTime time.Time // 最后一次字幕上传时间
}

// NewUploadScheduler 创建上传调度器实例
func NewUploadScheduler(
	app *core.AppServer,
	task *cron.Cron,
	db *gorm.DB,
	savedVideoService *services.SavedVideoService,
	taskStepService *services.TaskStepService,
) *UploadScheduler {
	return &UploadScheduler{
		App:               app,
		Task:              task,
		Db:                db,
		SavedVideoService: savedVideoService,
		TaskStepService:   taskStepService,
		logger:            app.Logger,
	}
}

// SetUp 启动上传调度器
func (s *UploadScheduler) SetUp() {
	// 每5分钟检查一次是否需要上传
	if _, err := s.Task.AddFunc("0 */5 * * * *", func() {
		if !s.mutex.TryLock() {
			s.logger.Debug("当前已有上传任务执行中，跳过本次检查")
			return
		}
		defer s.mutex.Unlock()
		defer func() {
			if r := recover(); r != nil {
				s.logger.Errorf("上传调度任务发生异常: %v", r)
			}
		}()

		// 0. 按保留天数清理已上传(300/399/400)任务的大体积视频文件（即使 auto_upload=false 也正常生效）
		s.cleanupExpiredCompletedVideos()

		// 自动上传开关：关闭时不自动上传，视频停在就绪态(200)等待用户手动上传。
		// 注意：dashboard 的手动上传(ExecuteManualUpload)不经过这里，不受此开关影响。
		if !s.App.Config.IsAutoUpload() {
			s.logger.Debug("自动上传已关闭，跳过本次自动上传检查")
			return
		}

		now := time.Now()

		// 1. 检查是否需要上传视频（每小时一次，仅在实际上传成功后刷新冷却时间）
		if now.Sub(s.lastVideoUploadTime) >= time.Hour {
			s.logger.Info("🔍 检查待上传的视频...")
			uploaded, err := s.uploadNextVideo()
			if err != nil {
				s.logger.Errorf("上传视频失败: %v", err)
			} else if uploaded {
				s.lastVideoUploadTime = now
			}
		}

		// 2. 检查是否需要上传字幕（按配置延迟分钟数调度，默认 60 分钟，允许设为 0）
		subDelay := s.subtitleUploadDelay()
		if subDelay == 0 || now.Sub(s.lastSubtitleUploadTime) >= subDelay {
			s.logger.Info("🔍 检查待上传字幕的视频...")
			uploaded, err := s.uploadNextSubtitle()
			if err != nil {
				s.logger.Errorf("上传字幕失败: %v", err)
			} else if uploaded {
				s.lastSubtitleUploadTime = now
			}
		}
	}); err != nil {
		s.logger.Errorf("注册上传调度任务失败: %v", err)
		return
	}

	s.logger.Info("✓ Upload scheduler started, checking every 5 minutes")
}

// subtitleUploadDelay 返回配置的字幕自动上传延迟；未配置 BilibiliConfig 时默认 60 分钟以兼容既有行为。
func (s *UploadScheduler) subtitleUploadDelay() time.Duration {
	if s == nil || s.App == nil || s.App.Config == nil {
		return time.Hour
	}
	s.App.Config.RLock()
	hasCfg := s.App.Config.BilibiliConfig != nil
	var minutes int
	if hasCfg {
		minutes = s.App.Config.BilibiliConfig.SubtitleUploadDelayMinutes
	}
	s.App.Config.RUnlock()
	if !hasCfg {
		return time.Hour
	}
	if minutes <= 0 {
		return 0
	}
	return time.Duration(minutes) * time.Minute
}

func (s *UploadScheduler) cleanupExpiredCompletedVideos() {
	if s == nil || s.App == nil || s.App.Config == nil || s.Db == nil {
		return
	}
	storageCfg := s.App.Config.GetStorageConfig()
	if storageCfg.RetentionDays <= 0 {
		return
	}
	var videos []model.SavedVideo
	if err := s.Db.Where("status IN ?", []string{"300", "399", "400"}).Find(&videos).Error; err != nil {
		return
	}
	removed, freed := services.CleanupExpiredCompletedVideos(s.App.Config.FileUpDir, videos, storageCfg.RetentionDays, time.Now())
	if removed > 0 {
		s.logger.Infof("🧹 保留期清理已完成: 删除 %d 个过期视频文件，释放 %.2f MB", removed, float64(freed)/(1024*1024))
	}
}

// uploadNextVideo 上传下一个准备好的视频，返回是否实际触发并完成了上传
func (s *UploadScheduler) uploadNextVideo() (bool, error) {
	// 查询状态为 '200' (准备就绪) 的视频
	var videos []struct {
		ID        uint
		VideoID   string
		Title     string
		CreatedAt time.Time
	}

	err := s.Db.Table("tb_saved_videos").
		Select("id, video_id, title, created_at").
		Where("status = ?", "200").
		Where("deleted_at IS NULL").
		Order("created_at ASC").
		Limit(1).
		Find(&videos).Error

	if err != nil {
		return false, fmt.Errorf("查询待上传视频失败: %v", err)
	}

	if len(videos) == 0 {
		s.logger.Debug("没有待上传的视频")
		return false, nil
	}

	video := videos[0]
	s.logger.Infof("📤 开始上传视频: %s (VideoID: %s)", video.Title, video.VideoID)

	// 更新状态为 '201' (上传视频中)
	updated, err := s.SavedVideoService.UpdateStatusIfCurrent(video.ID, "200", "201")
	if err != nil {
		return false, fmt.Errorf("更新视频状态失败: %v", err)
	}
	if !updated {
		s.logger.Infof("视频 %s 状态已被其他执行器抢占，跳过本次自动上传", video.VideoID)
		return false, nil
	}

	// 执行上传任务
	if err := s.executeUploadTask(video.VideoID, "上传到Bilibili"); err != nil {
		// 上传失败，更新状态为 '299' (上传失败)
		s.SavedVideoService.UpdateStatus(video.ID, "299")
		return false, fmt.Errorf("上传视频失败: %v", err)
	}

	// 上传成功，若单视频设置了跳过字幕上传则直接完成(400)，否则进入待传字幕(300)
	finalStatus := "300"
	if s.shouldSkipSubtitleAfterVideoUpload(video.VideoID, video.CreatedAt) {
		_ = s.TaskStepService.SkipTaskStepIfPending(video.VideoID, "上传字幕到Bilibili", "该视频已设置为跳过字幕上传")
		finalStatus = "400"
	}
	if err := s.SavedVideoService.UpdateStatus(video.ID, finalStatus); err != nil {
		return false, fmt.Errorf("更新视频状态失败: %v", err)
	}
	if finalStatus == "400" {
		s.autoCleanUploadedVideoIfEnabled(video.VideoID, video.CreatedAt)
	}

	s.logger.Infof("✅ 视频上传成功: %s (status=%s)", video.VideoID, finalStatus)
	return true, nil
}

func (s *UploadScheduler) shouldSkipSubtitleAfterVideoUpload(videoID string, createdAt time.Time) bool {
	if s == nil {
		return false
	}
	if s.TaskStepService != nil {
		if step, err := s.TaskStepService.GetTaskStepByName(videoID, "上传字幕到Bilibili"); err == nil && step != nil && step.Status == model.TaskStepStatusSkipped {
			return true
		}
	}
	if s.App == nil || s.App.Config == nil {
		return false
	}
	baseDir, err := filepath.Abs(s.App.Config.FileUpDir)
	if err != nil {
		return false
	}
	videoDir := filepath.Join(baseDir, createdAt.Format("2006-01-02"), videoID)
	override, err := handlers.LoadVideoUploadConfigOverride(videoDir)
	return err == nil && override != nil && override.SkipSubtitleUpload != nil && *override.SkipSubtitleUpload
}

func (s *UploadScheduler) autoCleanUploadedVideoIfEnabled(videoID string, createdAt time.Time) {
	if s == nil || s.App == nil || s.App.Config == nil {
		return
	}
	if !s.App.Config.GetStorageConfig().AutoCleanUploadedVideo {
		return
	}
	baseDir, err := filepath.Abs(s.App.Config.FileUpDir)
	if err != nil {
		return
	}
	videoDir := filepath.Join(baseDir, createdAt.Format("2006-01-02"), videoID)
	removed, freed, cleanErr := services.CleanVideoFiles(videoDir)
	if cleanErr != nil {
		s.logger.Warnf("⚠️ 上传完成后自动清理视频文件失败 (%s): %v", videoID, cleanErr)
	} else if removed > 0 {
		s.logger.Infof("🧹 上传完成自动清理本地视频 (%s): 删除 %d 个文件，释放 %.2f MB", videoID, removed, float64(freed)/(1024*1024))
	}
}

// uploadNextSubtitle 上传下一个待上传字幕的视频，返回是否实际触发并完成了上传
func (s *UploadScheduler) uploadNextSubtitle() (bool, error) {
	// 查询状态为 '300' (视频已上传，待上传字幕) 且达到配置延迟时间的视频
	var videos []struct {
		ID        uint
		VideoID   string
		Title     string
		UpdatedAt time.Time
		CreatedAt time.Time
	}

	delay := s.subtitleUploadDelay()
	cutoff := time.Now().Add(-delay)

	err := s.Db.Table("tb_saved_videos").
		Select("id, video_id, title, updated_at, created_at").
		Where("status = ? AND updated_at <= ?", "300", cutoff).
		Where("deleted_at IS NULL").
		Order("updated_at ASC").
		Limit(1).
		Find(&videos).Error

	if err != nil {
		return false, fmt.Errorf("查询待上传字幕的视频失败: %v", err)
	}

	if len(videos) == 0 {
		s.logger.Debug("没有待上传字幕的视频")
		return false, nil
	}

	video := videos[0]
	s.logger.Infof("📝 开始上传字幕: %s (VideoID: %s)", video.Title, video.VideoID)

	// 更新状态为 '301' (上传字幕中)
	updated, err := s.SavedVideoService.UpdateStatusIfCurrent(video.ID, "300", "301")
	if err != nil {
		return false, fmt.Errorf("更新视频状态失败: %v", err)
	}
	if !updated {
		s.logger.Infof("视频 %s 字幕状态已被其他执行器抢占，跳过本次自动上传", video.VideoID)
		return false, nil
	}

	// 执行上传字幕任务
	if err := s.executeUploadTask(video.VideoID, "上传字幕到Bilibili"); err != nil {
		// 上传失败，更新状态为 '399' (字幕上传失败)
		s.SavedVideoService.UpdateStatus(video.ID, "399")
		return false, fmt.Errorf("上传字幕失败: %v", err)
	}

	// 上传成功，更新状态为 '400' (全部完成)
	if err := s.SavedVideoService.UpdateStatus(video.ID, "400"); err != nil {
		return false, fmt.Errorf("更新视频状态失败: %v", err)
	}
	s.autoCleanUploadedVideoIfEnabled(video.VideoID, video.CreatedAt)

	s.logger.Infof("✅ 字幕上传成功: %s", video.VideoID)
	return true, nil
}

// executeUploadTask 执行上传任务
func (s *UploadScheduler) executeUploadTask(videoID, taskName string) error {
	// 获取视频信息
	savedVideo, err := s.SavedVideoService.GetVideoByVideoID(videoID)
	if err != nil {
		return fmt.Errorf("获取视频信息失败: %v", err)
	}

	// 获取当前目录
	currentDir, err := filepath.Abs(s.App.Config.FileUpDir)
	if err != nil {
		return fmt.Errorf("获取文件上传目录失败: %v", err)
	}

	// 创建状态管理器
	stateManager := manager.NewStateManager(savedVideo.ID, savedVideo.VideoID, currentDir, savedVideo.CreatedAt)

	// 更新步骤状态为运行中
	if err := s.TaskStepService.UpdateTaskStepStatus(videoID, taskName, "running"); err != nil {
		s.logger.Errorf("更新任务步骤状态失败: %v", err)
	}

	// 创建任务链
	chain := manager.NewTaskChain()
	var task types.Task

	// 根据任务名称创建对应的任务
	switch taskName {
	case "上传到Bilibili":
		task = handlers.NewUploadToBilibili("上传到Bilibili", s.App, stateManager, s.App.CosClient, s.SavedVideoService)
	case "上传字幕到Bilibili":
		task = handlers.NewUploadSubtitleToBilibili("上传字幕到Bilibili", s.App, stateManager, s.App.CosClient, s.SavedVideoService)
	default:
		return fmt.Errorf("未知的任务类型: %s", taskName)
	}

	// 添加任务到链
	chain.AddTask(task)

	s.logger.Infof("开始执行上传任务: %s (VideoID: %s)", taskName, videoID)

	// 执行任务（捕获 panic 避免上传协程崩溃导致状态停在上传中）
	result := func() (res map[string]interface{}) {
		defer func() {
			if r := recover(); r != nil {
				res = map[string]interface{}{
					"error": fmt.Sprintf("上传任务执行异常: %v", r),
				}
			}
		}()
		return chain.Run(false)
	}()

	// 检查执行结果
	success := true
	var errorMsg string
	if errorMsgInterface, exists := result["error"]; exists && errorMsgInterface != nil {
		success = false
		errorMsg = fmt.Sprintf("%v", errorMsgInterface)
	}

	// 更新步骤状态
	if success {
		stepStatus := "completed"
		if skipped, ok := result["step_skipped"].(bool); ok && skipped {
			stepStatus = "skipped"
		}
		if err := s.TaskStepService.UpdateTaskStepStatus(videoID, taskName, stepStatus); err != nil {
			s.logger.Errorf("更新任务步骤状态失败: %v", err)
		}
		if err := s.TaskStepService.UpdateTaskStepResult(videoID, taskName, result); err != nil {
			s.logger.Errorf("更新任务步骤结果失败: %v", err)
		}

		// 如果是上传视频任务且成功，更新主状态为 "300" (或跳过字幕直接 "400")
		if taskName == "上传到Bilibili" {
			if video, err := s.SavedVideoService.GetVideoByVideoID(videoID); err == nil {
				targetStatus := "300"
				if s.shouldSkipSubtitleAfterVideoUpload(video.VideoID, video.CreatedAt) {
					_ = s.TaskStepService.SkipTaskStepIfPending(video.VideoID, "上传字幕到Bilibili", "该视频已设置为跳过字幕上传")
					targetStatus = "400"
				}
				if err := s.SavedVideoService.UpdateStatus(video.ID, targetStatus); err != nil {
					s.logger.Errorf("更新视频主状态失败: %v", err)
				} else {
					s.logger.Infof("视频主状态已更新为 %s", targetStatus)
				}
				if targetStatus == "400" {
					s.autoCleanUploadedVideoIfEnabled(video.VideoID, video.CreatedAt)
				}
			}
		} else if taskName == "上传字幕到Bilibili" {
			if video, err := s.SavedVideoService.GetVideoByVideoID(videoID); err == nil {
				if err := s.SavedVideoService.UpdateStatus(video.ID, "400"); err != nil {
					s.logger.Errorf("更新视频主状态失败: %v", err)
				}
				s.autoCleanUploadedVideoIfEnabled(video.VideoID, video.CreatedAt)
			}
		}

		s.logger.Infof("任务 %s 执行成功 (status=%s)", taskName, stepStatus)
		return nil
	} else {
		if err := s.TaskStepService.UpdateTaskStepStatus(videoID, taskName, "failed", errorMsg); err != nil {
			s.logger.Errorf("更新任务步骤状态失败: %v", err)
		}
		s.logger.Errorf("任务 %s 执行失败: %s", taskName, errorMsg)
		return fmt.Errorf("任务执行失败: %s", errorMsg)
	}
}

// ExecuteManualUpload 手动执行上传任务（用于 Web 界面手动触发）
func (s *UploadScheduler) ExecuteManualUpload(videoID, taskType string) error {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.logger.Infof("🎯 手动执行上传任务: VideoID=%s, TaskType=%s", videoID, taskType)

	var taskName string
	switch taskType {
	case "video":
		taskName = "上传到Bilibili"
	case "subtitle":
		taskName = "上传字幕到Bilibili"
	default:
		return fmt.Errorf("未知的任务类型: %s", taskType)
	}

	return s.executeUploadTask(videoID, taskName)
}
