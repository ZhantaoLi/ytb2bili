package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	"gorm.io/gorm"
)

const (
	APIBaseURL      = "https://member.bilibili.com/x/bcut/rubick-interface"
	APIReqUpload    = APIBaseURL + "/resource/create"
	APICommitUpload = APIBaseURL + "/resource/create/complete"
	APICreateTask   = APIBaseURL + "/task"
	APIQueryResult  = APIBaseURL + "/task/result"

	bcutSegmentSeconds = 600
	bcutModelID        = "8"
)

var (
	bcutHTTPClient              = &http.Client{Timeout: 30 * time.Second}
	bcutQueryResultEndpoint     = APIQueryResult
	bcutBaseBackoff             = 2 * time.Second
	bcutMaxBackoff              = 30 * time.Second
	bcutSegmentDelay            = 3 * time.Second
	bcutMaxTransientQueryErrors = 5
)

type bcutRequestError struct {
	StatusCode  int
	ContentType string
	Snippet     string
	Retryable   bool
	Err         error
}

func (e *bcutRequestError) Error() string {
	if e.Err != nil && e.StatusCode == 0 {
		return fmt.Sprintf("请求失败: %v", e.Err)
	}
	switch {
	case e.StatusCode == http.StatusPreconditionFailed:
		return fmt.Sprintf("B站必剪接口触发风控 (HTTP 412, content-type=%s)，请稍后重试或切换字幕来源", e.ContentType)
	case e.StatusCode == http.StatusTooManyRequests:
		return "B站必剪接口触发限流 (HTTP 429)，请稍后重试"
	case e.StatusCode >= http.StatusInternalServerError:
		return fmt.Sprintf("B站必剪服务暂时异常 (HTTP %d): %s", e.StatusCode, e.Snippet)
	case e.StatusCode >= http.StatusOK && e.StatusCode < http.StatusMultipleChoices:
		return fmt.Sprintf("B站必剪返回非 JSON 页面 (HTTP %d, content-type=%s): %s", e.StatusCode, e.ContentType, e.Snippet)
	default:
		return fmt.Sprintf("B站必剪 HTTP %d (%s): %s", e.StatusCode, e.ContentType, e.Snippet)
	}
}

func (e *bcutRequestError) Unwrap() error {
	return e.Err
}

func isBcutRetryableError(err error) bool {
	var reqErr *bcutRequestError
	if errors.As(err, &reqErr) {
		return reqErr.Retryable
	}
	return false
}

func isBcut412Error(err error) bool {
	var reqErr *bcutRequestError
	if errors.As(err, &reqErr) {
		return reqErr.StatusCode == http.StatusPreconditionFailed
	}
	return false
}

func bcutBackoffDuration(attempt int) time.Duration {
	if bcutBaseBackoff <= 0 {
		return 0
	}
	if attempt < 0 {
		attempt = 0
	}
	d := bcutBaseBackoff << attempt
	if bcutMaxBackoff > 0 && d > bcutMaxBackoff {
		return bcutMaxBackoff
	}
	return d
}

// BcutHandler B站必剪语音转录处理器
type BcutHandler struct {
	base.BaseTask
	App      *core.AppServer
	DB       *gorm.DB
	Language string // 语言代码，如 "zh", "en"

	// 上传相关状态
	uploadID    string
	uploadURLs  []string
	perSize     int
	clips       int
	inBossKey   string
	resourceID  string
	downloadURL string
	etags       []string
	taskID      string
}

// NewBcutHandler 创建B站必剪转录处理器
func NewBcutHandler(name string, app *core.AppServer, stateManager *manager.StateManager, client *cos.CosClient, language string) *BcutHandler {
	if language == "" {
		language = "zh" // 默认中文
	}

	return &BcutHandler{
		BaseTask: base.BaseTask{
			Name:         name,
			StateManager: stateManager,
			Client:       client,
		},
		App:      app,
		Language: language,
		etags:    []string{},
	}
}

// Execute 执行B站必剪转录任务
func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (h *BcutHandler) logPrefix() string {
	if h != nil && h.StateManager != nil && strings.TrimSpace(h.StateManager.VideoID) != "" {
		return "[video=" + h.StateManager.VideoID + "] "
	}
	return ""
}

func (h *BcutHandler) logInfof(format string, args ...interface{}) {
	if h != nil && h.App != nil && h.App.Logger != nil {
		h.App.Logger.Infof(h.logPrefix()+format, args...)
	}
}

func (h *BcutHandler) logWarnf(format string, args ...interface{}) {
	if h != nil && h.App != nil && h.App.Logger != nil {
		h.App.Logger.Warnf(h.logPrefix()+format, args...)
	}
}

func (h *BcutHandler) logErrorf(format string, args ...interface{}) {
	if h != nil && h.App != nil && h.App.Logger != nil {
		h.App.Logger.Errorf(h.logPrefix()+format, args...)
	}
}

func markSubtitleUploadSkippedForVideo(videoDir, videoID string, db *gorm.DB, reason string) {
	if strings.TrimSpace(videoDir) != "" {
		skipTrue := true
		_ = MergeVideoUploadConfigOverride(videoDir, func(cfg *VideoUploadConfigOverride) {
			cfg.SkipSubtitleUpload = &skipTrue
		})
	}
	if db != nil && strings.TrimSpace(videoID) != "" {
		_ = db.Table("tb_task_steps").
			Where("video_id = ? AND step_name = ? AND status IN ?", videoID, "上传字幕到Bilibili", []string{"pending", "failed"}).
			Updates(map[string]interface{}{
				"status":      "skipped",
				"error_msg":   "",
				"result_data": fmt.Sprintf(`{"step_skipped":true,"skip_reason":%q}`, reason),
			}).Error
	}
}

func (h *BcutHandler) markAutoSkip(taskCtx map[string]interface{}, reason string) bool {
	var db *gorm.DB
	if h != nil && h.App != nil {
		db = h.App.DB
	}
	videoDir := ""
	videoID := ""
	if h != nil && h.StateManager != nil {
		videoDir = h.StateManager.CurrentDir
		videoID = h.StateManager.VideoID
	}
	markSubtitleUploadSkippedForVideo(videoDir, videoID, db, reason)
	taskCtx["step_skipped"] = true
	taskCtx["skip_reason"] = reason
	return true
}

