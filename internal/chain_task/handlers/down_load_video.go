package handlers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	"github.com/ZhantaoLi/ytb2bili/pkg/tikhub"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
	"gorm.io/gorm"
)

type DownloadVideo struct {
	base.BaseTask
	App               *core.AppServer
	DB                *gorm.DB
	SavedVideoService *services.SavedVideoService
}

type ytDlpAuthAttempt struct {
	label string
	args  []string
}

const defaultYtDlpFormat = "bestvideo[height<=1080][ext=mp4]+bestaudio[ext=m4a]/bestvideo[height<=1080]+bestaudio/best[height<=1080]/best"
const defaultDownloadCommandTimeout = 2 * time.Hour

func NewDownloadVideo(name string, app *core.AppServer, stateManager *manager.StateManager, client *cos.CosClient, savedVideoService *services.SavedVideoService) *DownloadVideo {
	return &DownloadVideo{
		BaseTask: base.BaseTask{
			Name:         name,
			StateManager: stateManager,
			Client:       client,
		},
		App:               app,
		SavedVideoService: savedVideoService,
	}
}

// findYtDlp 查找系统中的 yt-dlp 可执行文件（仅检测，不自动下载）
func (t *DownloadVideo) findYtDlp() (string, error) {
	var installDir string
	if t.App != nil && t.App.Config != nil {
		t.App.Config.RLock()
		installDir = t.App.Config.YtDlpPath
		t.App.Config.RUnlock()
	}

	path, err := utils.ResolveYtDlpBinary(t.App.Logger, installDir)
	if err != nil {
		return "", err
	}
	t.App.Logger.Debugf("找到 yt-dlp: %s", path)
	return path, nil
}

func (t *DownloadVideo) FindYtDlp() (string, error) {
	return t.findYtDlp()
}

func normalizeExecutablePath(path string) string {
	return utils.NormalizeExecutablePath(path)
}

// findLatestCookiesFile 查找最新的 cookies 文件
func (t *DownloadVideo) findLatestCookiesFile() string {
	var dataPath, configPath string
	if t.App != nil && t.App.Config != nil {
		t.App.Config.RLock()
		dataPath = t.App.Config.DataPath
		configPath = t.App.Config.Path
		t.App.Config.RUnlock()
	}

	cookiesPath := utils.FindLatestCookiesFile(dataPath, configPath)
	if cookiesPath != "" {
		t.App.Logger.Infof("🍪 找到 cookies 文件: %s", cookiesPath)
		return cookiesPath
	}

	t.App.Logger.Warn("⚠️ 未找到任何可用的 cookies 文件")
	return ""
}

// getVideoURL 根据 VideoID 构建完整的视频 URL
func (t *DownloadVideo) getVideoURL() string {
	videoID := t.StateManager.VideoID

	// 如果已经是完整 URL，直接返回
	if strings.HasPrefix(videoID, "http://") || strings.HasPrefix(videoID, "https://") {
		return videoID
	}

	// YouTube 短 ID 格式
	if len(videoID) == 11 && !strings.Contains(videoID, "/") {
		return fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
	}

	// Bilibili BV 号
	if strings.HasPrefix(videoID, "BV") {
		return fmt.Sprintf("https://www.bilibili.com/video/%s", videoID)
	}

	// 默认作为 YouTube ID 处理
	return fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
}

