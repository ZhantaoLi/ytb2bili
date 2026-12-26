package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/handlers"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
	"github.com/gin-gonic/gin"
)

const (
	maxSubtitlePreviewBytes = 512 * 1024
	maxSubtitleUploadBytes  = 2 * 1024 * 1024
)

func extractSkipReason(resultData string) string {
	resultData = strings.TrimSpace(resultData)
	if resultData == "" || !strings.HasPrefix(resultData, "{") {
		return ""
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(resultData), &parsed); err != nil {
		return ""
	}
	if reason, ok := parsed["skip_reason"].(string); ok {
		return strings.TrimSpace(reason)
	}
	return ""
}

func (h *VideoHandler) resolveSavedVideoParam(c *gin.Context) (*model.SavedVideo, bool) {
	idStr := c.Param("id")
	var savedVideo *model.SavedVideo
	var err error
	if id, parseErr := strconv.ParseUint(idStr, 10, 32); parseErr == nil {
		savedVideo, err = h.SavedVideoService.GetByID(uint(id))
	} else {
		savedVideo, err = h.SavedVideoService.GetVideoByVideoID(idStr)
	}
	if err != nil || savedVideo == nil {
		c.JSON(http.StatusNotFound, VideoListResponse{Code: 404, Message: "视频不存在"})
		return nil, false
	}
	return savedVideo, true
}

func (h *VideoHandler) resolveOrCreateVideoDir(savedVideo *model.SavedVideo) string {
	if dir := h.getVideoDirectory(savedVideo.VideoID); dir != "" {
		return dir
	}
	baseDir := h.App.Config.FileUpDir
	if abs, err := filepath.Abs(baseDir); err == nil {
		baseDir = abs
	}
	dateStr := savedVideo.CreatedAt.Format("2006-01-02")
	return filepath.Join(baseDir, dateStr, savedVideo.VideoID)
}

func (h *VideoHandler) loadVideoMetaStruct(videoDir string) *handlers.VideoMetadata {
	if videoDir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(videoDir, "meta.json"))
	if err != nil {
		return nil
	}
	var meta handlers.VideoMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil
	}
	return &meta
}

// ============================================================
// Issue #18: 下载前快速预检元信息与可用字幕
// ============================================================

type ProbeVideoRequest struct {
	URL string `json:"url" binding:"required"`
}

func (h *VideoHandler) probeVideoURL(c *gin.Context) {
	var req ProbeVideoRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "请提供视频链接"})
		return
	}
	rawURL := strings.TrimSpace(req.URL)
	if extracted := utils.ExtractDouyinShareURL(rawURL); extracted != "" {
		rawURL = extracted
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "无效的视频链接格式"})
		return
	}

	videoID := utils.ExtractVideoID(rawURL)
	lower := strings.ToLower(rawURL)
	if strings.Contains(lower, "douyin.com") || strings.Contains(lower, "iesdouyin.com") {
		info := &handlers.VideoProbeInfo{
			VideoID:         videoID,
			URL:             rawURL,
			Title:           "抖音视频（提交后直链解析标题与无水印文件）",
			Language:        "zh",
			ManualSubtitles: []string{},
			AutoSubtitles:   []string{},
			ProbedAt:        time.Now().Format(time.RFC3339),
			Warnings:        []string{"抖音链接采用直链无水印下载，无需 YouTube Cookies"},
		}
		c.JSON(http.StatusOK, VideoListResponse{Code: 200, Message: "success", Data: info})
		return
	}

	stateMgr := &manager.StateManager{VideoID: videoID}
	dl := handlers.NewDownloadVideo("预检视频", h.App, stateMgr, nil, nil)
	info, err := dl.ProbeURL("", rawURL)
	if err != nil {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "预检视频失败: " + err.Error()})
		return
	}
	if info.VideoID == "" {
		info.VideoID = videoID
	}
	info.Warnings = handlers.BuildProbeWarnings(info, h.App.Config.GetWhisperConfig())

	c.JSON(http.StatusOK, VideoListResponse{
		Code:    200,
		Message: "success",
		Data:    info,
	})
}

