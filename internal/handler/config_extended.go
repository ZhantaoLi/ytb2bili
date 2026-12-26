package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
	"github.com/gin-gonic/gin"
)

const maxCookieUploadBytes = utils.MaxCookieFileBytes

type YouTubeCookiesStatusResponse struct {
	Exists                bool     `json:"exists"`
	Path                  string   `json:"path"`
	TargetPath            string   `json:"target_path"`
	Source                string   `json:"source"`
	Format                string   `json:"format"`
	CookieCount           int      `json:"cookie_count"`
	HasAuthCookies        bool     `json:"has_auth_cookies"`
	AuthCookieNames       []string `json:"auth_cookie_names"`
	UpdatedAt             string   `json:"updated_at,omitempty"`
	SizeBytes             int64    `json:"size_bytes"`
	PriorityOverride      bool     `json:"priority_override"`
	CookieFallbackBrowser string   `json:"cookie_fallback_browser"`
	DetectedBrowser       string   `json:"detected_browser,omitempty"`
}

type CookieFallbackBrowserRequest struct {
	Browser string `json:"browser"`
}

type YouTubeCookiesUpdateRequest struct {
	Content string `json:"content"`
}

type ProxyTestRequest struct {
	ProxyHost *string `json:"proxyHost,omitempty"`
}

type ProxyTestResponse struct {
	Reachable  bool   `json:"reachable"`
	ProxyHost  string `json:"proxy_host"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMs  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
}

type OpenAIConfigRequest struct {
	Enabled     *bool    `json:"enabled,omitempty"`
	Provider    *string  `json:"provider,omitempty"`
	ApiKey      *string  `json:"api_key,omitempty"`
	BaseURL     *string  `json:"base_url,omitempty"`
	Model       *string  `json:"model,omitempty"`
	Timeout     *int     `json:"timeout,omitempty"`
	MaxTokens   *int     `json:"max_tokens,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
}

type OpenAIConfigResponse struct {
	Enabled     bool    `json:"enabled"`
	Provider    string  `json:"provider"`
	ApiKey      string  `json:"api_key"`
	HasApiKey   bool    `json:"has_api_key"`
	BaseURL     string  `json:"base_url"`
	Model       string  `json:"model"`
	Timeout     int     `json:"timeout"`
	MaxTokens   int     `json:"max_tokens"`
	Temperature float64 `json:"temperature"`
}

type DeepLXConfigRequest struct {
	Enabled    *bool   `json:"enabled,omitempty"`
	Endpoint   *string `json:"endpoint,omitempty"`
	SourceLang *string `json:"source_lang,omitempty"`
	TargetLang *string `json:"target_lang,omitempty"`
	Timeout    *int    `json:"timeout,omitempty"`
}

type DeepLXConfigResponse struct {
	Enabled    bool   `json:"enabled"`
	Endpoint   string `json:"endpoint"`
	SourceLang string `json:"source_lang"`
	TargetLang string `json:"target_lang"`
	Timeout    int    `json:"timeout"`
}

type GeminiConfigRequest struct {
	Enabled           *bool   `json:"enabled,omitempty"`
	ApiKey            *string `json:"api_key,omitempty"`
	Model             *string `json:"model,omitempty"`
	Timeout           *int    `json:"timeout,omitempty"`
	MaxTokens         *int    `json:"max_tokens,omitempty"`
	UseForMetadata    *bool   `json:"use_for_metadata,omitempty"`
	AnalyzeVideo      *bool   `json:"analyze_video,omitempty"`
	VideoSampleFrames *int    `json:"video_sample_frames,omitempty"`
}

type GeminiConfigResponse struct {
	Enabled           bool   `json:"enabled"`
	ApiKey            string `json:"api_key"`
	HasApiKey         bool   `json:"has_api_key"`
	Model             string `json:"model"`
	Timeout           int    `json:"timeout"`
	MaxTokens         int    `json:"max_tokens"`
	UseForMetadata    bool   `json:"use_for_metadata"`
	AnalyzeVideo      bool   `json:"analyze_video"`
	VideoSampleFrames int    `json:"video_sample_frames"`
}

type WhisperConfigRequest struct {
	Enabled          *bool   `json:"enabled,omitempty"`
	Provider         *string `json:"provider,omitempty"`
	APIBaseURL       *string `json:"api_base_url,omitempty"`
	APIKey           *string `json:"api_key,omitempty"`
	Model            *string `json:"model,omitempty"`
	BinaryPath       *string `json:"binary_path,omitempty"`
	Language         *string `json:"language,omitempty"`
	ModelPath        *string `json:"model_path,omitempty"`
	Threads          *int    `json:"threads,omitempty"`
	SkipOnNoSubtitle *bool   `json:"skip_on_no_subtitle,omitempty"`
}

type WhisperConfigResponse struct {
	Enabled          bool   `json:"enabled"`
	Provider         string `json:"provider"`
	APIBaseURL       string `json:"api_base_url"`
	APIKey           string `json:"api_key"`
	HasApiKey        bool   `json:"has_api_key"`
	Model            string `json:"model"`
	BinaryPath       string `json:"binary_path"`
	Language         string `json:"language"`
	ModelPath        string `json:"model_path"`
	Threads          int    `json:"threads"`
	SkipOnNoSubtitle bool   `json:"skip_on_no_subtitle"`
}

