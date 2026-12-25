package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/gin-gonic/gin"
)

const maxCookieUploadBytes = 512 * 1024

var youtubeKeyAuthCookies = map[string]bool{
	"SID":            true,
	"HSID":           true,
	"SSID":           true,
	"APISID":         true,
	"SAPISID":        true,
	"__Secure-1PSID": true,
	"__Secure-3PSID": true,
	"LOGIN_INFO":     true,
}

type YouTubeCookiesStatusResponse struct {
	Exists           bool     `json:"exists"`
	Path             string   `json:"path"`
	TargetPath       string   `json:"target_path"`
	Source           string   `json:"source"`
	Format           string   `json:"format"`
	CookieCount      int      `json:"cookie_count"`
	HasAuthCookies   bool     `json:"has_auth_cookies"`
	AuthCookieNames  []string `json:"auth_cookie_names"`
	UpdatedAt        string   `json:"updated_at,omitempty"`
	SizeBytes        int64    `json:"size_bytes"`
	PriorityOverride bool     `json:"priority_override"`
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
	Enabled   *bool   `json:"enabled,omitempty"`
	Language  *string `json:"language,omitempty"`
	ModelPath *string `json:"model_path,omitempty"`
	Threads   *int    `json:"threads,omitempty"`
}

type WhisperConfigResponse struct {
	Enabled   bool   `json:"enabled"`
	Language  string `json:"language"`
	ModelPath string `json:"model_path"`
	Threads   int    `json:"threads"`
}

type BilibiliConfigRequest struct {
	Copyright           *int    `json:"copyright,omitempty"`
	Source              *string `json:"source,omitempty"`
	NoReprint           *int    `json:"no_reprint,omitempty"`
	UseOriginalTitle    *bool   `json:"use_original_title,omitempty"`
	UseOriginalDesc     *bool   `json:"use_original_desc,omitempty"`
	CustomTitleTemplate *string `json:"custom_title_template,omitempty"`
	CustomDescTemplate  *string `json:"custom_desc_template,omitempty"`
	Tid                 *int    `json:"tid,omitempty"`
	Dynamic             *string `json:"dynamic,omitempty"`
	OpenElec            *int    `json:"open_elec,omitempty"`
	SelectionReserve    *int64  `json:"selection_reserve,omitempty"`
	UpSelectionReply    *int    `json:"up_selection_reply,omitempty"`
	UpCloseReply        *int    `json:"up_close_reply,omitempty"`
	UpCloseReward       *int    `json:"up_close_reward,omitempty"`
}

type BilibiliConfigResponse struct {
	Copyright           int    `json:"copyright"`
	Source              string `json:"source"`
	NoReprint           int    `json:"no_reprint"`
	UseOriginalTitle    bool   `json:"use_original_title"`
	UseOriginalDesc     bool   `json:"use_original_desc"`
	CustomTitleTemplate string `json:"custom_title_template"`
	CustomDescTemplate  string `json:"custom_desc_template"`
	Tid                 int    `json:"tid"`
	Dynamic             string `json:"dynamic"`
	OpenElec            int    `json:"open_elec"`
	SelectionReserve    int64  `json:"selection_reserve"`
	UpSelectionReply    int    `json:"up_selection_reply"`
	UpCloseReply        int    `json:"up_close_reply"`
	UpCloseReward       int    `json:"up_close_reward"`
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
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "empty", 0, []string{}
	}

	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	authSet := map[string]bool{}
	netscapeRows := 0
	hasNetscapeHeader := false

	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "# Netscape HTTP Cookie File") || strings.HasPrefix(s, "# HTTP Cookie File") {
			hasNetscapeHeader = true
			continue
		}
		if strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "#HttpOnly_") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) == 7 {
			netscapeRows++
			name := strings.TrimSpace(parts[5])
			if youtubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
	}

	if netscapeRows > 0 && (hasNetscapeHeader || len(lines) > 1 || netscapeRows == 1) {
		names := make([]string, 0, len(authSet))
		for k := range authSet {
			names = append(names, k)
		}
		sort.Strings(names)
		return "netscape", netscapeRows, names
	}

	// Fallback check: single-line HTTP Cookie header format
	header := trimmed
	if len(header) >= 7 && strings.EqualFold(header[:7], "cookie:") {
		header = strings.TrimSpace(header[7:])
	}
	if !strings.Contains(header, "\n") && strings.Contains(header, "=") {
		for _, part := range strings.Split(header, ";") {
			part = strings.TrimSpace(part)
			eq := strings.IndexByte(part, '=')
			if eq <= 0 {
				continue
			}
			name := strings.TrimSpace(part[:eq])
			if name == "" {
				continue
			}
			count++
			if youtubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
		if count > 0 {
			names := make([]string, 0, len(authSet))
			for k := range authSet {
				names = append(names, k)
			}
			sort.Strings(names)
			return "header", count, names
		}
	}

	return "invalid", 0, []string{}
}

