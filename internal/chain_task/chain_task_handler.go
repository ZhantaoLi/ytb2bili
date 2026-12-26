package chain_task

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/handlers"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	models2 "github.com/ZhantaoLi/ytb2bili/internal/core/models"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"

	"sync"

	"github.com/robfig/cron/v3"
	"go.uber.org/zap"

	"gorm.io/gorm"
)

// ChainTaskHandler 任务链执行器的实现
type ChainTaskHandler struct {
	App *core.AppServer

	SavedVideoService *services.SavedVideoService
	TaskStepService   *services.TaskStepService

	isRunning bool
	Task      *cron.Cron
	Db        *gorm.DB
	mutex     sync.Mutex
}

func NewChainTaskHandler(app *core.AppServer, task *cron.Cron, db *gorm.DB, savedVideoService *services.SavedVideoService, taskStepService *services.TaskStepService) *ChainTaskHandler {
	return &ChainTaskHandler{
		App:               app,
		Task:              task,
		Db:                db,
		SavedVideoService: savedVideoService,
		TaskStepService:   taskStepService,
		mutex:             sync.Mutex{},
		isRunning:         false,
	}
}

// SetUp 启动任务消费者
func (h *ChainTaskHandler) SetUp() {
	// 应用启动时重置所有"运行中"的任务步骤
	h.resetRunningTasksOnStartup()

	// 添加定时任务
	if _, err := h.Task.AddFunc("*/5 * * * * *", func() {
		if !h.mutex.TryLock() {
			h.App.Logger.Debug("当前有任务正在执行，跳过本次调度")
			return
		}
		defer h.mutex.Unlock()
		defer func() {
			if r := recover(); r != nil {
				h.App.Logger.Errorf("任务链调度异常: %v", r)
			}
			h.isRunning = false
		}()

		if h.isRunning {
			h.App.Logger.Debug("当前有任务正在执行，跳过本次请求")
			return
		}

		// 1. 优先处理重试的任务步骤（单步成功后若自动续跑后续准备步骤，在同一轮内连续推进）
		failedVideos := map[string]bool{}
		ranAnyRetry := false
		for pass := 0; pass < 8; pass++ {
			retrySteps, err := h.getRetrySteps()
			if err != nil {
				h.App.Logger.Errorf("查询重试步骤失败: %v", err)
				break
			}
			executableSteps := executableRetrySteps(retrySteps, h.App.Config.IsAutoUpload())
			var batch []*model.TaskStep
			for _, step := range executableSteps {
				if !failedVideos[step.VideoID] {
					batch = append(batch, step)
				}
			}
			if len(batch) == 0 {
				break
			}

			ranAnyRetry = true
			h.isRunning = true
			h.App.Logger.Infof("发现 %d 个待重试的步骤", len(batch))

			for _, step := range batch {
				if failedVideos[step.VideoID] {
					continue
				}
				h.App.Logger.Infof("🔄 开始重试步骤: %s - %s", step.VideoID, step.StepName)
				if err := h.RunSingleTaskStep(step.VideoID, step.StepName); err != nil {
					h.App.Logger.Errorf("重试步骤失败: %v", err)
					failedVideos[step.VideoID] = true
				}
			}
		}
		if ranAnyRetry {
			return
		}

		// 2. 处理新的视频任务
		// 查询状态为 '001' 的任务
		pendingTasks, err := h.getPendingTasks()
		if err != nil {
			h.App.Logger.Errorf("查询待处理任务失败: %v", err)
			return
		}

		if len(pendingTasks) == 0 {
			h.App.Logger.Debug("没有待处理的任务")
			return
		}

		// 状态流转

		// 001 (待处理) → 002 (处理中) → 100 (完成) 或 999 (失败)

		// 执行第一个待处理任务
		task := pendingTasks[0]
		h.App.Logger.Infof("找到待处理任务，VideoId: %s", task.VideoId)

		// 更新任务状态为处理中
		if err := h.updateSavedVideoStatus(task.Id, "002"); err != nil {
			h.App.Logger.Errorf("更新任务状态为处理中时出错: %v", err)
			return
		}

		h.isRunning = true
		h.App.Logger.Debug("开始执行任务链")

		// 执行任务链
		h.RunTaskChain(*task)

		h.App.Logger.Debug("任务链执行完成")
	}); err != nil {
		h.App.Logger.Errorf("注册任务链定时任务失败: %v", err)
		return
	}

	// 启动 cron 调度器
	h.Task.Start()
	h.App.Logger.Info("✓ Cron scheduler started, checking for tasks every 5 seconds")
}

