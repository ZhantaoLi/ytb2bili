package handlers

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/internal/storage"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/ZhantaoLi/ytb2bili/pkg/utils"
	"github.com/difyz9/bilibili-go-sdk/bilibili"
)

// https://github.com/biliup/biliup/issues/65

// 参考分区表
// https://github.com/biliup/biliup/wiki

// fetchAndSaveMetadata 尝试从 YouTube 获取元数据并保存到数据库
func (t *UploadToBilibili) fetchAndSaveMetadata(videoID string) error {
	if strings.HasPrefix(videoID, "dy_") {
		return fmt.Errorf("抖音视频不支持通过 YouTube 补充元数据")
	}
	t.App.Logger.Infof("🔄 尝试补充获取视频元数据: %s", videoID)

	// 1. 找到 yt-dlp
	var installDir string
	if t.App.Config != nil && t.App.Config.YtDlpPath != "" {
		installDir = t.App.Config.YtDlpPath
	}
	ytdlpPath, err := utils.ResolveYtDlpBinary(t.App.Logger, installDir)
	if err != nil {
		return err
	}

	// 2. 构建命令
	videoURL := fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
	command := []string{
		ytdlpPath,
		"--dump-json",
		"--no-download",
	}

	// 添加 cookies 支持（优先 data/cookies/cookies_*.txt，再回退到配置目录/当前目录 cookies.txt，自动兼容单行 Cookie 请求头）
	var dataPath, configPath string
	if t.App != nil && t.App.Config != nil {
		dataPath = t.App.Config.DataPath
		configPath = t.App.Config.Path
	}
	if cookiesPath := utils.FindLatestCookiesFile(dataPath, configPath); cookiesPath != "" {
		usablePath, cleanup, format, prepErr := utils.PrepareYtDlpCookiesFile(cookiesPath)
		if prepErr != nil {
			t.App.Logger.Warnf("⚠️ 补充元数据时跳过无效 cookies 文件: %v", prepErr)
		} else {
			defer cleanup()
			if format == "header" {
				t.App.Logger.Info("🍪 检测到单行 Cookie 请求头，已自动转换为临时 Netscape 格式文件供 yt-dlp 使用")
			}
			command = append(command, "--cookies", usablePath)
		}
	}

	command = utils.AppendYtDlpRuntimeArgs(command, exec.LookPath)

	// 添加代理
	if t.App != nil && t.App.Config != nil {
		proxyCfg := t.App.Config.GetProxyConfig()
		if proxyCfg.UseProxy && proxyCfg.ProxyHost != "" {
			command = append(command, "--proxy", proxyCfg.ProxyHost)
		}
	}
	command = append(command, "--", videoURL)

	// 3. 执行命令（带超时控制）
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	output, err := cmd.Output()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("执行 yt-dlp 获取元数据超时")
		}
		return fmt.Errorf("执行 yt-dlp 失败: %v", err)
	}

	// 4. 解析 JSON。yt-dlp 可能在 JSON 前输出 WARNING，需要复用下载链路的容错解析。
	metadata, err := parseYtDlpMetadata(output)
	if err != nil {
		return fmt.Errorf("解析元数据失败: %v", err)
	}

	// 5. 更新数据库
	savedVideo, err := t.SavedVideoService.GetVideoByVideoID(videoID)
	if err != nil {
		return fmt.Errorf("获取视频记录失败: %v", err)
	}

	savedVideo.Title = metadata.Title
	savedVideo.Description = metadata.Description
	// 如果需要，也可以更新其他字段

	if err := t.SavedVideoService.UpdateVideo(savedVideo); err != nil {
		return fmt.Errorf("更新数据库失败: %v", err)
	}

	t.App.Logger.Infof("✅ 成功补充获取并保存元数据: %s", metadata.Title)
	return nil
}

