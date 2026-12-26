package handlers

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
)

const probeCacheFilename = "probe.json"

// VideoProbeInfo 保存下载前轻量化探测（yt-dlp --dump-json --skip-download）的元信息与可用字幕列表。
type VideoProbeInfo struct {
	VideoID         string   `json:"video_id,omitempty"`
	URL             string   `json:"url,omitempty"`
	Title           string   `json:"title"`
	Description     string   `json:"description,omitempty"`
	Uploader        string   `json:"uploader,omitempty"`
	Duration        int      `json:"duration"`
	Language        string   `json:"language,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	FilesizeApprox  int64    `json:"filesize_approx"`
	ManualSubtitles []string `json:"manual_subtitles"`
	AutoSubtitles   []string `json:"auto_subtitles"`
	ProbedAt        string   `json:"probed_at,omitempty"`
	Warnings        []string `json:"warnings,omitempty"`
}

// ParseYtDlpProbeJSON 解析 yt-dlp --dump-json --skip-download 输出（容忍前置 WARNING 行）。
func ParseYtDlpProbeJSON(output []byte) (*VideoProbeInfo, error) {
	text := strings.TrimSpace(string(output))
	if jsonStart := strings.Index(text, "{"); jsonStart > 0 {
		text = text[jsonStart:]
	}

	var raw struct {
		ID                string                 `json:"id"`
		WebpageURL        string                 `json:"webpage_url"`
		Title             string                 `json:"title"`
		Description       string                 `json:"description"`
		Uploader          string                 `json:"uploader"`
		Duration          float64                `json:"duration"`
		Language          string                 `json:"language"`
		Tags              []string               `json:"tags"`
		Filesize          float64                `json:"filesize"`
		FilesizeApprox    float64                `json:"filesize_approx"`
		Subtitles         map[string]interface{} `json:"subtitles"`
		AutomaticCaptions map[string]interface{} `json:"automatic_captions"`
		Formats           []struct {
			VCodec         string  `json:"vcodec"`
			ACodec         string  `json:"acodec"`
			Height         int     `json:"height"`
			Filesize       float64 `json:"filesize"`
			FilesizeApprox float64 `json:"filesize_approx"`
			TBR            float64 `json:"tbr"`
		} `json:"formats"`
	}
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("解析视频预检 JSON 失败: %w", err)
	}

	manualSubs := sortedSubtitleTrackKeys(raw.Subtitles)
	autoSubs := sortedSubtitleTrackKeys(raw.AutomaticCaptions)

	var approxSize int64
	if raw.Filesize > 0 {
		approxSize = int64(math.Round(raw.Filesize))
	} else if raw.FilesizeApprox > 0 {
		approxSize = int64(math.Round(raw.FilesizeApprox))
	} else {
		var bestVideoSize, bestAudioSize int64
		for _, f := range raw.Formats {
			size := int64(math.Round(f.Filesize))
			if size <= 0 {
				size = int64(math.Round(f.FilesizeApprox))
			}
			if size <= 0 && f.TBR > 0 && raw.Duration > 0 {
				// tbr 单位为 kbps -> bytes = tbr * 1000 / 8 * duration
				size = int64(math.Round(f.TBR * 125.0 * raw.Duration))
			}
			if size <= 0 {
				continue
			}
			hasVideo := f.VCodec != "" && f.VCodec != "none"
			hasAudio := f.ACodec != "" && f.ACodec != "none"
			if hasVideo && (f.Height == 0 || f.Height <= 1080) {
				if size > bestVideoSize {
					bestVideoSize = size
				}
			} else if !hasVideo && hasAudio {
				if size > bestAudioSize {
					bestAudioSize = size
				}
			}
		}
		approxSize = bestVideoSize + bestAudioSize
	}

	cleanedTags := make([]string, 0, len(raw.Tags))
	seenTags := map[string]struct{}{}
	for _, t := range raw.Tags {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		if _, ok := seenTags[low]; ok {
			continue
		}
		seenTags[low] = struct{}{}
		cleanedTags = append(cleanedTags, t)
	}

	return &VideoProbeInfo{
		VideoID:         strings.TrimSpace(raw.ID),
		URL:             strings.TrimSpace(raw.WebpageURL),
		Title:           strings.TrimSpace(raw.Title),
		Description:     raw.Description,
		Uploader:        strings.TrimSpace(raw.Uploader),
		Duration:        int(math.Round(raw.Duration)),
		Language:        strings.TrimSpace(raw.Language),
		Tags:            cleanedTags,
		FilesizeApprox:  approxSize,
		ManualSubtitles: manualSubs,
		AutoSubtitles:   autoSubs,
		ProbedAt:        time.Now().Format(time.RFC3339),
	}, nil
}

func sortedSubtitleTrackKeys(m map[string]interface{}) []string {
	if len(m) == 0 {
		return []string{}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if strings.EqualFold(k, "live_chat") {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SaveVideoProbe 将预检结果写入 <dir>/probe.json 供后续步骤复用。
func SaveVideoProbe(dir string, info *VideoProbeInfo) error {
	if strings.TrimSpace(dir) == "" || info == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, probeCacheFilename), data, 0644)
}

// LoadVideoProbe 读取缓存的 <dir>/probe.json。
func LoadVideoProbe(dir string) (*VideoProbeInfo, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, os.ErrNotExist
	}
	data, err := os.ReadFile(filepath.Join(dir, probeCacheFilename))
	if err != nil {
		return nil, err
	}
	var info VideoProbeInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// ProbeInfoToSubtitleMaps 将 VideoProbeInfo 还原为 selectYouTubeSubtitleLanguages 所需的字幕轨道映射。
func ProbeInfoToSubtitleMaps(info *VideoProbeInfo) (string, map[string]interface{}, map[string]interface{}) {
	if info == nil {
		return "", nil, nil
	}
	manual := make(map[string]interface{}, len(info.ManualSubtitles))
	for _, k := range info.ManualSubtitles {
		manual[k] = true
	}
	auto := make(map[string]interface{}, len(info.AutoSubtitles))
	for _, k := range info.AutoSubtitles {
		auto[k] = true
	}
	return info.Language, manual, auto
}

// BuildProbeWarnings 根据预检结果与当前 ASR 配置生成前置风险提示。
func BuildProbeWarnings(info *VideoProbeInfo, whisperCfg types.WhisperConfig) []string {
	if info == nil {
		return nil
	}
	var warnings []string

	if info.Duration >= 3600 {
		minutes := info.Duration / 60
		warnings = append(warnings, fmt.Sprintf("视频时长较长（约 %d 分钟），下载与转录可能需要较长时间", minutes))
	}
	if info.FilesizeApprox >= 500*1024*1024 {
		mb := float64(info.FilesizeApprox) / (1024 * 1024)
		warnings = append(warnings, fmt.Sprintf("预估视频体积较大（约 %.0f MB），请注意磁盘空间", mb))
	}

	hasAnySub := len(info.ManualSubtitles) > 0 || len(info.AutoSubtitles) > 0
	provider := strings.ToLower(strings.TrimSpace(whisperCfg.Provider))
	if provider == "" {
		provider = "bcut"
	}
	videoBaseLang := normalizeSubtitleLangBase(info.Language)

	if !hasAnySub {
		switch {
		case provider == "bcut" && !whisperCfg.SkipOnNoSubtitle:
			if videoBaseLang != "" && videoBaseLang != "zh" {
				warnings = append(warnings, fmt.Sprintf("未检测到可用 YouTube 字幕（原声语种 %s），且当前仅启用中文 B站必剪 ASR；建议勾选「跳过字幕直接准备」或在系统设置中配置多语种 Whisper ASR", info.Language))
			} else {
				warnings = append(warnings, "未检测到可用 YouTube 字幕，下载后将回退到 B站必剪 ASR（容易触发 412 风控）；若为纯音乐/无对白视频建议勾选「跳过字幕直接准备」")
			}
		case provider == "none":
			warnings = append(warnings, "未检测到可用 YouTube 字幕且已关闭 ASR 回退，准备阶段将自动跳过字幕与翻译")
		}
	}

	return warnings
}