func (t *DownloadVideo) Execute(taskCtx map[string]interface{}) bool {
	t.App.Logger.Info("========================================")
	t.App.Logger.Info("DownloadVideo Handler Version: with-cookies-support-v3") // 版本标记
	t.App.Logger.Infof("开始下载视频: %s", t.StateManager.VideoID)
	t.App.Logger.Info("========================================")

	// 0. 抖音链接直链解析与分片下载（免 TikHub Key，跳过 yt-dlp）
	if douyinURL := t.resolveDouyinURL(); douyinURL != "" {
		return t.executeDouyinDownload(douyinURL, taskCtx)
	}

	// 1. 查找 yt-dlp 可执行文件
	ytdlpPath, err := t.findYtDlp()
	if err != nil {
		t.App.Logger.Errorf("❌ %v", err)
		taskCtx["error"] = err.Error()
		return false
	}

	// 2. 确保下载目录存在
	if err := os.MkdirAll(t.StateManager.CurrentDir, 0755); err != nil {
		t.App.Logger.Errorf("❌ 创建下载目录失败: %v", err)
		taskCtx["error"] = err.Error()
		return false
	}

	// 3. 下载前先执行轻量级元信息/字幕预检并缓存 probe.json（避免耗时下载后才发现无字幕或重复调用 yt-dlp）
	var cachedProbe *VideoProbeInfo
	if existingProbe, probeErr := LoadVideoProbe(t.StateManager.CurrentDir); probeErr == nil && existingProbe != nil {
		cachedProbe = existingProbe
	} else {
		if probeInfo, probeErr := t.ProbeURL(ytdlpPath, t.getVideoURL()); probeErr == nil && probeInfo != nil {
			cachedProbe = probeInfo
			if saveErr := SaveVideoProbe(t.StateManager.CurrentDir, probeInfo); saveErr != nil {
				t.App.Logger.Warnf("⚠️ 保存 probe.json 失败: %v", saveErr)
			}
		} else if probeErr != nil {
			t.App.Logger.Warnf("⚠️ 下载前预检元信息失败（将继续下载）: %v", probeErr)
		}
	}
	if cachedProbe != nil {
		t.applyProbeMetadata(cachedProbe, taskCtx)
	}

	// 4. 尝试下载（先用代理，失败后不用代理重试）
	videoURL := t.getVideoURL()
	proxyCfg := t.App.Config.GetProxyConfig()
	useProxy := proxyCfg.UseProxy && proxyCfg.ProxyHost != ""

	// 第一次尝试：使用代理（如果配置了）
	if useProxy {
		t.App.Logger.Info("🔄 尝试使用代理下载...")
		if t.executeDownload(ytdlpPath, videoURL, true, taskCtx) {
			return true
		}
		t.App.Logger.Warn("⚠️ 代理下载失败，尝试不使用代理重试...")
	}

	// 第二次尝试：不使用代理
	t.App.Logger.Info("🔄 尝试不使用代理下载...")
	return t.executeDownload(ytdlpPath, videoURL, false, taskCtx)
}

func isDouyinURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(lower, "douyin.com") || strings.Contains(lower, "iesdouyin.com")
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (t *DownloadVideo) resolveDouyinURL() string {
	videoID := strings.TrimSpace(t.StateManager.VideoID)
	if isDouyinURL(videoID) {
		return videoID
	}
	if t.SavedVideoService != nil && videoID != "" {
		if savedVideo, err := t.SavedVideoService.GetVideoByVideoID(videoID); err == nil && savedVideo != nil {
			if isDouyinURL(savedVideo.URL) {
				return strings.TrimSpace(savedVideo.URL)
			}
		}
	}
	if strings.HasPrefix(videoID, "dy_") {
		id := strings.TrimPrefix(videoID, "dy_")
		if id != "" {
			if isAllDigits(id) {
				return "https://www.douyin.com/video/" + id
			}
			return "https://v.douyin.com/" + id + "/"
		}
	}
	return ""
}