func (h *BcutHandler) Execute(taskCtx map[string]interface{}) bool {
	h.logInfof("开始执行字幕获取 / 语音转录步骤")

	// 0. 单视频显式跳过字幕/ASR（例如无对白/风景/纯音乐视频）
	if h.StateManager != nil {
		if override, err := LoadVideoUploadConfigOverride(h.StateManager.CurrentDir); err == nil && override != nil && override.SkipSubtitles != nil && *override.SkipSubtitles {
			reason := "任务已设置为跳过字幕与 ASR"
			h.logInfof("⏭️  %s", reason)
			return h.markAutoSkip(taskCtx, reason)
		}
	}

	if ok, err := h.downloadYouTubeSubtitle(taskCtx); ok {
		return true
	} else if err != nil {
		h.logWarnf("⚠️ YouTube 字幕下载不可用，准备回退到 ASR 转录: %v", err)
	}

	if h.useExistingSubtitle(taskCtx, "existing") {
		return true
	}

	var whisperCfg struct {
		Provider         string
		SkipOnNoSubtitle bool
	}
	if h.App != nil && h.App.Config != nil {
		wc := h.App.Config.GetWhisperConfig()
		whisperCfg.Provider = strings.ToLower(strings.TrimSpace(wc.Provider))
		whisperCfg.SkipOnNoSubtitle = wc.SkipOnNoSubtitle
	}
	if whisperCfg.Provider == "" {
		whisperCfg.Provider = "bcut"
	}

	if whisperCfg.Provider == "none" {
		reason := "未找到可用原生字幕且已禁用 ASR 回退（provider=none）"
		h.logInfof("⏭️  %s", reason)
		return h.markAutoSkip(taskCtx, reason)
	}

	// 检查音频文件是否存在
	audioPath := h.StateManager.OriginalWAV
	if audioPath == "" || !fileExists(audioPath) {
		// 如果没有WAV文件，尝试使用MP3音频格式
		audioPath = h.StateManager.OriginalMP3
	}

	if _, err := os.Stat(audioPath); os.IsNotExist(err) {
		if whisperCfg.SkipOnNoSubtitle {
			reason := fmt.Sprintf("未找到原生字幕且音频文件不存在 (%s)，已按配置跳过 ASR", filepath.Base(audioPath))
			h.logWarnf("⏭️  %s", reason)
			return h.markAutoSkip(taskCtx, reason)
		}
		h.logErrorf("错误: 音频文件不存在: %s", audioPath)
		taskCtx["error"] = fmt.Sprintf("音频文件不存在: %s", audioPath)
		return false
	}

	// 多语种 Whisper API / 本地 whisper-cli 后端
	if whisperCfg.Provider == "whisper_api" || whisperCfg.Provider == "whisper_cli" {
		wc := h.App.Config.GetWhisperConfig()
		proxyCfg := h.App.Config.GetProxyConfig()
		h.logInfof("🎙️ 使用 %s 进行多语种 ASR 转录: %s (language=%s)", whisperCfg.Provider, audioPath, h.Language)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()

		var srtText string
		var asrErr error
		if whisperCfg.Provider == "whisper_api" {
			srtText, asrErr = transcribeWithWhisperAPI(ctx, wc, proxyCfg, audioPath, h.Language)
		} else {
			srtText, asrErr = transcribeWithWhisperCLI(ctx, wc, audioPath, h.Language, h.StateManager.CurrentDir)
		}
		if asrErr != nil {
			if whisperCfg.SkipOnNoSubtitle {
				reason := fmt.Sprintf("未找到原生字幕且 %s 转录失败，已按配置跳过 ASR: %v", whisperCfg.Provider, asrErr)
				h.logWarnf("⏭️  %s", reason)
				return h.markAutoSkip(taskCtx, reason)
			}
			h.logErrorf("❌ %s 转录失败: %v", whisperCfg.Provider, asrErr)
			taskCtx["error"] = fmt.Sprintf("%s 转录失败: %v", whisperCfg.Provider, asrErr)
			return false
		}
		if err := os.WriteFile(h.StateManager.OriginalSRT, []byte(srtText), 0644); err != nil {
			h.logErrorf("❌ 保存字幕失败: %v", err)
			taskCtx["error"] = fmt.Sprintf("保存字幕失败: %v", err)
			return false
		}
		h.logInfof("✅ %s 转录完成，字幕保存至: %s", whisperCfg.Provider, h.StateManager.OriginalSRT)
		taskCtx["subtitle_path"] = h.StateManager.OriginalSRT
		taskCtx["subtitle_source"] = whisperCfg.Provider
		return true
	}

	// 默认：B站必剪 ASR（仅中文）
	baseLang := normalizeSubtitleLangBase(h.Language)
	if whisperCfg.SkipOnNoSubtitle && baseLang != "" && baseLang != "auto" && baseLang != "zh" &&
		!strings.HasPrefix(h.StateManager.VideoID, "dy_") && !strings.HasPrefix(h.StateManager.VideoID, "BV") {
		reason := fmt.Sprintf("未找到原生字幕且 B站必剪仅支持中文语音识别（期望语种 %s），已按配置跳过 ASR", h.Language)
		h.logWarnf("⏭️  %s", reason)
		return h.markAutoSkip(taskCtx, reason)
	}

	h.logInfof("📝 使用 B站必剪 转录: %s", audioPath)
	h.logInfof("   期望语言: %s（注意：B站必剪 ASR model_id=%s 仅支持中文语音识别，不支持外语 language 参数）", h.Language, bcutModelID)

	result, err := h.transcribeAudio(audioPath)
	if err != nil {
		if whisperCfg.SkipOnNoSubtitle {
			reason := fmt.Sprintf("未找到原生字幕且 B站必剪 ASR 不可用，已按配置跳过: %v", err)
			h.logWarnf("⏭️  %s", reason)
			return h.markAutoSkip(taskCtx, reason)
		}
		h.logErrorf("❌ B站必剪转录失败: %v", err)
		taskCtx["error"] = fmt.Sprintf("B站必剪转录失败: %v", err)
		return false
	}

	if err := h.saveSubtitle(result); err != nil {
		if whisperCfg.SkipOnNoSubtitle {
			reason := fmt.Sprintf("B站必剪字幕校验未通过，已按配置跳过: %v", err)
			h.logWarnf("⏭️  %s", reason)
			return h.markAutoSkip(taskCtx, reason)
		}
		h.logErrorf("❌ 保存字幕失败: %v", err)
		taskCtx["error"] = fmt.Sprintf("保存字幕失败: %v", err)
		return false
	}

	h.logInfof("✅ B站必剪转录完成，字幕文件保存至: %s", h.StateManager.OriginalSRT)
	taskCtx["subtitle_path"] = h.StateManager.OriginalSRT
	taskCtx["subtitle_source"] = "bcut"
	return true
}

