package handlers

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
)

const (
	uploadConfigFilename  = "upload_config.json"
	maxBiliTitleRunes     = 80
	maxBiliDescRunes      = 2000
	defaultBiliUploadTags = "视频"
)

var (
	uploadTitleHashtagRe = regexp.MustCompile(`\s*#[^\s#]+`)
	uploadMultiSpaceRe   = regexp.MustCompile(`\s+`)
)

// VideoUploadConfigOverride 单条视频的投稿覆盖配置（指针字段区分「未覆盖」与「显式置零/置空」）。
type VideoUploadConfigOverride struct {
	Title              *string `json:"title,omitempty"`
	Description        *string `json:"description,omitempty"`
	Tags               *string `json:"tags,omitempty"`
	Copyright          *int    `json:"copyright,omitempty"`
	Source             *string `json:"source,omitempty"`
	Tid                *int    `json:"tid,omitempty"`
	Dynamic            *string `json:"dynamic,omitempty"`
	NoReprint          *int    `json:"no_reprint,omitempty"`
	OpenElec           *int    `json:"open_elec,omitempty"`
	SelectionReserve   *int64  `json:"selection_reserve,omitempty"`
	UpSelectionReply   *int    `json:"up_selection_reply,omitempty"`
	UpCloseReply       *int    `json:"up_close_reply,omitempty"`
	UpCloseReward      *int    `json:"up_close_reward,omitempty"`
	SkipSubtitleUpload *bool   `json:"skip_subtitle_upload,omitempty"`
	SkipSubtitles      *bool   `json:"skip_subtitles,omitempty"`
}

// EffectiveUploadConfig 合并单视频覆盖与全局 [BilibiliConfig] 模板后的生效投稿配置。
type EffectiveUploadConfig struct {
	Title              string `json:"title"`
	Description        string `json:"description"`
	Tags               string `json:"tags"`
	Copyright          int    `json:"copyright"`
	Source             string `json:"source"`
	Tid                int    `json:"tid"`
	Dynamic            string `json:"dynamic"`
	NoReprint          int    `json:"no_reprint"`
	OpenElec           int    `json:"open_elec"`
	SelectionReserve   int64  `json:"selection_reserve"`
	UpSelectionReply   int    `json:"up_selection_reply"`
	UpCloseReply       int    `json:"up_close_reply"`
	UpCloseReward      int    `json:"up_close_reward"`
	SkipSubtitleUpload bool   `json:"skip_subtitle_upload"`
	SkipSubtitles      bool   `json:"skip_subtitles"`
	Customized         bool   `json:"customized"`
}

// LoadVideoUploadConfigOverride 读取 <videoDir>/upload_config.json；文件不存在时返回 (nil, nil)。
func LoadVideoUploadConfigOverride(videoDir string) (*VideoUploadConfigOverride, error) {
	if strings.TrimSpace(videoDir) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(videoDir, uploadConfigFilename))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var cfg VideoUploadConfigOverride
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// SaveVideoUploadConfigOverride 保存单视频投稿覆盖配置到 <videoDir>/upload_config.json。
func SaveVideoUploadConfigOverride(videoDir string, cfg *VideoUploadConfigOverride) error {
	if strings.TrimSpace(videoDir) == "" || cfg == nil {
		return nil
	}
	if err := os.MkdirAll(videoDir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(videoDir, uploadConfigFilename), data, 0644)
}

// MergeVideoUploadConfigOverride 将局部字段合并到已有 upload_config.json 中。
func MergeVideoUploadConfigOverride(videoDir string, patch func(*VideoUploadConfigOverride)) error {
	if strings.TrimSpace(videoDir) == "" || patch == nil {
		return nil
	}
	existing, err := LoadVideoUploadConfigOverride(videoDir)
	if err != nil || existing == nil {
		existing = &VideoUploadConfigOverride{}
	}
	patch(existing)
	return SaveVideoUploadConfigOverride(videoDir, existing)
}