type BilibiliConfigRequest struct {
	Copyright                  *int    `json:"copyright,omitempty"`
	Source                     *string `json:"source,omitempty"`
	NoReprint                  *int    `json:"no_reprint,omitempty"`
	UseOriginalTitle           *bool   `json:"use_original_title,omitempty"`
	UseOriginalDesc            *bool   `json:"use_original_desc,omitempty"`
	CustomTitleTemplate        *string `json:"custom_title_template,omitempty"`
	CustomDescTemplate         *string `json:"custom_desc_template,omitempty"`
	Tid                        *int    `json:"tid,omitempty"`
	Dynamic                    *string `json:"dynamic,omitempty"`
	OpenElec                   *int    `json:"open_elec,omitempty"`
	SelectionReserve           *int64  `json:"selection_reserve,omitempty"`
	UpSelectionReply           *int    `json:"up_selection_reply,omitempty"`
	UpCloseReply               *int    `json:"up_close_reply,omitempty"`
	UpCloseReward              *int    `json:"up_close_reward,omitempty"`
	SubtitleUploadDelayMinutes *int    `json:"subtitle_upload_delay_minutes,omitempty"`
}

type BilibiliConfigResponse struct {
	Copyright                  int    `json:"copyright"`
	Source                     string `json:"source"`
	NoReprint                  int    `json:"no_reprint"`
	UseOriginalTitle           bool   `json:"use_original_title"`
	UseOriginalDesc            bool   `json:"use_original_desc"`
	CustomTitleTemplate        string `json:"custom_title_template"`
	CustomDescTemplate         string `json:"custom_desc_template"`
	Tid                        int    `json:"tid"`
	Dynamic                    string `json:"dynamic"`
	OpenElec                   int    `json:"open_elec"`
	SelectionReserve           int64  `json:"selection_reserve"`
	UpSelectionReply           int    `json:"up_selection_reply"`
	UpCloseReply               int    `json:"up_close_reply"`
	UpCloseReward              int    `json:"up_close_reward"`
	SubtitleUploadDelayMinutes int    `json:"subtitle_upload_delay_minutes"`
}

type StorageConfigRequest struct {
	AutoCleanTempAudio     *bool `json:"auto_clean_temp_audio,omitempty"`
	AutoCleanUploadedVideo *bool `json:"auto_clean_uploaded_video,omitempty"`
	RetentionDays          *int  `json:"retention_days,omitempty"`
}

type StorageCleanupRequest struct {
	Scope   string `json:"scope"`    // "temp" | "uploaded_videos"
	VideoID string `json:"video_id"` // 可选，仅清理单条视频
}

func (h *ConfigHandler) configDir() string {
	h.App.Config.RLock()
	cfgPath := h.App.Config.Path
	h.App.Config.RUnlock()

	if cfgPath == "" {
		cfgPath = "config.toml"
	}
	dir := filepath.Dir(cfgPath)
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func (h *ConfigHandler) dataCookiesDir() string {
	h.App.Config.RLock()
	dataPath := h.App.Config.DataPath
	h.App.Config.RUnlock()

	if dataPath == "" {
		dataPath = "data"
	}
	dir := filepath.Join(dataPath, "cookies")
	if abs, err := filepath.Abs(dir); err == nil {
		return abs
	}
	return dir
}

func (h *ConfigHandler) activeCookiesFile() (path string, source string, priorityOverride bool) {
	cookiesDir := h.dataCookiesDir()
	if entries, err := os.ReadDir(cookiesDir); err == nil {
		var latestFile string
		var latestTime int64
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasPrefix(name, "cookies_") || !strings.HasSuffix(name, ".txt") {
				continue
			}
			if info, err := entry.Info(); err == nil && info.ModTime().UnixNano() > latestTime {
				latestTime = info.ModTime().UnixNano()
				latestFile = filepath.Join(cookiesDir, name)
			}
		}
		if latestFile != "" {
			return latestFile, "data_cookies", true
		}
	}

	target := filepath.Join(h.configDir(), "cookies.txt")
	if _, err := os.Stat(target); err == nil {
		return target, "config_dir", false
	}

	if abs, err := filepath.Abs("cookies.txt"); err == nil && abs != target {
		if _, err := os.Stat(abs); err == nil {
			return abs, "working_dir", false
		}
	}

	return "", "none", false
}

func inspectCookiesContent(raw string) (format string, count int, authNames []string) {
	return utils.InspectCookiesContent(raw)
}

func normalizeCookiesToNetscape(raw string, now time.Time) (normalized string, count int, format string, authNames []string, err error) {
	return utils.NormalizeCookiesToNetscape(raw, now)
}

func (h *ConfigHandler) buildYouTubeCookiesStatus() YouTubeCookiesStatusResponse {
	targetPath := filepath.Join(h.configDir(), "cookies.txt")
	activePath, source, priorityOverride := h.activeCookiesFile()
	fallbackCfg := h.App.Config.GetCookieFallbackBrowser()
	detectedBrowser, _ := utils.DetectAvailableCookieBrowser("auto")

	resp := YouTubeCookiesStatusResponse{
		Exists:                false,
		Path:                  "",
		TargetPath:            targetPath,
		Source:                source,
		Format:                "none",
		AuthCookieNames:       []string{},
		PriorityOverride:      priorityOverride,
		CookieFallbackBrowser: fallbackCfg,
		DetectedBrowser:       detectedBrowser,
	}

	if activePath != "" {
		info, err := os.Stat(activePath)
		if err == nil {
			data, readErr := os.ReadFile(activePath)
			resp.Exists = true
			resp.Path = activePath
			resp.SizeBytes = info.Size()
			resp.UpdatedAt = info.ModTime().Format(time.RFC3339)
			if readErr == nil {
				format, count, authNames := inspectCookiesContent(string(data))
				resp.Format = format
				resp.CookieCount = count
				resp.AuthCookieNames = authNames
				resp.HasAuthCookies = len(authNames) > 0
			}
		}
	}

	return resp
}