func (h *BcutHandler) useExistingSubtitle(context map[string]interface{}, source string) bool {
	if h == nil || h.StateManager == nil || !fileExists(h.StateManager.OriginalSRT) {
		return false
	}
	h.logInfof("✅ 复用已有字幕文件: %s", h.StateManager.OriginalSRT)
	context["subtitle_path"] = h.StateManager.OriginalSRT
	context["subtitle_source"] = source
	return true
}

type youtubeSubtitleCommandOptions struct {
	YtDlpPath   string
	VideoURL    string
	OutputBase  string
	Languages   []string
	Format      string
	ProxyURL    string
	AuthAttempt ytDlpAuthAttempt
}

func buildYouTubeSubtitleCommand(options youtubeSubtitleCommandOptions) []string {
	format := strings.TrimSpace(options.Format)
	if format == "" {
		format = "srt"
	}
	languages := options.Languages
	if len(languages) == 0 {
		languages = preferredYouTubeSubtitleLanguages()
	}

	command := []string{
		options.YtDlpPath,
		"--ignore-no-formats-error",
		"--skip-download",
		"--write-subs",
		"--write-auto-subs",
		"--sub-langs", strings.Join(languages, ","),
		"--sub-format", format,
		"--convert-subs", format,
		"-o", options.OutputBase + ".%(ext)s",
	}
	command = append(command, options.AuthAttempt.args...)
	command = appendYtDlpRuntimeArgs(command, exec.LookPath)
	if strings.TrimSpace(options.ProxyURL) != "" {
		command = append(command, "--proxy", options.ProxyURL)
	}
	return append(command, "--", options.VideoURL)
}

func preferredYouTubeSubtitleLanguages() []string {
	return preferredYouTubeSubtitleLanguagesFor("en")
}

func preferredYouTubeSubtitleLanguagesFor(lang string) []string {
	base := normalizeSubtitleLangBase(lang)
	switch base {
	case "", "auto", "en":
		return []string{"en-orig", "en", "en-US", "en-GB"}
	case "zh":
		return []string{"zh-Hans", "zh-CN", "zh-Hant", "zh", "en-orig", "en"}
	default:
		return []string{base + "-orig", base, "en-orig", "en"}
	}
}

func normalizeSubtitleLangBase(lang string) string {
	trimmed := strings.ToLower(strings.TrimSpace(lang))
	if trimmed == "" {
		return ""
	}
	if idx := strings.IndexAny(trimmed, "-_"); idx > 0 {
		return trimmed[:idx]
	}
	return trimmed
}

// selectYouTubeSubtitleLanguages 根据配置的期望语种、视频原声语种以及实际可用的人工/自动字幕表，
// 按优先级挑选应下载的 YouTube 字幕语种列表。
func selectYouTubeSubtitleLanguages(configuredLang, videoLang string, manualSubs, autoSubs map[string]interface{}) []string {
	addUnique := func(dst []string, seen map[string]struct{}, keys ...string) []string {
		for _, k := range keys {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			dst = append(dst, k)
		}
		return dst
	}

	matchingKeys := func(m map[string]interface{}, lang string) []string {
		if len(m) == 0 {
			return nil
		}
		raw := strings.TrimSpace(lang)
		base := normalizeSubtitleLangBase(raw)
		if base == "" || base == "auto" {
			return nil
		}
		var out []string
		seen := map[string]struct{}{}
		for _, exact := range []string{base + "-orig", raw, base} {
			if _, ok := m[exact]; ok {
				out = addUnique(out, seen, exact)
			}
		}
		var prefixMatches []string
		for k := range m {
			if normalizeSubtitleLangBase(k) == base {
				prefixMatches = append(prefixMatches, k)
			}
		}
		sort.Strings(prefixMatches)
		return addUnique(out, seen, prefixMatches...)
	}

	var result []string
	seen := map[string]struct{}{}

	cfgBase := normalizeSubtitleLangBase(configuredLang)
	// 1. 显式配置了具体语种（非空/非 auto）且视频实际存在对应轨道时，优先命中
	if cfgBase != "" && cfgBase != "auto" {
		result = addUnique(result, seen, matchingKeys(manualSubs, configuredLang)...)
		result = addUnique(result, seen, matchingKeys(autoSubs, configuredLang)...)
		if len(result) > 0 {
			return result
		}
	}

	// 2. auto 或默认语种未命中时，自动按优先级探测：
	//    人工中文字幕 -> 人工原声字幕 -> 其他人工字幕 -> 自动 *-orig 原声字幕 -> 自动 videoLang -> 常见备选
	zhPriority := []string{"zh-Hans", "zh-CN", "zh-Hant", "zh-TW", "zh"}
	for _, z := range zhPriority {
		if _, ok := manualSubs[z]; ok {
			result = addUnique(result, seen, z)
		}
	}
	result = addUnique(result, seen, matchingKeys(manualSubs, "zh")...)

	videoBase := normalizeSubtitleLangBase(videoLang)
	if videoBase != "" && videoBase != "auto" {
		result = addUnique(result, seen, matchingKeys(manualSubs, videoLang)...)
	}

	if len(manualSubs) > 0 {
		var otherManual []string
		for k := range manualSubs {
			if strings.EqualFold(k, "live_chat") {
				continue
			}
			otherManual = append(otherManual, k)
		}
		sort.Strings(otherManual)
		result = addUnique(result, seen, otherManual...)
	}

	if videoBase != "" && videoBase != "auto" {
		origKey := videoBase + "-orig"
		if _, ok := autoSubs[origKey]; ok {
			result = addUnique(result, seen, origKey)
		}
	}
	if len(autoSubs) > 0 {
		var autoOrig []string
		for k := range autoSubs {
			if strings.HasSuffix(strings.ToLower(k), "-orig") {
				autoOrig = append(autoOrig, k)
			}
		}
		sort.Strings(autoOrig)
		result = addUnique(result, seen, autoOrig...)
	}

	if videoBase != "" && videoBase != "auto" {
		result = addUnique(result, seen, matchingKeys(autoSubs, videoLang)...)
	}

	commonFallbacks := []string{"en-orig", "en", "en-US", "en-GB", "ja-orig", "ja", "ko-orig", "ko", "zh-Hans", "zh-CN"}
	for _, cand := range commonFallbacks {
		if _, ok := manualSubs[cand]; ok {
			result = addUnique(result, seen, cand)
		} else if _, ok := autoSubs[cand]; ok {
			result = addUnique(result, seen, cand)
		}
	}

	return result
}

