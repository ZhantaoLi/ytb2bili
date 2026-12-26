package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
)

const uploadConfigFilename = "upload_config.json"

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

// HasUploadCustomization 判断是否存在非空覆盖项。
func (o *VideoUploadConfigOverride) HasUploadCustomization() bool {
	if o == nil {
		return false
	}
	return o.Title != nil || o.Description != nil || o.Tags != nil ||
		o.Copyright != nil || o.Source != nil || o.Tid != nil ||
		o.Dynamic != nil || o.NoReprint != nil || o.OpenElec != nil ||
		o.SelectionReserve != nil || o.UpSelectionReply != nil ||
		o.UpCloseReply != nil || o.UpCloseReward != nil ||
		o.SkipSubtitleUpload != nil || o.SkipSubtitles != nil
}

// ResolveEffectiveUploadConfig 按优先级合并：单视频覆盖 > 全局 [BilibiliConfig] > DefaultBilibiliConfig。
func ResolveEffectiveUploadConfig(
	videoDir string,
	global types.BilibiliConfig,
	savedVideo *model.SavedVideo,
	meta *VideoMetadata,
) EffectiveUploadConfig {
	def := types.DefaultBilibiliConfig()

	effective := EffectiveUploadConfig{
		Copyright:        global.Copyright,
		Source:           global.Source,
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

	// 初始化默认标题、简介、标签（meta.json / DB 生成字段 / 原始标题）
	var defaultTitle, defaultDesc, defaultTags string
	if savedVideo != nil {
		if global.UseOriginalTitle && strings.TrimSpace(savedVideo.Title) != "" {
			defaultTitle = strings.TrimSpace(savedVideo.Title)
		} else if strings.TrimSpace(savedVideo.GeneratedTitle) != "" {
			defaultTitle = strings.TrimSpace(savedVideo.GeneratedTitle)
		} else if strings.TrimSpace(savedVideo.Title) != "" {
			defaultTitle = strings.TrimSpace(savedVideo.Title)
		} else {
			defaultTitle = savedVideo.VideoID
		}

		if global.UseOriginalDesc && strings.TrimSpace(savedVideo.Description) != "" {
			defaultDesc = strings.TrimSpace(savedVideo.Description)
		} else if strings.TrimSpace(savedVideo.GeneratedDesc) != "" {
			defaultDesc = strings.TrimSpace(savedVideo.GeneratedDesc)
		} else if strings.TrimSpace(savedVideo.Description) != "" {
			defaultDesc = strings.TrimSpace(savedVideo.Description)
		}
		defaultTags = strings.TrimSpace(savedVideo.GeneratedTags)
	}
	if meta != nil {
		if !global.UseOriginalTitle && strings.TrimSpace(meta.Title) != "" {
			defaultTitle = strings.TrimSpace(meta.Title)
		}
		if !global.UseOriginalDesc && strings.TrimSpace(meta.Description) != "" {
			defaultDesc = strings.TrimSpace(meta.Description)
		}
		if len(meta.Tags) > 0 && defaultTags == "" {
			defaultTags = strings.Join(meta.Tags, ",")
		}
	}
	effective.Title = defaultTitle
	effective.Description = defaultDesc
	effective.Tags = defaultTags

	override, err := LoadVideoUploadConfigOverride(videoDir)
	if err != nil || override == nil {
		return effective
	}

	effective.Customized = override.HasUploadCustomization()
	if override.Title != nil {
		effective.Title = *override.Title
	}
	if override.Description != nil {
		effective.Description = *override.Description
	}
	if override.Tags != nil {
		effective.Tags = *override.Tags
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

	return effective
}