func (h *ConfigHandler) getYouTubeCookiesStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data":    h.buildYouTubeCookiesStatus(),
	})
}

func (h *ConfigHandler) updateYouTubeCookies(c *gin.Context) {
	var req YouTubeCookiesUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}
	if len(req.Content) > maxCookieUploadBytes {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "cookies 内容过大（上限 512 KB）",
		})
		return
	}

	normalized, count, detectedFormat, authNames, err := normalizeCookiesToNetscape(req.Content, time.Now())
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": err.Error(),
		})
		return
	}

	targetDir := h.configDir()
	targetPath := filepath.Join(targetDir, "cookies.txt")
	if err := utils.WriteSecretFileAtomic(targetPath, []byte(normalized)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "保存 cookies.txt 失败: " + err.Error(),
		})
		return
	}

	resp := h.buildYouTubeCookiesStatus()

	msg := "已保存 cookies.txt（立即生效，无需重启）"
	if resp.PriorityOverride {
		msg = "已保存 cookies.txt，但 data/cookies/ 下存在更高优先级的 cookies_*.txt"
	} else if detectedFormat == "header" {
		msg = "已自动将请求头格式转换为 Netscape 格式并保存为 cookies.txt"
	}
	h.App.Logger.Infof("🍪 YouTube cookies.txt updated via Web UI (source_format=%s, count=%d, auth=%v)", detectedFormat, count, len(authNames) > 0)

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": msg,
		"data":    resp,
	})
}

func (h *ConfigHandler) deleteYouTubeCookies(c *gin.Context) {
	targetPath := filepath.Join(h.configDir(), "cookies.txt")
	if err := os.Remove(targetPath); err != nil && !os.IsNotExist(err) {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "删除 cookies.txt 失败: " + err.Error(),
		})
		return
	}

	resp := h.buildYouTubeCookiesStatus()
	msg := "已清除 cookies.txt"
	if resp.PriorityOverride {
		msg = "已删除 cookies.txt，但 data/cookies/ 下仍存在更高优先级的 cookies 文件"
	} else if resp.Source == "working_dir" {
		msg = "已删除配置目录 cookies.txt，但工作目录下仍存在 cookies.txt"
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": msg,
		"data":    resp,
	})
}

func (h *ConfigHandler) updateCookieFallbackBrowser(c *gin.Context) {
	var req CookieFallbackBrowserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请求参数错误: " + err.Error()})
		return
	}
	normalized, ok := utils.NormalizeCookieFallbackBrowser(req.Browser)
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "不支持的浏览器回退策略，仅支持 auto/none/chrome/edge/firefox/chromium/brave/safari"})
		return
	}

	h.App.Config.Lock()
	prev := h.App.Config.CookieFallbackBrowser
	h.App.Config.CookieFallbackBrowser = normalized
	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		h.App.Config.CookieFallbackBrowser = prev
	}
	h.App.Config.Unlock()

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "浏览器 Cookie 回退策略已保存（热生效）",
		"data":    h.buildYouTubeCookiesStatus(),
	})
}

func validateProxyURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("代理地址格式无效")
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return fmt.Errorf("代理协议仅支持 http、https、socks5 或 socks5h")
	}
	if parsed.Host == "" {
		return fmt.Errorf("代理地址缺少主机和端口")
	}
	if ip := net.ParseIP(parsed.Hostname()); ip != nil && utils.IsLinkLocalOrMetadataIP(ip) {
		return fmt.Errorf("禁止将链路本地或云元数据地址作为代理主机")
	}
	return nil
}

func isAllowedWhisperBinaryName(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	if strings.ContainsAny(trimmed, `/\:`) || strings.Contains(trimmed, "..") {
		return false
	}
	switch strings.ToLower(trimmed) {
	case "whisper-cli", "whisper-cli.exe", "whisper", "whisper.exe", "main", "main.exe":
		return true
	default:
		return false
	}
}

func (h *ConfigHandler) testProxyConfig(c *gin.Context) {
	var req ProxyTestRequest
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    400,
				"message": "请求参数错误: " + err.Error(),
			})
			return
		}
	}

	var proxyHost string
	if req.ProxyHost != nil {
		proxyHost = strings.TrimSpace(*req.ProxyHost)
	} else {
		proxyCfg := h.App.Config.GetProxyConfig()
		proxyHost = strings.TrimSpace(proxyCfg.ProxyHost)
	}

	if proxyHost == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请先填写代理地址",
		})
		return
	}
	if err := validateProxyURL(proxyHost); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": err.Error(),
		})
		return
	}

	proxyURL, _ := url.Parse(proxyHost)
	transport := &http.Transport{
		Proxy: http.ProxyURL(proxyURL),
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://www.youtube.com", nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": err.Error(),
		})
		return
	}

	start := time.Now()
	resp, err := client.Do(httpReq)
	latencyMs := time.Since(start).Milliseconds()
	safeProxyHost := utils.RedactSensitiveLogText(proxyHost)

	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    200,
			"message": "测试完成",
			"data": ProxyTestResponse{
				Reachable: false,
				ProxyHost: safeProxyHost,
				LatencyMs: latencyMs,
				Error:     utils.RedactSensitiveLogText(err.Error()),
			},
		})
		return
	}
	_ = resp.Body.Close()

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "测试完成",
		"data": ProxyTestResponse{
			Reachable:  resp.StatusCode >= 200 && resp.StatusCode < 400,
			ProxyHost:  safeProxyHost,
			StatusCode: resp.StatusCode,
			LatencyMs:  latencyMs,
		},
	})
}

