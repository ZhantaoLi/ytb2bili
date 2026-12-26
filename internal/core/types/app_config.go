package types

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/BurntSushi/toml"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
)

// AppConfig 应用程序配置
type AppConfig struct {
	mu          sync.RWMutex  `toml:"-"`
	Path        string        `toml:"-"`
	Listen      string        `toml:"listen"`
	Environment string        `toml:"environment"`
	Debug       bool          `toml:"debug"`
	Database    Database      `toml:"database"`
	Auth        AuthConfig    `toml:"auth"`
	AppAuth     AppAuthConfig `toml:"app_auth"` // 应用启动认证配置
	APIAuth     APIAuthConfig `toml:"api_auth"` // API请求认证配置（go-auth）
	FileUpDir             string        `toml:"fileUpDir"`
	DataPath              string        `toml:"data_path"`               // 数据存储路径（用于 cookies 等）
	YtDlpPath             string        `toml:"yt_dlp_path"`             // yt-dlp 安装路径
	CookieFallbackBrowser string        `toml:"cookie_fallback_browser"` // 无 cookies.txt 时的浏览器回退策略: auto/none/chrome/edge/firefox/chromium
	AutoUpload            bool          `toml:"auto_upload"`             // 是否自动上传准备就绪的视频到Bilibili（false=仅准备到就绪态，需手动上传）

	PrimaryAIService       string                  `toml:"primary_ai_service"`     // 首选AI服务提供商
	TenCosConfig           *TencentCosConfig       `toml:"TenCosConfig"`           // 腾讯云 COS 存储配置
	OpenAICompatibleConfig *OpenAICompatibleConfig `toml:"OpenAICompatibleConfig"` // OpenAI兼容API配置
	DeepLXConfig           *DeepLXConfig           `toml:"DeepLXConfig"`           // DeepLX 翻译配置
	BaiduTransConfig       *BaiduTransConfig       `toml:"BaiduTransConfig"`       // 百度翻译服务配置
	DeepSeekTransConfig    *DeepSeekTransConfig    `toml:"DeepSeekTransConfig"`    // DeepSeek翻译服务配置
	GeminiConfig           *GeminiConfig           `toml:"GeminiConfig"`           // Gemini多模态服务配置
	TranslatorConfig       *TranslatorConfig       `toml:"TranslatorConfig"`       // 翻译器总配置
	ProxyConfig            *ProxyConfig            `toml:"ProxyConfig"`            // 代理配置
	AnalyticsConfig        *AnalyticsConfig        `toml:"AnalyticsConfig"`        // 数据分析配置
	BilibiliConfig         *BilibiliConfig         `toml:"BilibiliConfig"`         // Bilibili上传配置
	WhisperConfig          *WhisperConfig          `toml:"WhisperConfig"`          // Whisper 语音识别配置
	StorageConfig          *StorageConfig          `toml:"StorageConfig"`          // 存储与临时文件清理配置
}

// BilibiliConfig Bilibili上传配置
type BilibiliConfig struct {
	Copyright           int    `toml:"copyright"`             // 1=自制, 2=转载
	Source              string `toml:"source"`                // 转载来源（当 Copyright=2 时必填）
	NoReprint           int    `toml:"no_reprint"`            // 0=允许转载, 1=禁止转载
	UseOriginalTitle    bool   `toml:"use_original_title"`    // true=使用原视频标题, false=使用AI生成标题
	UseOriginalDesc     bool   `toml:"use_original_desc"`     // true=使用原视频描述, false=使用AI生成描述
	CustomTitleTemplate string `toml:"custom_title_template"` // 自定义标题模板，支持变量: {original_title}, {ai_title}
	CustomDescTemplate  string `toml:"custom_desc_template"`  // 自定义描述模板，支持变量: {original_desc}, {ai_desc}

	// 新增配置项
	Tid              int    `toml:"tid"`                // 分区ID（默认122，可自定义）
	Dynamic          string `toml:"dynamic"`            // 动态文本（默认"发布了新视频！"）
	OpenElec         int    `toml:"open_elec"`          // 是否开启充电面板 0=关闭, 1=开启
	SelectionReserve int64  `toml:"selection_reserve"`  // 参与活动ID（0表示不参与）
	UpSelectionReply           int    `toml:"up_selection_reply"`            // 是否展示推荐评论 0=关闭, 1=开启
	UpCloseReply               int    `toml:"up_close_reply"`                // 是否关闭评论 0=开启评论, 1=关闭评论
	UpCloseReward              int    `toml:"up_close_reward"`               // 是否关闭打赏 0=开启, 1=关闭
	SubtitleUploadDelayMinutes int    `toml:"subtitle_upload_delay_minutes"` // 视频上传后自动上传字幕的延迟分钟数（默认60，0表示尽快上传）
}

