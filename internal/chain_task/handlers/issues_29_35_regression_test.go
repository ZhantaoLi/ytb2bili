package handlers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"go.uber.org/zap"
)

func TestBuildYouTubeSubtitleCommandHasDoubleDashSeparator(t *testing.T) {
	cmd := buildYouTubeSubtitleCommand(youtubeSubtitleCommandOptions{
		YtDlpPath:  "yt-dlp",
		VideoURL:   "-malicious-flag",
		OutputBase: "/tmp/out",
	})
	if len(cmd) < 2 || cmd[len(cmd)-2] != "--" || cmd[len(cmd)-1] != "-malicious-flag" {
		t.Fatalf("expected '--' immediately before VideoURL, got tail %v", cmd[max(0, len(cmd)-3):])
	}
}

func TestExtractTitleKeywordTagsSplitsShortEnglishTitle(t *testing.T) {
	tags := extractTitleKeywordTags("My Great Go Tutorial")
	for _, tag := range tags {
		if strings.EqualFold(tag, "MyGreatGoTutorial") || strings.Contains(tag, "GreatGo") {
			t.Fatalf("short English title was concatenated without spaces: %v", tags)
		}
	}
	if !needsMetadataTranslation("Tokyo 東京 Vlog") {
		t.Fatal("mixed mostly-English title with one CJK word should still need translation")
	}
	if needsMetadataTranslation("2026-12-26") {
		t.Fatal("pure numbers/symbols should not need translation")
	}
}

func TestBcutLanguageMismatchHangulAndEmptyUtterances(t *testing.T) {
	mismatch, _ := detectBcutLanguageMismatch("ko", "yt-korean-1", map[string]interface{}{
		"utterances": []interface{}{
			map[string]interface{}{"transcript": "今天天气真不错大家一起来学习吧"},
		},
	})
	if !mismatch {
		t.Fatal("expected Hangul mismatch when expected=ko but transcript is Chinese")
	}

	dir := t.TempDir()
	h := &BcutHandler{
		BaseTask: base.BaseTask{
			StateManager: &manager.StateManager{
				VideoID:     "empty-utt",
				CurrentDir:  dir,
				OriginalSRT: filepath.Join(dir, "en.srt"),
			},
		},
		App: &core.AppServer{Logger: zap.NewNop().Sugar()},
	}
	if err := h.saveSubtitle(map[string]interface{}{"result": `{"utterances":[]}`}); err == nil {
		t.Fatal("expected error when utterances is empty")
	}
}

func TestWhisperJSONConversionRoundingAndInvalidJSONError(t *testing.T) {
	srt, err := convertWhisperJSONToSRT([]byte(`{"segments":[{"start":1.0006,"end":2.5006,"text":"hello"}]}`))
	if err != nil {
		t.Fatalf("convertWhisperJSONToSRT error: %v", err)
	}
	if !strings.Contains(srt, "00:00:01,001 --> 00:00:02,501") {
		t.Fatalf("expected rounded timestamps, got:\n%s", srt)
	}
	if _, err := convertWhisperJSONToSRT([]byte(`{"error":"bad request"}`)); err == nil {
		t.Fatal("expected error for JSON without segments or text")
	}
}

func TestFindSubtitleFilesIgnoresOptimizedAndEmptyAndInfersJapanese(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "zh_optimized.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\n优化\n"), 0644)
	_ = os.WriteFile(filepath.Join(dir, "zh.srt"), []byte(""), 0644) // 0-byte should be ignored
	_ = os.WriteFile(filepath.Join(dir, "en.srt"), []byte("1\n00:00:01,000 --> 00:00:02,000\nこんにちは、今日はいい天気ですね。よろしくお願いします。\n"), 0644)

	u := &UploadSubtitleToBilibili{
		BaseTask: base.BaseTask{
			StateManager: &manager.StateManager{VideoID: "jp-1", CurrentDir: dir},
		},
		App: &core.AppServer{Logger: zap.NewNop().Sugar()},
	}
	files := u.findSubtitleFiles()
	if len(files) != 1 || filepath.Base(files[0].Path) != "en.srt" || files[0].Language != "ja" {
		t.Fatalf("expected only en.srt with inferred language 'ja', got %+v", files)
	}
}

func TestResolveEffectiveUploadConfigEmptyTagsFooterAndCopyright1(t *testing.T) {
	dir := t.TempDir()
	empty := ""
	longDesc := strings.Repeat("简介内容测试", 500) // 3000 runes > 2000
	copyrightSelf := 1
	_ = SaveVideoUploadConfigOverride(dir, &VideoUploadConfigOverride{
		Tags:        &empty,
		Description: &longDesc,
	})

	sv := &model.SavedVideo{
		VideoID:       "BV1xx411c7mD",
		URL:           "",
		GeneratedTags: "科技,编程",
	}
	eff := ResolveEffectiveUploadConfig(dir, types.DefaultBilibiliConfig(), sv, nil)
	if eff.Tags != "科技,编程" {
		t.Fatalf("empty override tags should keep DB tags, got %q", eff.Tags)
	}
	if eff.Source != "https://www.bilibili.com/video/BV1xx411c7mD" {
		t.Fatalf("BV fallback source = %q", eff.Source)
	}
	if len([]rune(eff.Description)) > 2000 {
		t.Fatalf("override description exceeded 2000 runes: %d", len([]rune(eff.Description)))
	}
	if !strings.Contains(eff.Description, "原视频链接：") {
		t.Fatalf("reprint description missing source footer: %q", eff.Description[max(0, len(eff.Description)-120):])
	}

	_ = SaveVideoUploadConfigOverride(dir, &VideoUploadConfigOverride{
		Copyright: &copyrightSelf,
	})
	effSelf := ResolveEffectiveUploadConfig(dir, types.DefaultBilibiliConfig(), sv, nil)
	if effSelf.Source != "" {
		t.Fatalf("copyright=1 must clear source, got %q", effSelf.Source)
	}
}