// resetRunningTasksOnStartup 应用启动时重置所有"运行中"的任务步骤并收敛历史状态
func (h *ChainTaskHandler) resetRunningTasksOnStartup() {
	h.App.Logger.Info("🔄 正在重置应用重启前的运行中任务...")

	// 重置所有"运行中"状态的任务步骤为"待执行"
	err := h.TaskStepService.ResetAllRunningTasks()
	if err != nil {
		h.App.Logger.Errorf("❌ 重置运行中任务失败: %v", err)
	} else {
		h.App.Logger.Info("✅ 已重置所有运行中的任务步骤，它们将在下次调度时重新执行")
	}

	h.convergeLegacyStatusesOnStartup()
}

// convergeLegacyStatusesOnStartup 收敛历史遗留状态：
// 1. 将已废弃的 250 状态迁移为 200（准备就绪）；
// 2. 将已上传视频（300/399）且已跳过字幕（upload_config.json skip_subtitle_upload=true 或第9步 skipped）的任务收敛为 400。
func (h *ChainTaskHandler) convergeLegacyStatusesOnStartup() {
	if h == nil || h.Db == nil || h.SavedVideoService == nil {
		return
	}

	if res := h.Db.Model(&model.SavedVideo{}).Where("status = ?", "250").Update("status", "200"); res.Error == nil && res.RowsAffected > 0 {
		h.App.Logger.Infof("🔄 已将 %d 条历史 250 状态视频迁移为 200（准备就绪）", res.RowsAffected)
	}

	var uploadedVideos []model.SavedVideo
	if err := h.Db.Where("status IN ?", []string{"300", "399"}).Find(&uploadedVideos).Error; err != nil {
		h.App.Logger.Warnf("⚠️ 查询历史 300/399 视频失败: %v", err)
		return
	}

	baseDir := ""
	if h.App != nil && h.App.Config != nil && strings.TrimSpace(h.App.Config.FileUpDir) != "" {
		if abs, err := filepath.Abs(h.App.Config.FileUpDir); err == nil {
			baseDir = abs
		} else {
			baseDir = h.App.Config.FileUpDir
		}
	}

	converged := 0
	for _, v := range uploadedVideos {
		skipSub := false
		if h.TaskStepService != nil {
			if subStep, err := h.TaskStepService.GetTaskStepByName(v.VideoID, "上传字幕到Bilibili"); err == nil && subStep != nil && subStep.Status == model.TaskStepStatusSkipped {
				skipSub = true
			}
		}
		if !skipSub && baseDir != "" {
			vDir := filepath.Join(baseDir, v.CreatedAt.Format("2006-01-02"), v.VideoID)
			if override, err := handlers.LoadVideoUploadConfigOverride(vDir); err == nil && override != nil && override.SkipSubtitleUpload != nil && *override.SkipSubtitleUpload {
				skipSub = true
			}
		}
		if !skipSub {
			continue
		}
		if h.TaskStepService != nil {
			_ = h.TaskStepService.SkipTaskStepIfPending(v.VideoID, "上传字幕到Bilibili", "该视频已设置为跳过字幕上传")
		}
		if err := h.SavedVideoService.UpdateStatus(v.ID, "400"); err != nil {
			h.App.Logger.Warnf("⚠️ 收敛视频 %s (status=%s -> 400) 失败: %v", v.VideoID, v.Status, err)
			continue
		}
		converged++
	}
	if converged > 0 {
		h.App.Logger.Infof("✅ 已自动收敛 %d 条已跳过字幕的历史 300/399 视频为 400（全部完成）", converged)
	}
}