type TencentCosConfig struct {
	Enabled      bool   `toml:"enabled"` // 是否启用腾讯云 COS 存储
	CosBucketURL string `toml:"cos_bucket_url"`
	CosSecretId  string `toml:"cos_secret_id"`
	CosSecretKey string `toml:"cos_secret_key"`
	CosRegion    string `toml:"cos_region"`
	CosBucket    string `toml:"cos_bucket"`
	SubAppId     string `toml:"sub_app_id"`
	CosUrL       string `toml:"cos_url"`
}

// Database 数据库配置
type Database struct {
	Type     string `toml:"type"`     // postgres, mysql, sqlite
	Host     string `toml:"host"`     // 对于 sqlite，这是数据库文件路径
	Port     int    `toml:"port"`     // sqlite 不需要
	Username string `toml:"username"` // sqlite 不需要
	Password string `toml:"password"` // sqlite 不需要
	Database string `toml:"database"` // 对于 sqlite，这是文件名
	SSLMode  string `toml:"ssl_mode"` // sqlite 不需要
	Timezone string `toml:"timezone"`
}

// AuthConfig 认证配置
type AuthConfig struct {
	JWTSecret     string `toml:"jwt_secret"`
	JWTExpiration int    `toml:"jwt_expiration"` // 小时
	SessionSecret string `toml:"session_secret"`
}

// AppAuthConfig 应用启动认证配置
type AppAuthConfig struct {
	Enabled       bool   `toml:"enabled"`        // 是否启用应用认证
	APIURL        string `toml:"api_url"`        // 认证API地址
	AppID         string `toml:"app_id"`         // 应用ID
	AppSecret     string `toml:"app_secret"`     // 应用密钥
	CheckInterval int    `toml:"check_interval"` // 定期检查间隔（分钟），0表示只在启动时检查
	SkipOnError   bool   `toml:"skip_on_error"`  // 认证失败时是否跳过（开发环境可设置为true）
}

// APIAuthConfig API请求认证配置（使用go-auth进行签名验证）
type APIAuthConfig struct {
	AppID             string `toml:"app_id"`              // 应用ID
	AppSecret         string `toml:"app_secret"`          // 应用密钥
	CookiesDecryptKey string `toml:"cookies_decrypt_key"` // Cookies 解密密钥
}

// GetDSN 获取数据库连接字符串
func (d Database) GetDSN() string {
	switch d.Type {
	case "postgres", "postgresql":
		return fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%d sslmode=%s TimeZone=%s",
			d.Host, d.Username, d.Password, d.Database, d.Port, d.SSLMode, d.Timezone)
	case "mysql":
		return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=True&loc=Local",
			d.Username, d.Password, d.Host, d.Port, d.Database)
	case "sqlite", "sqlite3":
		// SQLite 数据库文件路径
		if d.Host != "" {
			// 如果指定了 host，使用 host 作为完整路径
			return d.Host
		}
		// 否则使用 database 作为文件名，存储在当前目录
		if d.Database == "" {
			d.Database = filepath.Join("data", "ytb2bili.db")
		}
		return d.Database
	default:
		return ""
	}
}

// BaiduTransConfig 百度翻译服务配置
type BaiduTransConfig struct {
	Enabled   bool   `toml:"enabled"`    // 是否启用翻译服务
	AppId     string `toml:"app_id"`     // 百度翻译AppID
	SecretKey string `toml:"secret_key"` // 百度翻译密钥
	Endpoint  string `toml:"endpoint"`   // API端点
}