// ============================================================
// Issue #17: 手动跳过可选字幕/ASR步骤并继续准备流程
// ============================================================

var skippableTaskSteps = map[string]bool{
	"B站必剪转录":       true,
	"生成字幕":         true,
	"翻译字幕":         true,
	"上传字幕到Bilibili": true,
}

func (h *VideoHandler) skipTaskStep(c *gin.Context) {
	savedVideo, ok := h.resolveSavedVideoParam(c)
	if !ok {
		return
	}
	stepName := c.Param("stepName")
	if !skippableTaskSteps[stepName] {
		c.JSON(http.StatusBadRequest, VideoListResponse{
			Code:    400,
			Message: fmt.Sprintf("步骤「%s」为必需步骤，不支持跳过", stepName),
		})
		return
	}

	if _, err := h.TaskStepService.GetTaskStepByName(savedVideo.VideoID, stepName); err != nil {
		c.JSON(http.StatusNotFound, VideoListResponse{Code: 404, Message: "任务步骤不存在"})
		return
	}

	reason := "用户手动跳过"
	if err := h.TaskStepService.SkipTaskStepIfPending(savedVideo.VideoID, stepName, reason); err != nil {
		c.JSON(http.StatusInternalServerError, VideoListResponse{Code: 500, Message: "跳过步骤失败: " + err.Error()})
		return
	}

	videoDir := h.resolveOrCreateVideoDir(savedVideo)
	skipTrue := true

	// 跳过上传字幕步骤 -> 直接标记任务全部完成 (400)
	if stepName == "上传字幕到Bilibili" {
		_ = handlers.MergeVideoUploadConfigOverride(videoDir, func(cfg *handlers.VideoUploadConfigOverride) {
			cfg.SkipSubtitleUpload = &skipTrue
		})
		if savedVideo.Status == "300" || savedVideo.Status == "399" {
			_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "400")
		}
		c.JSON(http.StatusOK, VideoListResponse{
			Code:    200,
			Message: "已跳过字幕上传，任务标记为全部完成",
			Data: gin.H{
				"video_id":  savedVideo.VideoID,
				"step_name": stepName,
				"status":    "400",
			},
		})
		return
	}

	// 跳过字幕/ASR 步骤 -> 同步跳过翻译字幕与后续字幕上传，并续跑剩余准备步骤（下载封面 / 生成视频元数据）
	if stepName == "B站必剪转录" || stepName == "生成字幕" {
		_ = h.TaskStepService.SkipTaskStepIfPending(savedVideo.VideoID, "翻译字幕", "上游字幕步骤已手动跳过")
		_ = handlers.MergeVideoUploadConfigOverride(videoDir, func(cfg *handlers.VideoUploadConfigOverride) {
			cfg.SkipSubtitles = &skipTrue
			cfg.SkipSubtitleUpload = &skipTrue
		})
	} else if stepName == "翻译字幕" {
		_ = handlers.MergeVideoUploadConfigOverride(videoDir, func(cfg *handlers.VideoUploadConfigOverride) {
			cfg.SkipSubtitleUpload = &skipTrue
		})
	}

	useBcut := h.App != nil && h.App.Config != nil && h.App.Config.GetWhisperConfig().Enabled
	nextStep, allPrepDone, err := h.TaskStepService.QueueNextPreparationStep(savedVideo.VideoID, useBcut)
	if err != nil {
		c.JSON(http.StatusInternalServerError, VideoListResponse{Code: 500, Message: "推进后续准备步骤失败: " + err.Error()})
		return
	}

	newStatus := savedVideo.Status
	msg := fmt.Sprintf("已跳过「%s」", stepName)
	if allPrepDone {
		_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "200")
		newStatus = "200"
		msg = fmt.Sprintf("已跳过「%s」，准备步骤已全部完成（状态已就绪）", stepName)
	} else if nextStep != "" {
		if savedVideo.Status == "999" || savedVideo.Status == "001" {
			_ = h.SavedVideoService.UpdateStatus(savedVideo.ID, "002")
			newStatus = "002"
		}
		msg = fmt.Sprintf("已跳过「%s」，将自动继续执行「%s」", stepName, nextStep)
	}

	c.JSON(http.StatusOK, VideoListResponse{
		Code:    200,
		Message: msg,
		Data: gin.H{
			"video_id":  savedVideo.VideoID,
			"step_name": stepName,
			"next_step": nextStep,
			"status":    newStatus,
		},
	})
}