// DeleteVideoUploadConfigOverride 删除单视频投稿覆盖配置（恢复为全局模板）。
func DeleteVideoUploadConfigOverride(videoDir string) error {
	if strings.TrimSpace(videoDir) == "" {
		return nil
	}
	err := os.Remove(filepath.Join(videoDir, uploadConfigFilename))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ResetUploadMetadataOverride 仅重置单视频投稿元数据/参数覆盖项，保留提交或步骤流程设置的 skip_subtitles / skip_subtitle_upload 标记。
func ResetUploadMetadataOverride(videoDir string) error {
	if strings.TrimSpace(videoDir) == "" {
		return nil
	}
	existing, err := LoadVideoUploadConfigOverride(videoDir)
	if err != nil || existing == nil {
		return DeleteVideoUploadConfigOverride(videoDir)
	}
	if existing.SkipSubtitles == nil && existing.SkipSubtitleUpload == nil {
		return DeleteVideoUploadConfigOverride(videoDir)
	}
	preserved := &VideoUploadConfigOverride{
		SkipSubtitles:      existing.SkipSubtitles,
		SkipSubtitleUpload: existing.SkipSubtitleUpload,
	}
	return SaveVideoUploadConfigOverride(videoDir, preserved)
}

// HasUploadCustomization 判断是否存在非空投稿自定义覆盖项。
func (o *VideoUploadConfigOverride) HasUploadCustomization() bool {
	if o == nil {
		return false
	}
	return o.Title != nil || o.Description != nil || o.Tags != nil ||
		o.Copyright != nil || o.Source != nil || o.Tid != nil ||
		o.Dynamic != nil || o.NoReprint != nil || o.OpenElec != nil ||
		o.SelectionReserve != nil || o.UpSelectionReply != nil ||
		o.UpCloseReply != nil || o.UpCloseReward != nil
}

func cleanTitleHashtags(title string) string {
	cleaned := uploadTitleHashtagRe.ReplaceAllString(title, "")
	cleaned = strings.TrimSpace(cleaned)
	cleaned = uploadMultiSpaceRe.ReplaceAllString(cleaned, " ")
	return cleaned
}

func isValidBilibiliDescription(desc string) bool {
	trimmed := strings.TrimSpace(desc)
	if trimmed == "" {
		return false
	}
	invalidDescriptions := []string{
		"YouTube",
		"自动上传的视频",
		"Uploaded by",
		"Auto-generated",
	}
	for _, invalid := range invalidDescriptions {
		if strings.Contains(trimmed, invalid) && len(trimmed) < 50 {
			return false
		}
	}
	return true
}

func normalizeUploadTags(raw string) string {
	raw = strings.ReplaceAll(raw, "，", ",")
	parts := strings.Split(raw, ",")
	cleaned := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		tag := strings.TrimSpace(p)
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		cleaned = append(cleaned, tag)
	}
	return strings.Join(cleaned, ",")
}

func truncateRunes(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen])
}

func resolveDefaultReprintSource(savedVideo *model.SavedVideo, videoID string) string {
	if savedVideo != nil && strings.TrimSpace(savedVideo.URL) != "" {
		return strings.TrimSpace(savedVideo.URL)
	}
	if videoID == "" && savedVideo != nil {
		videoID = savedVideo.VideoID
	}
	if videoID == "" {
		return ""
	}
	if strings.HasPrefix(videoID, "dy_") {
		id := strings.TrimPrefix(videoID, "dy_")
		if isAllDigits(id) {
			return "https://www.douyin.com/video/" + id
		}
		if id != "" {
			return "https://v.douyin.com/" + id + "/"
		}
		return ""
	}
	if strings.HasPrefix(videoID, "BV") || strings.HasPrefix(videoID, "bv") {
		return "https://www.bilibili.com/video/" + videoID
	}
	return fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)
}

