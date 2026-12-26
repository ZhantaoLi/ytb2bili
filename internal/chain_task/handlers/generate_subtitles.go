package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
)

const (
	defaultASRSplitCommandTimeout = 30 * time.Minute
	defaultASRProbeCommandTimeout = 30 * time.Second
)

type GenerateSubtitles struct {
	base.BaseTask
	App               *core.AppServer
	SavedVideoService *services.SavedVideoService
}

func NewGenerateSubtitles(name string, app *core.AppServer, stateManager *manager.StateManager, client *cos.CosClient, savedVideoService *services.SavedVideoService) *GenerateSubtitles {
	return &GenerateSubtitles{
		BaseTask: base.BaseTask{
			Name:         name,
			StateManager: stateManager,
			Client:       client,
		},
		App:               app,
		SavedVideoService: savedVideoService,
	}
}

// formatTime 将秒数转换为 SRT 时间格式 (HH:MM:SS,mmm)
func (t *GenerateSubtitles) formatTime(seconds float64) string {
	hours := int(seconds / 3600)
	minutes := int((seconds - float64(hours*3600)) / 60)
	secs := int(seconds - float64(hours*3600) - float64(minutes*60))
	milliseconds := int((seconds - float64(int(seconds))) * 1000)

	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, minutes, secs, milliseconds)
}

// generateSRT 生成 SRT 格式字幕内容
func (t *GenerateSubtitles) generateSRT(subtitles []model.SavedVideoSubtitle) string {
	var srtContent strings.Builder

	for i, subtitle := range subtitles {
		// SRT 序号（从1开始）
		srtContent.WriteString(fmt.Sprintf("%d\n", i+1))

		// 时间轴
		startTime := t.formatTime(subtitle.Offset)
		endTime := t.formatTime(subtitle.Offset + subtitle.Duration)
		srtContent.WriteString(fmt.Sprintf("%s --> %s\n", startTime, endTime))

		// 字幕文本
		srtContent.WriteString(subtitle.Text)
		srtContent.WriteString("\n\n")
	}

	return srtContent.String()
}