// ============================================================
// Issue #16: 单视频可编辑投稿配置（全局 BilibiliConfig 作为默认模板）
// ============================================================

func (h *VideoHandler) getVideoUploadConfig(c *gin.Context) {
	savedVideo, ok := h.resolveSavedVideoParam(c)
	if !ok {
		return
	}
	videoDir := h.getVideoDirectory(savedVideo.VideoID)
	meta := h.loadVideoMetaStruct(videoDir)
	globalCfg := h.App.Config.GetBilibiliConfig()
	effective := handlers.ResolveEffectiveUploadConfig(videoDir, globalCfg, savedVideo, meta)

	hasSubtitles := false
	if videoDir != "" {
		for _, name := range []string{"zh.srt", "en.srt"} {
			if info, err := os.Stat(filepath.Join(videoDir, name)); err == nil && !info.IsDir() && info.Size() > 0 {
				hasSubtitles = true
				break
			}
		}
	}

	def := types.DefaultBilibiliConfig()
	if globalCfg.Copyright != 1 && globalCfg.Copyright != 2 {
		globalCfg.Copyright = def.Copyright
	}
	if globalCfg.Tid <= 0 {
		globalCfg.Tid = def.Tid
	}

	c.JSON(http.StatusOK, VideoListResponse{
		Code:    200,
		Message: "success",
		Data: gin.H{
			"config":        effective,
			"customized":    effective.Customized,
			"has_subtitles": hasSubtitles,
			"video_url":     savedVideo.URL,
			"global_defaults": BilibiliConfigResponse{
				Copyright:                  globalCfg.Copyright,
				Source:                     globalCfg.Source,
				NoReprint:                  globalCfg.NoReprint,
				UseOriginalTitle:           globalCfg.UseOriginalTitle,
				UseOriginalDesc:            globalCfg.UseOriginalDesc,
				CustomTitleTemplate:        globalCfg.CustomTitleTemplate,
				CustomDescTemplate:         globalCfg.CustomDescTemplate,
				Tid:                        globalCfg.Tid,
				Dynamic:                    globalCfg.Dynamic,
				OpenElec:                   globalCfg.OpenElec,
				SelectionReserve:           globalCfg.SelectionReserve,
				UpSelectionReply:           globalCfg.UpSelectionReply,
				UpCloseReply:               globalCfg.UpCloseReply,
				UpCloseReward:              globalCfg.UpCloseReward,
				SubtitleUploadDelayMinutes: globalCfg.SubtitleUploadDelayMinutes,
			},
		},
	})
}