// DeepSeekTransConfig DeepSeek翻译服务配置
type DeepSeekTransConfig struct {
	Enabled   bool   `toml:"enabled"`    // 是否启用翻译服务
	ApiKey    string `toml:"api_key"`    // DeepSeek API密钥
	Model     string `toml:"models"`     // 使用的模型，默认为 deepseek-chat
	Endpoint  string `toml:"endpoint"`   // API端点，默认为 https://api.deepseek.com
	Timeout   int    `toml:"timeout"`    // 超时时间（秒）
	MaxTokens int    `toml:"max_tokens"` // 最大token数
}

// DeepLXConfig DeepLX 翻译服务配置
type DeepLXConfig struct {
	Enabled    bool   `toml:"enabled"`     // 是否启用 DeepLX 翻译
	Endpoint   string `toml:"endpoint"`    // DeepLX /translate 完整端点
	SourceLang string `toml:"source_lang"` // 源语言，默认 EN
	TargetLang string `toml:"target_lang"` // 目标语言，默认 ZH
	Timeout    int    `toml:"timeout"`     // 超时时间（秒）
}

// GeminiConfig Gemini多模态服务配置
type GeminiConfig struct {
	Enabled           bool   `toml:"enabled"`             // 是否启用Gemini服务
	ApiKey            string `toml:"api_key"`             // Google AI API密钥
	Model             string `toml:"model"`               // 使用的模型，默认为 gemini-1.5-pro
	Timeout           int    `toml:"timeout"`             // 超时时间（秒）
	MaxTokens         int    `toml:"max_tokens"`          // 最大输出token数
	UseForMetadata    bool   `toml:"use_for_metadata"`    // 是否使用Gemini生成元数据（优先于DeepSeek）
	AnalyzeVideo      bool   `toml:"analyze_video"`       // 是否分析视频文件（true=多模态，false=仅文本）
	VideoSampleFrames int    `toml:"video_sample_frames"` // 视频采样帧数（0=上传完整视频）
}

// TranslatorConfig 翻译器总配置
type TranslatorConfig struct {
	DefaultProvider   string   `toml:"default_provider"`   // 默认翻译提供商
	FallbackProviders []string `toml:"fallback_providers"` // 备选翻译提供商
	MaxRetries        int      `toml:"max_retries"`        // 最大重试次数
	Timeout           int      `toml:"timeout"`            // 超时时间（秒）
	EnableCache       bool     `toml:"enable_cache"`       // 是否启用缓存
	CacheExpiry       int      `toml:"cache_expiry"`       // 缓存过期时间（秒）
}

// ProxyConfig 代理配置
type ProxyConfig struct {
	UseProxy  bool   `toml:"use_proxy"`  // 是否使用代理
	ProxyHost string `toml:"proxy_host"` // 代理地址 (例如: http://127.0.0.1:7890)
}

// AnalyticsConfig 数据分析配置
type AnalyticsConfig struct {
	Enabled       bool   `toml:"enabled"`        // 是否启用数据分析
	ServerURL     string `toml:"server_url"`     // 分析服务器地址
	APIKey        string `toml:"api_key"`        // API密钥
	ProductID     string `toml:"product_id"`     // 产品ID
	Debug         bool   `toml:"debug"`          // 是否启用调试模式
	EncryptionKey string `toml:"encryption_key"` // AES加密密钥（可选，16/24/32字节）
}

// WhisperConfig Whisper / 字幕与 ASR 语音识别配置
type WhisperConfig struct {
	Enabled          bool   `toml:"enabled"`             // 是否启用字幕/ASR 分支
	Provider         string `toml:"provider"`            // ASR 后端: bcut(默认) / whisper_api / whisper_cli / none
	APIBaseURL       string `toml:"api_base_url"`        // OpenAI 兼容 ASR API Base URL（如 Groq/SiliconFlow/OpenAI）
	APIKey           string `toml:"api_key"`             // OpenAI 兼容 ASR API Key
	Model            string `toml:"model"`               // ASR 模型名（如 whisper-large-v3-turbo / whisper-1）
	BinaryPath       string `toml:"binary_path"`         // 本地 whisper-cli 可执行文件路径（留空自动查找 PATH）
	ModelPath        string `toml:"model_path"`          // 本地 Whisper 模型文件路径
	Language         string `toml:"language"`            // 识别语言 (en, zh, auto等)
	Threads          int    `toml:"threads"`             // 使用的线程数
	SkipOnNoSubtitle bool   `toml:"skip_on_no_subtitle"` // 无可用原生字幕且 ASR 不可用/不匹配时自动跳过并继续准备流程
}