func (h *ConfigHandler) getOpenAIConfig(c *gin.Context) {
	cfg := h.App.Config.GetOpenAICompatibleConfig()
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": OpenAIConfigResponse{
			Enabled:     cfg.Enabled,
			Provider:    cfg.Provider,
			ApiKey:      maskApiKey(cfg.APIKey),
			HasApiKey:   cfg.APIKey != "",
			BaseURL:     cfg.BaseURL,
			Model:       cfg.Model,
			Timeout:     cfg.Timeout,
			MaxTokens:   cfg.MaxTokens,
			Temperature: cfg.Temperature,
		},
	})
}

func validateServiceURL(raw string, fieldName string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("%s 地址格式无效", fieldName)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return fmt.Errorf("%s 协议仅支持 http 或 https", fieldName)
	}
	if parsed.Host == "" {
		return fmt.Errorf("%s 缺少主机名", fieldName)
	}
	return nil
}

func (h *ConfigHandler) updateOpenAIConfig(c *gin.Context) {
	var req OpenAIConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "Invalid request body: " + err.Error()})
		return
	}
	if req.BaseURL != nil {
		if err := validateServiceURL(*req.BaseURL, "OpenAI base_url"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
			return
		}
	}
	if req.Timeout != nil && *req.Timeout <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "timeout 必须大于 0"})
		return
	}
	if req.MaxTokens != nil && *req.MaxTokens <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "max_tokens 必须大于 0"})
		return
	}
	if req.Temperature != nil && (*req.Temperature < 0 || *req.Temperature > 2) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "temperature 必须在 0 到 2 之间"})
		return
	}

	h.App.Config.Lock()
	if h.App.Config.OpenAICompatibleConfig == nil {
		h.App.Config.OpenAICompatibleConfig = &types.OpenAICompatibleConfig{
			Provider:    "local",
			BaseURL:     "http://127.0.0.1:11434/v1",
			Model:       "qwen2.5:7b",
			Timeout:     60,
			MaxTokens:   4000,
			Temperature: 0.7,
		}
	}
	prev := *h.App.Config.OpenAICompatibleConfig
	cfg := h.App.Config.OpenAICompatibleConfig
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.Provider != nil {
		cfg.Provider = strings.TrimSpace(*req.Provider)
	}
	if req.ApiKey != nil {
		cfg.APIKey = *req.ApiKey
	}
	if req.BaseURL != nil {
		cfg.BaseURL = strings.TrimSpace(*req.BaseURL)
	}
	if req.Model != nil {
		cfg.Model = strings.TrimSpace(*req.Model)
	}
	if req.Timeout != nil && *req.Timeout > 0 {
		cfg.Timeout = *req.Timeout
	}
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		cfg.MaxTokens = *req.MaxTokens
	}
	if req.Temperature != nil && *req.Temperature >= 0 && *req.Temperature <= 2 {
		cfg.Temperature = *req.Temperature
	}

	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*cfg = prev
	}
	snap := *cfg
	h.App.Config.Unlock()

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "OpenAI 兼容配置已保存（热生效）",
		"data": OpenAIConfigResponse{
			Enabled:     snap.Enabled,
			Provider:    snap.Provider,
			ApiKey:      maskApiKey(snap.APIKey),
			HasApiKey:   snap.APIKey != "",
			BaseURL:     snap.BaseURL,
			Model:       snap.Model,
			Timeout:     snap.Timeout,
			MaxTokens:   snap.MaxTokens,
			Temperature: snap.Temperature,
		},
	})
}

func (h *ConfigHandler) getDeepLXConfig(c *gin.Context) {
	cfg := h.App.Config.GetDeepLXConfig()
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": DeepLXConfigResponse{
			Enabled:    cfg.Enabled,
			Endpoint:   cfg.Endpoint,
			SourceLang: cfg.SourceLang,
			TargetLang: cfg.TargetLang,
			Timeout:    cfg.Timeout,
		},
	})
}