func (t *GenerateSubtitles) Execute(context map[string]interface{}) bool {
	t.App.Logger.Info("========================================")
	t.App.Logger.Info("开始生成字幕文件")
	t.App.Logger.Info("========================================")

	// 0. 单视频显式跳过字幕
	if t.StateManager != nil {
		if override, err := LoadVideoUploadConfigOverride(t.StateManager.CurrentDir); err == nil && override != nil && override.SkipSubtitles != nil && *override.SkipSubtitles {
			reason := "任务已设置为跳过字幕与 ASR"
			t.App.Logger.Infof("⏭️  %s", reason)
			markSubtitleUploadSkippedForVideo(t.StateManager.CurrentDir, t.StateManager.VideoID, t.App.DB, reason)
			context["step_skipped"] = true
			context["skip_reason"] = reason
			return true
		}
	}

	skipOnNoSubtitle := t.App != nil && t.App.Config != nil && t.App.Config.GetWhisperConfig().SkipOnNoSubtitle

	// 1. 从数据库读取视频信息
	savedVideo, err := t.SavedVideoService.GetVideoByID(t.StateManager.Id)
	if err != nil {
		t.App.Logger.Errorf("❌ 查询视频信息失败: %v", err)
		context["error"] = err.Error()
		return false
	}

	if savedVideo == nil {
		errMsg := "视频信息不存在"
		t.App.Logger.Error("❌ " + errMsg)
		context["error"] = errMsg
		return false
	}

	// 2. 检查字幕数据是否存在
	if isEmptySubtitleJSON(savedVideo.Subtitles) {
		if skipOnNoSubtitle {
			reason := "数据库中没有可用字幕，已按配置跳过字幕步骤"
			t.App.Logger.Warnf("⏭️  %s", reason)
			markSubtitleUploadSkippedForVideo(t.StateManager.CurrentDir, t.StateManager.VideoID, t.App.DB, reason)
			context["step_skipped"] = true
			context["skip_reason"] = reason
			return true
		}
		errMsg := "数据库中没有可用字幕；请使用 B站必剪转录 步骤生成字幕"
		t.App.Logger.Warn("⚠️  " + errMsg)
		context["error"] = errMsg
		context["subtitle_skipped"] = "no_subtitle_source"
		return false
	}

	// 3. 解析字幕 JSON 数据
	var subtitles []model.SavedVideoSubtitle
	if err := json.Unmarshal([]byte(savedVideo.Subtitles), &subtitles); err != nil {
		t.App.Logger.Errorf("❌ 解析字幕数据失败: %v", err)
		context["error"] = fmt.Sprintf("解析字幕数据失败: %v", err)
		return false
	}

	if len(subtitles) == 0 {
		if skipOnNoSubtitle {
			reason := "字幕数据为空，已按配置跳过字幕步骤"
			t.App.Logger.Warnf("⏭️  %s", reason)
			markSubtitleUploadSkippedForVideo(t.StateManager.CurrentDir, t.StateManager.VideoID, t.App.DB, reason)
			context["step_skipped"] = true
			context["skip_reason"] = reason
			return true
		}
		errMsg := "字幕数据为空；请使用 B站必剪转录 步骤生成字幕"
		t.App.Logger.Warn("⚠️  " + errMsg)
		context["error"] = errMsg
		context["subtitle_skipped"] = "empty_subtitle_source"
		return false
	}

	t.App.Logger.Infof("📝 找到 %d 条字幕", len(subtitles))

	// 4. 生成 SRT 内容
	srtContent := t.generateSRT(subtitles)

	// 5. 确保输出目录存在
	if err := os.MkdirAll(t.StateManager.CurrentDir, 0755); err != nil {
		t.App.Logger.Errorf("❌ 创建字幕目录失败: %v", err)
		context["error"] = err.Error()
		return false
	}

	// 6. 生成字幕文件路径
	srtFileName := fmt.Sprintf("%s.srt", t.StateManager.VideoID)
	srtFilePath := filepath.Join(t.StateManager.CurrentDir, srtFileName)

	// 7. 写入 SRT 文件
	if err := os.WriteFile(srtFilePath, []byte(srtContent), 0644); err != nil {
		t.App.Logger.Errorf("❌ 写入字幕文件失败: %v", err)
		context["error"] = fmt.Sprintf("写入字幕文件失败: %v", err)
		return false
	}

	// 8. 验证文件是否创建成功
	if _, err := os.Stat(srtFilePath); os.IsNotExist(err) {
		errMsg := "字幕文件创建失败"
		t.App.Logger.Error("❌ " + errMsg)
		context["error"] = errMsg
		return false
	}

	enSrtFileName := fmt.Sprintf("%s.srt", "en")
	enSrtFilePath := filepath.Join(t.StateManager.CurrentDir, enSrtFileName)

	if err := utils.CopyFile(srtFilePath, enSrtFilePath); err != nil {
		t.App.Logger.Errorf("❌ 复制英文字幕文件失败: %v", err)
		context["error"] = fmt.Sprintf("复制英文字幕文件失败: %v", err)
		return false
	}

	// 9. 保存字幕文件路径到 context，供后续任务使用
	context["subtitle_file"] = srtFilePath
	context["subtitle_count"] = len(subtitles)

	// 10. 显示字幕预览（前3条）
	previewCount := 3
	if len(subtitles) < previewCount {
		previewCount = len(subtitles)
	}
	t.App.Logger.Info("📋 字幕预览（前3条）：")
	for i := 0; i < previewCount; i++ {
		sub := subtitles[i]
		t.App.Logger.Infof("  [%d] %.2fs-%.2fs: %s",
			i+1,
			sub.Offset,
			sub.Offset+sub.Duration,
			truncateString(sub.Text, 50))
	}

	t.App.Logger.Infof("✓ 字幕文件生成成功: %s", srtFilePath)
	t.App.Logger.Infof("✓ 共生成 %d 条字幕", len(subtitles))
	t.App.Logger.Info("========================================")

	return true
}