func (h *VideoHandler) updateVideoUploadConfig(c *gin.Context) {
	savedVideo, ok := h.resolveSavedVideoParam(c)
	if !ok {
		return
	}

	var req handlers.VideoUploadConfigOverride
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "请求参数错误: " + err.Error()})
		return
	}

	if req.Copyright != nil && *req.Copyright != 1 && *req.Copyright != 2 {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "copyright 仅支持 1（自制）或 2（转载）"})
		return
	}
	if req.Tid != nil && *req.Tid <= 0 {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "tid 必须大于 0"})
		return
	}
	for name, ptr := range map[string]*int{
		"no_reprint":         req.NoReprint,
		"open_elec":          req.OpenElec,
		"up_selection_reply": req.UpSelectionReply,
		"up_close_reply":     req.UpCloseReply,
		"up_close_reward":    req.UpCloseReward,
	} {
		if ptr != nil && *ptr != 0 && *ptr != 1 {
			c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: name + " 仅支持 0 或 1"})
			return
		}
	}
	if req.SelectionReserve != nil && *req.SelectionReserve < 0 {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "selection_reserve 不能小于 0"})
		return
	}

	videoDir := h.resolveOrCreateVideoDir(savedVideo)
	if err := handlers.MergeVideoUploadConfigOverride(videoDir, func(dst *handlers.VideoUploadConfigOverride) {
		if req.Title != nil {
			v := strings.TrimSpace(*req.Title)
			dst.Title = &v
		}
		if req.Description != nil {
			v := *req.Description
			dst.Description = &v
		}
		if req.Tags != nil {
			v := strings.TrimSpace(*req.Tags)
			dst.Tags = &v
		}
		if req.Copyright != nil {
			v := *req.Copyright
			dst.Copyright = &v
		}
		if req.Source != nil {
			v := strings.TrimSpace(*req.Source)
			dst.Source = &v
		}
		if req.Tid != nil {
			v := *req.Tid
			dst.Tid = &v
		}
		if req.Dynamic != nil {
			v := *req.Dynamic
			dst.Dynamic = &v
		}
		if req.NoReprint != nil {
			v := *req.NoReprint
			dst.NoReprint = &v
		}
		if req.OpenElec != nil {
			v := *req.OpenElec
			dst.OpenElec = &v
		}
		if req.SelectionReserve != nil {
			v := *req.SelectionReserve
			dst.SelectionReserve = &v
		}
		if req.UpSelectionReply != nil {
			v := *req.UpSelectionReply
			dst.UpSelectionReply = &v
		}
		if req.UpCloseReply != nil {
			v := *req.UpCloseReply
			dst.UpCloseReply = &v
		}
		if req.UpCloseReward != nil {
			v := *req.UpCloseReward
			dst.UpCloseReward = &v
		}
		if req.SkipSubtitleUpload != nil {
			v := *req.SkipSubtitleUpload
			dst.SkipSubtitleUpload = &v
		}
		if req.SkipSubtitles != nil {
			v := *req.SkipSubtitles
			dst.SkipSubtitles = &v
		}
	}); err != nil {
		c.JSON(http.StatusInternalServerError, VideoListResponse{Code: 500, Message: "保存投稿配置失败: " + err.Error()})
		return
	}

	// 同步标题/简介/标签到数据库展示字段，方便列表与详情即时反映修改
	dbUpdated := false
	if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
		savedVideo.GeneratedTitle = strings.TrimSpace(*req.Title)
		dbUpdated = true
	}
	if req.Description != nil {
		savedVideo.GeneratedDesc = *req.Description
		dbUpdated = true
	}
	if req.Tags != nil {
		savedVideo.GeneratedTags = strings.TrimSpace(*req.Tags)
		dbUpdated = true
	}
	if dbUpdated {
		_ = h.SavedVideoService.UpdateVideo(savedVideo)
	}

	// 若视频已处于 300/399（视频已上传待传字幕）且用户勾选了跳过字幕上传，直接推进为 400
	if req.SkipSubtitleUpload != nil && *req.SkipSubtitleUpload && (savedVideo.Status == "300" || savedVideo.Status == "399") {
		h.finalizeSkippedSubtitleUpload(savedVideo, videoDir)
	}

	effective := handlers.ResolveEffectiveUploadConfig(videoDir, h.App.Config.GetBilibiliConfig(), savedVideo, h.loadVideoMetaStruct(videoDir))
	c.JSON(http.StatusOK, VideoListResponse{
		Code:    200,
		Message: "单视频投稿配置已保存",
		Data: gin.H{
			"config":     effective,
			"customized": effective.Customized,
		},
	})
}

func (h *VideoHandler) resetVideoUploadConfig(c *gin.Context) {
	savedVideo, ok := h.resolveSavedVideoParam(c)
	if !ok {
		return
	}
	videoDir := h.getVideoDirectory(savedVideo.VideoID)
	if err := handlers.DeleteVideoUploadConfigOverride(videoDir); err != nil {
		c.JSON(http.StatusInternalServerError, VideoListResponse{Code: 500, Message: "恢复默认模板失败: " + err.Error()})
		return
	}
	effective := handlers.ResolveEffectiveUploadConfig(videoDir, h.App.Config.GetBilibiliConfig(), savedVideo, h.loadVideoMetaStruct(videoDir))
	c.JSON(http.StatusOK, VideoListResponse{
		Code:    200,
		Message: "已恢复为全局默认模板",
		Data: gin.H{
			"config":     effective,
			"customized": false,
		},
	})
}