func extractSubtitleLanguageFromFilename(outputBase, subtitlePath string) string {
	baseName := filepath.Base(outputBase)
	fileName := filepath.Base(subtitlePath)
	prefix := baseName + "."
	if !strings.HasPrefix(fileName, prefix) {
		return ""
	}
	rest := strings.TrimPrefix(fileName, prefix)
	ext := filepath.Ext(rest)
	if ext != "" {
		rest = strings.TrimSuffix(rest, ext)
	}
	return strings.TrimSpace(rest)
}

func (h *BcutHandler) probeYouTubeSubtitleTracks(ytdlpPath, videoURL, proxyURL string, authAttempt ytDlpAuthAttempt) (string, map[string]interface{}, map[string]interface{}, error) {
	args := []string{"--dump-json", "--no-download", "--ignore-no-formats-error"}
	args = append(args, authAttempt.args...)
	args = appendYtDlpRuntimeArgs(args, exec.LookPath)
	if strings.TrimSpace(proxyURL) != "" {
		args = append(args, "--proxy", proxyURL)
	}
	args = append(args, "--", videoURL)

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ytdlpPath, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", nil, nil, fmt.Errorf("探测 YouTube 字幕列表失败: %w", err)
	}

	raw := strings.TrimSpace(string(output))
	if jsonStart := strings.Index(raw, "{"); jsonStart > 0 {
		raw = raw[jsonStart:]
	}

	var info struct {
		Language          string                 `json:"language"`
		Subtitles         map[string]interface{} `json:"subtitles"`
		AutomaticCaptions map[string]interface{} `json:"automatic_captions"`
	}
	if err := json.Unmarshal([]byte(raw), &info); err != nil {
		return "", nil, nil, fmt.Errorf("解析 YouTube 字幕列表失败: %w", err)
	}
	return info.Language, info.Subtitles, info.AutomaticCaptions, nil
}

func detectBcutLanguageMismatch(expectedLang, videoID string, resultData map[string]interface{}) (bool, string) {
	base := normalizeSubtitleLangBase(expectedLang)
	if base == "" || base == "auto" || base == "zh" {
		return false, ""
	}
	if strings.HasPrefix(videoID, "dy_") || strings.HasPrefix(videoID, "BV") {
		return false, ""
	}

	detectedLang := ""
	if rawLang, ok := resultData["language"].(string); ok {
		detectedLang = normalizeSubtitleLangBase(rawLang)
	}

	utterances, _ := resultData["utterances"].([]interface{})
	var hanCount, kanaCount, hangulCount, cyrillicCount, latinCount int
	for _, u := range utterances {
		m, ok := u.(map[string]interface{})
		if !ok {
			continue
		}
		text, _ := m["transcript"].(string)
		for _, r := range text {
			switch {
			case unicode.Is(unicode.Han, r):
				hanCount++
			case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
				kanaCount++
			case unicode.Is(unicode.Hangul, r):
				hangulCount++
			case unicode.Is(unicode.Cyrillic, r):
				cyrillicCount++
			case unicode.Is(unicode.Latin, r):
				latinCount++
			}
		}
	}

	totalScript := hanCount + kanaCount + hangulCount + cyrillicCount + latinCount
	if totalScript < 6 {
		return false, ""
	}
	hanRatio := float64(hanCount) / float64(totalScript)

	if base == "ja" {
		if detectedLang == "zh" || (kanaCount == 0 && hanRatio >= 0.6) {
			return true, fmt.Sprintf("expected=%s detected=%q han=%d kana=%d latin=%d", base, detectedLang, hanCount, kanaCount, latinCount)
		}
		return false, ""
	}
	if base == "ko" {
		if detectedLang == "zh" || (hangulCount == 0 && hanRatio >= 0.5) {
			return true, fmt.Sprintf("expected=%s detected=%q han=%d hangul=%d latin=%d", base, detectedLang, hanCount, hangulCount, latinCount)
		}
		return false, ""
	}

	if detectedLang == "zh" || hanRatio >= 0.5 {
		return true, fmt.Sprintf("expected=%s detected=%q han=%d latin=%d", base, detectedLang, hanCount, latinCount)
	}
	return false, ""
}