// getPendingTasks 获取状态为 '001' 的待处理任务（从 SavedVideo 表查询）
func (h *ChainTaskHandler) getPendingTasks() ([]*models2.TbVideo, error) {
	// 使用 SavedVideoService 查询状态为 '001' 的任务
	savedVideos, err := h.SavedVideoService.GetPendingVideos(10)
	if err != nil {
		return nil, err
	}

	// 将 SavedVideo 转换为 TbVideo 格式
	var tasks []*models2.TbVideo
	for _, sv := range savedVideos {
		task := &models2.TbVideo{
			Id:        sv.ID,
			URL:       sv.URL,
			Title:     sv.Title,
			VideoId:   sv.VideoID,
			Status:    sv.Status,
			CreatedAt: sv.CreatedAt,
			UpdatedAt: sv.UpdatedAt,
		}
		tasks = append(tasks, task)
	}

	return tasks, nil
}

// getRetrySteps 获取状态为 'pending' 的重试步骤
func (h *ChainTaskHandler) getRetrySteps() ([]*model.TaskStep, error) {
	return h.TaskStepService.GetPendingSteps()
}

func executableRetrySteps(steps []*model.TaskStep, autoUpload bool) []*model.TaskStep {
	executable := make([]*model.TaskStep, 0, len(steps))
	for _, step := range steps {
		if step == nil {
			continue
		}
		if isUploadRetryStep(step.StepName) && !autoUpload {
			continue
		}
		executable = append(executable, step)
	}
	return executable
}

func isUploadRetryStep(stepName string) bool {
	return stepName == "上传到Bilibili" || stepName == "上传字幕到Bilibili"
}

func subtitleBranchStepToSkip(useBcut bool) string {
	if useBcut {
		return "生成字幕"
	}
	return "B站必剪转录"
}