func (t *DownloadVideo) executeDouyinDownload(shareURL string, taskCtx map[string]interface{}) bool {
	t.App.Logger.Infof("🎵 检测到抖音链接，使用直链无水印下载: %s", shareURL)
	if err := os.MkdirAll(t.StateManager.CurrentDir, 0755); err != nil {
		t.App.Logger.Errorf("❌ 创建下载目录失败: %v", err)
		taskCtx["error"] = err.Error()
		return false
	}

	resolver := tikhub.NewDirectResolver(t.App.Logger.Desugar())
	downloader := tikhub.NewDirectDownloader(resolver, t.App.Logger.Desugar())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	result, err := downloader.Download(ctx, tikhub.DownloadRequest{
		ShareURL:  shareURL,
		FileName:  t.StateManager.VideoID,
		OutputDir: t.StateManager.CurrentDir,
	})
	if err != nil {
		t.App.Logger.Errorf("❌ 抖音视频下载失败: %v", err)
		taskCtx["error"] = "抖音视频下载失败: " + err.Error()
		return false
	}

	taskCtx["downloaded_file"] = result.FilePath
	t.App.Logger.Infof("✓ 抖音视频下载成功: %s (%d bytes)", result.FilePath, result.FileSize)
	if strings.TrimSpace(result.Title) != "" {
		taskCtx["original_title"] = result.Title
		if t.SavedVideoService != nil {
			if savedVideo, getErr := t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID); getErr == nil && savedVideo != nil {
				savedVideo.Title = result.Title
				if updErr := t.SavedVideoService.UpdateVideo(savedVideo); updErr != nil {
					t.App.Logger.Warnf("⚠️ 保存抖音视频标题失败: %v", updErr)
				}
			}
		}
	}
	return true
}

// executeDownload 执行实际的下载操作
func (t *DownloadVideo) executeDownload(ytdlpPath, videoURL string, useProxy bool, context map[string]interface{}) bool {
	authAttempts, cleanupCookies := t.buildYtDlpAuthAttempts()
	defer cleanupCookies()
	var lastErr error
	var lastStderr []string

	for i, authAttempt := range authAttempts {
		command := t.buildDownloadCommand(ytdlpPath, videoURL, useProxy, authAttempt)
		t.App.Logger.Infof("🔐 下载认证方式: %s", authAttempt.label)
		t.App.Logger.Infof("执行命令: %s", utils.RedactSensitiveLogText(strings.Join(command, " ")))
		t.App.Logger.Infof("下载目录: %s", t.StateManager.CurrentDir)
		t.App.Logger.Infof("视频URL: %s", videoURL)

		stderrLines, err := t.runDownloadCommand(command)
		if err == nil {
			lastErr = nil
			lastStderr = nil
			break
		}

		if shouldReplaceDownloadFailure(lastStderr, stderrLines) {
			lastErr = err
			lastStderr = stderrLines
		}
		t.App.Logger.Errorf("❌ 视频下载失败: %v", err)

		if i+1 < len(authAttempts) && (isYouTubeAuthChallenge(stderrLines) || isBrowserCookieExtractionError(stderrLines)) {
			t.App.Logger.Warn("⚠️ 当前认证/浏览器 cookies 不可用，自动切换到下一种认证方式重试")
			continue
		}

		context["error"] = formatDownloadError(lastErr, lastStderr)
		return false
	}

	if lastErr != nil {
		context["error"] = formatDownloadError(lastErr, lastStderr)
		return false
	}

	// 10. 验证下载的文件
	downloadedFile := t.findDownloadedFile()
	if downloadedFile == "" {
		errMsg := "下载完成但未找到视频文件"
		t.App.Logger.Error("❌ " + errMsg)
		context["error"] = errMsg
		return false
	}

	// 11. 保存文件信息到 context
	context["downloaded_file"] = downloadedFile
	t.App.Logger.Infof("✓ 视频下载成功: %s", downloadedFile)

	// 12. 复用下载前缓存的 probe.json 元数据；仅在预检缺失时回退再次调用 yt-dlp
	if cachedProbe, err := LoadVideoProbe(t.StateManager.CurrentDir); err == nil && cachedProbe != nil && strings.TrimSpace(cachedProbe.Title) != "" {
		t.App.Logger.Info("📋 复用下载前预检缓存的 probe.json 元数据（跳过重复 yt-dlp 调用）")
		t.applyProbeMetadata(cachedProbe, context)
	} else {
		t.App.Logger.Info("📋 获取视频元数据...")
		metadata, err := t.getVideoMetadata(ytdlpPath)
		if err != nil {
			t.App.Logger.Warnf("⚠️ 获取视频元数据失败: %v，将使用默认值", err)
		} else {
			context["original_title"] = metadata.Title
			context["original_description"] = metadata.Description
			t.App.Logger.Infof("✓ 原始标题: %s", metadata.Title)
			if metadata.Description != "" {
				t.App.Logger.Infof("✓ 原始描述: %s", t.truncateString(metadata.Description, 100))
			}

			// 保存到数据库
			if t.SavedVideoService != nil {
				savedVideo, err := t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID)
				if err == nil {
					savedVideo.Title = metadata.Title
					savedVideo.Description = metadata.Description
					if err := t.SavedVideoService.UpdateVideo(savedVideo); err != nil {
						t.App.Logger.Errorf("❌ 保存原始元数据到数据库失败: %v", err)
					} else {
						t.App.Logger.Info("✅ 原始元数据已保存到数据库")
					}
				}
			}
		}
	}

	t.App.Logger.Info("========================================")

	return true
}

