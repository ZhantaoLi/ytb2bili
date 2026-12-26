package handler

import (
	"net/http"
	"strings"

	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"

	"github.com/gin-gonic/gin"
)

type ConfigHandler struct {
	BaseHandler
}

func NewConfigHandler(app *core.AppServer) *ConfigHandler {
	return &ConfigHandler{
		BaseHandler: BaseHandler{App: app},
	}
}

// RegisterRoutes 注册配置相关路由
func (h *ConfigHandler) RegisterRoutes(server *core.AppServer) {
	api := server.Engine.Group("/api/v1")

	config := api.Group("/config")
	{
		config.GET("/deepseek", h.getDeepSeekConfig)
		config.PUT("/deepseek", h.updateDeepSeekConfig)
		config.GET("/openai", h.getOpenAIConfig)
		config.PUT("/openai", h.updateOpenAIConfig)
		config.GET("/deeplx", h.getDeepLXConfig)
		config.PUT("/deeplx", h.updateDeepLXConfig)
		config.GET("/gemini", h.getGeminiConfig)
		config.PUT("/gemini", h.updateGeminiConfig)
		config.GET("/whisper", h.getWhisperConfig)
		config.PUT("/whisper", h.updateWhisperConfig)
		config.GET("/bilibili", h.getBilibiliConfig)
		config.PUT("/bilibili", h.updateBilibiliConfig)
		config.GET("/proxy", h.getProxyConfig)
		config.PUT("/proxy", h.updateProxyConfig)
		config.POST("/proxy/test", h.testProxyConfig)
		config.GET("/auto-upload", h.getAutoUploadConfig)
		config.PUT("/auto-upload", h.updateAutoUploadConfig)
		config.GET("/youtube-cookies", h.getYouTubeCookiesStatus)
		config.PUT("/youtube-cookies", h.updateYouTubeCookies)
		config.PUT("/youtube-cookies/fallback", h.updateCookieFallbackBrowser)
		config.DELETE("/youtube-cookies", h.deleteYouTubeCookies)
		config.GET("/storage", h.getStorageConfigAndUsage)
		config.PUT("/storage", h.updateStorageConfig)
		config.POST("/storage/cleanup", h.cleanupStorage)
		config.GET("/runtime-status", h.getRuntimeStatus)
	}
}

// AutoUploadConfigRequest 自动上传配置请求
type AutoUploadConfigRequest struct {
	Enabled *bool `json:"enabled,omitempty"` // 是否启用自动上传
}

// AutoUploadConfigResponse 自动上传配置响应
type AutoUploadConfigResponse struct {
	Enabled bool `json:"enabled"`
}

// getAutoUploadConfig 获取自动上传开关状态
func (h *ConfigHandler) getAutoUploadConfig(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data":    AutoUploadConfigResponse{Enabled: h.App.Config.IsAutoUpload()},
	})
}

// updateAutoUploadConfig 更新自动上传开关（热生效，无需重启）
func (h *ConfigHandler) updateAutoUploadConfig(c *gin.Context) {
	var req AutoUploadConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误，需要提供 enabled 字段",
		})
		return
	}

	h.App.Config.Lock()
	prev := h.App.Config.AutoUpload
	h.App.Config.AutoUpload = *req.Enabled
	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		h.App.Config.AutoUpload = prev
	}
	enabled := h.App.Config.AutoUpload
	h.App.Config.Unlock()

	if err != nil {
		h.App.Logger.Errorf("保存自动上传配置失败: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "保存配置失败: " + err.Error(),
		})
		return
	}

	h.App.Logger.Infof("✅ 自动上传开关已更新为: %v（已热生效）", enabled)
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data":    AutoUploadConfigResponse{Enabled: enabled},
	})
}

// DeepSeekConfigRequest DeepSeek配置请求
type DeepSeekConfigRequest struct {
	Enabled   *bool   `json:"enabled,omitempty"`    // 是否启用（可选）
	ApiKey    *string `json:"api_key,omitempty"`    // API Key（可选）
	Model     *string `json:"model,omitempty"`      // 模型（可选）
	Endpoint  *string `json:"endpoint,omitempty"`   // 端点（可选）
	Timeout   *int    `json:"timeout,omitempty"`    // 超时时间（可选）
	MaxTokens *int    `json:"max_tokens,omitempty"` // 最大Token数（可选）
}