func (h *BcutHandler) downloadYouTubeSubtitle(context map[string]interface{}) (bool, error) {
	if h == nil || h.App == nil || h.App.Config == nil || h.StateManager == nil {
		return false, nil
	}
	if strings.HasPrefix(h.StateManager.VideoID, "dy_") || strings.HasPrefix(h.StateManager.VideoID, "BV") {
		return false, nil
	}
	if strings.TrimSpace(h.StateManager.CurrentDir) == "" || strings.TrimSpace(h.StateManager.OriginalSRT) == "" {
		return false, nil
	}

	downloadTask := NewDownloadVideo("下载YouTube字幕", h.App, h.StateManager, h.Client, nil)
	ytdlpPath, err := downloadTask.findYtDlp()
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(h.StateManager.CurrentDir, 0755); err != nil {
		return false, err
	}

	videoURL := downloadTask.getVideoURL()
	configuredBase := normalizeSubtitleLangBase(h.Language)
	isAutoLang := configuredBase == "" || configuredBase == "auto"
	outputBase := filepath.Join(h.StateManager.CurrentDir, "youtube_captions")
	proxyCfg := h.App.Config.GetProxyConfig()
	proxyURL := proxyCfg.ProxyHost
	useProxy := proxyCfg.UseProxy && strings.TrimSpace(proxyURL) != ""

	authAttempts, cleanupCookies := downloadTask.buildYtDlpAuthAttempts()
	defer cleanupCookies()

	tryDownload := func(langs []string, pURL string, authAttempt ytDlpAuthAttempt) (string, []string, error) {
		command := buildYouTubeSubtitleCommand(youtubeSubtitleCommandOptions{
			YtDlpPath:   ytdlpPath,
			VideoURL:    videoURL,
			OutputBase:  outputBase,
			Languages:   langs,
			Format:      "srt",
			ProxyURL:    pURL,
			AuthAttempt: authAttempt,
		})
		stderrLines, runErr := runCommandWithTimeout(
			command,
			h.StateManager.CurrentDir,
			10*time.Minute,
			nil,
			func(reader io.Reader) {
				downloadTask.logOutput(reader, "INFO")
			},
			func(reader io.Reader) []string {
				return downloadTask.logAndCollectOutput(reader, "ERROR")
			},
		)
		if runErr != nil {
			return "", stderrLines, runErr
		}
		return findPreferredYouTubeSubtitleFile(outputBase, langs, "srt"), stderrLines, nil
	}

	var lastErr error
	for _, proxyURL := range subtitleProxyAttempts(useProxy, proxyURL) {
		for _, authAttempt := range authAttempts {
			h.App.Logger.Infof("🔐 YouTube 字幕认证方式: %s", authAttempt.label)
			if proxyURL != "" {
				h.App.Logger.Infof("📡 YouTube 字幕使用代理: %s", proxyURL)
			}

			var subtitlePath string
			var chosenLangs []string

			if !isAutoLang {
				chosenLangs = preferredYouTubeSubtitleLanguagesFor(h.Language)
				path, stderrLines, runErr := tryDownload(chosenLangs, proxyURL, authAttempt)
				if runErr != nil {
					lastErr = fmt.Errorf("%w: %s", runErr, strings.TrimSpace(strings.Join(stderrLines, "\n")))
					if isYouTubeAuthChallenge(stderrLines) {
						continue
					}
				} else {
					subtitlePath = path
				}
			}

			// auto 模式，或显式默认语种未命中时，自动探测视频实际可用字幕语种（如 ko-orig / ja-orig / zh-Hans）
			if subtitlePath == "" {
				var videoLang string
				var manualSubs, autoSubs map[string]interface{}
				var probeErr error

				// 优先复用下载前缓存的 probe.json，避免重复调用 yt-dlp --dump-json
				if cachedProbe, loadErr := LoadVideoProbe(h.StateManager.CurrentDir); loadErr == nil && cachedProbe != nil {
					videoLang, manualSubs, autoSubs = ProbeInfoToSubtitleMaps(cachedProbe)
					h.logInfof("📋 复用 probe.json 字幕轨道信息 (video_lang=%q, manual=%d, auto=%d)", videoLang, len(manualSubs), len(autoSubs))
				} else {
					videoLang, manualSubs, autoSubs, probeErr = h.probeYouTubeSubtitleTracks(ytdlpPath, videoURL, proxyURL, authAttempt)
				}
				if probeErr != nil {
					if lastErr == nil {
						lastErr = probeErr
					}
					continue
				}
				detectedLangs := selectYouTubeSubtitleLanguages("", videoLang, manualSubs, autoSubs)
				if len(detectedLangs) == 0 {
					lastErr = fmt.Errorf("视频无可用 YouTube 字幕轨道 (video_lang=%q)", videoLang)
					continue
				}
				if len(detectedLangs) > 4 {
					detectedLangs = detectedLangs[:4]
				}
				h.App.Logger.Infof("🔎 自动探测到 YouTube 可用字幕语种 (video_lang=%q): %s", videoLang, strings.Join(detectedLangs, ", "))
				path, stderrLines, runErr := tryDownload(detectedLangs, proxyURL, authAttempt)
				if runErr != nil {
					lastErr = fmt.Errorf("%w: %s", runErr, strings.TrimSpace(strings.Join(stderrLines, "\n")))
					continue
				}
				subtitlePath = path
				chosenLangs = detectedLangs
			}

			if subtitlePath == "" {
				lastErr = fmt.Errorf("yt-dlp 未生成 YouTube 字幕文件 (langs=%v)", chosenLangs)
				continue
			}

			if err := copyLocalFile(subtitlePath, h.StateManager.OriginalSRT); err != nil {
				return false, err
			}

			actualLang := extractSubtitleLanguageFromFilename(outputBase, subtitlePath)
			if actualLang != "" {
				context["subtitle_language"] = actualLang
				context["language"] = actualLang
				if baseLang := normalizeSubtitleLangBase(actualLang); baseLang != "" {
					langSRT := filepath.Join(h.StateManager.CurrentDir, baseLang+".srt")
					if filepath.Clean(langSRT) != filepath.Clean(h.StateManager.OriginalSRT) {
						_ = copyLocalFile(subtitlePath, langSRT)
					}
				}
			}

			h.App.Logger.Infof("✅ 已优先使用 YouTube 字幕: %s (language=%s)", subtitlePath, actualLang)
			context["subtitle_path"] = h.StateManager.OriginalSRT
			context["subtitle_source"] = "youtube"
			context["youtube_subtitle_path"] = subtitlePath
			return true, nil
		}
	}

	return false, lastErr
}

func subtitleProxyAttempts(useProxy bool, proxyURL string) []string {
	if useProxy && strings.TrimSpace(proxyURL) != "" {
		return []string{proxyURL, ""}
	}
	return []string{""}
}

func findPreferredYouTubeSubtitleFile(outputBase string, languages []string, format string) string {
	for _, language := range languages {
		candidate := fmt.Sprintf("%s.%s.%s", outputBase, language, format)
		if fileExists(candidate) {
			return candidate
		}
	}

	matches, err := filepath.Glob(fmt.Sprintf("%s*.%s", outputBase, format))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	for _, match := range matches {
		if fileExists(match) {
			return match
		}
	}
	return ""
}

func copyLocalFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0644)
}