func shouldReplaceDownloadFailure(currentStderr, candidateStderr []string) bool {
	if len(currentStderr) == 0 {
		return true
	}
	if isYouTubeAuthChallenge(currentStderr) && !isYouTubeAuthChallenge(candidateStderr) {
		return false
	}
	return true
}

func (t *DownloadVideo) buildDownloadCommand(ytdlpPath, videoURL string, useProxy bool, authAttempt ytDlpAuthAttempt) []string {
	command := []string{
		ytdlpPath,
		"--newline",
		"-P", t.StateManager.CurrentDir,
		"-o", "%(id)s.%(ext)s",
		"-f", defaultYtDlpFormat,
		"--merge-output-format", "mp4",
	}

	command = append(command, authAttempt.args...)
	command = appendYtDlpRuntimeArgs(command, exec.LookPath)

	proxyCfg := t.App.Config.GetProxyConfig()
	if useProxy && proxyCfg.UseProxy && proxyCfg.ProxyHost != "" {
		command = append(command, "--proxy", proxyCfg.ProxyHost)
		t.App.Logger.Infof("📡 使用代理: %s", proxyCfg.ProxyHost)
	} else if !useProxy {
		t.App.Logger.Info("🌐 不使用代理")
	}

	return append(command, "--", videoURL)
}

func (t *DownloadVideo) runDownloadCommand(command []string) ([]string, error) {
	return runCommandWithTimeout(
		command,
		t.StateManager.CurrentDir,
		defaultDownloadCommandTimeout,
		nil,
		func(reader io.Reader) {
			t.logOutput(reader, "INFO")
		},
		func(reader io.Reader) []string {
			return t.logAndCollectOutput(reader, "ERROR")
		},
	)
}

func runCommandWithTimeout(command []string, workDir string, timeout time.Duration, extraEnv []string, stdoutHandler func(io.Reader), stderrHandler func(io.Reader) []string) ([]string, error) {
	if timeout <= 0 {
		timeout = defaultDownloadCommandTimeout
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = workDir
	configureProcessTreeKill(cmd)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}

	// 捕获标准输出和标准错误
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}

	// 启动命令
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	// 实时读取输出，同时保留 stderr 用于返回给前端排障。
	var outputWG sync.WaitGroup
	var stderrLines []string
	outputWG.Add(2)
	go func() {
		defer outputWG.Done()
		if stdoutHandler != nil {
			stdoutHandler(stdout)
		}
	}()
	go func() {
		defer outputWG.Done()
		if stderrHandler != nil {
			stderrLines = stderrHandler(stderr)
		}
	}()

	// 先等待 stdout/stderr 管道读完再调用 Wait，避免与 Wait 关闭管道竞态或丢失末尾 stderr
	outputWG.Wait()

	// 等待命令完成
	if err := cmd.Wait(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return stderrLines, fmt.Errorf("command timed out after %s", timeout)
		}
		return stderrLines, err
	}

	return stderrLines, nil
}