func (h *ChainTaskHandler) RunTaskChain(video models2.TbVideo) {

	currentDir, err := filepath.Abs(h.App.Config.FileUpDir)
	if err != nil {
		h.App.Logger.Errorf("获取文件上传目录失败: %v", err)
		// 任务失败，更新状态为失败
		if updateErr := h.SavedVideoService.UpdateStatus(video.Id, "999"); updateErr != nil {
			h.App.Logger.Errorf("更新任务状态为失败时出错: %v", updateErr)
		}
		return

	}

	// 初始化任务步骤
	if err := h.TaskStepService.InitTaskSteps(video.VideoId); err != nil {
		h.App.Logger.Errorf("初始化任务步骤失败: %v", err)
	}

	stateManager := manager.NewStateManager(video.Id, video.VideoId, currentDir, video.CreatedAt)
	chain := manager.NewTaskChain()

	//// 任务1: 下载视频
	downloadTask := handlers.NewDownloadVideo("下载视频", h.App, stateManager, h.App.CosClient, h.SavedVideoService)
	chain.AddTask(h.wrapTaskWithStepTracking(downloadTask, video.VideoId))

	// 任务2: 分离音频，供后续字幕分支使用
	extractAudioTask := handlers.NewExtractAudio("分离音频", h.App, stateManager, h.App.CosClient)
	chain.AddTask(h.wrapTaskWithStepTracking(extractAudioTask, video.VideoId))

	// 任务3: 使用 B站必剪 转录生成字幕（如果启用）
	whisperCfg := h.App.Config.GetWhisperConfig()
	useBcut := whisperCfg.Enabled
	if err := h.TaskStepService.SkipTaskStepIfPending(video.VideoId, subtitleBranchStepToSkip(useBcut), "subtitle branch not selected"); err != nil {
		h.App.Logger.Warnf("标记未执行字幕分支失败: %v", err)
	}
	if useBcut {
		h.App.Logger.Info("✓ B站必剪 已启用，将使用 B站必剪 进行语音转录")
		whisperTask := handlers.NewBcutHandler(
			"B站必剪转录",
			h.App,
			stateManager,
			h.App.CosClient,
			whisperCfg.Language,
		)
		chain.AddTask(h.wrapTaskWithStepTracking(whisperTask, video.VideoId))
	} else {
		// 备用方案：使用原有的字幕生成方法
		h.App.Logger.Info("使用默认字幕生成方法")
		subtitleTask := handlers.NewGenerateSubtitles("生成字幕", h.App, stateManager, h.App.CosClient, h.SavedVideoService)
		chain.AddTask(h.wrapTaskWithStepTracking(subtitleTask, video.VideoId))
	}
	chain.AddTask(h.wrapTaskWithStepTracking(handlers.NewDownloadImgHandler("下载封面", h.App, stateManager, h.App.CosClient), video.VideoId))
	// 任务3: 翻译字幕（动态检查配置）
	translateTask := handlers.NewTranslateSubtitle("翻译字幕", h.App, stateManager, h.App.CosClient, h.Db, "")
	chain.AddTask(h.wrapTaskWithStepTracking(translateTask, video.VideoId))

	// 任务4: 生成视频标题和描述（动态检查配置）
	metadataTask := handlers.NewGenerateMetadata("生成视频元数据", h.App, stateManager, h.App.CosClient, "", h.Db, h.SavedVideoService)
	chain.AddTask(h.wrapTaskWithStepTracking(metadataTask, video.VideoId))

	// 注意: 上传任务已移至 UploadScheduler 定时执行
	// - 视频上传: 每小时上传一个视频
	// - 字幕上传: 视频上传后1小时再上传字幕

	h.App.Logger.Info("开始执行任务链（准备阶段）")
	startTime := time.Now()

	// 执行任务链
	result := chain.Run(true)

	duration := time.Since(startTime)
	h.App.Logger.Infof("任务链执行完成, 耗时: %v", duration)

	// 检查任务链是否成功执行（如果context中有错误信息，则认为失败）
	success := true
	if errorMsg, exists := result["error"]; exists && errorMsg != nil {
		success = false
		h.App.Logger.Errorf("任务链执行过程中发生错误: %v", errorMsg)
	}

	// 根据执行结果更新任务状态
	if success {
		// 任务成功完成，更新状态为完成
		if err := h.updateSavedVideoStatus(video.Id, "200"); err != nil {
			h.App.Logger.Errorf("更新任务状态为完成时出错: %v", err)
		} else {
			h.App.Logger.Infof("任务 %s 执行成功，状态已更新为完成", video.VideoId)
			h.autoCleanTempArtifactsIfEnabled(stateManager.CurrentDir, video.VideoId)
		}
	} else {
		// 任务失败，更新状态为失败
		if err := h.updateSavedVideoStatus(video.Id, "999"); err != nil {
			h.App.Logger.Errorf("更新任务状态为失败时出错: %v", err)
		} else {
			h.App.Logger.Errorf("任务 %s 执行失败，状态已更新为失败", video.VideoId)
		}
	}

}