// DeepSeekConfigResponse DeepSeek配置响应
type DeepSeekConfigResponse struct {
	Enabled   bool   `json:"enabled"`
	ApiKey    string `json:"api_key"` // 为了安全只返回部分字符
	HasApiKey bool   `json:"has_api_key"`
	Model     string `json:"model"`
	Endpoint  string `json:"endpoint"`
	Timeout   int    `json:"timeout"`
	MaxTokens int    `json:"max_tokens"`
}

// ProxyConfigRequest 代理配置请求
type ProxyConfigRequest struct {
	UseProxy  *bool   `json:"useProxy,omitempty"`  // 是否使用代理（可选）
	ProxyHost *string `json:"proxyHost,omitempty"` // 代理地址（可选）
}

// ProxyConfigResponse 代理配置响应
type ProxyConfigResponse struct {
	UseProxy  bool   `json:"useProxy"`  // 是否使用代理
	ProxyHost string `json:"proxyHost"` // 代理地址
}

// getDeepSeekConfig 获取DeepSeek配置
func (h *ConfigHandler) getDeepSeekConfig(c *gin.Context) {
	h.App.Config.RLock()
	var cfgCopy types.DeepSeekTransConfig
	hasConfig := h.App.Config.DeepSeekTransConfig != nil
	if hasConfig {
		cfgCopy = *h.App.Config.DeepSeekTransConfig
	}
	h.App.Config.RUnlock()

	if !hasConfig {
		c.JSON(http.StatusOK, gin.H{
			"code":    200,
			"message": "success",
			"data": DeepSeekConfigResponse{
				Enabled:   false,
				ApiKey:    "",
				Model:     "deepseek-chat",
				Endpoint:  "https://api.deepseek.com",
				Timeout:   60,
				MaxTokens: 4000,
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": DeepSeekConfigResponse{
			Enabled:   cfgCopy.Enabled,
			ApiKey:    maskApiKey(cfgCopy.ApiKey),
			HasApiKey: cfgCopy.ApiKey != "",
			Model:     cfgCopy.Model,
			Endpoint:  cfgCopy.Endpoint,
			Timeout:   cfgCopy.Timeout,
			MaxTokens: cfgCopy.MaxTokens,
		},
	})
}

// updateDeepSeekConfig 更新DeepSeek配置
func (h *ConfigHandler) updateDeepSeekConfig(c *gin.Context) {
	var req DeepSeekConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "Invalid request body: " + err.Error(),
		})
		return
	}
	if req.Endpoint != nil {
		if err := validateServiceURL(*req.Endpoint, "DeepSeek endpoint"); err != nil {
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

	h.App.Config.Lock()
	// 确保配置对象存在
	if h.App.Config.DeepSeekTransConfig == nil {
		h.App.Config.DeepSeekTransConfig = &types.DeepSeekTransConfig{
			Enabled:   false,
			ApiKey:    "",
			Model:     "deepseek-chat",
			Endpoint:  "https://api.deepseek.com",
			Timeout:   60,
			MaxTokens: 4000,
		}
	}

	prev := *h.App.Config.DeepSeekTransConfig
	config := h.App.Config.DeepSeekTransConfig

	// 更新配置字段（只更新提供的字段）
	if req.Enabled != nil {
		config.Enabled = *req.Enabled
		h.App.Logger.Infof("Updated DeepSeek enabled: %v", config.Enabled)
	}

	if req.ApiKey != nil {
		config.ApiKey = *req.ApiKey
		h.App.Logger.Infof("Updated DeepSeek API Key: %s", maskApiKey(*req.ApiKey))
	}

	if req.Model != nil {
		config.Model = strings.TrimSpace(*req.Model)
		h.App.Logger.Infof("Updated DeepSeek model: %s", config.Model)
	}

	if req.Endpoint != nil {
		config.Endpoint = strings.TrimSpace(*req.Endpoint)
		h.App.Logger.Infof("Updated DeepSeek endpoint: %s", config.Endpoint)
	}

	if req.Timeout != nil {
		config.Timeout = *req.Timeout
		h.App.Logger.Infof("Updated DeepSeek timeout: %d", config.Timeout)
	}

	if req.MaxTokens != nil {
		config.MaxTokens = *req.MaxTokens
		h.App.Logger.Infof("Updated DeepSeek max_tokens: %d", config.MaxTokens)
	}

	// 保存配置到文件，失败则回滚内存状态
	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*config = prev
	}
	snapshot := *config
	h.App.Config.Unlock()

	if err != nil {
		h.App.Logger.Errorf("Failed to save config: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Failed to save configuration: " + err.Error(),
		})
		return
	}

	h.App.Logger.Info("✅ DeepSeek configuration updated and applied successfully (no restart required)")

	// 返回成功响应
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "Configuration updated and applied successfully (no restart required)",
		"data": DeepSeekConfigResponse{
			Enabled:   snapshot.Enabled,
			ApiKey:    maskApiKey(snapshot.ApiKey),
			HasApiKey: snapshot.ApiKey != "",
			Model:     snapshot.Model,
			Endpoint:  snapshot.Endpoint,
			Timeout:   snapshot.Timeout,
			MaxTokens: snapshot.MaxTokens,
		},
	})
}

