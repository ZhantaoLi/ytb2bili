package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"go.uber.org/zap"
)

func TestDeduplicateMetadataDescriptionRemovesBilingualRepeats(t *testing.T) {
	input := "今天我在森林里搭帐篷露营，听着雨声画水彩画，非常放松。\n\n今天我在森林里搭帐篷露营，听着雨声画水彩画，十分放松。\n\n欢迎订阅我的频道！"
	got := deduplicateMetadataDescription(input)
	if strings.Count(got, "森林里搭帐篷露营") != 1 {
		t.Fatalf("expected near-duplicate bilingual paragraph to be deduplicated, got:\n%s", got)
	}
	if !strings.Contains(got, "欢迎订阅我的频道") {
		t.Fatalf("expected distinct paragraph to be preserved, got:\n%s", got)
	}
}

func TestFreeFallbackUsesProbeTagsAndTitleKeywords(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[[["` + q + `","` + q + `",null,null,10]],null,"en"]`))
	}))
	defer srv.Close()

	restore := overrideFreeTranslateEndpointsForTest(srv.URL)
	defer restore()

	dir := t.TempDir()
	if err := SaveVideoProbe(dir, &VideoProbeInfo{
		Title:       "Solo Rainy Camping | Forest Watercolor",
		Description: "Peaceful trip",
		Tags:        []string{"camping", "painting", "rain", "ASMR"},
	}); err != nil {
		t.Fatalf("SaveVideoProbe: %v", err)
	}

	cfg := types.NewDefaultConfig()
	app := &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()}
	sm := &manager.StateManager{VideoID: "vidTags0001", CurrentDir: dir}
	gm := NewGenerateMetadata("生成视频元数据", app, sm, nil, "", nil, nil)

	taskCtx := map[string]interface{}{}
	if !gm.executeWithFreeFallback(taskCtx) {
		t.Fatalf("executeWithFreeFallback failed: %+v", taskCtx)
	}

	tags, _ := taskCtx["video_tags"].([]string)
	if len(tags) < 3 {
		t.Fatalf("expected rich localized tags from probe.json, got %v", tags)
	}
	for _, tag := range tags {
		if tag == "视频" {
			t.Fatalf("expected real tags instead of generic fallback '视频', got %v", tags)
		}
	}
}

func TestMetadataTagCandidatesExtractsTitleKeywordsWhenNoProbeTags(t *testing.T) {
	cands := metadataTagCandidates(&VideoMetadata{
		Title:       "Rust Async Runtime Deep Dive - Tokio Scheduler | 2026",
		Description: "Learn systems programming",
	})
	if len(cands) == 0 {
		t.Fatal("expected title keyword candidates, got empty")
	}
}

func overrideFreeTranslateEndpointsForTest(baseURL string) func() {
	origGTX := freeGoogleGTXURL
	origMyMemory := freeMyMemoryURL
	origMobile := freeGoogleTranslateURL
	origDelay := freeTranslateRequestDelay
	freeGoogleGTXURL = baseURL
	freeMyMemoryURL = baseURL
	freeGoogleTranslateURL = baseURL
	freeTranslateRequestDelay = 0
	return func() {
		freeGoogleGTXURL = origGTX
		freeMyMemoryURL = origMyMemory
		freeGoogleTranslateURL = origMobile
		freeTranslateRequestDelay = origDelay
	}
}