// RunSingleTaskStep 执行单个任务步骤
func (h *ChainTaskHandler) RunSingleTaskStep(videoID, stepName string) error {
	// 注意：此方法假设调用方已经获得了锁，因此不在这里加锁

	// 获取视频信息
	savedVideo, err := h.SavedVideoService.GetVideoByVideoID(videoID)
	if err != nil {
		return fmt.Errorf("获取视频信息失败: %v", err)
	}

	// 转换为TbVideo格式
	video := models2.TbVideo{
		Id:        savedVideo.ID,
		URL:       savedVideo.URL,
		Title:     savedVideo.Title,
		VideoId:   savedVideo.VideoID,
		Status:    savedVideo.Status,
		CreatedAt: savedVideo.CreatedAt,
		UpdatedAt: savedVideo.UpdatedAt,
	}

	// 获取当前目录
	currentDir, err := filepath.Abs(h.App.Config.FileUpDir)
	if err != nil {
		return fmt.Errorf("获取文件上传目录失败: %v", err)
	}

	// 创建状态管理器
	stateManager := manager.NewStateManager(video.Id, video.VideoId, currentDir, video.CreatedAt)

	whisperCfg := h.App.Config.GetWhisperConfig()
	useBcut := whisperCfg.Enabled
	if stepName == subtitleBranchStepToSkip(useBcut) {
		if err := h.TaskStepService.SkipTaskStepIfPending(videoID, stepName, "subtitle branch not selected"); err != nil {
			return fmt.Errorf("标记未执行字幕分支失败: %v", err)
		}
		h.App.Logger.Infof("任务步骤 %s 已跳过：subtitle branch not selected", stepName)
		return nil
	}

	// 先构建任务步骤，避免构建失败时把步骤永久留在 running 状态
	task, err := h.buildSingleTaskStep(stepName, stateManager)
	if err != nil {
		_ = h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, "failed", err.Error())
		return err
	}

	if task == nil {
		err := fmt.Errorf("任务步骤未创建: %s", stepName)
		_ = h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, "failed", err.Error())
		return err
	}

	// 若单步执行的是上传步骤，先校验允许的前置状态并原子抢占视频状态（201/301），防止重复投稿或污损状态
	isVideoUploadStep := stepName == "上传到Bilibili"
	isSubtitleUploadStep := stepName == "上传字幕到Bilibili"
	if isVideoUploadStep {
		if savedVideo.Status != "200" && savedVideo.Status != "299" {
			err := fmt.Errorf("视频 %s 当前状态为 %s，仅 200/299 允许执行视频上传", videoID, savedVideo.Status)
			_ = h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, "failed", err.Error())
			return err
		}
		claimed, claimErr := h.SavedVideoService.UpdateStatusIfCurrent(savedVideo.ID, savedVideo.Status, "201")
		if claimErr != nil {
			return fmt.Errorf("抢占视频上传状态失败: %w", claimErr)
		}
		if !claimed {
			return fmt.Errorf("视频 %s 状态已变更（当前 %s），跳过重复上传", videoID, savedVideo.Status)
		}
	} else if isSubtitleUploadStep {
		if (savedVideo.Status != "300" && savedVideo.Status != "399") || strings.TrimSpace(savedVideo.BiliBVID) == "" {
			err := fmt.Errorf("视频 %s 当前状态为 %s (bvid=%q)，仅已上传视频(300/399)允许执行字幕上传", videoID, savedVideo.Status, savedVideo.BiliBVID)
			_ = h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, "failed", err.Error())
			return err
		}
		claimed, claimErr := h.SavedVideoService.UpdateStatusIfCurrent(savedVideo.ID, savedVideo.Status, "301")
		if claimErr != nil {
			return fmt.Errorf("抢占字幕上传状态失败: %w", claimErr)
		}
		if !claimed {
			return fmt.Errorf("视频 %s 状态已变更（当前 %s），跳过重复上传字幕", videoID, savedVideo.Status)
		}
	} else if isUploadedOrUploadingStatus(savedVideo.Status) {
		err := fmt.Errorf("视频 %s 已进入上传/完成状态（%s），拒绝执行准备步骤 %s", videoID, savedVideo.Status, stepName)
		_ = h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, "failed", err.Error())
		return err
	}

	// 重置步骤状态
	if err := h.TaskStepService.ResetTaskStep(videoID, stepName); err != nil {
		h.App.Logger.Errorf("重置任务步骤失败: %v", err)
	}

	// 更新步骤状态为运行中
	if err := h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, "running"); err != nil {
		h.App.Logger.Errorf("更新任务步骤状态失败: %v", err)
	}

	// 创建单个任务的链
	chain := manager.NewTaskChain()
	// 添加任务到链
	chain.AddTask(task)

	h.App.Logger.Infof("开始执行单个任务步骤: %s (VideoID: %s)", stepName, videoID)

	// 执行任务（捕获 panic 避免步骤滞留 running）
	result := func() (res map[string]interface{}) {
		defer func() {
			if r := recover(); r != nil {
				res = map[string]interface{}{
					"error": fmt.Sprintf("任务执行异常: %v", r),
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
		stepStatus := model.TaskStepStatusCompleted
		if skipped, ok := result["step_skipped"].(bool); ok && skipped {
			stepStatus = model.TaskStepStatusSkipped
		}
		if err := h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, stepStatus); err != nil {
			h.App.Logger.Errorf("更新任务步骤状态失败: %v", err)
		}
		if isVideoUploadStep {
			skipSub := false
			if override, loadErr := handlers.LoadVideoUploadConfigOverride(stateManager.CurrentDir); loadErr == nil && override != nil && override.SkipSubtitleUpload != nil && *override.SkipSubtitleUpload {
				skipSub = true
			}
			if !skipSub {
				if subStep, stepErr := h.TaskStepService.GetTaskStepByName(videoID, "上传字幕到Bilibili"); stepErr == nil && subStep != nil && subStep.Status == model.TaskStepStatusSkipped {
					skipSub = true
				}
			}
			if skipSub {
				_ = h.TaskStepService.SkipTaskStepIfPending(videoID, "上传字幕到Bilibili", "该视频已设置为跳过字幕上传")
				_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "400")
				if h.App != nil && h.App.Config != nil && h.App.Config.GetStorageConfig().AutoCleanUploadedVideo {
					if rm, freed, cleanErr := services.CleanVideoFiles(stateManager.CurrentDir); cleanErr == nil && rm > 0 {
						h.App.Logger.Infof("🧹 上传完成自动清理本地视频 (%s): 删除 %d 个文件，释放 %.2f MB", videoID, rm, float64(freed)/(1024*1024))
					}
				}
			} else {
				_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "300")
			}
		} else if isSubtitleUploadStep {
			_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "400")
			if h.App != nil && h.App.Config != nil && h.App.Config.GetStorageConfig().AutoCleanUploadedVideo {
				if rm, freed, cleanErr := services.CleanVideoFiles(stateManager.CurrentDir); cleanErr == nil && rm > 0 {
					h.App.Logger.Infof("🧹 上传完成自动清理本地视频 (%s): 删除 %d 个文件，释放 %.2f MB", videoID, rm, float64(freed)/(1024*1024))
				}
			}
		}
		if err := h.TaskStepService.UpdateTaskStepResult(videoID, stepName, result); err != nil {
			h.App.Logger.Errorf("更新任务步骤结果失败: %v", err)
		}
		if !isVideoUploadStep && !isSubtitleUploadStep {
			h.advancePreparationAfterStepSuccess(savedVideo, stateManager.CurrentDir)
		}
		h.App.Logger.Infof("任务步骤 %s 执行成功 (status=%s)", stepName, stepStatus)
	} else {
		if err := h.TaskStepService.UpdateTaskStepStatus(videoID, stepName, "failed", errorMsg); err != nil {
			h.App.Logger.Errorf("更新任务步骤状态失败: %v", err)
		}
		if isVideoUploadStep {
			_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "299")
		} else if isSubtitleUploadStep {
			_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "399")
		} else if !isUploadedOrUploadingStatus(savedVideo.Status) {
			_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "999")
		}
		h.App.Logger.Errorf("任务步骤 %s 执行失败: %s", stepName, errorMsg)
		return fmt.Errorf("任务执行失败: %s", errorMsg)
	}

	return nil
}