func (h *ConfigHandler) updateDeepLXConfig(c *gin.Context) {
	var req DeepLXConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "Invalid request body: " + err.Error()})
		return
	}
	if req.Endpoint != nil {
		if err := validateServiceURL(*req.Endpoint, "DeepLX endpoint"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
			return
		}
	}
	if req.Timeout != nil && *req.Timeout <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "timeout 必须大于 0"})
		return
	}

	h.App.Config.Lock()
	if h.App.Config.DeepLXConfig == nil {
		h.App.Config.DeepLXConfig = &types.DeepLXConfig{
			SourceLang: "EN",
			TargetLang: "ZH",
			Timeout:    30,
		}
	}
	prev := *h.App.Config.DeepLXConfig
	cfg := h.App.Config.DeepLXConfig
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.Endpoint != nil {
		cfg.Endpoint = strings.TrimSpace(*req.Endpoint)
	}
	if req.SourceLang != nil {
		cfg.SourceLang = strings.TrimSpace(*req.SourceLang)
	}
	if req.TargetLang != nil {
		cfg.TargetLang = strings.TrimSpace(*req.TargetLang)
	}
	if req.Timeout != nil && *req.Timeout > 0 {
		cfg.Timeout = *req.Timeout
	}

	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*cfg = prev
	}
	snap := *cfg
	h.App.Config.Unlock()

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "DeepLX 配置已保存（热生效）",
		"data": DeepLXConfigResponse{
			Enabled:    snap.Enabled,
			Endpoint:   snap.Endpoint,
			SourceLang: snap.SourceLang,
			TargetLang: snap.TargetLang,
			Timeout:    snap.Timeout,
		},
	})
}

func (h *ConfigHandler) getGeminiConfig(c *gin.Context) {
	cfg := h.App.Config.GetGeminiConfig()
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": GeminiConfigResponse{
			Enabled:           cfg.Enabled,
			ApiKey:            maskApiKey(cfg.ApiKey),
			HasApiKey:         cfg.ApiKey != "",
			Model:             cfg.Model,
			Timeout:           cfg.Timeout,
			MaxTokens:         cfg.MaxTokens,
			UseForMetadata:    cfg.UseForMetadata,
			AnalyzeVideo:      cfg.AnalyzeVideo,
			VideoSampleFrames: cfg.VideoSampleFrames,
		},
	})
}

func (h *ConfigHandler) updateGeminiConfig(c *gin.Context) {
	var req GeminiConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "Invalid request body: " + err.Error()})
		return
	}
	if req.Timeout != nil && *req.Timeout <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "timeout 必须大于 0"})
		return
	}
	if req.MaxTokens != nil && *req.MaxTokens <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "max_tokens 必须大于 0"})
		return
	}
	if req.VideoSampleFrames != nil && *req.VideoSampleFrames < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "video_sample_frames 不能小于 0"})
		return
	}

	h.App.Config.Lock()
	if h.App.Config.GeminiConfig == nil {
		h.App.Config.GeminiConfig = &types.GeminiConfig{
			Model:        "gemini-2.5-flash",
			Timeout:      120,
			MaxTokens:    8000,
			AnalyzeVideo: true,
		}
	}
	prev := *h.App.Config.GeminiConfig
	cfg := h.App.Config.GeminiConfig
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.ApiKey != nil {
		cfg.ApiKey = *req.ApiKey
	}
	if req.Model != nil {
		cfg.Model = strings.TrimSpace(*req.Model)
	}
	if req.Timeout != nil && *req.Timeout > 0 {
		cfg.Timeout = *req.Timeout
	}
	if req.MaxTokens != nil && *req.MaxTokens > 0 {
		cfg.MaxTokens = *req.MaxTokens
	}
	if req.UseForMetadata != nil {
		cfg.UseForMetadata = *req.UseForMetadata
	}
	if req.AnalyzeVideo != nil {
		cfg.AnalyzeVideo = *req.AnalyzeVideo
	}
	if req.VideoSampleFrames != nil && *req.VideoSampleFrames >= 0 {
		cfg.VideoSampleFrames = *req.VideoSampleFrames
	}

	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*cfg = prev
	}
	snap := *cfg
	h.App.Config.Unlock()

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "Gemini 配置已保存（热生效）",
		"data": GeminiConfigResponse{
			Enabled:           snap.Enabled,
			ApiKey:            maskApiKey(snap.ApiKey),
			HasApiKey:         snap.ApiKey != "",
			Model:             snap.Model,
			Timeout:           snap.Timeout,
			MaxTokens:         snap.MaxTokens,
			UseForMetadata:    snap.UseForMetadata,
			AnalyzeVideo:      snap.AnalyzeVideo,
			VideoSampleFrames: snap.VideoSampleFrames,
		},
	})
}

func (h *ConfigHandler) getWhisperConfig(c *gin.Context) {
	cfg := h.App.Config.GetWhisperConfig()
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = "bcut"
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": WhisperConfigResponse{
			Enabled:          cfg.Enabled,
			Provider:         provider,
			APIBaseURL:       cfg.APIBaseURL,
			APIKey:           maskApiKey(cfg.APIKey),
			HasApiKey:        strings.TrimSpace(cfg.APIKey) != "",
			Model:            cfg.Model,
			BinaryPath:       cfg.BinaryPath,
			Language:         cfg.Language,
			ModelPath:        cfg.ModelPath,
			Threads:          cfg.Threads,
			SkipOnNoSubtitle: cfg.SkipOnNoSubtitle,
		},
	})
}