type UploadToBilibili struct {
	base.BaseTask
	App               *core.AppServer
	SavedVideoService *services.SavedVideoService
	LoginStore        *storage.LoginStore // 可选：注入的登录存储
}

func NewUploadToBilibili(name string, app *core.AppServer, stateManager *manager.StateManager, client *cos.CosClient, savedVideoService *services.SavedVideoService) *UploadToBilibili {
	return &UploadToBilibili{
		BaseTask: base.BaseTask{
			Name:         name,
			StateManager: stateManager,
			Client:       client,
		},
		App:               app,
		SavedVideoService: savedVideoService,
	}
}

func (t *UploadToBilibili) Execute(context map[string]interface{}) bool {
	t.App.Logger.Info("========================================")
	t.App.Logger.Info("开始上传视频到 Bilibili")
	t.App.Logger.Info("========================================")

	// 1. 检查登录信息
	var loginStore *storage.LoginStore
	if t.LoginStore != nil {
		loginStore = t.LoginStore
	} else {
		loginStore = storage.GetDefaultStore()
	}

	if !loginStore.IsValid() {
		t.App.Logger.Error("❌ 没有有效的 Bilibili 登录信息，请先扫码登录")
		context["error"] = "未登录 Bilibili"
		return false
	}

	loginInfo, err := loginStore.Load()
	if err != nil {
		t.App.Logger.Errorf("❌ 加载登录信息失败: %v", err)
		context["error"] = fmt.Sprintf("加载登录信息失败: %v", err)
		return false
	}

	t.App.Logger.Infof("✓ 已加载登录信息，用户 MID: %d", loginInfo.TokenInfo.Mid)

	// 2. 检查并准备元数据 (如果在之前的步骤中未获取到)
	savedVideo, err := t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID)
	if err == nil && savedVideo != nil && savedVideo.Title == "" {
		t.App.Logger.Info("ℹ️ 视频标题为空，尝试补充获取元数据...")
		if err := t.fetchAndSaveMetadata(t.StateManager.VideoID); err != nil {
			t.App.Logger.Warnf("⚠️ 补充获取元数据失败: %v", err)
		} else {
			// 重新获取最新的视频信息
			savedVideo, _ = t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID)
		}
	} else if err != nil {
		t.App.Logger.Warnf("⚠️ 无法从数据库获取视频信息: %v", err)
	}

	// 3. 查找下载的视频文件
	videoFiles := t.findVideoFiles()
	if len(videoFiles) == 0 {
		errMsg := "未找到视频文件"
		t.App.Logger.Error("❌ " + errMsg)
		context["error"] = errMsg
		return false
	}

	videoPath := videoFiles[0] // 使用第一个视频文件
	t.App.Logger.Infof("📹 找到视频文件: %s", filepath.Base(videoPath))

	// 4. 创建上传客户端
	uploadClient := bilibili.NewUploadClient(loginInfo)

	// 5. 上传视频文件到 Bilibili
	t.App.Logger.Info("⏫ 开始上传视频到 Bilibili...")
	video, err := uploadClient.UploadVideo(videoPath)
	if err != nil {
		userFriendlyError := t.getUserFriendlyError(err, "上传视频")
		t.App.Logger.Errorf("❌ 上传视频失败: %v", err)
		context["error"] = userFriendlyError
		return false
	}

	t.App.Logger.Infof("✓ 视频上传成功！")
	t.App.Logger.Infof("  Filename: %s", video.Filename)
	t.App.Logger.Infof("  Title: %s", video.Title)

	// 6. 上传封面 (如果有)
	coverURL := ""
	if coverImagePath := t.resolveCoverImagePath(context); coverImagePath != "" {
		t.App.Logger.Infof("📸 找到封面图片: %s", filepath.Base(coverImagePath))
		t.App.Logger.Info("⏫ 开始上传封面...")

		uploadedCoverURL, err := uploadClient.UploadCover(coverImagePath)
		if err != nil {
			t.App.Logger.Errorf("❌ 上传封面失败: %v", err)
			t.App.Logger.Warn("⚠️ 将使用默认封面或截取视频画面")
		} else {
			coverURL = uploadedCoverURL
			t.App.Logger.Infof("✓ 封面上传成功: %s", coverURL)
		}
	}

	// 7. 准备投稿信息 (组装 Studio)
	studio := t.buildStudioInfo(video, coverURL, context)

	// 8. 提交视频到 Bilibili
	t.App.Logger.Info("📝 提交视频投稿信息...")
	t.App.Logger.Debugf("投稿标题: %s", studio.Title)
	t.App.Logger.Debugf("投稿分区: %d", studio.Tid)

	result, err := uploadClient.SubmitVideo(studio)
	if err != nil {
		userFriendlyError := t.getUserFriendlyError(err, "提交视频")
		t.App.Logger.Errorf("❌ 提交视频失败: %v", err)
		context["error"] = userFriendlyError
		return false
	}

	// 9. 检查提交结果
	if result.Code != 0 {
		errMsg := fmt.Sprintf("提交失败: code=%d, message=%s", result.Code, result.Message)
		t.App.Logger.Error("❌ " + errMsg)
		context["error"] = errMsg
		return false
	}

	// 9. 保存上传结果到数据库
	context["bili_video"] = video
	context["bili_result"] = result

	// 10. 保存结果信息到数据库和context
	t.App.Logger.Info("💾 保存上传结果到数据库...")
	savedVideo, err = t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID)
	if err != nil {
		t.App.Logger.Errorf("❌ 获取视频记录失败: %v", err)
	} else {
		// 尝试从 result.Data 中解析 BVID 和 AID
		if result.Data != nil {
			if dataMap, ok := result.Data.(map[string]interface{}); ok {
				if bvid, exists := dataMap["bvid"]; exists {
					if bvidStr, ok := bvid.(string); ok {
						savedVideo.BiliBVID = bvidStr
						// 保存BVID到context供后续字幕上传使用
						context["bili_bvid"] = bvidStr
						t.App.Logger.Infof("📺 BVID: %s", bvidStr)
					}
				}
				if aid, exists := dataMap["aid"]; exists {
					if aidFloat, ok := aid.(float64); ok {
						savedVideo.BiliAID = int64(aidFloat)
						// 保存AID到context
						context["bili_aid"] = int64(aidFloat)
						t.App.Logger.Infof("🆔 AID: %d", int64(aidFloat))
					}
				}
			}
		}

		// 更新视频状态为 300 (已上传)
		savedVideo.Status = "300"
		if err := t.SavedVideoService.UpdateVideo(savedVideo); err != nil {
			t.App.Logger.Errorf("❌ 保存上传结果到数据库失败: %v", err)
		} else {
			t.App.Logger.Info("✅ 上传结果已保存到数据库，状态已更新为 300")
		}
	}

	// 10. 输出成功信息
	t.App.Logger.Info("========================================")
	t.App.Logger.Infof("✓ 视频投稿成功！")
	if savedVideo != nil && savedVideo.BiliBVID != "" {
		t.App.Logger.Infof("  BVID: %s", savedVideo.BiliBVID)
		t.App.Logger.Infof("  访问链接: https://www.bilibili.com/video/%s", savedVideo.BiliBVID)
	}
	t.App.Logger.Info("========================================")

	return true
}