func (h *ChainTaskHandler) advancePreparationAfterStepSuccess(savedVideo *model.SavedVideo, currentDir string) {
	if savedVideo == nil || isUploadedOrUploadingStatus(savedVideo.Status) {
		return
	}

	useBcut := h.App != nil && h.App.Config != nil && h.App.Config.GetWhisperConfig().Enabled
	nextStep, allPrepDone, err := h.TaskStepService.QueueNextPreparationStep(savedVideo.VideoID, useBcut)
	if err != nil {
		h.App.Logger.Warnf("检查后续准备步骤失败: %v", err)
		h.markVideoReadyForUploadIfPossible(savedVideo, currentDir)
		return
	}

	if nextStep != "" {
		if savedVideo.Status == "999" || savedVideo.Status == "001" {
			_ = h.updateSavedVideoStatus(savedVideo.ID, "002")
		}
		h.App.Logger.Infof("➡️ 准备步骤续跑：已自动将「%s」加入执行队列 (VideoID: %s)", nextStep, savedVideo.VideoID)
		return
	}

	if allPrepDone {
		if err := h.updateSavedVideoStatus(savedVideo.ID, "200"); err != nil {
			h.App.Logger.Errorf("更新视频状态为准备上传失败: %v", err)
			return
		}
		h.App.Logger.Infof("✅ 视频 %s 准备阶段步骤已全部完成，状态推进为 200", savedVideo.VideoID)
		h.autoCleanTempArtifactsIfEnabled(currentDir, savedVideo.VideoID)
		return
	}

	h.markVideoReadyForUploadIfPossible(savedVideo, currentDir)
}