func normalizeCookiesToNetscape(raw string, now time.Time) (normalized string, count int, format string, authNames []string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, "empty", nil, fmt.Errorf("cookies 内容不能为空")
	}

	detectedFormat, _, _ := inspectCookiesContent(trimmed)
	authSet := map[string]bool{}

	switch detectedFormat {
	case "netscape":
		var out []string
		out = append(out, "# Netscape HTTP Cookie File")
		for _, line := range strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n") {
			s := strings.TrimSpace(line)
			if s == "" {
				continue
			}
			if strings.HasPrefix(s, "# Netscape HTTP Cookie File") || strings.HasPrefix(s, "# HTTP Cookie File") {
				continue
			}
			if strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "#HttpOnly_") {
				continue
			}
			parts := strings.Split(line, "\t")
			if len(parts) != 7 {
				continue
			}
			out = append(out, line)
			count++
			name := strings.TrimSpace(parts[5])
			if youtubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
		if count == 0 {
			return "", 0, "invalid", nil, fmt.Errorf("未解析到有效的 Netscape cookie 行")
		}
		normalized = strings.Join(out, "\n") + "\n"

	case "header":
		header := trimmed
		if len(header) >= 7 && strings.EqualFold(header[:7], "cookie:") {
			header = strings.TrimSpace(header[7:])
		}
		exp := fmt.Sprintf("%d", now.Add(30*24*time.Hour).Unix())
		var out []string
		out = append(out, "# Netscape HTTP Cookie File")
		for _, part := range strings.Split(header, ";") {
			part = strings.TrimSpace(part)
			eq := strings.IndexByte(part, '=')
			if eq <= 0 {
				continue
			}
			name := strings.TrimSpace(part[:eq])
			val := strings.TrimSpace(part[eq+1:])
			if name == "" || strings.ContainsAny(name, "\t\r\n") || strings.ContainsAny(val, "\t\r\n") {
				continue
			}
			secure := "FALSE"
			if strings.HasPrefix(name, "__Secure-") ||
				strings.HasPrefix(name, "__Host-") ||
				name == "SSID" || name == "SAPISID" || name == "LOGIN_INFO" || name == "PREF" ||
				strings.Contains(name, "PSID") {
				secure = "TRUE"
			}
			domain := ".youtube.com"
			includeSubdomains := "TRUE"
			if strings.HasPrefix(name, "__Host-") {
				domain = "www.youtube.com"
				includeSubdomains = "FALSE"
			}
			out = append(out, strings.Join([]string{domain, includeSubdomains, "/", secure, exp, name, val}, "\t"))
			count++
			if youtubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
		if count == 0 {
			return "", 0, "invalid", nil, fmt.Errorf("未解析到有效的 Cookie 键值对")
		}
		normalized = strings.Join(out, "\n") + "\n"

	default:
		return "", 0, detectedFormat, nil, fmt.Errorf("无法识别 cookies 格式，请粘贴 Netscape 7 列格式或单行 Cookie 请求头")
	}

	authNames = make([]string, 0, len(authSet))
	for k := range authSet {
		authNames = append(authNames, k)
	}
	sort.Strings(authNames)
	return normalized, count, detectedFormat, authNames, nil
}