func (h *BcutHandler) transcribeAudio(audioPath string) (map[string]interface{}, error) {
	duration := probeAudioDuration(audioPath)
	needSegment := duration > bcutSegmentSeconds
	// 无论时长是否超过 600s，只要体积超过 20MB（例如大体积 WAV）都转码切分，避免全量 ReadFile 占内存或格式不符
	if !needSegment {
		if fi, err := os.Stat(audioPath); err == nil && fi.Size() > 20*1024*1024 {
			needSegment = true
		}
	}
	if !needSegment {
		return h.transcribeAudioFile(audioPath)
	}

	segmentsDir, segmentPaths, err := h.splitAudioForBcut(audioPath, bcutSegmentSeconds)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(segmentsDir)

	combined := map[string]interface{}{}
	var combinedUtterances []interface{}
	var language string
	var offsetMS int64
	for i, segmentPath := range segmentPaths {
		if i > 0 && bcutSegmentDelay > 0 {
			time.Sleep(bcutSegmentDelay)
		}
		h.logInfof("🎙️ B站必剪转录片段 %d/%d: %s (offset=%dms)", i+1, len(segmentPaths), filepath.Base(segmentPath), offsetMS)
		result, err := h.transcribeAudioFile(segmentPath)
		if err != nil {
			return nil, fmt.Errorf("片段 %d 转录失败: %w", i+1, err)
		}
		resultJSON, ok := result["result"].(string)
		if !ok {
			return nil, fmt.Errorf("片段 %d 缺少 result 字段", i+1)
		}
		var resultData map[string]interface{}
		if err := json.Unmarshal([]byte(resultJSON), &resultData); err != nil {
			return nil, fmt.Errorf("解析片段 %d 结果失败: %w", i+1, err)
		}
		if lang, ok := resultData["language"].(string); ok && language == "" {
			language = lang
		}
		utterances, ok := resultData["utterances"].([]interface{})
		if !ok {
			return nil, fmt.Errorf("片段 %d 缺少 utterances 数据", i+1)
		}
		for _, item := range utterances {
			utterance, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			if start, ok := utterance["start_time"].(float64); ok {
				utterance["start_time"] = start + float64(offsetMS)
			}
			if end, ok := utterance["end_time"].(float64); ok {
				utterance["end_time"] = end + float64(offsetMS)
			}
			combinedUtterances = append(combinedUtterances, utterance)
		}
		// 优先使用实际探测的片段时长推进偏移，消除长视频时间戳漂移
		segDurSec := probeAudioDuration(segmentPath)
		if segDurSec > 0 {
			offsetMS += int64(math.Round(segDurSec * 1000))
		} else {
			offsetMS += int64(bcutSegmentSeconds) * 1000
		}
	}

	resultData := map[string]interface{}{"utterances": combinedUtterances}
	if language != "" {
		resultData["language"] = language
	}
	resultBytes, err := json.Marshal(resultData)
	if err != nil {
		return nil, err
	}
	combined["result"] = string(resultBytes)
	return combined, nil
}

func (h *BcutHandler) transcribeAudioFile(audioPath string) (map[string]interface{}, error) {
	h.resetUploadState()

	fileData, err := os.ReadFile(audioPath)
	if err != nil {
		return nil, fmt.Errorf("读取音频文件失败: %w", err)
	}

	if err := h.requestUpload(len(fileData)); err != nil {
		return nil, fmt.Errorf("申请上传失败: %w", err)
	}
	if err := h.uploadParts(fileData); err != nil {
		return nil, fmt.Errorf("上传音频失败: %w", err)
	}
	if err := h.commitUpload(); err != nil {
		return nil, fmt.Errorf("提交上传失败: %w", err)
	}
	if err := h.createTask(); err != nil {
		return nil, fmt.Errorf("创建任务失败: %w", err)
	}
	result, err := h.queryResultWithRetry(60, 3*time.Second)
	if err != nil {
		return nil, fmt.Errorf("查询结果失败: %w", err)
	}
	return result, nil
}

func (h *BcutHandler) resetUploadState() {
	h.uploadID = ""
	h.uploadURLs = nil
	h.perSize = 0
	h.clips = 0
	h.inBossKey = ""
	h.resourceID = ""
	h.downloadURL = ""
	h.etags = []string{}
	h.taskID = ""
}

func (h *BcutHandler) splitAudioForBcut(audioPath string, segmentSeconds int) (string, []string, error) {
	segmentsRoot := filepath.Join(h.StateManager.CurrentDir, "bcut_segments")
	if err := os.MkdirAll(segmentsRoot, 0755); err != nil {
		return "", nil, err
	}
	segmentsDir, err := os.MkdirTemp(segmentsRoot, "run-*")
	if err != nil {
		return "", nil, err
	}

	outputPattern := filepath.Join(segmentsDir, "segment_%04d.mp3")
	command := []string{
		"ffmpeg",
		"-y",
		"-i", audioPath,
		"-vn",
		"-ac", "1",
		"-ar", "16000",
		"-b:a", "64k",
		"-f", "segment",
		"-segment_time", fmt.Sprintf("%d", segmentSeconds),
		"-reset_timestamps", "1",
		outputPattern,
	}
	output, err := runASRCommandWithTimeout(command, defaultASRSplitCommandTimeout, nil)
	if err != nil {
		_ = os.RemoveAll(segmentsDir)
		return "", nil, fmt.Errorf("ffmpeg 切分必剪音频失败: %v, output=%s", err, strings.TrimSpace(string(output)))
	}

	segments, err := filepath.Glob(filepath.Join(segmentsDir, "segment_*.mp3"))
	if err != nil {
		_ = os.RemoveAll(segmentsDir)
		return "", nil, err
	}
	if len(segments) == 0 {
		_ = os.RemoveAll(segmentsDir)
		return "", nil, fmt.Errorf("ffmpeg 未生成必剪音频片段")
	}
	sort.Strings(segments)
	return segmentsDir, segments, nil
}

// requestUpload 申请上传
func (h *BcutHandler) requestUpload(fileSize int) error {
	payload := map[string]interface{}{
		"type":             2,
		"name":             "audio.mp3",
		"size":             fileSize,
		"ResourceFileType": "mp3",
		"model_id":         bcutModelID,
	}

	respData, err := h.makeRequestWithRetry("POST", APIReqUpload, payload, 3)
	if err != nil {
		return err
	}

	data, ok := respData["data"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("bcut requestUpload 响应缺少 data 字段")
	}
	uploadID, ok := data["upload_id"].(string)
	if !ok || uploadID == "" {
		return fmt.Errorf("bcut requestUpload 响应缺少 upload_id")
	}
	resourceID, ok := data["resource_id"].(string)
	if !ok || resourceID == "" {
		return fmt.Errorf("bcut requestUpload 响应缺少 resource_id")
	}
	inBossKey, ok := data["in_boss_key"].(string)
	if !ok || inBossKey == "" {
		return fmt.Errorf("bcut requestUpload 响应缺少 in_boss_key")
	}
	perSizeFloat, ok := data["per_size"].(float64)
	if !ok || int(perSizeFloat) <= 0 {
		return fmt.Errorf("bcut requestUpload 响应 per_size 无效")
	}
	uploadURLs, ok := data["upload_urls"].([]interface{})
	if !ok || len(uploadURLs) == 0 {
		return fmt.Errorf("bcut requestUpload 响应缺少 upload_urls")
	}

	h.uploadID = uploadID
	h.resourceID = resourceID
	h.inBossKey = inBossKey
	h.perSize = int(perSizeFloat)
	h.uploadURLs = make([]string, len(uploadURLs))
	for i, rawURL := range uploadURLs {
		u, ok := rawURL.(string)
		if !ok || u == "" {
			return fmt.Errorf("bcut requestUpload 响应 upload_urls[%d] 无效", i)
		}
		h.uploadURLs[i] = u
	}

	h.clips = len(h.uploadURLs)

	h.logInfof("📤 申请上传成功 - ID: %s, 分片数: %d, 分片大小: %dKB",
		h.uploadID, h.clips, h.perSize/1024)

	return nil
}