func (h *ConfigHandler) updateWhisperConfig(c *gin.Context) {
	var req WhisperConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "Invalid request body: " + err.Error()})
		return
	}
	if req.Threads != nil && *req.Threads < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "threads 不能小于 0"})
		return
	}
	if req.Provider != nil {
		p := strings.ToLower(strings.TrimSpace(*req.Provider))
		switch p {
		case "", "bcut", "whisper_api", "whisper_cli", "none":
		default:
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "provider 仅支持 bcut、whisper_api、whisper_cli 或 none"})
			return
		}
	}
	if req.APIBaseURL != nil && strings.TrimSpace(*req.APIBaseURL) != "" {
		if err := validateServiceURL(*req.APIBaseURL, "Whisper API Base URL"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": err.Error()})
			return
		}
	}

	h.App.Config.Lock()
	if h.App.Config.WhisperConfig == nil {
		h.App.Config.WhisperConfig = &types.WhisperConfig{
			Enabled:  true,
			Provider: "bcut",
			Language: "en",
		}
	}
	prev := *h.App.Config.WhisperConfig
	cfg := h.App.Config.WhisperConfig
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
	}
	if req.Provider != nil {
		p := strings.ToLower(strings.TrimSpace(*req.Provider))
		if p == "" {
			p = "bcut"
		}
		cfg.Provider = p
	}
	if req.APIBaseURL != nil {
		cfg.APIBaseURL = strings.TrimSpace(*req.APIBaseURL)
	}
	if req.APIKey != nil {
		cfg.APIKey = strings.TrimSpace(*req.APIKey)
	}
	if req.Model != nil {
		cfg.Model = strings.TrimSpace(*req.Model)
	}
	if req.BinaryPath != nil {
		bin := strings.TrimSpace(*req.BinaryPath)
		if !isAllowedWhisperBinaryName(bin) {
			h.App.Config.Unlock()
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    400,
				"message": "出于安全限制，不能通过 API 设置自定义可执行文件路径（仅支持留空或 whisper-cli/whisper），如需自定义路径请直接编辑 config.toml",
			})
			return
		}
		cfg.BinaryPath = bin
	}
	if req.Language != nil {
		cfg.Language = strings.TrimSpace(*req.Language)
	}
	if req.ModelPath != nil {
		cfg.ModelPath = strings.TrimSpace(*req.ModelPath)
	}
	if req.Threads != nil && *req.Threads >= 0 {
		cfg.Threads = *req.Threads
	}
	if req.SkipOnNoSubtitle != nil {
		cfg.SkipOnNoSubtitle = *req.SkipOnNoSubtitle
	}

	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*cfg = prev
	}
	snap := *cfg
	h.App.Config.Unlock()

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存配置失败: " + err.Error()})
		return
	}

	provider := snap.Provider
	if provider == "" {
		provider = "bcut"
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "字幕与 ASR 配置已保存（热生效）",
		"data": WhisperConfigResponse{
			Enabled:          snap.Enabled,
			Provider:         provider,
			APIBaseURL:       snap.APIBaseURL,
			APIKey:           maskApiKey(snap.APIKey),
			HasApiKey:        strings.TrimSpace(snap.APIKey) != "",
			Model:            snap.Model,
			BinaryPath:       snap.BinaryPath,
			Language:         snap.Language,
			ModelPath:        snap.ModelPath,
			Threads:          snap.Threads,
			SkipOnNoSubtitle: snap.SkipOnNoSubtitle,
		},
	})
}

func (h *ConfigHandler) getBilibiliConfig(c *gin.Context) {
	def := types.DefaultBilibiliConfig()
	cfg := h.App.Config.GetBilibiliConfig()
	if cfg.Copyright != 1 && cfg.Copyright != 2 {
		cfg.Copyright = def.Copyright
	}
	if cfg.Tid <= 0 {
		cfg.Tid = def.Tid
	}
	if cfg.SubtitleUploadDelayMinutes < 0 {
		cfg.SubtitleUploadDelayMinutes = def.SubtitleUploadDelayMinutes
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": BilibiliConfigResponse{
			Copyright:                  cfg.Copyright,
			Source:                     cfg.Source,
			NoReprint:                  cfg.NoReprint,
			UseOriginalTitle:           cfg.UseOriginalTitle,
			UseOriginalDesc:            cfg.UseOriginalDesc,
			CustomTitleTemplate:        cfg.CustomTitleTemplate,
			CustomDescTemplate:         cfg.CustomDescTemplate,
			Tid:                        cfg.Tid,
			Dynamic:                    cfg.Dynamic,
			OpenElec:                   cfg.OpenElec,
			SelectionReserve:           cfg.SelectionReserve,
			UpSelectionReply:           cfg.UpSelectionReply,
			UpCloseReply:               cfg.UpCloseReply,
			UpCloseReward:              cfg.UpCloseReward,
			SubtitleUploadDelayMinutes: cfg.SubtitleUploadDelayMinutes,
		},
	})
}