// findVideoFiles 查找下载目录中的视频文件
func (t *UploadToBilibili) findVideoFiles() []string {
	var videoFiles []string
	videoExtensions := []string{".mp4", ".flv", ".mkv", ".webm", ".avi", ".mov"}

	files, err := os.ReadDir(t.StateManager.CurrentDir)
	if err != nil {
		t.App.Logger.Errorf("读取目录失败: %v", err)
		return videoFiles
	}

	for _, file := range files {
		if file.IsDir() {
			continue
		}

		ext := strings.ToLower(filepath.Ext(file.Name()))
		for _, videoExt := range videoExtensions {
			if ext == videoExt {
				fullPath := filepath.Join(t.StateManager.CurrentDir, file.Name())
				videoFiles = append(videoFiles, fullPath)
				break
			}
		}
	}

	return videoFiles
}

func (t *UploadToBilibili) resolveCoverImagePath(context map[string]interface{}) string {
	if context != nil {
		if coverImagePath, ok := context["cover_image_path"].(string); ok && isUsableLocalFile(coverImagePath) {
			return coverImagePath
		}
	}

	coverImagePath := t.findLocalCoverImage()
	if coverImagePath != "" && context != nil {
		context["cover_image_path"] = coverImagePath
	}
	return coverImagePath
}

