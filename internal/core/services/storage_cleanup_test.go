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