// StorageConfig 存储与临时产物自动清理配置
type StorageConfig struct {
	AutoCleanTempAudio     bool `toml:"auto_clean_temp_audio" json:"auto_clean_temp_audio"`         // 准备完成后自动清理 bcut_segments/ 与临时 mp3/wav（默认 true）
	AutoCleanUploadedVideo bool `toml:"auto_clean_uploaded_video" json:"auto_clean_uploaded_video"` // 全部上传完成(400)后自动清理本地原始视频文件（默认 false）
	RetentionDays          int  `toml:"retention_days" json:"retention_days"`                       // 已全部完成(400)任务大视频保留天数，0 表示不按天数自动清理
}

// DefaultStorageConfig 返回安全保守的默认存储清理策略。
func DefaultStorageConfig() StorageConfig {
	return StorageConfig{
		AutoCleanTempAudio:     true,
		AutoCleanUploadedVideo: false,
		RetentionDays:          0,
	}
}

// OpenAICompatibleConfig OpenAI兼容API配置
type OpenAICompatibleConfig struct {
	Enabled     bool    `toml:"enabled"`     // 是否启用
	Provider    string  `toml:"provider"`    // 提供商: openai, deepseek, qwen, zhipu, gemini等
	APIKey      string  `toml:"api_key"`     // API密钥
	BaseURL     string  `toml:"base_url"`    // API基础URL
	Model       string  `toml:"model"`       // 使用的模型
	Timeout     int     `toml:"timeout"`     // 超时时间（秒）
	MaxTokens   int     `toml:"max_tokens"`  // 最大token数
	Temperature float64 `toml:"temperature"` // 温度参数（0-2）
}

// DefaultBilibiliConfig 返回 B 站投稿默认参数（搬运场景默认转载模式）。
func DefaultBilibiliConfig() BilibiliConfig {
	return BilibiliConfig{
		Copyright:           2,   // 默认转载（搬运场景）
		Source:              "",  // 留空时投稿阶段自动填入原视频 URL
		NoReprint:           0,   // 默认关闭禁止转载
		UseOriginalTitle:    false,
		UseOriginalDesc:     false,
		CustomTitleTemplate: "",
		CustomDescTemplate:  "",
		Tid:                 122, // 默认分区：知识 → 野生技能协会（生活 → 日常为 21）
		Dynamic:             "",  // 默认留空
		OpenElec:            0,   // 默认关闭充电
		SelectionReserve:    0,   // 默认不参与活动
		UpSelectionReply:           0,   // 默认不展示推荐评论
		UpCloseReply:               0,   // 默认开启评论
		UpCloseReward:              1,   // 默认关闭打赏
		SubtitleUploadDelayMinutes: 60,  // 默认视频上传后 60 分钟上传字幕，可设为 0
	}
}

