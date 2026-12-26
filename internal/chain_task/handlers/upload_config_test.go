package handlers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
	"github.com/difyz9/bilibili-go-sdk/bilibili"
	"go.uber.org/zap"
)

func TestResolveEffectiveUploadConfigOverridesAndFallbacks(t *testing.T) {
	dir := t.TempDir()
	global := types.BilibiliConfig{
		Copyright:        2,
		Source:           "https://global.example.com",
		NoReprint:        1,
		Tid:              122,
		Dynamic:          "全局动态",
		OpenElec:         1,
		UpSelectionReply: 1,
		UpCloseReply:     0,
		UpCloseReward:    1,
	}
	saved := &model.SavedVideo{
		VideoID:        "vid001",
		URL:            "https://www.youtube.com/watch?v=vid001",
		Title:          "Original Title",
		GeneratedTitle: "生成的标题",
		GeneratedDesc:  "生成的简介",
		GeneratedTags:  "科技,编程",
	}

	// 1. 无覆盖时完全回退全局模板 + 生成元数据
	eff := ResolveEffectiveUploadConfig(dir, global, saved, nil)
	if eff.Customized {
		t.Fatal("expected Customized=false before saving override")
	}
	if eff.Tid != 122 || eff.Copyright != 2 || eff.Dynamic != "全局动态" || eff.OpenElec != 1 || eff.Title != "生成的标题" {
		t.Fatalf("unexpected fallback config: %+v", eff)
	}

	// 2. 单视频覆盖（含显式置零/置空值）应优先于全局模板，未覆盖项保持回退
	customTitle := "自定义投稿标题"
	customTid := 21
	customCopyright := 1
	zero := 0
	emptyDynamic := ""
	skipSub := true
	if err := SaveVideoUploadConfigOverride(dir, &VideoUploadConfigOverride{
		Title:              &customTitle,
		Tid:                &customTid,
		Copyright:          &customCopyright,
		Dynamic:            &emptyDynamic,
		OpenElec:           &zero,
		SkipSubtitleUpload: &skipSub,
	}); err != nil {
		t.Fatalf("SaveVideoUploadConfigOverride() error = %v", err)
	}

	eff = ResolveEffectiveUploadConfig(dir, global, saved, nil)
	if !eff.Customized {
		t.Fatal("expected Customized=true after saving override")
	}
	if eff.Title != customTitle || eff.Tid != 21 || eff.Copyright != 1 || eff.Dynamic != "" || eff.OpenElec != 0 || !eff.SkipSubtitleUpload {
		t.Fatalf("override fields not applied: %+v", eff)
	}
	// 未覆盖字段回退全局默认值
	if eff.NoReprint != 1 || eff.UpSelectionReply != 1 || eff.UpCloseReward != 1 || eff.Tags != "科技,编程" {
		t.Fatalf("unoverridden fields did not fall back to global defaults: %+v", eff)
	}

	// 3. 删除覆盖后恢复全局默认模板
	if err := DeleteVideoUploadConfigOverride(dir); err != nil {
		t.Fatalf("DeleteVideoUploadConfigOverride() error = %v", err)
	}
	eff = ResolveEffectiveUploadConfig(dir, global, saved, nil)
	if eff.Customized || eff.Tid != 122 || eff.Dynamic != "全局动态" {
		t.Fatalf("reset did not restore global defaults: %+v", eff)
	}
}

func TestBuildStudioAppliesPerVideoUploadConfigOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "zh.srt"), []byte("1\n00:00:00,000 --> 00:00:02,000\n你好\n"), 0644); err != nil {
		t.Fatalf("write zh.srt: %v", err)
	}

	customTitle := "单视频定制标题"
	customTid := 160
	customDynamic := "定制动态"
	skipSub := true
	if err := SaveVideoUploadConfigOverride(dir, &VideoUploadConfigOverride{
		Title:              &customTitle,
		Tid:                &customTid,
		Dynamic:            &customDynamic,
		SkipSubtitleUpload: &skipSub,
	}); err != nil {
		t.Fatalf("save override: %v", err)
	}

	cfg := types.NewDefaultConfig()
	app := &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()}
	stateMgr := &manager.StateManager{VideoID: "dQw4w9WgXcQ", CurrentDir: dir}
	uploader := NewUploadToBilibili("上传到Bilibili", app, stateMgr, nil, nil)

	studio := uploader.buildStudioInfo(&bilibili.Video{Filename: "test.mp4"}, "", map[string]interface{}{})
	if studio.Title != customTitle {
		t.Fatalf("studio.Title = %q, want %q", studio.Title, customTitle)
	}
	if studio.Tid != customTid {
		t.Fatalf("studio.Tid = %d, want %d", studio.Tid, customTid)
	}
	if studio.Dynamic != customDynamic {
		t.Fatalf("studio.Dynamic = %q, want %q", studio.Dynamic, customDynamic)
	}
	if studio.OpenSubtitle {
		t.Fatal("expected studio.OpenSubtitle=false when SkipSubtitleUpload=true")
	}
}