func (t *UploadToBilibili) findLocalCoverImage() string {
	if t.StateManager == nil || strings.TrimSpace(t.StateManager.CurrentDir) == "" {
		return ""
	}

	names := []string{
		"maxresdefault.jpg",
		"sddefault.jpg",
		"hqdefault.jpg",
		"mqdefault.jpg",
		"default.jpg",
		"cover.jpg",
		"thumbnail.jpg",
	}
	for _, name := range names {
		path := filepath.Join(t.StateManager.CurrentDir, name)
		if isUsableLocalFile(path) {
			return path
		}
	}
	return ""
}

func isUsableLocalFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Size() > 0
}

// buildStudioInfo 构建投稿信息
func (t *UploadToBilibili) buildStudioInfo(video *bilibili.Video, coverURL string, context map[string]interface{}) *bilibili.Studio {
	// 默认值
	title := t.StateManager.VideoID
	desc := "自动上传的视频"
	tags := "视频"

	// 从数据库查询视频的标题和描述信息
	var savedVideo *model.SavedVideo
	var err error
	if t.SavedVideoService != nil {
		savedVideo, err = t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID)
	} else {
		err = fmt.Errorf("SavedVideoService 未初始化")
	}
	if err != nil {
		t.App.Logger.Warnf("⚠️ 无法从数据库获取视频信息: %v，将使用默认值", err)
	} else {
		// 此处不再重复调用 fetchAndSaveMetadata，已在 Execute 中处理

		// 清理标题中的标签（#hashtag）
		cleanTitle := func(title string) string {
			// 使用正则表达式移除 #标签
			re := regexp.MustCompile(`\s*#[^\s#]+`)
			cleaned := re.ReplaceAllString(title, "")
			// 清理多余的空格
			cleaned = strings.TrimSpace(cleaned)
			// 将多个连续空格替换为单个空格
			re2 := regexp.MustCompile(`\s+`)
			cleaned = re2.ReplaceAllString(cleaned, " ")
			return cleaned
		}

		// 根据配置选择标题来源
		biliConfig := t.App.Config.GetBilibiliConfig()
		generatedTitle := strings.TrimSpace(savedVideo.GeneratedTitle)
		cleanedOriginalTitle := cleanTitle(savedVideo.Title)
		if biliConfig.CustomTitleTemplate != "" {
			// 使用自定义标题模板
			title = biliConfig.CustomTitleTemplate
			title = strings.ReplaceAll(title, "{original_title}", cleanedOriginalTitle)
			title = strings.ReplaceAll(title, "{ai_title}", generatedTitle)
			t.App.Logger.Infof("✓ 使用自定义标题模板: %s", title)
		} else if generatedTitle != "" {
			title = generatedTitle
			t.App.Logger.Infof("✓ 使用生成/翻译后的标题: %s", title)
		} else {
			if cleanedOriginalTitle != "" {
				title = cleanedOriginalTitle
				t.App.Logger.Infof("✓ 生成标题不存在，回退使用原始标题（已清理标签）: %s", title)
			}
		}

		// B站标题长度限制（80个字符）
		const maxTitleLength = 80
		titleRunes := []rune(title)
		if len(titleRunes) > maxTitleLength {
			title = string(titleRunes[:maxTitleLength])
			t.App.Logger.Warnf("⚠️ 标题过长，已截断至 %d 字符: %s", maxTitleLength, title)
		}
		t.App.Logger.Infof("📝 标题长度: %d/%d 字符", len([]rune(title)), maxTitleLength)

		// 过滤无效的描述（YouTube的默认描述）
		isValidDescription := func(desc string) bool {
			if desc == "" {
				return false
			}
			// 过滤YouTube的默认描述
			invalidDescriptions := []string{
				"YouTube",
				"自动上传的视频",
				"Uploaded by",
				"Auto-generated",
			}
			for _, invalid := range invalidDescriptions {
				if strings.Contains(desc, invalid) && len(desc) < 50 {
					return false
				}
			}
			return true
		}

		// 根据配置选择描述来源
		generatedDesc := strings.TrimSpace(savedVideo.GeneratedDesc)
		if biliConfig.CustomDescTemplate != "" {
			// 使用自定义模板
			desc = biliConfig.CustomDescTemplate
			desc = strings.ReplaceAll(desc, "{original_desc}", savedVideo.Description)
			desc = strings.ReplaceAll(desc, "{ai_desc}", generatedDesc)
			t.App.Logger.Infof("✓ 使用自定义描述模板")
		} else if generatedDesc != "" {
			desc = generatedDesc
			t.App.Logger.Infof("✓ 使用生成/翻译后的简介")
		} else if biliConfig.UseOriginalDesc {
			// 配置为使用原始描述
			if isValidDescription(savedVideo.Description) {
				desc = savedVideo.Description
				t.App.Logger.Infof("✓ 使用YouTube原始描述")
			} else {
				desc = ""
				t.App.Logger.Info("✓ 无有效描述，仅使用原视频链接")
			}
		} else {
			// 默认使用AI生成的描述 + 原视频简介
			aiIntro := ""
			originalDesc := ""

			// 获取AI生成的精炼介绍（100字以内）
			if generatedDesc != "" {
				aiIntro = generatedDesc
				t.App.Logger.Infof("✓ AI生成的精炼介绍: %s", aiIntro)
			}

			// 获取原视频简介
			if isValidDescription(savedVideo.Description) {
				originalDesc = savedVideo.Description
				t.App.Logger.Infof("✓ 原视频简介长度: %d 字符", len([]rune(originalDesc)))
			}

			// 拼接描述：AI介绍 + 分隔线 + 原视频简介
			if aiIntro != "" && originalDesc != "" {
				desc = fmt.Sprintf("%s\n\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n📄 原视频简介：\n%s", aiIntro, originalDesc)
				t.App.Logger.Info("✓ 使用AI介绍 + 原视频简介")
			} else if aiIntro != "" {
				desc = aiIntro
				t.App.Logger.Info("✓ 仅使用AI介绍")
			} else if originalDesc != "" {
				desc = originalDesc
				t.App.Logger.Info("✓ 仅使用原视频简介")
			} else {
				desc = ""
				t.App.Logger.Info("✓ 无有效描述，仅使用原视频链接")
			}
		}

		// 使用AI生成的标签
		if savedVideo.GeneratedTags != "" {
			tags = savedVideo.GeneratedTags
			t.App.Logger.Infof("✓ 使用数据库中AI生成的标签: %s", tags)
		}

		// B站简介字数限制（2000字）
		const maxDescLength = 2000

		// 在描述末尾添加原视频链接
		linkSuffix := ""
		if savedVideo.URL != "" {
			linkSuffix = fmt.Sprintf("\n\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n📺 原视频链接：%s\n🔄 本视频为转载内容，仅供学习交流使用", savedVideo.URL)
		}

		// 计算链接后缀的长度（字符数）
		linkSuffixLength := len([]rune(linkSuffix))
		t.App.Logger.Infof("🔗 原视频链接后缀长度: %d 字符", linkSuffixLength)

		// 预先截断描述，确保有足够空间给链接
		descRunes := []rune(desc)
		originalDescLength := len(descRunes)
		t.App.Logger.Infof("📄 原始描述长度: %d 字符", originalDescLength)

		// 计算可用的描述长度（留20个字符的安全缓冲）
		maxAllowedDescLength := maxDescLength - linkSuffixLength - 20
		if maxAllowedDescLength < 0 {
			maxAllowedDescLength = 0
		}

		// 如果描述超过可用长度，截断它
		if len(descRunes) > maxAllowedDescLength {
			if maxAllowedDescLength > 3 {
				desc = string(descRunes[:maxAllowedDescLength]) + "..."
				t.App.Logger.Warnf("⚠️ 描述过长，已截断至 %d 字符（原长度: %d）", maxAllowedDescLength, originalDescLength)
			} else {
				desc = ""
				t.App.Logger.Warn("⚠️ 空间不足，已清空描述内容，仅保留原视频链接")
			}
		}

		// 添加链接后缀
		if linkSuffix != "" {
			desc += linkSuffix
			t.App.Logger.Infof("✓ 已添加原视频链接到描述")
		}

		// 最终检查长度
		finalDescLength := len([]rune(desc))
		t.App.Logger.Infof("📝 最终描述长度: %d/%d 字符", finalDescLength, maxDescLength)

		// 最后的安全检查，如果还是超长，强制截断
		if finalDescLength > maxDescLength {
			desc = string([]rune(desc)[:maxDescLength])
			t.App.Logger.Errorf("❌ 描述仍然超长！强制截断至 %d 字符", maxDescLength)
		}
	}

	// 封面上传已移至 Execute 方法处理，此处仅接收 coverURL
	if coverURL != "" {
		t.App.Logger.Infof("🖼️ 使用封面URL: %s", coverURL)
	} else if context["cover_image_path"] != nil {
		t.App.Logger.Warn("⚠️ 有封面图片路径但未上传成功，视频可能使用默认截屏封面")
	}

	// 检查单视频投稿覆盖配置（upload_config.json）：优先于全局 [BilibiliConfig] 模板
	override, _ := LoadVideoUploadConfigOverride(t.StateManager.CurrentDir)
	if override != nil {
		if override.Title != nil && strings.TrimSpace(*override.Title) != "" {
			title = strings.TrimSpace(*override.Title)
		}
		if override.Description != nil {
			desc = *override.Description
		}
		if override.Tags != nil {
			tags = strings.TrimSpace(*override.Tags)
		}
	}

	// 检查是否有中文字幕
	zhSRTPath := filepath.Join(t.StateManager.CurrentDir, "zh.srt")
	hasZhSubtitle := false
	if _, err := os.Stat(zhSRTPath); err == nil {
		hasZhSubtitle = true
		t.App.Logger.Info("✓ 检测到中文字幕文件")
	}
	if override != nil && override.SkipSubtitleUpload != nil && *override.SkipSubtitleUpload {
		hasZhSubtitle = false
	}

	// 更新video对象的Title为翻译后的标题
	video.Title = title
	t.App.Logger.Infof("✓ 设置视频Title为: %s", title)

	// 读取配置（单视频覆盖 > 全局 [BilibiliConfig] > DefaultBilibiliConfig）
	defaults := types.DefaultBilibiliConfig()
	biliConfig := t.App.Config.GetBilibiliConfig()

	copyright := biliConfig.Copyright
	if copyright != 1 && copyright != 2 {
		copyright = defaults.Copyright
	}
	noReprint := biliConfig.NoReprint
	source := strings.TrimSpace(biliConfig.Source)
	tid := biliConfig.Tid
	if tid <= 0 {
		tid = defaults.Tid
	}
	dynamic := biliConfig.Dynamic
	openElec := biliConfig.OpenElec
	selectionReserve := biliConfig.SelectionReserve
	upSelectionReply := biliConfig.UpSelectionReply
	upCloseReply := biliConfig.UpCloseReply
	upCloseReward := biliConfig.UpCloseReward

	if override != nil {
		if override.Copyright != nil && (*override.Copyright == 1 || *override.Copyright == 2) {
			copyright = *override.Copyright
		}
		if override.NoReprint != nil && (*override.NoReprint == 0 || *override.NoReprint == 1) {
			noReprint = *override.NoReprint
		}
		if override.Source != nil {
			source = strings.TrimSpace(*override.Source)
		}
		if override.Tid != nil && *override.Tid > 0 {
			tid = *override.Tid
		}
		if override.Dynamic != nil {
			dynamic = *override.Dynamic
		}
		if override.OpenElec != nil && (*override.OpenElec == 0 || *override.OpenElec == 1) {
			openElec = *override.OpenElec
		}
		if override.SelectionReserve != nil && *override.SelectionReserve >= 0 {
			selectionReserve = *override.SelectionReserve
		}
		if override.UpSelectionReply != nil && (*override.UpSelectionReply == 0 || *override.UpSelectionReply == 1) {
			upSelectionReply = *override.UpSelectionReply
		}
		if override.UpCloseReply != nil && (*override.UpCloseReply == 0 || *override.UpCloseReply == 1) {
			upCloseReply = *override.UpCloseReply
		}
		if override.UpCloseReward != nil && (*override.UpCloseReward == 0 || *override.UpCloseReward == 1) {
			upCloseReward = *override.UpCloseReward
		}
	}

	// 如果是转载且没有提供来源，使用视频URL作为来源
	if copyright == 2 && source == "" {
		if savedVideo != nil && strings.TrimSpace(savedVideo.URL) != "" {
			source = strings.TrimSpace(savedVideo.URL)
		} else if strings.HasPrefix(t.StateManager.VideoID, "dy_") {
			id := strings.TrimPrefix(t.StateManager.VideoID, "dy_")
			if isAllDigits(id) {
				source = "https://www.douyin.com/video/" + id
			} else if id != "" {
				source = "https://v.douyin.com/" + id + "/"
			}
		} else {
			source = fmt.Sprintf("https://www.youtube.com/watch?v=%s", t.StateManager.VideoID)
		}
	}

	studio := &bilibili.Studio{
		Copyright:     copyright,
		Title:         t.truncateTitle(title, 80), // B站标题最长80字符
		Desc:          desc,
		Tag:           tags,
		Tid:           tid,
		Cover:         coverURL, // 使用上传的封面URL
		Dynamic:       dynamic,
		OpenSubtitle:  hasZhSubtitle, // 如果有中文字幕则开启
		Interactive:   0,
		Dolby:         0,
		LosslessMusic: 0,
		NoReprint:     noReprint,
		OpenElec:      openElec,
		Videos: []bilibili.Video{
			*video,
		},
		Source: source,
	}

	// 记录暂不支持的高级配置（需要SDK更新）
	if selectionReserve > 0 {
		t.App.Logger.Warnf("⚠️ 参与活动功能(selection_reserve=%d)暂不被SDK支持，已忽略", selectionReserve)
	}
	if upSelectionReply > 0 {
		t.App.Logger.Warnf("⚠️ 推荐评论功能(up_selection_reply=%d)暂不被SDK支持，已忽略", upSelectionReply)
	}
	if upCloseReply > 0 {
		t.App.Logger.Warnf("⚠️ 关闭评论功能(up_close_reply=%d)暂不被SDK支持，已忽略", upCloseReply)
	}
	if upCloseReward > 0 {
		t.App.Logger.Warnf("⚠️ 关闭打赏功能(up_close_reward=%d)暂不被SDK支持，已忽略", upCloseReward)
	}

	t.App.Logger.Infof("📋 投稿信息:")
	t.App.Logger.Infof("  标题: %s", studio.Title)
	t.App.Logger.Infof("  简介: %s", t.truncateString(studio.Desc, 100))
	t.App.Logger.Infof("  标签: %s", studio.Tag)
	t.App.Logger.Infof("  分区: %d", studio.Tid)
	t.App.Logger.Infof("  封面: %s", studio.Cover)
	t.App.Logger.Infof("  字幕: %v", studio.OpenSubtitle)
	t.App.Logger.Infof("  类型: %d (1=自制, 2=转载)", studio.Copyright)
	if studio.Copyright == 2 {
		t.App.Logger.Infof("  来源: %s", studio.Source)
	}

	return studio
}