func appendSourceFooterAndTruncate(desc string, copyright int, sourceURL string) string {
	linkSuffix := ""
	if copyright == 2 && strings.TrimSpace(sourceURL) != "" &&
		!strings.Contains(desc, sourceURL) && !strings.Contains(desc, "原视频链接：") {
		linkSuffix = fmt.Sprintf("\n\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n📺 原视频链接：%s\n🔄 本视频为转载内容，仅供学习交流使用", sourceURL)
	}

	linkSuffixLen := len([]rune(linkSuffix))
	descRunes := []rune(desc)

	if linkSuffix != "" {
		maxAllowedDesc := maxBiliDescRunes - linkSuffixLen - 20
		if maxAllowedDesc < 0 {
			maxAllowedDesc = 0
		}
		if len(descRunes) > maxAllowedDesc {
			if maxAllowedDesc > 3 {
				desc = string(descRunes[:maxAllowedDesc]) + "..."
			} else {
				desc = ""
			}
		}
		desc += linkSuffix
	}

	if len([]rune(desc)) > maxBiliDescRunes {
		desc = string([]rune(desc)[:maxBiliDescRunes])
	}
	return desc
}

// ResolveEffectiveUploadConfig 按优先级合并：单视频覆盖 > 全局 [BilibiliConfig] > DefaultBilibiliConfig。
// 预览接口与实际投稿（buildStudioInfo）共用此函数，确保模板、UseOriginalTitle/Desc、来源尾注与字数截断完全一致。
func ResolveEffectiveUploadConfig(
	videoDir string,
	global types.BilibiliConfig,
	savedVideo *model.SavedVideo,
	meta *VideoMetadata,
) EffectiveUploadConfig {
	def := types.DefaultBilibiliConfig()

	effective := EffectiveUploadConfig{
		Copyright:        global.Copyright,
		Source:           strings.TrimSpace(global.Source),
		Tid:              global.Tid,
		Dynamic:          global.Dynamic,
		NoReprint:        global.NoReprint,
		OpenElec:         global.OpenElec,
		SelectionReserve: global.SelectionReserve,
		UpSelectionReply: global.UpSelectionReply,
		UpCloseReply:     global.UpCloseReply,
		UpCloseReward:    global.UpCloseReward,
	}
	if effective.Copyright != 1 && effective.Copyright != 2 {
		effective.Copyright = def.Copyright
	}
	if effective.Tid <= 0 {
		effective.Tid = def.Tid
	}

	var rawOrigTitle, rawOrigDesc, generatedTitle, generatedDesc, defaultTags, videoID string
	if savedVideo != nil {
		videoID = savedVideo.VideoID
		rawOrigTitle = savedVideo.Title
		rawOrigDesc = savedVideo.Description
		generatedTitle = strings.TrimSpace(savedVideo.GeneratedTitle)
		generatedDesc = strings.TrimSpace(savedVideo.GeneratedDesc)
		defaultTags = normalizeUploadTags(savedVideo.GeneratedTags)
	}
	if meta != nil {
		if generatedTitle == "" && strings.TrimSpace(meta.Title) != "" {
			generatedTitle = strings.TrimSpace(meta.Title)
		}
		if generatedDesc == "" && strings.TrimSpace(meta.Description) != "" {
			generatedDesc = strings.TrimSpace(meta.Description)
		}
		if defaultTags == "" && len(meta.Tags) > 0 {
			defaultTags = normalizeUploadTags(strings.Join(meta.Tags, ","))
		}
	}

	cleanedOriginalTitle := cleanTitleHashtags(rawOrigTitle)

	// 1. 标题优先级：CustomTitleTemplate > UseOriginalTitle > generatedTitle > cleanedOriginalTitle > videoID
	var title string
	if strings.TrimSpace(global.CustomTitleTemplate) != "" {
		title = global.CustomTitleTemplate
		title = strings.ReplaceAll(title, "{original_title}", cleanedOriginalTitle)
		title = strings.ReplaceAll(title, "{ai_title}", generatedTitle)
		title = strings.TrimSpace(title)
	}
	if title == "" {
		if global.UseOriginalTitle && cleanedOriginalTitle != "" {
			title = cleanedOriginalTitle
		} else if generatedTitle != "" {
			title = generatedTitle
		} else if cleanedOriginalTitle != "" {
			title = cleanedOriginalTitle
		} else {
			title = videoID
		}
	}

	// 2. 简介优先级：CustomDescTemplate > UseOriginalDesc > generatedDesc > valid original desc
	var desc string
	validOrigDesc := ""
	if isValidBilibiliDescription(rawOrigDesc) {
		validOrigDesc = strings.TrimSpace(rawOrigDesc)
	}
	if strings.TrimSpace(global.CustomDescTemplate) != "" {
		desc = global.CustomDescTemplate
		desc = strings.ReplaceAll(desc, "{original_desc}", rawOrigDesc)
		desc = strings.ReplaceAll(desc, "{ai_desc}", generatedDesc)
	} else if global.UseOriginalDesc {
		if validOrigDesc != "" {
			desc = validOrigDesc
		} else if generatedDesc != "" {
			desc = generatedDesc
		}
	} else if generatedDesc != "" {
		desc = generatedDesc
	} else if validOrigDesc != "" {
		desc = validOrigDesc
	}

	// 3. 标签兜底：DB > meta.json > "视频"
	tags := defaultTags
	if tags == "" {
		tags = defaultBiliUploadTags
	}

	// 4. 应用单视频覆盖（空 title/tags 不会覆盖已有默认值）
	override, err := LoadVideoUploadConfigOverride(videoDir)
	if err == nil && override != nil {
		effective.Customized = override.HasUploadCustomization()
		if override.Title != nil && strings.TrimSpace(*override.Title) != "" {
			title = strings.TrimSpace(*override.Title)
		}
		if override.Description != nil {
			desc = *override.Description
		}
		if override.Tags != nil {
			if normalized := normalizeUploadTags(*override.Tags); normalized != "" {
				tags = normalized
			}
		}
		if override.Copyright != nil && (*override.Copyright == 1 || *override.Copyright == 2) {
			effective.Copyright = *override.Copyright
		}
		if override.Source != nil {
			effective.Source = strings.TrimSpace(*override.Source)
		}
		if override.Tid != nil && *override.Tid > 0 {
			effective.Tid = *override.Tid
		}
		if override.Dynamic != nil {
			effective.Dynamic = *override.Dynamic
		}
		if override.NoReprint != nil && (*override.NoReprint == 0 || *override.NoReprint == 1) {
			effective.NoReprint = *override.NoReprint
		}
		if override.OpenElec != nil && (*override.OpenElec == 0 || *override.OpenElec == 1) {
			effective.OpenElec = *override.OpenElec
		}
		if override.SelectionReserve != nil && *override.SelectionReserve >= 0 {
			effective.SelectionReserve = *override.SelectionReserve
		}
		if override.UpSelectionReply != nil && (*override.UpSelectionReply == 0 || *override.UpSelectionReply == 1) {
			effective.UpSelectionReply = *override.UpSelectionReply
		}
		if override.UpCloseReply != nil && (*override.UpCloseReply == 0 || *override.UpCloseReply == 1) {
			effective.UpCloseReply = *override.UpCloseReply
		}
		if override.UpCloseReward != nil && (*override.UpCloseReward == 0 || *override.UpCloseReward == 1) {
			effective.UpCloseReward = *override.UpCloseReward
		}
		if override.SkipSubtitleUpload != nil {
			effective.SkipSubtitleUpload = *override.SkipSubtitleUpload
		}
		if override.SkipSubtitles != nil {
			effective.SkipSubtitles = *override.SkipSubtitles
		}
	}

	// 5. 版权与来源一致性：自制必须清空 source；转载缺省自动补原视频 URL
	if effective.Copyright == 1 {
		effective.Source = ""
	} else if effective.Copyright == 2 && effective.Source == "" {
		effective.Source = resolveDefaultReprintSource(savedVideo, videoID)
	}

	// 6. 统一后处理：80 字标题截断 + 转载来源尾注 + 2000 字简介截断
	effective.Title = truncateRunes(title, maxBiliTitleRunes)
	footerURL := ""
	if savedVideo != nil && strings.TrimSpace(savedVideo.URL) != "" {
		footerURL = strings.TrimSpace(savedVideo.URL)
	} else {
		footerURL = effective.Source
	}
	effective.Description = appendSourceFooterAndTruncate(desc, effective.Copyright, footerURL)
	effective.Tags = tags

	return effective
}