func (h *ConfigHandler) updateBilibiliConfig(c *gin.Context) {
	var req BilibiliConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "Invalid request body: " + err.Error()})
		return
	}
	if req.Copyright != nil && *req.Copyright != 1 && *req.Copyright != 2 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "copyright 仅支持 1（自制）或 2（转载）"})
		return
	}
	if req.NoReprint != nil && *req.NoReprint != 0 && *req.NoReprint != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "no_reprint 仅支持 0 或 1"})
		return
	}
	if req.Tid != nil && *req.Tid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "tid 必须大于 0"})
		return
	}
	if req.OpenElec != nil && *req.OpenElec != 0 && *req.OpenElec != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "open_elec 仅支持 0 或 1"})
		return
	}
	if req.SelectionReserve != nil && *req.SelectionReserve < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "selection_reserve 不能小于 0"})
		return
	}
	if req.UpSelectionReply != nil && *req.UpSelectionReply != 0 && *req.UpSelectionReply != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "up_selection_reply 仅支持 0 或 1"})
		return
	}
	if req.UpCloseReply != nil && *req.UpCloseReply != 0 && *req.UpCloseReply != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "up_close_reply 仅支持 0 或 1"})
		return
	}
	if req.UpCloseReward != nil && *req.UpCloseReward != 0 && *req.UpCloseReward != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "up_close_reward 仅支持 0 或 1"})
		return
	}
	if req.SubtitleUploadDelayMinutes != nil && *req.SubtitleUploadDelayMinutes < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "subtitle_upload_delay_minutes 不能小于 0"})
		return
	}

	h.App.Config.Lock()
	if h.App.Config.BilibiliConfig == nil {
		def := types.DefaultBilibiliConfig()
		h.App.Config.BilibiliConfig = &def
	}
	prev := *h.App.Config.BilibiliConfig
	cfg := h.App.Config.BilibiliConfig
	if req.Copyright != nil && (*req.Copyright == 1 || *req.Copyright == 2) {
		cfg.Copyright = *req.Copyright
	}
	if req.Source != nil {
		cfg.Source = strings.TrimSpace(*req.Source)
	}
	if req.NoReprint != nil && (*req.NoReprint == 0 || *req.NoReprint == 1) {
		cfg.NoReprint = *req.NoReprint
	}
	if req.UseOriginalTitle != nil {
		cfg.UseOriginalTitle = *req.UseOriginalTitle
	}
	if req.UseOriginalDesc != nil {
		cfg.UseOriginalDesc = *req.UseOriginalDesc
	}
	if req.CustomTitleTemplate != nil {
		cfg.CustomTitleTemplate = *req.CustomTitleTemplate
	}
	if req.CustomDescTemplate != nil {
		cfg.CustomDescTemplate = *req.CustomDescTemplate
	}
	if req.Tid != nil && *req.Tid > 0 {
		cfg.Tid = *req.Tid
	}
	if req.Dynamic != nil {
		cfg.Dynamic = *req.Dynamic
	}
	if req.OpenElec != nil && (*req.OpenElec == 0 || *req.OpenElec == 1) {
		cfg.OpenElec = *req.OpenElec
	}
	if req.SelectionReserve != nil && *req.SelectionReserve >= 0 {
		cfg.SelectionReserve = *req.SelectionReserve
	}
	if req.UpSelectionReply != nil && (*req.UpSelectionReply == 0 || *req.UpSelectionReply == 1) {
		cfg.UpSelectionReply = *req.UpSelectionReply
	}
	if req.UpCloseReply != nil && (*req.UpCloseReply == 0 || *req.UpCloseReply == 1) {
		cfg.UpCloseReply = *req.UpCloseReply
	}
	if req.UpCloseReward != nil && (*req.UpCloseReward == 0 || *req.UpCloseReward == 1) {
		cfg.UpCloseReward = *req.UpCloseReward
	}
	if req.SubtitleUploadDelayMinutes != nil && *req.SubtitleUploadDelayMinutes >= 0 {
		cfg.SubtitleUploadDelayMinutes = *req.SubtitleUploadDelayMinutes
	}

	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*cfg = prev
	}
	snap := *cfg
	h.App.Config.Unlock()

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "B 站投稿默认配置已保存（热生效）",
		"data": BilibiliConfigResponse{
			Copyright:                  snap.Copyright,
			Source:                     snap.Source,
			NoReprint:                  snap.NoReprint,
			UseOriginalTitle:           snap.UseOriginalTitle,
			UseOriginalDesc:            snap.UseOriginalDesc,
			CustomTitleTemplate:        snap.CustomTitleTemplate,
			CustomDescTemplate:         snap.CustomDescTemplate,
			Tid:                        snap.Tid,
			Dynamic:                    snap.Dynamic,
			OpenElec:                   snap.OpenElec,
			SelectionReserve:           snap.SelectionReserve,
			UpSelectionReply:           snap.UpSelectionReply,
			UpCloseReply:               snap.UpCloseReply,
			UpCloseReward:              snap.UpCloseReward,
			SubtitleUploadDelayMinutes: snap.SubtitleUploadDelayMinutes,
		},
	})
}

func (h *ConfigHandler) listVideosForStorage() ([]model.SavedVideo, error) {
	if h == nil || h.App == nil || h.App.DB == nil {
		return nil, fmt.Errorf("数据库未初始化")
	}
	var videos []model.SavedVideo
	if err := h.App.DB.Find(&videos).Error; err != nil {
		return nil, err
	}
	return videos, nil
}

func (h *ConfigHandler) getStorageConfigAndUsage(c *gin.Context) {
	cfg := h.App.Config.GetStorageConfig()
	videos, err := h.listVideosForStorage()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询视频记录失败: " + err.Error()})
		return
	}
	usage, err := services.ScanStorageUsage(h.App.Config.FileUpDir, videos)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "扫描存储占用失败: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": gin.H{
			"config": cfg,
			"usage":  usage,
		},
	})
}