// truncateString 截断字符串用于日志显示
func (t *UploadToBilibili) truncateString(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// truncateTitle 截断标题到指定长度
func (t *UploadToBilibili) truncateTitle(title string, maxLen int) string {
	runes := []rune(title)
	if len(runes) <= maxLen {
		return title
	}
	return string(runes[:maxLen-3]) + "..."
}

// getUserFriendlyError 将技术错误转换为用户友好的错误信息
func (t *UploadToBilibili) getUserFriendlyError(err error, operation string) string {
	errorStr := err.Error()

	// 网络相关错误
	if strings.Contains(errorStr, "broken pipe") || strings.Contains(errorStr, "connection reset") {
		return fmt.Sprintf("%s失败：网络连接中断，请检查网络状态后重试", operation)
	}

	if strings.Contains(errorStr, "timeout") || strings.Contains(errorStr, "deadline exceeded") {
		return fmt.Sprintf("%s失败：网络超时，请稍后重试", operation)
	}

	if strings.Contains(errorStr, "connection refused") {
		return fmt.Sprintf("%s失败：无法连接到B站服务器，请检查网络连接", operation)
	}

	if strings.Contains(errorStr, "no such host") || strings.Contains(errorStr, "dns") {
		return fmt.Sprintf("%s失败：网络域名解析失败，请检查网络设置", operation)
	}

	// 文件相关错误
	if strings.Contains(errorStr, "no such file") || strings.Contains(errorStr, "file not found") {
		return fmt.Sprintf("%s失败：找不到视频文件，请确认文件已正确下载", operation)
	}

	if strings.Contains(errorStr, "permission denied") {
		return fmt.Sprintf("%s失败：文件访问权限不足", operation)
	}

	if strings.Contains(errorStr, "file too large") {
		return fmt.Sprintf("%s失败：文件过大，超出B站上传限制", operation)
	}

	// B站API相关错误
	if strings.Contains(errorStr, "401") || strings.Contains(errorStr, "unauthorized") {
		return fmt.Sprintf("%s失败：登录状态已过期，请重新登录", operation)
	}

	if strings.Contains(errorStr, "403") || strings.Contains(errorStr, "forbidden") {
		return fmt.Sprintf("%s失败：账号权限不足或被限制", operation)
	}

	if strings.Contains(errorStr, "429") || strings.Contains(errorStr, "rate limit") {
		return fmt.Sprintf("%s失败：操作频率过快，请稍后再试", operation)
	}

	if strings.Contains(errorStr, "500") || strings.Contains(errorStr, "internal server error") {
		return fmt.Sprintf("%s失败：B站服务器临时异常，请稍后重试", operation)
	}

	if strings.Contains(errorStr, "upload chunks") {
		return fmt.Sprintf("%s失败：视频分片上传中断，可能是网络不稳定导致，请重试", operation)
	}

	// 通用错误处理
	if strings.Contains(errorStr, "failed to") {
		return fmt.Sprintf("%s失败：操作执行失败，请稍后重试", operation)
	}

	// 如果是未知错误，返回简化的错误信息
	return fmt.Sprintf("%s失败：发生未知错误，请重试或联系技术支持", operation)
}