type executableLookPath = utils.ExecutableLookPath

func isBrowserCookieExtractionError(stderrLines []string) bool {
	joined := strings.ToLower(strings.Join(stderrLines, "\n"))
	return strings.Contains(joined, "could not copy chrome cookie database") ||
		strings.Contains(joined, "could not find") && strings.Contains(joined, "cookies database") ||
		strings.Contains(joined, "failed to decrypt") && strings.Contains(joined, "dpapi") ||
		strings.Contains(joined, "cookies-from-browser")
}

func (t *DownloadVideo) buildYtDlpAuthAttempts() ([]ytDlpAuthAttempt, func()) {
	configuredFallback := "auto"
	if t.App != nil && t.App.Config != nil {
		configuredFallback = t.App.Config.GetCookieFallbackBrowser()
	}
	fallbackBrowsers := utils.DetectAvailableCookieBrowsers(configuredFallback)

	cookiesPath := t.findLatestCookiesFile()
	if cookiesPath == "" {
		if len(fallbackBrowsers) > 0 {
			t.App.Logger.Infof("🍪 未找到 cookies 文件，回退使用浏览器 cookies: %s", strings.Join(fallbackBrowsers, " -> "))
		} else {
			t.App.Logger.Info("🍪 未找到 cookies 文件且当前主机无可用浏览器回退，使用无 cookies 直连")
		}
		return buildYtDlpAuthAttemptsFromCookiesWithBrowsers("", fallbackBrowsers), func() {}
	}

	usablePath, cleanup, format, err := utils.PrepareYtDlpCookiesFile(cookiesPath)
	if err != nil {
		if len(fallbackBrowsers) > 0 {
			t.App.Logger.Warnf("⚠️ cookies 文件不可用，已跳过并回退到浏览器 cookies (%s): %v", strings.Join(fallbackBrowsers, " -> "), err)
		} else {
			t.App.Logger.Warnf("⚠️ cookies 文件不可用，已跳过并改用无 cookies 直连: %v", err)
		}
		return buildYtDlpAuthAttemptsFromCookiesWithBrowsers("", fallbackBrowsers), func() {}
	}

	if format == "header" {
		t.App.Logger.Infof("🍪 检测到单行 Cookie 请求头，已自动转换为临时 Netscape 格式文件供 yt-dlp 使用")
	} else {
		t.App.Logger.Infof("🍪 使用 Cookies 文件: %s", usablePath)
	}
	return buildYtDlpAuthAttemptsFromCookiesWithBrowsers(usablePath, fallbackBrowsers), cleanup
}

func buildYtDlpAuthAttemptsFromCookies(cookiesPath string) []ytDlpAuthAttempt {
	return buildYtDlpAuthAttemptsFromCookiesWithBrowser(cookiesPath, "chrome")
}

func buildYtDlpAuthAttemptsFromCookiesWithBrowser(cookiesPath, fallbackBrowser string) []ytDlpAuthAttempt {
	fallbackBrowser = strings.TrimSpace(fallbackBrowser)
	var browsers []string
	if fallbackBrowser != "" {
		browsers = []string{fallbackBrowser}
	}
	return buildYtDlpAuthAttemptsFromCookiesWithBrowsers(cookiesPath, browsers)
}

func buildYtDlpAuthAttemptsFromCookiesWithBrowsers(cookiesPath string, fallbackBrowsers []string) []ytDlpAuthAttempt {
	var attempts []ytDlpAuthAttempt
	if cookiesPath != "" {
		attempts = append(attempts, ytDlpAuthAttempt{
			label: "用户提交的 cookies 文件",
			args:  []string{"--cookies", cookiesPath},
		})
	}
	for _, b := range fallbackBrowsers {
		b = strings.TrimSpace(b)
		if b == "" {
			continue
		}
		attempts = append(attempts, ytDlpAuthAttempt{
			label: fmt.Sprintf("%s 浏览器 cookies", b),
			args:  []string{"--cookies-from-browser", b},
		})
	}
	if len(attempts) == 0 {
		attempts = append(attempts, ytDlpAuthAttempt{
			label: "无 cookies 直连",
			args:  nil,
		})
	}
	return attempts
}