// ============================================================
// Issue #19: 字幕预览 / 下载 / 替换 / 跳过上传
// ============================================================

type SubtitlePreviewItem struct {
	Filename     string `json:"filename"`
	Role         string `json:"role"` // "translated" | "source" | "other"
	Language     string `json:"language"`
	SizeBytes    int64  `json:"size_bytes"`
	LineCount    int    `json:"line_count"`
	CueCount     int    `json:"cue_count"`
	Content      string `json:"content"`
	Truncated    bool   `json:"truncated"`
	UpdatedAt    string `json:"updated_at"`
	DownloadPath string `json:"download_path"`
}

func classifySubtitleFile(name string) (role, lang string) {
	lower := strings.ToLower(name)
	switch lower {
	case "zh.srt":
		return "translated", "zh-Hans"
	case "en.srt":
		return "source", "en"
	default:
		base := strings.TrimSuffix(lower, ".srt")
		if base == "zh-hans" || base == "zh-cn" || base == "zh-hant" {
			return "translated", base
		}
		return "source", base
	}
}

func (h *VideoHandler) getVideoSubtitles(c *gin.Context) {
	savedVideo, ok := h.resolveSavedVideoParam(c)
	if !ok {
		return
	}
	videoDir := h.getVideoDirectory(savedVideo.VideoID)
	items := make([]SubtitlePreviewItem, 0)

	if videoDir != "" {
		if entries, err := os.ReadDir(videoDir); err == nil {
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				name := entry.Name()
				lower := strings.ToLower(name)
				if !strings.HasSuffix(lower, ".srt") {
					continue
				}
				if strings.HasPrefix(lower, "youtube_captions") || lower == "zh_optimized.srt" {
					continue
				}
				fullPath := filepath.Join(videoDir, name)
				info, statErr := entry.Info()
				if statErr != nil {
					continue
				}
				raw, readErr := os.ReadFile(fullPath)
				if readErr != nil {
					continue
				}
				truncated := false
				if len(raw) > maxSubtitlePreviewBytes {
					raw = raw[:maxSubtitlePreviewBytes]
					truncated = true
				}
				content := string(raw)
				lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
				cueCount := 0
				for _, l := range lines {
					if strings.Contains(l, "-->") {
						cueCount++
					}
				}
				role, lang := classifySubtitleFile(name)
				items = append(items, SubtitlePreviewItem{
					Filename:     name,
					Role:         role,
					Language:     lang,
					SizeBytes:    info.Size(),
					LineCount:    len(lines),
					CueCount:     cueCount,
					Content:      content,
					Truncated:    truncated,
					UpdatedAt:    info.ModTime().Format(time.RFC3339),
					DownloadPath: fmt.Sprintf("/api/v1/videos/%s/files/%s", savedVideo.VideoID, name),
				})
			}
		}
	}

	sort.Slice(items, func(i, j int) bool {
		priority := func(name string) int {
			switch strings.ToLower(name) {
			case "zh.srt":
				return 0
			case "en.srt":
				return 1
			default:
				return 2
			}
		}
		pi, pj := priority(items[i].Filename), priority(items[j].Filename)
		if pi != pj {
			return pi < pj
		}
		return items[i].Filename < items[j].Filename
	})

	skipSubtitleUpload := false
	if override, err := handlers.LoadVideoUploadConfigOverride(videoDir); err == nil && override != nil && override.SkipSubtitleUpload != nil {
		skipSubtitleUpload = *override.SkipSubtitleUpload
	}

	delayMinutes := h.App.Config.GetBilibiliConfig().SubtitleUploadDelayMinutes
	if delayMinutes < 0 {
		delayMinutes = 60
	}
	var estimatedUploadAt string
	if savedVideo.Status == "300" && !skipSubtitleUpload {
		eta := savedVideo.UpdatedAt.Add(time.Duration(delayMinutes) * time.Minute)
		estimatedUploadAt = eta.Format(time.RFC3339)
	}

	c.JSON(http.StatusOK, VideoListResponse{
		Code:    200,
		Message: "success",
		Data: gin.H{
			"files":                         items,
			"skip_subtitle_upload":          skipSubtitleUpload,
			"subtitle_upload_delay_minutes": delayMinutes,
			"estimated_upload_at":           estimatedUploadAt,
		},
	})
}