// uploadParts 上传音频分片
func (h *BcutHandler) uploadParts(fileData []byte) error {
	if h.perSize <= 0 {
		return fmt.Errorf("无效的分片大小: %d", h.perSize)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	for i := 0; i < h.clips; i++ {
		start := i * h.perSize
		if start >= len(fileData) {
			break
		}
		end := start + h.perSize
		if end > len(fileData) {
			end = len(fileData)
		}

		h.logInfof("📤 上传分片 %d/%d: %d-%d bytes", i+1, h.clips, start, end)

		etag, err := func() (string, error) {
			req, err := http.NewRequest("PUT", h.uploadURLs[i], bytes.NewReader(fileData[start:end]))
			if err != nil {
				return "", fmt.Errorf("创建上传请求失败: %v", err)
			}
			req.Header.Set("Content-Type", "application/octet-stream")

			resp, err := client.Do(req)
			if err != nil {
				return "", fmt.Errorf("上传分片 %d 失败: %v", i, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				return "", fmt.Errorf("上传分片 %d 失败，状态码: %d", i, resp.StatusCode)
			}
			return strings.Trim(resp.Header.Get("ETag"), "\""), nil
		}()
		if err != nil {
			return err
		}
		h.etags = append(h.etags, etag)

		h.logInfof("✅ 分片 %d 上传成功，ETag: %s", i+1, etag)
	}

	return nil
}

// commitUpload 提交上传
func (h *BcutHandler) commitUpload() error {
	payload := map[string]interface{}{
		"InBossKey":  h.inBossKey,
		"ResourceId": h.resourceID,
		"Etags":      strings.Join(h.etags, ","),
		"UploadId":   h.uploadID,
		"model_id":   bcutModelID,
	}

	respData, err := h.makeRequestWithRetry("POST", APICommitUpload, payload, 3)
	if err != nil {
		return err
	}
	data, ok := respData["data"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("bcut commitUpload 响应缺少 data 字段")
	}
	downloadURL, ok := data["download_url"].(string)
	if !ok || downloadURL == "" {
		return fmt.Errorf("bcut commitUpload 响应缺少 download_url")
	}
	h.downloadURL = downloadURL

	h.logInfof("✅ 上传提交成功")
	return nil
}

// createTask 创建转录任务
func (h *BcutHandler) createTask() error {
	payload := map[string]interface{}{
		"resource": h.downloadURL,
		"model_id": bcutModelID,
	}

	respData, err := h.makeRequestWithRetry("POST", APICreateTask, payload, 3)
	if err != nil {
		return err
	}

	data, ok := respData["data"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("bcut createTask 响应缺少 data 字段")
	}
	taskID, ok := data["task_id"].(string)
	if !ok || taskID == "" {
		return fmt.Errorf("bcut createTask 响应缺少 task_id")
	}
	h.taskID = taskID

	h.logInfof("✅ 任务创建成功 - TaskID: %s", h.taskID)
	return nil
}

// queryResult 查询转录结果
func (h *BcutHandler) queryResult() (map[string]interface{}, error) {
	url := bcutQueryResultURL(h.taskID)

	respData, err := h.makeRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}

	data, ok := respData["data"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("bcut queryResult 响应缺少 data 字段")
	}
	return data, nil
}

func bcutQueryResultURL(taskID string) string {
	return fmt.Sprintf("%s?model_id=%s&task_id=%s", bcutQueryResultEndpoint, bcutModelID, url.QueryEscape(taskID))
}

// queryResultWithRetry 轮询查询结果（复用同一 taskID，对 412/429/5xx/临时网络错误做指数退避重试）
func (h *BcutHandler) queryResultWithRetry(maxRetries int, interval time.Duration) (map[string]interface{}, error) {
	h.logInfof("🔄 开始查询转录结果，最多轮询 %d 次...", maxRetries)

	consecutiveTransientErrors := 0
	for i := 0; i < maxRetries; i++ {
		result, err := h.queryResult()
		if err != nil {
			if !isBcutRetryableError(err) {
				return nil, err
			}
			consecutiveTransientErrors++
			if consecutiveTransientErrors > bcutMaxTransientQueryErrors {
				if isBcut412Error(err) {
					return nil, fmt.Errorf("B站必剪接口持续触发风控 (HTTP 412)，请稍后重试或切换字幕来源: %w", err)
				}
				return nil, fmt.Errorf("查询转录结果连续失败 %d 次: %w", consecutiveTransientErrors, err)
			}
			backoff := bcutBackoffDuration(consecutiveTransientErrors - 1)
			h.logWarnf("⚠️ 查询必剪结果遇到可重试错误 (%d/%d): %v，%v 后重试同一任务",
				consecutiveTransientErrors, bcutMaxTransientQueryErrors, err, backoff)
			if backoff > 0 {
				time.Sleep(backoff)
			}
			continue
		}
		consecutiveTransientErrors = 0

		stateFloat, ok := result["state"].(float64)
		if !ok {
			return nil, fmt.Errorf("bcut queryResult 响应缺少 state 字段")
		}
		state := int(stateFloat)

		switch state {
		case 4: // 成功
			h.logInfof("✅ 转录成功")
			return result, nil
		case 5: // 失败
			errorCode := "Unknown"
			if ec, ok := result["error_code"]; ok {
				errorCode = fmt.Sprintf("%v", ec)
			}
			return nil, fmt.Errorf("转录任务失败，错误代码: %s", errorCode)
		default:
			h.logInfof("⏳ 转录处理中... state=%d (%d/%d)", state, i+1, maxRetries)
			if interval > 0 {
				time.Sleep(interval)
			}
		}
	}

	return nil, fmt.Errorf("查询超时，已重试 %d 次", maxRetries)
}

// saveSubtitle 保存字幕文件
func (h *BcutHandler) saveSubtitle(result map[string]interface{}) error {
	resultJSON, ok := result["result"].(string)
	if !ok || strings.TrimSpace(resultJSON) == "" {
		return fmt.Errorf("bcut 结果缺少有效的 result 字段")
	}

	var resultData map[string]interface{}
	if err := json.Unmarshal([]byte(resultJSON), &resultData); err != nil {
		return fmt.Errorf("解析结果JSON失败: %v", err)
	}

	utterances, ok := resultData["utterances"].([]interface{})
	if !ok {
		return fmt.Errorf("未找到utterances数据")
	}

	videoID := ""
	if h.StateManager != nil {
		videoID = h.StateManager.VideoID
	}
	if mismatch, detail := detectBcutLanguageMismatch(h.Language, videoID, resultData); mismatch {
		return fmt.Errorf("B站必剪 ASR 仅支持中文语音识别（不支持 language=%s，%s），且未能获取到 YouTube 原生字幕，已拦截疑似中文空耳结果写入 %s；请检查 YouTube Cookies 以拉取原生字幕，或将默认语言调整为 zh", h.Language, detail, filepath.Base(h.StateManager.OriginalSRT))
	}

	if len(utterances) == 0 {
		return fmt.Errorf("bcut 转录返回空字幕（utterances 为空）")
	}

	// 先构建完整 SRT 文本，校验非空后再原子落盘
	var srtBuf strings.Builder
	seq := 0
	for _, u := range utterances {
		utterance, ok := u.(map[string]interface{})
		if !ok {
			continue
		}
		rawText, _ := utterance["transcript"].(string)
		text := strings.TrimSpace(rawText)
		if text == "" {
			continue
		}
		startFloat, okStart := utterance["start_time"].(float64)
		endFloat, okEnd := utterance["end_time"].(float64)
		if !okStart || !okEnd {
			continue
		}
		seq++

		startTime := int64(math.Round(startFloat))
		endTime := int64(math.Round(endFloat))

		fmt.Fprintf(&srtBuf, "%d\n%s --> %s\n%s\n\n",
			seq,
			formatSRTTimeFromMS(startTime),
			formatSRTTimeFromMS(endTime),
			text)
	}
	if seq == 0 {
		return fmt.Errorf("bcut 转录结果不含有效字幕条目")
	}

	dir := filepath.Dir(h.StateManager.OriginalSRT)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("创建字幕目录失败: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, ".bcut-*.srt.tmp")
	if err != nil {
		return fmt.Errorf("创建临时字幕文件失败: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.WriteString(srtBuf.String()); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("写入字幕文件失败: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("关闭临时字幕文件失败: %w", err)
	}
	if err := os.Rename(tmpPath, h.StateManager.OriginalSRT); err != nil {
		return fmt.Errorf("保存字幕文件失败: %w", err)
	}
	cleanupTmp = false

	// 提取语言信息
	if lang, ok := resultData["language"].(string); ok {
		h.logInfof("📝 检测到语言: %s", lang)
	}

	return nil
}

func (h *BcutHandler) makeRequestWithRetry(method, reqURL string, payload interface{}, maxRetries int) (map[string]interface{}, error) {
	var lastErr error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			if backoff := bcutBackoffDuration(attempt - 1); backoff > 0 {
				time.Sleep(backoff)
			}
		}
		respData, err := h.makeRequest(method, reqURL, payload)
		if err == nil {
			return respData, nil
		}
		lastErr = err
		if !isBcutRetryableError(err) {
			return nil, err
		}
	}
	return nil, lastErr
}

// makeRequest 发起HTTP请求（检查 HTTP 状态码与 Content-Type，识别 412 风控页与非 JSON 响应）
func (h *BcutHandler) makeRequest(method, reqURL string, payload interface{}) (map[string]interface{}, error) {
	var body io.Reader

	if payload != nil {
		jsonData, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("序列化请求数据失败: %v", err)
		}
		body = bytes.NewReader(jsonData)
	}

	req, err := http.NewRequest(method, reqURL, body)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %v", err)
	}

	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	req.Header.Set("Origin", "https://member.bilibili.com")
	req.Header.Set("Referer", "https://member.bilibili.com/")

	resp, err := bcutHTTPClient.Do(req)
	if err != nil {
		return nil, &bcutRequestError{Retryable: true, Err: err}
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, &bcutRequestError{Retryable: true, Err: fmt.Errorf("读取响应失败: %w", err)}
	}

	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	snippet := truncateBcutBodySnippet(respBody)

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		retryable := resp.StatusCode == http.StatusPreconditionFailed ||
			resp.StatusCode == http.StatusTooManyRequests ||
			resp.StatusCode >= http.StatusInternalServerError
		return nil, &bcutRequestError{
			StatusCode:  resp.StatusCode,
			ContentType: contentType,
			Snippet:     snippet,
			Retryable:   retryable,
		}
	}

	trimmed := bytes.TrimSpace(respBody)
	if strings.Contains(strings.ToLower(contentType), "text/html") || bytes.HasPrefix(trimmed, []byte("<")) {
		return nil, &bcutRequestError{
			StatusCode:  resp.StatusCode,
			ContentType: contentType,
			Snippet:     snippet,
			Retryable:   true,
		}
	}

	var result map[string]interface{}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("解析响应JSON失败 (HTTP %d, content-type=%s): %v, snippet=%s", resp.StatusCode, contentType, err, snippet)
	}

	code, ok := result["code"].(float64)
	if !ok {
		return nil, fmt.Errorf("API响应缺少数值型 code 字段, response=%s", snippet)
	}
	if int(code) != 0 {
		message := "未知错误"
		if msg, ok := result["message"].(string); ok {
			message = msg
		}
		return nil, fmt.Errorf("API错误 (code: %.0f): %s, response=%s", code, message, snippet)
	}

	return result, nil
}

func truncateBcutBodySnippet(body []byte) string {
	s := strings.TrimSpace(string(body))
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

// formatSRTTimeFromMS 格式化毫秒时间为SRT格式 (HH:MM:SS,mmm)
func formatSRTTimeFromMS(ms int64) string {
	totalSeconds := ms / 1000
	milliseconds := ms % 1000

	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60

	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, minutes, seconds, milliseconds)
}