func (h *ConfigHandler) buildYouTubeCookiesStatus() YouTubeCookiesStatusResponse {
	targetPath := filepath.Join(h.configDir(), "cookies.txt")
	activePath, source, priorityOverride := h.activeCookiesFile()

	resp := YouTubeCookiesStatusResponse{
		Exists:           false,
		Path:             "",
		TargetPath:       targetPath,
		Source:           source,
		Format:           "none",
		AuthCookieNames:  []string{},
		PriorityOverride: priorityOverride,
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
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "创建配置目录失败: " + err.Error(),
		})
		return
	}
	targetPath := filepath.Join(targetDir, "cookies.txt")

	tmpFile, err := os.CreateTemp(targetDir, "cookies-*.tmp")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "创建临时文件失败: " + err.Error(),
		})
		return
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.WriteString(normalized); err != nil {
		_ = tmpFile.Close()
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "写入 cookies 失败: " + err.Error(),
		})
		return
	}
	if err := tmpFile.Close(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "关闭临时文件失败: " + err.Error(),
		})
		return
	}
	if err := os.Chmod(tmpPath, 0600); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "设置文件权限失败: " + err.Error(),
		})
		return
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "保存 cookies.txt 失败: " + err.Error(),
		})
		return
	}
	cleanupTmp = false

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
	return nil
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
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		},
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

	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"code":    200,
			"message": "测试完成",
			"data": ProxyTestResponse{
				Reachable: false,
				ProxyHost: proxyHost,
				LatencyMs: latencyMs,
				Error:     err.Error(),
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
			ProxyHost:  proxyHost,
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

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": WhisperConfigResponse{
			Enabled:   cfg.Enabled,
			Language:  cfg.Language,
			ModelPath: cfg.ModelPath,
			Threads:   cfg.Threads,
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

	h.App.Config.Lock()
	if h.App.Config.WhisperConfig == nil {
		h.App.Config.WhisperConfig = &types.WhisperConfig{
			Enabled:  true,
			Language: "en",
		}
	}
	prev := *h.App.Config.WhisperConfig
	cfg := h.App.Config.WhisperConfig
	if req.Enabled != nil {
		cfg.Enabled = *req.Enabled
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
		"message": "字幕分支配置已保存（热生效）",
		"data": WhisperConfigResponse{
			Enabled:   snap.Enabled,
			Language:  snap.Language,
			ModelPath: snap.ModelPath,
			Threads:   snap.Threads,
		},
	})
}

func (h *ConfigHandler) getBilibiliConfig(c *gin.Context) {
	cfg := h.App.Config.GetBilibiliConfig()
	if cfg.Copyright == 0 && cfg.Tid == 0 && cfg.Dynamic == "" {
		cfg = types.BilibiliConfig{
			Copyright:     1,
			NoReprint:     1,
			Tid:           122,
			Dynamic:       "发布了新视频！",
			UpCloseReward: 1,
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": BilibiliConfigResponse{
			Copyright:           cfg.Copyright,
			Source:              cfg.Source,
			NoReprint:           cfg.NoReprint,
			UseOriginalTitle:    cfg.UseOriginalTitle,
			UseOriginalDesc:     cfg.UseOriginalDesc,
			CustomTitleTemplate: cfg.CustomTitleTemplate,
			CustomDescTemplate:  cfg.CustomDescTemplate,
			Tid:                 cfg.Tid,
			Dynamic:             cfg.Dynamic,
			OpenElec:            cfg.OpenElec,
			SelectionReserve:    cfg.SelectionReserve,
			UpSelectionReply:    cfg.UpSelectionReply,
			UpCloseReply:        cfg.UpCloseReply,
			UpCloseReward:       cfg.UpCloseReward,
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

	h.App.Config.Lock()
	if h.App.Config.BilibiliConfig == nil {
		h.App.Config.BilibiliConfig = &types.BilibiliConfig{
			Copyright:     1,
			NoReprint:     1,
			Tid:           122,
			Dynamic:       "发布了新视频！",
			UpCloseReward: 1,
		}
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
			Copyright:           snap.Copyright,
			Source:              snap.Source,
			NoReprint:           snap.NoReprint,
			UseOriginalTitle:    snap.UseOriginalTitle,
			UseOriginalDesc:     snap.UseOriginalDesc,
			CustomTitleTemplate: snap.CustomTitleTemplate,
			CustomDescTemplate:  snap.CustomDescTemplate,
			Tid:                 snap.Tid,
			Dynamic:             snap.Dynamic,
			OpenElec:            snap.OpenElec,
			SelectionReserve:    snap.SelectionReserve,
			UpSelectionReply:    snap.UpSelectionReply,
			UpCloseReply:        snap.UpCloseReply,
			UpCloseReward:       snap.UpCloseReward,
		},
	})
}