func appendYtDlpRuntimeArgs(args []string, lookPath executableLookPath) []string {
	return utils.AppendYtDlpRuntimeArgs(args, lookPath)
}

const maxRetainedOutputLines = 200

// logOutput 实时输出日志（不累积 stdout 内存）
func (t *DownloadVideo) logOutput(reader io.Reader, level string) {
	t.scanOutput(reader, level, false)
}

func (t *DownloadVideo) logAndCollectOutput(reader io.Reader, level string) []string {
	return t.scanOutput(reader, level, true)
}

func (t *DownloadVideo) scanOutput(reader io.Reader, level string, collect bool) []string {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	var lines []string
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}
		if collect {
			if len(lines) >= maxRetainedOutputLines {
				lines = append(lines[1:], line)
			} else {
				lines = append(lines, line)
			}
		}

		// 解析进度信息
		if strings.Contains(line, "[download]") {
			if strings.Contains(line, "Destination:") {
				t.App.Logger.Infof("📥 %s", line)
			} else if strings.Contains(line, "%") {
				// 进度信息，使用 Debug 级别避免日志过多
				t.App.Logger.Debugf("⏳ %s", line)
			} else {
				t.App.Logger.Infof("📥 %s", line)
			}
		} else if strings.Contains(line, "[ffmpeg]") {
			t.App.Logger.Infof("🔄 %s", line)
		} else {
			if level == "ERROR" {
				t.App.Logger.Warnf("⚠️  %s", line)
			} else {
				t.App.Logger.Debugf("%s", line)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.App.Logger.Warnf("⚠️ 读取 yt-dlp 输出异常（排空管道防死锁）: %v", err)
		_, _ = io.Copy(io.Discard, reader)
	}
	return lines
}

func formatDownloadError(err error, stderrLines []string) string {
	detail := strings.TrimSpace(strings.Join(stderrLines, "\n"))
	if detail == "" {
		return fmt.Sprintf("下载失败: %v", err)
	}

	for _, line := range stderrLines {
		if strings.Contains(line, "Sign in to confirm") || strings.Contains(line, "not a bot") {
			return fmt.Sprintf("下载失败: YouTube 要求登录验证，需要 YouTube cookies。yt-dlp 输出: %s", strings.TrimSpace(line))
		}
	}

	for _, line := range stderrLines {
		if strings.Contains(line, "ERROR:") {
			return fmt.Sprintf("下载失败: %s", strings.TrimSpace(line))
		}
	}

	if len(stderrLines) > 3 {
		stderrLines = stderrLines[len(stderrLines)-3:]
	}
	return fmt.Sprintf("下载失败: %s", strings.TrimSpace(strings.Join(stderrLines, " | ")))
}

func isYouTubeAuthChallenge(stderrLines []string) bool {
	for _, line := range stderrLines {
		if strings.Contains(line, "Sign in to confirm") || strings.Contains(line, "not a bot") {
			return true
		}
	}
	return false
}

// findDownloadedFile 查找下载的视频文件
func (t *DownloadVideo) findDownloadedFile() string {
	// 查找目录下的 mp4 文件
	files, err := filepath.Glob(filepath.Join(t.StateManager.CurrentDir, "*.mp4"))
	if err != nil || len(files) == 0 {
		// 尝试查找其他视频格式
		for _, ext := range []string{"*.webm", "*.mkv", "*.flv"} {
			files, err = filepath.Glob(filepath.Join(t.StateManager.CurrentDir, ext))
			if err == nil && len(files) > 0 {
				break
			}
		}
	}

	if len(files) > 0 {
		// 返回最新的文件
		latestFile := files[0]
		latestTime := int64(0)

		for _, file := range files {
			info, err := os.Stat(file)
			if err != nil {
				continue
			}
			if info.ModTime().UnixNano() > latestTime {
				latestTime = info.ModTime().UnixNano()
				latestFile = file
			}
		}

		return latestFile
	}

	return ""
}

