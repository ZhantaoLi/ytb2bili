package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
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

		// 仅回写 BVID/AID，不在此处覆盖 status，由调用方（UploadScheduler / RunSingleTaskStep）原子推进为 300 或 400
		if t.SavedVideoService != nil && t.SavedVideoService.DB != nil {
			if err := t.SavedVideoService.DB.Model(&model.SavedVideo{}).
				Where("id = ?", savedVideo.ID).
				UpdateColumns(map[string]interface{}{
					"bili_bvid": savedVideo.BiliBVID,
					"bili_aid":  savedVideo.BiliAID,
				}).Error; err != nil {
				t.App.Logger.Errorf("❌ 保存上传 BVID/AID 到数据库失败: %v", err)
			} else {
				t.App.Logger.Info("✅ 上传 BVID/AID 已保存到数据库")
			}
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

// buildStudioInfo 构建投稿信息（与预览接口共用 ResolveEffectiveUploadConfig，保证模板、尾注、截断和单视频覆盖完全一致）
func (t *UploadToBilibili) buildStudioInfo(video *bilibili.Video, coverURL string, context map[string]interface{}) *bilibili.Studio {
	var savedVideo *model.SavedVideo
	var err error
	if t.SavedVideoService != nil {
		savedVideo, err = t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID)
	} else {
		err = fmt.Errorf("SavedVideoService 未初始化")
	}
	if err != nil {
		t.App.Logger.Warnf("⚠️ 无法从数据库获取视频信息: %v，将使用默认值", err)
		savedVideo = &model.SavedVideo{VideoID: t.StateManager.VideoID}
	}

	var meta *VideoMetadata
	if data, readErr := os.ReadFile(filepath.Join(t.StateManager.CurrentDir, "meta.json")); readErr == nil {
		var parsed VideoMetadata
		if json.Unmarshal(data, &parsed) == nil {
			meta = &parsed
		}
	}

	biliConfig := t.App.Config.GetBilibiliConfig()
	effective := ResolveEffectiveUploadConfig(t.StateManager.CurrentDir, biliConfig, savedVideo, meta)

	// 封面上传已移至 Execute 方法处理，此处仅接收 coverURL
	if coverURL != "" {
		t.App.Logger.Infof("🖼️ 使用封面URL: %s", coverURL)
	} else if context["cover_image_path"] != nil {
		t.App.Logger.Warn("⚠️ 有封面图片路径但未上传成功，视频可能使用默认截屏封面")
	}

	// 检查是否有中文字幕
	zhSRTPath := filepath.Join(t.StateManager.CurrentDir, "zh.srt")
	hasZhSubtitle := false
	if info, statErr := os.Stat(zhSRTPath); statErr == nil && !info.IsDir() && info.Size() > 0 {
		hasZhSubtitle = true
		t.App.Logger.Info("✓ 检测到中文字幕文件")
	}
	if effective.SkipSubtitleUpload {
		hasZhSubtitle = false
	}

	// 更新 video 对象的 Title 为截断后的最终标题
	video.Title = effective.Title
	t.App.Logger.Infof("✓ 设置视频Title为: %s", effective.Title)

	studio := &bilibili.Studio{
		Copyright:     effective.Copyright,
		Title:         effective.Title,
		Desc:          effective.Description,
		Tag:           effective.Tags,
		Tid:           effective.Tid,
		Cover:         coverURL,
		Dynamic:       effective.Dynamic,
		OpenSubtitle:  hasZhSubtitle,
		Interactive:   0,
		Dolby:         0,
		LosslessMusic: 0,
		NoReprint:     effective.NoReprint,
		OpenElec:      effective.OpenElec,
		Videos: []bilibili.Video{
			*video,
		},
		Source: effective.Source,
	}

	// 记录暂不支持的高级配置（需要SDK更新）
	if effective.SelectionReserve > 0 {
		t.App.Logger.Warnf("⚠️ 参与活动功能(selection_reserve=%d)暂不被SDK支持，已忽略", effective.SelectionReserve)
	}
	if effective.UpSelectionReply > 0 {
		t.App.Logger.Warnf("⚠️ 推荐评论功能(up_selection_reply=%d)暂不被SDK支持，已忽略", effective.UpSelectionReply)
	}
	if effective.UpCloseReply > 0 {
		t.App.Logger.Warnf("⚠️ 关闭评论功能(up_close_reply=%d)暂不被SDK支持，已忽略", effective.UpCloseReply)
	}
	if effective.UpCloseReward > 0 {
		t.App.Logger.Warnf("⚠️ 关闭打赏功能(up_close_reward=%d)暂不被SDK支持，已忽略", effective.UpCloseReward)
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
