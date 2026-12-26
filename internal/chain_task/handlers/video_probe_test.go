package handlers

import (
	"strings"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
)

func TestParseYtDlpProbeJSONAndCacheRoundTrip(t *testing.T) {
	raw := []byte(`WARNING: old yt-dlp
{
  "id": "abc12345678",
  "webpage_url": "https://www.youtube.com/watch?v=abc12345678",
  "title": "Solo Camping in Heavy Rain",
  "description": "Enjoy the rain",
  "uploader": "Camper",
  "duration": 3720.4,
  "language": "en",
  "tags": ["camping", "rain", "Camping", ""],
  "subtitles": {"zh-Hans": [{}], "live_chat": [{}]},
  "automatic_captions": {"en-orig": [{}], "en": [{}]},
  "formats": [
    {"vcodec": "avc1", "acodec": "none", "height": 1080, "filesize_approx": 600000000},
    {"vcodec": "avc1", "acodec": "none", "height": 2160, "filesize_approx": 2000000000},
    {"vcodec": "none", "acodec": "mp4a", "filesize_approx": 25000000}
  ]
}`)

	info, err := ParseYtDlpProbeJSON(raw)
	if err != nil {
		t.Fatalf("ParseYtDlpProbeJSON() error = %v", err)
	}
	if info.VideoID != "abc12345678" || info.Duration != 3720 {
		t.Fatalf("unexpected probe info: %+v", info)
	}
	if info.FilesizeApprox != 625000000 {
		t.Fatalf("FilesizeApprox = %d, want 625000000 (<=1080p video + audio)", info.FilesizeApprox)
	}
	if len(info.Tags) != 2 {
		t.Fatalf("Tags = %v, want deduplicated 2 tags", info.Tags)
	}
	if len(info.ManualSubtitles) != 1 || info.ManualSubtitles[0] != "zh-Hans" {
		t.Fatalf("ManualSubtitles = %v, want [zh-Hans] (excluding live_chat)", info.ManualSubtitles)
	}

	dir := t.TempDir()
	if err := SaveVideoProbe(dir, info); err != nil {
		t.Fatalf("SaveVideoProbe() error = %v", err)
	}
	loaded, err := LoadVideoProbe(dir)
	if err != nil {
		t.Fatalf("LoadVideoProbe() error = %v", err)
	}
	if loaded.Title != info.Title || len(loaded.AutoSubtitles) != 2 {
		t.Fatalf("loaded probe mismatch: %+v", loaded)
	}

	lang, manualMap, autoMap := ProbeInfoToSubtitleMaps(loaded)
	if lang != "en" || len(manualMap) != 1 || len(autoMap) != 2 {
		t.Fatalf("ProbeInfoToSubtitleMaps mismatch: lang=%q manual=%v auto=%v", lang, manualMap, autoMap)
	}
}

func TestBuildProbeWarningsFlagsNoSubtitlesAndLargeVideo(t *testing.T) {
	info := &VideoProbeInfo{
		Duration:        4200,
		FilesizeApprox:  700 * 1024 * 1024,
		Language:        "ja",
		ManualSubtitles: []string{},
		AutoSubtitles:   []string{},
	}
	warnings := BuildProbeWarnings(info, types.WhisperConfig{Enabled: true, Provider: "bcut", SkipOnNoSubtitle: false})
	if len(warnings) < 3 {
		t.Fatalf("expected duration + size + no-subtitle warnings, got %v", warnings)
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, "跳过字幕") {
		t.Fatalf("expected skip-subtitle hint in warnings, got %q", joined)
	}
}