// VideoMetadataInfo 视频元数据信息
type VideoMetadataInfo struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Uploader    string `json:"uploader"`
	Duration    int    `json:"duration"`
}

// getVideoMetadata 使用 yt-dlp 获取视频元数据（带代理回退）
func (t *DownloadVideo) getVideoMetadata(ytdlpPath string) (*VideoMetadataInfo, error) {
	videoURL := t.getVideoURL()
	authAttempts, cleanupCookies := t.buildYtDlpAuthAttempts()
	defer cleanupCookies()
	proxyCfg := t.App.Config.GetProxyConfig()
	useProxy := proxyCfg.UseProxy && proxyCfg.ProxyHost != ""

	for i, authAttempt := range authAttempts {
		output, err := t.runMetadataCommand(ytdlpPath, videoURL, useProxy, authAttempt)
		if err == nil {
			return parseYtDlpMetadata(output)
		}

		if isYouTubeAuthChallenge([]string{err.Error()}) && i+1 < len(authAttempts) {
			t.App.Logger.Warn("⚠️ 当前 cookies 获取元数据失败，自动切换到下一种认证方式重试")
			continue
		}

		if err != nil && useProxy {
			t.App.Logger.Warnf("⚠️ 使用代理获取元数据失败，尝试不使用代理...")
			output, err = t.runMetadataCommand(ytdlpPath, videoURL, false, authAttempt)
			if err == nil {
				t.App.Logger.Info("✓ 不使用代理成功获取元数据")
				return parseYtDlpMetadata(output)
			}
		}
	}

	return nil, fmt.Errorf("获取元数据失败")
}

func (t *DownloadVideo) GetVideoMetadata(ytdlpPath string) (*VideoMetadataInfo, error) {
	return t.getVideoMetadata(ytdlpPath)
}

func parseYtDlpMetadata(output []byte) (*VideoMetadataInfo, error) {
	text := strings.TrimSpace(string(output))
	if jsonStart := strings.Index(text, "{"); jsonStart > 0 {
		text = text[jsonStart:]
	}

	var metadata VideoMetadataInfo
	if err := json.Unmarshal([]byte(text), &metadata); err != nil {
		return nil, fmt.Errorf("解析元数据失败: %v", err)
	}
	return &metadata, nil
}