func isEmptySubtitleJSON(subtitleJSON string) bool {
	trimmed := strings.TrimSpace(subtitleJSON)
	return trimmed == "" || trimmed == "null" || trimmed == "[]"
}

func (t *GenerateSubtitles) findSourceVideo() (string, error) {
	candidates := []string{
		t.StateManager.InputVideoPath,
		filepath.Join(t.StateManager.CurrentDir, t.StateManager.VideoID+".mp4"),
	}
	for _, path := range candidates {
		if fileInfo, err := os.Stat(path); err == nil && !fileInfo.IsDir() && fileInfo.Size() > 0 {
			return path, nil
		}
	}

	for _, pattern := range []string{"*.mp4", "*.webm", "*.mkv", "*.flv"} {
		matches, err := filepath.Glob(filepath.Join(t.StateManager.CurrentDir, pattern))
		if err != nil {
			return "", err
		}
		sort.Strings(matches)
		for _, path := range matches {
			if fileInfo, err := os.Stat(path); err == nil && !fileInfo.IsDir() && fileInfo.Size() > 0 {
				return path, nil
			}
		}
	}

	return "", fmt.Errorf("未找到可用于 ASR 的视频文件: %s", t.StateManager.CurrentDir)
}

func (t *GenerateSubtitles) splitVideoForASR(videoPath string, segmentSeconds int) ([]string, error) {
	asrRoot := filepath.Join(t.StateManager.CurrentDir, "asr_segments")
	if err := os.MkdirAll(asrRoot, 0755); err != nil {
		return nil, err
	}
	segmentsDir, err := os.MkdirTemp(asrRoot, "seg-*")
	if err != nil {
		return nil, err
	}

	outputPattern := filepath.Join(segmentsDir, "segment_%04d.mp3")
	command := []string{
		"ffmpeg",
		"-y",
		"-i", videoPath,
		"-vn",
		"-ac", "1",
		"-ar", "16000",
		"-b:a", "64k",
		"-f", "segment",
		"-segment_time", strconv.Itoa(segmentSeconds),
		"-reset_timestamps", "1",
		outputPattern,
	}
	output, err := runASRCommandWithTimeout(command, defaultASRSplitCommandTimeout, nil)
	if err != nil {
		return nil, fmt.Errorf("ffmpeg 切分失败: %v, output=%s", err, strings.TrimSpace(string(output)))
	}

	segments, err := filepath.Glob(filepath.Join(segmentsDir, "segment_*.mp3"))
	if err != nil {
		return nil, err
	}
	sort.Strings(segments)
	if len(segments) == 0 {
		return nil, fmt.Errorf("ffmpeg 未生成 ASR 音频片段")
	}
	return segments, nil
}

func (t *GenerateSubtitles) writeSubtitleFiles(srtContent string) (string, error) {
	if err := os.MkdirAll(t.StateManager.CurrentDir, 0755); err != nil {
		return "", err
	}

	srtFilePath := filepath.Join(t.StateManager.CurrentDir, fmt.Sprintf("%s.srt", t.StateManager.VideoID))
	if err := os.WriteFile(srtFilePath, []byte(srtContent), 0644); err != nil {
		return "", err
	}

	enSrtFilePath := filepath.Join(t.StateManager.CurrentDir, "en.srt")
	if err := utils.CopyFile(srtFilePath, enSrtFilePath); err != nil {
		return "", err
	}

	return srtFilePath, nil
}

func probeAudioDuration(audioPath string) float64 {
	output, err := runASRCommandWithTimeout([]string{
		"ffprobe",
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		audioPath,
	}, defaultASRProbeCommandTimeout, nil)
	if err != nil {
		return 0
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(string(output)), 64)
	if err != nil {
		return 0
	}
	return duration
}

func runASRCommandWithTimeout(command []string, timeout time.Duration, env []string) ([]byte, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("empty command")
	}
	if timeout <= 0 {
		timeout = defaultASRSplitCommandTimeout
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}

	output, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return output, fmt.Errorf("command timed out after %s", timeout)
	}
	return output, err
}

// truncateString 按 rune 安全截断字符串，避免切坏 UTF-8 中文字符
func truncateString(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
