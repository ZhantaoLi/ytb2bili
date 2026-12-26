package handlers

import (
	"fmt"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/services"
	"github.com/ZhantaoLi/ytb2bili/internal/storage"
	"github.com/ZhantaoLi/ytb2bili/pkg/cos"
	"github.com/difyz9/bilibili-go-sdk/bilibili"
	"os"
	"path/filepath"
	"strings"
)

type subtitleUploader interface {
	UploadSubtitle(bvid, srtPath, language string) error
}

// mapSubtitleUploadLanguage 将常见地区/脚本子标签归一化为 B 站字幕接口稳妥接受的语言码。
func mapSubtitleUploadLanguage(language string) string {
	trimmed := strings.TrimSpace(language)
	switch trimmed {
	case "zh-CN", "zh-Hans", "zh":
		return "zh"
	case "en-US", "en-GB", "en":
		return "en"
	default:
		return trimmed
	}
}

func isInvalidSubtitleLanguageError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "79011") || strings.Contains(msg, "不合法的语言")
}

func (t *UploadSubtitleToBilibili) uploadSubtitleWithFallback(uploader subtitleUploader, bvid, srtPath, language string) (string, error) {
	err := uploader.UploadSubtitle(bvid, srtPath, language)
	if err == nil {
		return language, nil
	}
	if !isInvalidSubtitleLanguageError(err) {
		return language, err
	}
	fallback := mapSubtitleUploadLanguage(language)
	if fallback == "" || fallback == language {
		return language, err
	}
	if t.App != nil && t.App.Logger != nil {
		t.App.Logger.Warnf("⚠️ B 站拒绝字幕语言码 %q，自动回退为 %q 重试", language, fallback)
	}
	return fallback, uploader.UploadSubtitle(bvid, srtPath, fallback)
}

type UploadSubtitleToBilibili struct {
	base.BaseTask
	App               *core.AppServer
	SavedVideoService *services.SavedVideoService
	LoginStore        *storage.LoginStore
}

func NewUploadSubtitleToBilibili(name string, app *core.AppServer, stateManager *manager.StateManager, client *cos.CosClient, savedVideoService *services.SavedVideoService) *UploadSubtitleToBilibili {
	return &UploadSubtitleToBilibili{
		BaseTask: base.BaseTask{
			Name:         name,
			StateManager: stateManager,
			Client:       client,
		},
		App:               app,
		SavedVideoService: savedVideoService,
	}
}

func (t *UploadSubtitleToBilibili) Execute(context map[string]interface{}) bool {
	t.App.Logger.Info("========================================")
	t.App.Logger.Info("开始上传字幕到 Bilibili")
	t.App.Logger.Info("========================================")

	// 0. 检查单视频是否配置为跳过字幕上传
	if t.StateManager != nil {
		if override, err := LoadVideoUploadConfigOverride(t.StateManager.CurrentDir); err == nil && override != nil && override.SkipSubtitleUpload != nil && *override.SkipSubtitleUpload {
			reason := "该视频已设置为跳过字幕上传"
			t.App.Logger.Infof("⏭️  %s (VideoID=%s)", reason, t.StateManager.VideoID)
			context["step_skipped"] = true
			context["skip_reason"] = reason
			return true
		}
	}

	// 1. 检查是否有BVID（视频已上传成功）
	bvid, exists := context["bili_bvid"].(string)
	if !exists || bvid == "" {
		// 尝试从数据库获取BVID
		savedVideo, err := t.SavedVideoService.GetVideoByVideoID(t.StateManager.VideoID)
		if err != nil || savedVideo.BiliBVID == "" {
			errMsg := "未找到 BVID，无法上传字幕到 Bilibili"
			if err != nil {
				errMsg = fmt.Sprintf("%s: %v", errMsg, err)
			}
			t.App.Logger.Warnf("⚠️  %s", errMsg)
			context["error"] = errMsg
			return false
		}
		bvid = savedVideo.BiliBVID
	}

	t.App.Logger.Infof("📺 视频BVID: %s", bvid)

	// 2. 先确认字幕文件存在，避免缺少产物时把任务标记为成功。
	subtitleFiles := t.findSubtitleFiles()
	if len(subtitleFiles) == 0 {
		errMsg := "未找到字幕文件，无法上传字幕到 Bilibili"
		t.App.Logger.Warnf("⚠️  %s", errMsg)
		context["error"] = errMsg
		return false
	}

	// 3. 检查登录信息
	loginStore := t.LoginStore
	if loginStore == nil {
		loginStore = storage.GetDefaultStore()
	}
	if !loginStore.IsValid() {
		t.App.Logger.Error("❌ 没有有效的 Bilibili 登录信息，无法上传字幕")
		context["error"] = "未登录 Bilibili"
		return false
	}

	loginInfo, err := loginStore.Load()
	if err != nil {
		t.App.Logger.Errorf("❌ 加载登录信息失败: %v", err)
		context["error"] = "加载登录信息失败"
		return false
	}

	// 4. 创建 Bilibili 客户端和字幕上传器
	client := bilibili.NewClient()
	uploader := bilibili.NewSubtitleUploader(client, loginInfo)

	// 5. 上传字幕文件
	uploadedCount := 0
	primaryChinesePresent := false
	primaryChineseUploaded := false
	var lastErr error
	for _, subtitleFile := range subtitleFiles {
		isPrimaryZh := subtitleFile.Language == "zh-Hans" || subtitleFile.Language == "zh-CN"
		if isPrimaryZh {
			primaryChinesePresent = true
		}
		t.App.Logger.Infof("📝 正在上传字幕: %s (%s)", filepath.Base(subtitleFile.Path), subtitleFile.Language)

		usedLang, err := t.uploadSubtitleWithFallback(uploader, bvid, subtitleFile.Path, subtitleFile.Language)
		if err != nil {
			lastErr = err
			t.App.Logger.Errorf("❌ 上传字幕失败 %s: %v", subtitleFile.Path, err)
			continue
		}

		t.App.Logger.Infof("✅ 字幕上传成功: %s (%s)", filepath.Base(subtitleFile.Path), usedLang)
		uploadedCount++
		if isPrimaryZh {
			primaryChineseUploaded = true
		}
	}

	// 6. 记录结果：若存在主中文字幕但上传失败，不得仅因原文字幕成功而标记完成
	if primaryChinesePresent && !primaryChineseUploaded {
		errMsg := "中文字幕上传失败"
		if lastErr != nil {
			errMsg = fmt.Sprintf("中文字幕上传失败: %v", lastErr)
		}
		t.App.Logger.Errorf("❌ %s", errMsg)
		context["error"] = errMsg
		return false
	}

	if uploadedCount > 0 {
		t.App.Logger.Info("========================================")
		t.App.Logger.Infof("✅ 字幕上传完成！成功上传 %d 个字幕文件", uploadedCount)
		t.App.Logger.Infof("  视频链接: https://www.bilibili.com/video/%s", bvid)
		t.App.Logger.Info("========================================")

		context["subtitle_upload_count"] = uploadedCount
		return true
	}
	t.App.Logger.Error("❌ 没有成功上传任何字幕文件")
	context["error"] = "字幕上传失败"
	return false
}