func (t *DownloadVideo) runMetadataCommand(ytdlpPath, videoURL string, useProxy bool, authAttempt ytDlpAuthAttempt) ([]byte, error) {
	args := []string{"--dump-json", "--no-download"}
	args = append(args, authAttempt.args...)
	args = appendYtDlpRuntimeArgs(args, exec.LookPath)

	proxyCfg := t.App.Config.GetProxyConfig()
	if useProxy && proxyCfg.UseProxy && proxyCfg.ProxyHost != "" {
		args = append(args, "--proxy", proxyCfg.ProxyHost)
		t.App.Logger.Debugf("📡 使用代理获取元数据: %s", proxyCfg.ProxyHost)
	}

	args = append(args, "--", videoURL)
	t.App.Logger.Debugf("🔐 元数据认证方式: %s", authAttempt.label)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, ytdlpPath, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("获取元数据超时")
		}
		return nil, fmt.Errorf("获取元数据失败: %v: %s", err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

// ProbeURL 使用 yt-dlp --dump-json --skip-download 快速预检视频元信息与可用字幕（带代理与认证回退）。
func (t *DownloadVideo) ProbeURL(ytdlpPath, videoURL string) (*VideoProbeInfo, error) {
	if strings.TrimSpace(ytdlpPath) == "" {
		var err error
		ytdlpPath, err = t.findYtDlp()
		if err != nil {
			return nil, err
		}
	}
	authAttempts, cleanupCookies := t.buildYtDlpAuthAttempts()
	defer cleanupCookies()

	proxyCfg := t.App.Config.GetProxyConfig()
	useProxy := proxyCfg.UseProxy && proxyCfg.ProxyHost != ""

	var lastErr error
	for i, authAttempt := range authAttempts {
		output, err := t.runProbeCommand(ytdlpPath, videoURL, useProxy, authAttempt)
		if err == nil {
			info, parseErr := ParseYtDlpProbeJSON(output)
			if parseErr == nil {
				if info.URL == "" {
					info.URL = videoURL
				}
				return info, nil
			}
			lastErr = parseErr
			continue
		}
		lastErr = err

		if isYouTubeAuthChallenge([]string{err.Error()}) && i+1 < len(authAttempts) {
			t.App.Logger.Warn("⚠️ 当前 cookies 预检失败，自动切换到下一种认证方式重试")
			continue
		}

		if useProxy {
			t.App.Logger.Warn("⚠️ 使用代理预检失败，尝试不使用代理...")
			output, err = t.runProbeCommand(ytdlpPath, videoURL, false, authAttempt)
			if err == nil {
				info, parseErr := ParseYtDlpProbeJSON(output)
				if parseErr == nil {
					if info.URL == "" {
						info.URL = videoURL
					}
					return info, nil
				}
				lastErr = parseErr
			} else {
				lastErr = err
			}
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("视频预检失败")
}

func (t *DownloadVideo) runProbeCommand(ytdlpPath, videoURL string, useProxy bool, authAttempt ytDlpAuthAttempt) ([]byte, error) {
	args := []string{"--dump-json", "--skip-download", "--ignore-no-formats-error"}
	args = append(args, authAttempt.args...)
	args = appendYtDlpRuntimeArgs(args, exec.LookPath)

	proxyCfg := t.App.Config.GetProxyConfig()
	if useProxy && proxyCfg.UseProxy && proxyCfg.ProxyHost != "" {
		args = append(args, "--proxy", proxyCfg.ProxyHost)
	}
	args = append(args, "--", videoURL)

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ytdlpPath, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("视频预检超时")
		}
		return nil, fmt.Errorf("视频预检失败: %v: %s", err, strings.TrimSpace(string(output)))
	}
	return output, nil
}

func (t *DownloadVideo) applyProbeMetadata(info *VideoProbeInfo, taskCtx map[string]interface{}) {
	if info == nil {
		return
	}
	if taskCtx != nil {
		if info.Title != "" {
			taskCtx["original_title"] = info.Title
		}
		if info.Description != "" {
			taskCtx["original_description"] = info.Description
		}
		if len(info.Tags) > 0 {
			taskCtx["original_tags"] = info.Tags
		}
		taskCtx["probe_info"] = map[string]interface{}{
			"duration":         info.Duration,
			"language":         info.Language,
			"filesize_approx":  info.FilesizeApprox,
			"manual_subtitles": info.ManualSubtitles,
			"auto_subtitles":   info.AutoSubtitles,
		}
	}
	if t.SavedVideoService != nil && t.StateManager != nil && strings.TrimSpace(info.Title) != "" {
		if savedVideo, err := t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID); err == nil && savedVideo != nil {
			savedVideo.Title = info.Title
			if info.Description != "" {
				savedVideo.Description = info.Description
			}
			if err := t.SavedVideoService.UpdateVideo(savedVideo); err != nil {
				t.App.Logger.Warnf("⚠️ 保存预检元数据到数据库失败: %v", err)
			}
		}
	}
}

// truncateString 截断字符串用于日志显示
func (t *DownloadVideo) truncateString(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}