type UpdateVideoSubtitlesRequest struct {
	Filename           *string `json:"filename,omitempty"`
	Content            *string `json:"content,omitempty"`
	SkipSubtitleUpload *bool   `json:"skip_subtitle_upload,omitempty"`
}

func (h *VideoHandler) updateVideoSubtitles(c *gin.Context) {
	savedVideo, ok := h.resolveSavedVideoParam(c)
	if !ok {
		return
	}
	var req UpdateVideoSubtitlesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "请求参数错误: " + err.Error()})
		return
	}

	videoDir := h.resolveOrCreateVideoDir(savedVideo)
	if err := os.MkdirAll(videoDir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, VideoListResponse{Code: 500, Message: "创建视频目录失败: " + err.Error()})
		return
	}

	if req.Filename != nil || req.Content != nil {
		filename := ""
		if req.Filename != nil {
			filename = strings.TrimSpace(*req.Filename)
		}
		if filename == "" || filepath.Base(filename) != filename || strings.ContainsAny(filename, `/\`) || !strings.HasSuffix(strings.ToLower(filename), ".srt") {
			c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "仅允许保存安全的 .srt 字幕文件名（如 zh.srt 或 en.srt）"})
			return
		}
		content := ""
		if req.Content != nil {
			content = *req.Content
		}
		if len(content) == 0 {
			c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "字幕内容不能为空"})
			return
		}
		if len(content) > maxSubtitleUploadBytes {
			c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "字幕文件过大（上限 2MB）"})
			return
		}
		if !strings.Contains(content, "-->") {
			c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "字幕内容缺少有效的时间轴标记 (-->)"})
			return
		}

		targetPath := filepath.Join(videoDir, filename)
		if !isPathInsideDirectory(videoDir, targetPath) {
			c.JSON(http.StatusBadRequest, VideoListResponse{Code: 400, Message: "非法的字幕文件路径"})
			return
		}
		if err := os.WriteFile(targetPath, []byte(content), 0644); err != nil {
			c.JSON(http.StatusInternalServerError, VideoListResponse{Code: 500, Message: "保存字幕文件失败: " + err.Error()})
			return
		}
	}

	if req.SkipSubtitleUpload != nil {
		v := *req.SkipSubtitleUpload
		if err := handlers.MergeVideoUploadConfigOverride(videoDir, func(cfg *handlers.VideoUploadConfigOverride) {
			cfg.SkipSubtitleUpload = &v
		}); err != nil {
			c.JSON(http.StatusInternalServerError, VideoListResponse{Code: 500, Message: "保存跳过字幕设置失败: " + err.Error()})
			return
		}
		if v && (savedVideo.Status == "300" || savedVideo.Status == "399") {
			h.finalizeSkippedSubtitleUpload(savedVideo, videoDir)
		}
	}

	h.getVideoSubtitles(c)
}

func (h *VideoHandler) finalizeSkippedSubtitleUpload(savedVideo *model.SavedVideo, videoDir string) {
	if savedVideo == nil {
		return
	}
	if h.TaskStepService != nil {
		_ = h.TaskStepService.SkipTaskStepIfPending(savedVideo.VideoID, "上传字幕到Bilibili", "该视频已设置为跳过字幕上传")
	}
	if h.SavedVideoService != nil {
		if err := h.SavedVideoService.UpdateStatus(savedVideo.ID, "400"); err == nil {
			savedVideo.Status = "400"
		}
	}
	if h.App != nil && h.App.Config != nil && h.App.Config.GetStorageConfig().AutoCleanUploadedVideo {
		if rm, freed, cleanErr := services.CleanVideoFiles(videoDir); cleanErr == nil && rm > 0 && h.App.Logger != nil {
			h.App.Logger.Infof("🧹 跳过字幕完成后自动清理本地视频 (%s): 删除 %d 个文件，释放 %.2f MB", savedVideo.VideoID, rm, float64(freed)/(1024*1024))
		}
	}
}