// SubtitleFileInfo 字幕文件信息
type SubtitleFileInfo struct {
	Path     string
	Language string
}

// inferOriginalSubtitleLanguage 根据目录中的语言副件、probe.json 或文本字符集推断 en.srt（OriginalSRT）的真实语种。
func inferOriginalSubtitleLanguage(videoDir, srtPath string) string {
	// 1. 检查是否存在同目录的其他非 zh/en 语种文件（bcut_handler 会同步写入 <baseLang>.srt）
	for _, cand := range []struct {
		file string
		lang string
	}{
		{"ja.srt", "ja"},
		{"ko.srt", "ko"},
		{"fr.srt", "fr"},
		{"de.srt", "de"},
		{"es.srt", "es"},
		{"ru.srt", "ru"},
	} {
		if info, err := os.Stat(filepath.Join(videoDir, cand.file)); err == nil && !info.IsDir() && info.Size() > 0 {
			return cand.lang
		}
	}
	// 2. 基于 SRT 内容脚本分布推断（日文假名 / 韩文谚文 / 中文汉字）
	if raw, err := os.ReadFile(srtPath); err == nil && len(raw) > 0 {
		if len(raw) > 8192 {
			raw = raw[:8192]
		}
		var han, kana, hangul, latin int
		for _, r := range string(raw) {
			switch {
			case (r >= 0x3040 && r <= 0x30FF):
				kana++
			case (r >= 0xAC00 && r <= 0xD7AF):
				hangul++
			case (r >= 0x4E00 && r <= 0x9FFF):
				han++
			case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
				latin++
			}
		}
		if kana >= 10 {
			return "ja"
		}
		if hangul >= 10 {
			return "ko"
		}
		if han >= 20 && han > latin {
			return "zh-Hans"
		}
	}
	return "en"
}

// findSubtitleFiles 查找字幕文件（忽略空文件、目录以及临时产物 zh_optimized.srt）
func (t *UploadSubtitleToBilibili) findSubtitleFiles() []SubtitleFileInfo {
	var subtitleFiles []SubtitleFileInfo

	seenLang := make(map[string]bool)

	zhPath := filepath.Join(t.StateManager.CurrentDir, "zh.srt")
	if info, err := os.Stat(zhPath); err == nil && !info.IsDir() && info.Size() > 0 {
		seenLang["zh-Hans"] = true
		subtitleFiles = append(subtitleFiles, SubtitleFileInfo{
			Path:     zhPath,
			Language: "zh-Hans",
		})
		t.App.Logger.Infof("🎯 找到字幕文件: zh.srt (zh-Hans)")
	}

	origPath := filepath.Join(t.StateManager.CurrentDir, "en.srt")
	if info, err := os.Stat(origPath); err == nil && !info.IsDir() && info.Size() > 0 {
		lang := inferOriginalSubtitleLanguage(t.StateManager.CurrentDir, origPath)
		if !seenLang[lang] {
			seenLang[lang] = true
			subtitleFiles = append(subtitleFiles, SubtitleFileInfo{
				Path:     origPath,
				Language: lang,
			})
			t.App.Logger.Infof("🎯 找到字幕文件: en.srt (%s)", lang)
		}
	}

	return subtitleFiles
}