// NewDefaultConfig 创建默认配置
func NewDefaultConfig() *AppConfig {
	defaultBili := DefaultBilibiliConfig()
	defaultStorage := DefaultStorageConfig()
	return &AppConfig{
		Listen:                ":8096",
		Environment:           "development",
		Debug:                 true,
		FileUpDir:             "./data", // 默认任务文件目录
		DataPath:              "./data", // 默认数据存储路径
		YtDlpPath:             "",
		CookieFallbackBrowser: "auto",
		AutoUpload:            false, // 默认关闭自动上传：视频准备到就绪态后停在 200，由用户手动上传
		Database: Database{
			Type:     "sqlite",
			Database: filepath.Join("data", "ytb2bili.db"),
			Timezone: "Asia/Shanghai",
		},

		Auth: AuthConfig{
			JWTSecret:     "",
			JWTExpiration: 24,
			SessionSecret: "your-session-secret",
		},

		// API 认证配置默认关闭；如需启用，请在 config.toml 中自行配置。
		APIAuth: APIAuthConfig{
			AppID:             "",
			AppSecret:         "",
			CookiesDecryptKey: "",
		},

		// 首选AI服务提供商（空表示自动选择）
		PrimaryAIService: "",

		// 腾讯云 COS 配置（默认值，可被 config.toml 覆盖）
		TenCosConfig: &TencentCosConfig{
			Enabled:      false,
			CosBucketURL: "",
			CosSecretId:  "",
			CosSecretKey: "",
			CosRegion:    "",
			CosBucket:    "",
			SubAppId:     "",
			CosUrL:       "",
		},

		// DeepSeek 翻译配置（默认值，可被 config.toml 覆盖）
		DeepSeekTransConfig: &DeepSeekTransConfig{
			Enabled:   false,
			ApiKey:    "",
			Model:     "deepseek-chat",
			Endpoint:  "https://api.deepseek.com",
			Timeout:   60,
			MaxTokens: 4000,
		},

		// DeepLX 翻译配置默认关闭；如需启用，请在 config.toml 中自行配置 endpoint。
		DeepLXConfig: &DeepLXConfig{
			Enabled:    false,
			Endpoint:   "",
			SourceLang: "EN",
			TargetLang: "ZH",
			Timeout:    30,
		},

		// Gemini 多模态配置（默认值，可被 config.toml 覆盖）
		GeminiConfig: &GeminiConfig{
			Enabled:           false,
			ApiKey:            "",
			Model:             "gemini-2.5-flash",
			Timeout:           120,
			MaxTokens:         8000,
			UseForMetadata:    false, // 默认不启用，优先使用DeepSeek
			AnalyzeVideo:      true,  // 默认启用视频分析
			VideoSampleFrames: 0,     // 默认上传完整视频
		},

		// 代理配置（默认值，可被 config.toml 覆盖）
		ProxyConfig: &ProxyConfig{
			UseProxy:  false,
			ProxyHost: "",
		},

		// 数据分析配置（默认值，可被 config.toml 覆盖）
		AnalyticsConfig: &AnalyticsConfig{
			Enabled:   false,
			ServerURL: "http://localhost:8080",
			APIKey:    "",
			ProductID: "bili-up-api",
			Debug:     false,
		},

		// Bilibili 配置（默认值，可被 config.toml 覆盖）
		BilibiliConfig: &defaultBili,

		// 存储清理配置（默认值，可被 config.toml 覆盖）
		StorageConfig: &defaultStorage,

		// // OpenAI 兼容 API 配置（默认值，可被 config.toml 覆盖）
		OpenAICompatibleConfig: &OpenAICompatibleConfig{
			Enabled:     false,
			Provider:    "local",
			APIKey:      "",
			BaseURL:     "http://127.0.0.1:11434/v1",
			Model:       "qwen2.5:7b",
			Timeout:     60,
			MaxTokens:   4000,
			Temperature: 0.7,
		},
	}
}

// LoadConfig 加载配置
func LoadConfig(configFile string) (*AppConfig, error) {
	// 先创建默认配置（包含所有硬编码的配置）
	config := NewDefaultConfig()
	config.Path = configFile

	// 检查配置文件是否存在
	_, err := os.Stat(configFile)
	if err != nil {
		// 如果文件不存在，不创建默认配置文件，使用硬编码配置即可
		return config, nil
	}

	if _, err := toml.DecodeFile(configFile, config); err != nil {
		return nil, err
	}
	return config, nil
}

// Lock 获取配置写锁
func (c *AppConfig) Lock() {
	if c != nil {
		c.mu.Lock()
	}
}

// Unlock 释放配置写锁
func (c *AppConfig) Unlock() {
	if c != nil {
		c.mu.Unlock()
	}
}

// RLock 获取配置读锁
func (c *AppConfig) RLock() {
	if c != nil {
		c.mu.RLock()
	}
}

// RUnlock 释放配置读锁
func (c *AppConfig) RUnlock() {
	if c != nil {
		c.mu.RUnlock()
	}
}

// IsAutoUpload 线程安全读取自动上传开关
func (c *AppConfig) IsAutoUpload() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.AutoUpload
}

// SaveConfig 保存配置（只保存可配置字段，原子写入避免中断损坏）
func SaveConfig(config *AppConfig) error {
	if config == nil {
		return fmt.Errorf("config is nil")
	}
	config.RLock()
	defer config.RUnlock()
	return saveConfigLocked(config)
}

// SaveConfigLocked 在调用方已持有 config.Lock() 或 config.RLock() 时原子保存配置
func SaveConfigLocked(config *AppConfig) error {
	if config == nil {
		return fmt.Errorf("config is nil")
	}
	return saveConfigLocked(config)
}