func (h *ChainTaskHandler) buildSingleTaskStep(stepName string, stateManager *manager.StateManager) (types.Task, error) {
	switch stepName {
	case "下载视频":
		return handlers.NewDownloadVideo("下载视频", h.App, stateManager, h.App.CosClient, h.SavedVideoService), nil
	case "分离音频":
		return handlers.NewExtractAudio("分离音频", h.App, stateManager, h.App.CosClient), nil
	case "B站必剪转录", "Whisper转录":
		whisperCfg := h.App.Config.GetWhisperConfig()
		if whisperCfg.Enabled {
			return handlers.NewBcutHandler(
				"B站必剪转录",
				h.App,
				stateManager,
				h.App.CosClient,
				whisperCfg.Language,
			), nil
		}
		return nil, fmt.Errorf("B站必剪 未启用或配置不完整")
	case "生成字幕":
		return handlers.NewGenerateSubtitles("生成字幕", h.App, stateManager, h.App.CosClient, h.SavedVideoService), nil
	case "下载封面":
		return handlers.NewDownloadImgHandler("下载封面", h.App, stateManager, h.App.CosClient), nil
	case "翻译字幕":
		return handlers.NewTranslateSubtitle("翻译字幕", h.App, stateManager, h.App.CosClient, h.Db, ""), nil
	case "生成视频元数据", "生成元数据":
		return handlers.NewGenerateMetadata("生成视频元数据", h.App, stateManager, h.App.CosClient, "", h.Db, h.SavedVideoService), nil
	case "上传到Bilibili":
		return handlers.NewUploadToBilibili("上传到Bilibili", h.App, stateManager, h.App.CosClient, h.SavedVideoService), nil
	case "上传字幕到Bilibili":
		return handlers.NewUploadSubtitleToBilibili("上传字幕到Bilibili", h.App, stateManager, h.App.CosClient, h.SavedVideoService), nil
	default:
		return nil, fmt.Errorf("未知的任务步骤: %s", stepName)
	}
}

// wrapTaskWithStepTracking 包装任务以添加步骤跟踪
func (h *ChainTaskHandler) wrapTaskWithStepTracking(task types.Task, videoID string) types.Task {
	return &TaskStepWrapper{
		task:            task,
		videoID:         videoID,
		taskStepService: h.TaskStepService,
		logger:          h.App.Logger,
	}
}

// TaskStepWrapper 任务步骤包装器
type TaskStepWrapper struct {
	task            types.Task
	videoID         string
	taskStepService *services.TaskStepService
	logger          *zap.SugaredLogger
}

func (w *TaskStepWrapper) GetName() string {
	return w.task.GetName()
}

func (w *TaskStepWrapper) InsertTask() error {
	return w.task.InsertTask()
}

func (w *TaskStepWrapper) UpdateStatus(status, message string) error {
	return w.task.UpdateStatus(status, message)
}

func (w *TaskStepWrapper) Execute(context map[string]interface{}) (success bool) {
	stepName := w.task.GetName()
	defer func() {
		if r := recover(); r != nil {
			errorMsg := fmt.Sprintf("任务执行异常: %v", r)
			context["error"] = errorMsg
			if err := w.taskStepService.UpdateTaskStepStatus(w.videoID, stepName, "failed", errorMsg); err != nil {
				w.logger.Errorf("更新任务步骤异常状态失败: %v", err)
			}
			w.logger.Errorf("任务步骤 %s 执行异常: %v", stepName, r)
			success = false
		}
	}()

	// 更新步骤状态为运行中
	if err := w.taskStepService.UpdateTaskStepStatus(w.videoID, stepName, "running"); err != nil {
		w.logger.Errorf("更新任务步骤状态失败: %v", err)
	}

	// 执行原始任务
	success = w.task.Execute(context)

	// 更新步骤状态
	if success {
		stepStatus := model.TaskStepStatusCompleted
		if skipped, ok := context["step_skipped"].(bool); ok && skipped {
			stepStatus = model.TaskStepStatusSkipped
		}
		if err := w.taskStepService.UpdateTaskStepStatus(w.videoID, stepName, stepStatus); err != nil {
			w.logger.Errorf("更新任务步骤状态失败: %v", err)
		}

		// 仅持久化精简步骤结果摘要，避免将整份共享 context 重复落库导致 result_data 膨胀
		result := compactStepResultData(context)
		if err := w.taskStepService.UpdateTaskStepResult(w.videoID, stepName, result); err != nil {
			w.logger.Errorf("更新任务步骤结果失败: %v", err)
		}
		// 清理单步的跳过标志，避免串流污染后续正常步骤（如 下载封面 / 生成视频元数据）
		delete(context, "step_skipped")
		delete(context, "skip_reason")
	} else {
		errorMsg := ""
		if err, exists := context["error"]; exists {
			errorMsg = fmt.Sprintf("%v", err)
		}

		if err := w.taskStepService.UpdateTaskStepStatus(w.videoID, stepName, "failed", errorMsg); err != nil {
			w.logger.Errorf("更新任务步骤状态失败: %v", err)
		}
	}

	return success
}