// getProxyConfig 获取代理配置
func (h *ConfigHandler) getProxyConfig(c *gin.Context) {
	h.App.Config.RLock()
	var proxyCopy types.ProxyConfig
	hasProxy := h.App.Config.ProxyConfig != nil
	if hasProxy {
		proxyCopy = *h.App.Config.ProxyConfig
	}
	h.App.Config.RUnlock()

	if !hasProxy {
		c.JSON(http.StatusOK, gin.H{
			"code":    200,
			"message": "success",
			"data": ProxyConfigResponse{
				UseProxy:  false,
				ProxyHost: "",
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "success",
		"data": ProxyConfigResponse{
			UseProxy:  proxyCopy.UseProxy,
			ProxyHost: proxyCopy.ProxyHost,
		},
	})
}

// updateProxyConfig 更新代理配置
func (h *ConfigHandler) updateProxyConfig(c *gin.Context) {
	var req ProxyConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "Invalid request body: " + err.Error(),
		})
		return
	}

	if req.ProxyHost != nil {
		if err := validateProxyURL(*req.ProxyHost); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"code":    400,
				"message": err.Error(),
			})
			return
		}
	}

	h.App.Config.Lock()
	// 确保配置对象存在
	if h.App.Config.ProxyConfig == nil {
		h.App.Config.ProxyConfig = &types.ProxyConfig{
			UseProxy:  false,
			ProxyHost: "",
		}
	}

	prev := *h.App.Config.ProxyConfig
	config := h.App.Config.ProxyConfig

	// 更新配置字段（只更新提供的字段）
	if req.UseProxy != nil {
		config.UseProxy = *req.UseProxy
		h.App.Logger.Infof("Updated proxy enabled: %v", config.UseProxy)
	}

	if req.ProxyHost != nil {
		config.ProxyHost = strings.TrimSpace(*req.ProxyHost)
		h.App.Logger.Infof("Updated proxy host: %s", config.ProxyHost)
	}

	// 保存配置到文件，失败则回滚内存状态
	err := types.SaveConfigLocked(h.App.Config)
	if err != nil {
		*config = prev
	}
	snapshot := *config
	h.App.Config.Unlock()

	if err != nil {
		h.App.Logger.Errorf("Failed to save config: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "Failed to save configuration: " + err.Error(),
		})
		return
	}

	h.App.Logger.Info("✅ Proxy configuration updated and applied successfully (no restart required)")

	// 返回成功响应
	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "Configuration updated and applied successfully (no restart required)",
		"data": ProxyConfigResponse{
			UseProxy:  snapshot.UseProxy,
			ProxyHost: snapshot.ProxyHost,
		},
	})
}

// maskApiKey 隐藏API Key的敏感信息
func maskApiKey(apiKey string) string {
	if apiKey == "" {
		return ""
	}
	if len(apiKey) > 10 {
		return apiKey[:6] + "..." + apiKey[len(apiKey)-4:]
	}
	return "***"
}