func (h *ConfigHandler) updateStorageConfig(c *gin.Context) {
	var req StorageConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请求参数错误: " + err.Error()})
		return
	}
	if req.RetentionDays != nil && *req.RetentionDays < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "retention_days 不能小于 0"})
		return
	}

	h.App.Config.Lock()
	if h.App.Config.StorageConfig == nil {
		def := types.DefaultStorageConfig()
		h.App.Config.StorageConfig = &def
	}
	prev := *h.App.Config.StorageConfig
	cfg := h.App.Config.StorageConfig
	if req.AutoCleanTempAudio != nil {
		cfg.AutoCleanTempAudio = *req.AutoCleanTempAudio
	}
	if req.AutoCleanUploadedVideo != nil {
		cfg.AutoCleanUploadedVideo = *req.AutoCleanUploadedVideo
	}
	if req.RetentionDays != nil {
		cfg.RetentionDays = *req.RetentionDays
	}
	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*cfg = prev
	}
	snap := *cfg
	h.App.Config.Unlock()

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "保存存储配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "存储与清理策略已保存（热生效）",
		"data":    snap,
	})
}

func (h *ConfigHandler) cleanupStorage(c *gin.Context) {
	var req StorageCleanupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "请求参数错误: " + err.Error()})
		return
	}
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "temp"
	}
	if scope != "temp" && scope != "uploaded_videos" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "scope 仅支持 temp 或 uploaded_videos"})
		return
	}
	targetVideoID := strings.TrimSpace(req.VideoID)
	if targetVideoID != "" && !isSafeVideoID(targetVideoID) {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 video_id"})
		return
	}

	videosBefore, err := h.listVideosForStorage()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询视频记录失败，为避免误删已中止清理: " + err.Error()})
		return
	}
	usageBefore, err := services.ScanStorageUsage(h.App.Config.FileUpDir, videosBefore)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "扫描存储目录失败: " + err.Error()})
		return
	}

	var totalRemoved int
	var totalFreed int64
	var skippedVideos []string

	for _, item := range usageBefore.Items {
		if targetVideoID != "" && item.VideoID != targetVideoID {
			continue
		}
		if scope == "temp" {
			if !item.CanCleanTemp {
				if item.TempBytes > 0 {
					skippedVideos = append(skippedVideos, item.VideoID)
				}
				continue
			}
			rm, freed, cleanErr := services.CleanTempArtifacts(item.Dir)
			if cleanErr != nil {
				skippedVideos = append(skippedVideos, item.VideoID)
				continue
			}
			totalRemoved += rm
			totalFreed += freed
		} else {
			if !item.CanCleanVideo {
				if item.VideoBytes > 0 {
					skippedVideos = append(skippedVideos, item.VideoID)
				}
				continue
			}
			rm, freed, cleanErr := services.CleanVideoFiles(item.Dir)
			if cleanErr != nil {
				skippedVideos = append(skippedVideos, item.VideoID)
				continue
			}
			totalRemoved += rm
			totalFreed += freed
		}
	}

	var usageAfter *services.StorageUsageReport
	if videosAfter, listErr := h.listVideosForStorage(); listErr == nil {
		usageAfter, _ = services.ScanStorageUsage(h.App.Config.FileUpDir, videosAfter)
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": fmt.Sprintf("清理完成：删除 %d 个文件，释放 %.2f MB", totalRemoved, float64(totalFreed)/(1024*1024)),
		"data": gin.H{
			"removed_files":  totalRemoved,
			"freed_bytes":    totalFreed,
			"skipped_videos": skippedVideos,
			"usage":          usageAfter,
		},
	})
}

type RuntimeToolStatus struct {
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
}

type RuntimeStatusResponse struct {
	YtDlp          RuntimeToolStatus            `json:"yt_dlp"`
	FFmpeg         RuntimeToolStatus            `json:"ffmpeg"`
	Node           RuntimeToolStatus            `json:"node"`
	Proxy          ProxyConfigResponse          `json:"proxy"`
	YouTubeCookies YouTubeCookiesStatusResponse `json:"youtube_cookies"`
	AutoUpload     bool                         `json:"auto_upload"`
}

func (h *ConfigHandler) getRuntimeStatus(c *gin.Context) {
	var ytDlpDir string
	if h.App != nil && h.App.Config != nil {
		h.App.Config.RLock()
		ytDlpDir = h.App.Config.YtDlpPath
		h.App.Config.RUnlock()
	}

	var ytDlpStatus RuntimeToolStatus
	manager := utils.NewYtDlpManager(h.App.Logger, ytDlpDir)
	if manager.IsInstalled() {
		ytDlpStatus.Installed = true
		ytDlpStatus.Path = utils.NormalizeExecutablePath(manager.GetBinaryPath())
		if ver, err := manager.GetVersion(); err == nil {
			ytDlpStatus.Version = ver
		}
	}

	var ffmpegStatus RuntimeToolStatus
	if p, err := exec.LookPath("ffmpeg"); err == nil && p != "" {
		ffmpegStatus.Installed = true
		ffmpegStatus.Path = utils.NormalizeExecutablePath(p)
	}

	var nodeStatus RuntimeToolStatus
	if p, err := exec.LookPath("node"); err == nil && p != "" {
		nodeStatus.Installed = true
		nodeStatus.Path = utils.NormalizeExecutablePath(p)
	}

	proxyCfg := h.App.Config.GetProxyConfig()
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": RuntimeStatusResponse{
			YtDlp:  ytDlpStatus,
			FFmpeg: ffmpegStatus,
			Node:   nodeStatus,
			Proxy: ProxyConfigResponse{
				UseProxy:  proxyCfg.UseProxy,
				ProxyHost: proxyCfg.ProxyHost,
			},
			YouTubeCookies: h.buildYouTubeCookiesStatus(),
			AutoUpload:     h.App.Config.IsAutoUpload(),
		},
	})
}
