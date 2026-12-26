package services

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZhantaoLi/ytb2bili/pkg/store/model"
)

func TestScanAndCleanTempAndVideoArtifacts(t *testing.T) {
	root := t.TempDir()
	vDir := filepath.Join(root, "2026-12-26", "vidClean001")
	segDir := filepath.Join(vDir, "bcut_segments", "run-1")
	if err := os.MkdirAll(segDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	writeFile := func(p string, n int) {
		if err := os.WriteFile(p, make([]byte, n), 0644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}
	writeFile(filepath.Join(vDir, "vidClean001.mp4"), 1000)
	writeFile(filepath.Join(vDir, "audio.mp3"), 300)
	writeFile(filepath.Join(segDir, "segment_0000.mp3"), 200)
	writeFile(filepath.Join(vDir, "zh.srt"), 50)
	writeFile(filepath.Join(vDir, "meta.json"), 40)

	videos := []model.SavedVideo{{VideoID: "vidClean001", Title: "Demo", Status: "400"}}
	report, err := ScanStorageUsage(root, videos)
	if err != nil {
		t.Fatalf("ScanStorageUsage() error = %v", err)
	}
	if report.TotalBytes != 1590 || report.VideoBytes != 1000 || report.TempBytes != 500 || report.OtherBytes != 90 {
		t.Fatalf("unexpected usage breakdown: %+v", report)
	}
	if !report.Items[0].CanCleanTemp || !report.Items[0].CanCleanVideo {
		t.Fatalf("expected status 400 item to allow temp and video cleanup: %+v", report.Items[0])
	}

	removed, freed, err := CleanTempArtifacts(vDir)
	if err != nil {
		t.Fatalf("CleanTempArtifacts() error = %v", err)
	}
	if removed < 2 || freed != 500 {
		t.Fatalf("CleanTempArtifacts() = (%d, %d), want (>=2, 500)", removed, freed)
	}
	if _, err := os.Stat(filepath.Join(vDir, "zh.srt")); err != nil {
		t.Fatal("zh.srt should be preserved")
	}
	if _, err := os.Stat(filepath.Join(vDir, "vidClean001.mp4")); err != nil {
		t.Fatal("mp4 should be preserved by CleanTempArtifacts")
	}

	removedV, freedV, err := CleanVideoFiles(vDir)
	if err != nil {
		t.Fatalf("CleanVideoFiles() error = %v", err)
	}
	if removedV != 1 || freedV != 1000 {
		t.Fatalf("CleanVideoFiles() = (%d, %d), want (1, 1000)", removedV, freedV)
	}
}

func TestCleanupExpiredCompletedVideosRespectsRetentionDays(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	oldCreated := now.AddDate(0, 0, -10)
	oldDir := filepath.Join(root, oldCreated.Format("2006-01-02"), "vidOld")
	_ = os.MkdirAll(oldDir, 0755)
	_ = os.WriteFile(filepath.Join(oldDir, "vidOld.mp4"), make([]byte, 512), 0644)

	recentDir := filepath.Join(root, now.Format("2006-01-02"), "vidRecent")
	_ = os.MkdirAll(recentDir, 0755)
	_ = os.WriteFile(filepath.Join(recentDir, "vidRecent.mp4"), make([]byte, 512), 0644)

	vOld := model.SavedVideo{VideoID: "vidOld", Status: "400"}
	vOld.CreatedAt = oldCreated
	vOld.UpdatedAt = oldCreated
	vRecent := model.SavedVideo{VideoID: "vidRecent", Status: "400"}
	vRecent.CreatedAt = now
	vRecent.UpdatedAt = now
	videos := []model.SavedVideo{vOld, vRecent}

	rm, freed := CleanupExpiredCompletedVideos(root, videos, 7, now)
	if rm != 1 || freed != 512 {
		t.Fatalf("CleanupExpiredCompletedVideos() = (%d, %d), want (1, 512)", rm, freed)
	}
	if _, err := os.Stat(filepath.Join(recentDir, "vidRecent.mp4")); err != nil {
		t.Fatal("recent video should not be deleted")
	}
}

func TestScanStorageUsageAllows300And399VideoCleanupAndProtectsActive(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		videoID        string
		status         string
		wantCleanVideo bool
	}{
		{"vid300", "300", true},
		{"vid399", "399", true},
		{"vid400", "400", true},
		{"vid200", "200", false},
		{"vid201", "201", false},
		{"vid301", "301", false},
		{"vid299", "299", false},
	}

	var videos []model.SavedVideo
	for _, tc := range cases {
		dir := filepath.Join(root, "2026-12-26", tc.videoID)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("mkdir %s: %v", tc.videoID, err)
		}
		if err := os.WriteFile(filepath.Join(dir, tc.videoID+".mp4"), make([]byte, 1024), 0644); err != nil {
			t.Fatalf("write mp4: %v", err)
		}
		videos = append(videos, model.SavedVideo{VideoID: tc.videoID, Status: tc.status})
	}

	report, err := ScanStorageUsage(root, videos)
	if err != nil {
		t.Fatalf("ScanStorageUsage() error = %v", err)
	}
	byID := map[string]VideoStorageItem{}
	for _, it := range report.Items {
		byID[it.VideoID] = it
	}
	for _, tc := range cases {
		item, ok := byID[tc.videoID]
		if !ok {
			t.Fatalf("missing item %s in report", tc.videoID)
		}
		if item.CanCleanVideo != tc.wantCleanVideo {
			t.Fatalf("video %s (status=%s) CanCleanVideo = %v, want %v", tc.videoID, tc.status, item.CanCleanVideo, tc.wantCleanVideo)
		}
	}
}

func TestCleanupExpiredCompletedVideosIncludes300And399(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	oldTime := now.AddDate(0, 0, -10)

	mk := func(id, status string) model.SavedVideo {
		dir := filepath.Join(root, oldTime.Format("2006-01-02"), id)
		_ = os.MkdirAll(dir, 0755)
		_ = os.WriteFile(filepath.Join(dir, id+".mp4"), make([]byte, 256), 0644)
		v := model.SavedVideo{VideoID: id, Status: status}
		v.CreatedAt = oldTime
		v.UpdatedAt = oldTime
		return v
	}

	videos := []model.SavedVideo{
		mk("v300", "300"),
		mk("v399", "399"),
		mk("v200", "200"),
	}
	rm, freed := CleanupExpiredCompletedVideos(root, videos, 7, now)
	if rm != 2 || freed != 512 {
		t.Fatalf("CleanupExpiredCompletedVideos() = (%d, %d), want (2, 512)", rm, freed)
	}
}