func saveConfigLocked(config *AppConfig) error {
	// 只保存用户可配置的字段
	fileConfig := struct {
		Listen                 string                  `toml:"listen"`
		Environment            string                  `toml:"environment"`
		Debug                  bool                    `toml:"debug"`
		Database               Database                `toml:"database"`
		Auth                   AuthConfig              `toml:"auth"`
		APIAuth                APIAuthConfig           `toml:"api_auth"`
		FileUpDir              string                  `toml:"fileUpDir"`
		DataPath               string                  `toml:"data_path"`
		YtDlpPath              string                  `toml:"yt_dlp_path"`
		CookieFallbackBrowser  string                  `toml:"cookie_fallback_browser"`
		AutoUpload             bool                    `toml:"auto_upload"`
		PrimaryAIService       string                  `toml:"primary_ai_service"`
		TenCosConfig           *TencentCosConfig       `toml:"TenCosConfig"`
		OpenAICompatibleConfig *OpenAICompatibleConfig `toml:"OpenAICompatibleConfig"`
		DeepLXConfig           *DeepLXConfig           `toml:"DeepLXConfig"`
		DeepSeekTransConfig    *DeepSeekTransConfig    `toml:"DeepSeekTransConfig"`
		GeminiConfig           *GeminiConfig           `toml:"GeminiConfig"`
		ProxyConfig            *ProxyConfig            `toml:"ProxyConfig"`
		AnalyticsConfig        *AnalyticsConfig        `toml:"AnalyticsConfig"`
		BilibiliConfig         *BilibiliConfig         `toml:"BilibiliConfig"`
		WhisperConfig          *WhisperConfig          `toml:"WhisperConfig"`
		StorageConfig          *StorageConfig          `toml:"StorageConfig"`
	}{
		Listen:                 config.Listen,
		Environment:            config.Environment,
		Debug:                  config.Debug,
		Database:               config.Database,
		Auth:                   config.Auth,
		APIAuth:                config.APIAuth,
		FileUpDir:              config.FileUpDir,
		DataPath:               config.DataPath,
		YtDlpPath:              config.YtDlpPath,
		CookieFallbackBrowser:  config.CookieFallbackBrowser,
		AutoUpload:             config.AutoUpload,
		PrimaryAIService:       config.PrimaryAIService,
		TenCosConfig:           config.TenCosConfig,
		OpenAICompatibleConfig: config.OpenAICompatibleConfig,
		DeepLXConfig:           config.DeepLXConfig,
		DeepSeekTransConfig:    config.DeepSeekTransConfig,
		GeminiConfig:           config.GeminiConfig,
		ProxyConfig:            config.ProxyConfig,
		AnalyticsConfig:        config.AnalyticsConfig,
		BilibiliConfig:         config.BilibiliConfig,
		WhisperConfig:          config.WhisperConfig,
		StorageConfig:          config.StorageConfig,
	}

	buf := new(bytes.Buffer)

	// 写入注释说明
	buf.WriteString("# Bilibili 视频上传后端 - 配置文件\n\n")
	buf.WriteString("# 注意：以下配置已硬编码在代码中，无需在此配置：\n")
	buf.WriteString("# - BaiduTransConfig (百度翻译)\n")
	buf.WriteString("# - app_auth (应用认证)\n")
	buf.WriteString("# \n")
	buf.WriteString("# 所有配置都可以通过 config.toml 或 API 接口动态配置\n\n")

	encoder := toml.NewEncoder(buf)
	if err := encoder.Encode(&fileConfig); err != nil {
		return err
	}

	dir := filepath.Dir(config.Path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}

	tmpFile, err := os.CreateTemp(dir, ".config.toml.*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0600); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if _, err := tmpFile.Write(buf.Bytes()); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpPath, config.Path); err != nil {
		// Single-file Docker bind mounts return EXDEV/EBUSY on rename; fall back to in-place truncate+sync.
		if errors.Is(err, syscall.EXDEV) || errors.Is(err, syscall.EBUSY) {
			f, openErr := os.OpenFile(config.Path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
			if openErr != nil {
				return fmt.Errorf("rename failed (%w) and fallback open failed: %v", err, openErr)
			}
			_ = f.Chmod(0600)
			if _, writeErr := f.Write(buf.Bytes()); writeErr != nil {
				_ = f.Close()
				return writeErr
			}
			if syncErr := f.Sync(); syncErr != nil {
				_ = f.Close()
				return syncErr
			}
			closeErr := f.Close()
			if closeErr == nil {
				_ = utils.HardenSecretPath(config.Path, false)
			}
			return closeErr
		}
		return err
	}
	cleanupTmp = false
	_ = utils.HardenSecretPath(config.Path, false)
	return nil
}

// GetProxyConfig 返回代理配置的线程安全值拷贝。
func (c *AppConfig) GetProxyConfig() ProxyConfig {
	if c == nil {
		return ProxyConfig{}
	}
	c.RLock()
	defer c.RUnlock()
	if c.ProxyConfig == nil {
		return ProxyConfig{}
	}
	return *c.ProxyConfig
}

// GetDeepSeekConfig 返回 DeepSeek 配置的线程安全值拷贝。
func (c *AppConfig) GetDeepSeekConfig() DeepSeekTransConfig {
	if c == nil {
		return DeepSeekTransConfig{}
	}
	c.RLock()
	defer c.RUnlock()
	if c.DeepSeekTransConfig == nil {
		return DeepSeekTransConfig{}
	}
	return *c.DeepSeekTransConfig
}

// GetOpenAICompatibleConfig 返回 OpenAI 兼容配置的线程安全值拷贝。
func (c *AppConfig) GetOpenAICompatibleConfig() OpenAICompatibleConfig {
	if c == nil {
		return OpenAICompatibleConfig{}
	}
	c.RLock()
	defer c.RUnlock()
	if c.OpenAICompatibleConfig == nil {
		return OpenAICompatibleConfig{}
	}
	return *c.OpenAICompatibleConfig
}

// GetDeepLXConfig 返回 DeepLX 配置的线程安全值拷贝。
func (c *AppConfig) GetDeepLXConfig() DeepLXConfig {
	if c == nil {
		return DeepLXConfig{}
	}
	c.RLock()
	defer c.RUnlock()
	if c.DeepLXConfig == nil {
		return DeepLXConfig{}
	}
	return *c.DeepLXConfig
}

// GetGeminiConfig 返回 Gemini 配置的线程安全值拷贝。
func (c *AppConfig) GetGeminiConfig() GeminiConfig {
	if c == nil {
		return GeminiConfig{}
	}
	c.RLock()
	defer c.RUnlock()
	if c.GeminiConfig == nil {
		return GeminiConfig{}
	}
	return *c.GeminiConfig
}

// GetBilibiliConfig 返回 Bilibili 配置的线程安全值拷贝。
func (c *AppConfig) GetBilibiliConfig() BilibiliConfig {
	if c == nil {
		return DefaultBilibiliConfig()
	}
	c.RLock()
	defer c.RUnlock()
	if c.BilibiliConfig == nil {
		return DefaultBilibiliConfig()
	}
	return *c.BilibiliConfig
}

// GetWhisperConfig 返回 Whisper/必剪字幕分支配置的线程安全值拷贝。
func (c *AppConfig) GetWhisperConfig() WhisperConfig {
	if c == nil {
		return WhisperConfig{}
	}
	c.RLock()
	defer c.RUnlock()
	if c.WhisperConfig == nil {
		return WhisperConfig{}
	}
	return *c.WhisperConfig
}

// GetStorageConfig 返回存储清理配置的线程安全值拷贝。
func (c *AppConfig) GetStorageConfig() StorageConfig {
	if c == nil {
		return DefaultStorageConfig()
	}
	c.RLock()
	defer c.RUnlock()
	if c.StorageConfig == nil {
		return DefaultStorageConfig()
	}
	return *c.StorageConfig
}

// GetCookieFallbackBrowser 返回浏览器 Cookie 回退策略配置的线程安全值拷贝。
func (c *AppConfig) GetCookieFallbackBrowser() string {
	if c == nil {
		return "auto"
	}
	c.RLock()
	defer c.RUnlock()
	if c.CookieFallbackBrowser == "" {
		return "auto"
	}
	return c.CookieFallbackBrowser
}