func compactStepResultData(context map[string]interface{}) map[string]interface{} {
	result := make(map[string]interface{})
	for _, k := range []string{
		"step_skipped",
		"skip_reason",
		"bili_bvid",
		"bili_aid",
		"subtitle_path",
		"subtitle_source",
		"subtitle_upload_count",
		"downloaded_file",
		"cover_image_path",
		"video_title",
	} {
		if v, ok := context[k]; ok && v != nil {
			result[k] = v
		}
	}
	return result
}

// updateSavedVideoStatus 更新 SavedVideo 的状态
func (h *ChainTaskHandler) updateSavedVideoStatus(id uint, status string) error {
	return h.SavedVideoService.UpdateStatus(id, status)
}

func (h *ChainTaskHandler) autoCleanTempArtifactsIfEnabled(videoDir, videoID string) {
	if h == nil || h.App == nil || h.App.Config == nil {
		return
	}
	if !h.App.Config.GetStorageConfig().AutoCleanTempAudio {
		return
	}
	removed, freed, err := services.CleanTempArtifacts(videoDir)
	if err != nil {
		h.App.Logger.Warnf("⚠️ 准备完成自动清理临时产物失败 (%s): %v", videoID, err)
	} else if removed > 0 {
		h.App.Logger.Infof("🧹 准备完成自动清理临时音频/切片 (%s): 删除 %d 个文件，释放 %.2f MB", videoID, removed, float64(freed)/(1024*1024))
	}
}

func (h *ChainTaskHandler) markVideoReadyForUploadIfPossible(savedVideo *model.SavedVideo, currentDir string) {
	if savedVideo == nil || isUploadedOrUploadingStatus(savedVideo.Status) {
		return
	}
	if !hasLocalVideoFile(currentDir) {
		h.App.Logger.Warnf("视频 %s 尚未找到本地视频文件，不更新为准备上传状态", savedVideo.VideoID)
		return
	}

	for _, stepName := range []string{"下载视频", "生成视频元数据"} {
		step, err := h.TaskStepService.GetTaskStepByName(savedVideo.VideoID, stepName)
		if err != nil || step.Status != model.TaskStepStatusCompleted {
			return
		}
	}

	if err := h.updateSavedVideoStatus(savedVideo.ID, "200"); err != nil {
		h.App.Logger.Errorf("更新视频状态为准备上传失败: %v", err)
		return
	}
	h.App.Logger.Infof("视频 %s 已满足无字幕上传前置条件，状态更新为 200", savedVideo.VideoID)
}

func isUploadedOrUploadingStatus(status string) bool {
	switch status {
	case "201", "300", "301", "400":
		return true
	default:
		return false
	}
}

func hasLocalVideoFile(dir string) bool {
	files, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	videoExtensions := map[string]struct{}{
		".mp4":  {},
		".flv":  {},
		".mkv":  {},
		".webm": {},
		".avi":  {},
		".mov":  {},
	}
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(file.Name()))
		if _, ok := videoExtensions[ext]; !ok {
			continue
		}
		info, err := file.Info()
		if err == nil && info.Size() > 0 {
			return true
		}
	}
	return false
}
