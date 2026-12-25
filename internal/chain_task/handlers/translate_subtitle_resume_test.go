package handlers

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/base"
	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"go.uber.org/zap"
)

func TestFindSourceSRTPathPrefersEnglishOverDefault(t *testing.T) {
	tmpDir := t.TempDir()
	videoID := "JiMap1t4okA"
	defaultSRT := filepath.Join(tmpDir, videoID+".srt")
	enSRT := filepath.Join(tmpDir, videoID+".en.srt")

	if err := os.WriteFile(defaultSRT, []byte("1\n00:00:00,000 --> 00:00:01,000\n这是中文\n"), 0644); err != nil {
		t.Fatalf("write default srt: %v", err)
	}
	if err := os.WriteFile(enSRT, []byte("1\n00:00:00,000 --> 00:00:01,000\nThis is English\n"), 0644); err != nil {
		t.Fatalf("write en srt: %v", err)
	}

	task := &TranslateSubtitle{
		BaseTask: base.BaseTask{
			StateManager: &manager.StateManager{
				VideoID:    videoID,
				CurrentDir: tmpDir,
			},
		},
		App: &core.AppServer{Logger: zap.NewNop().Sugar()},
	}

	got, err := task.findSourceSRTPath()
	if err != nil {
		t.Fatalf("findSourceSRTPath: %v", err)
	}
	if got != enSRT {
		t.Fatalf("got %q, want english source %q", got, enSRT)
	}
}

func TestTranslateTextsInGroupsResumeFromCheckpoint(t *testing.T) {
	tmpDir := t.TempDir()
	sourceSRT := filepath.Join(tmpDir, "en.srt")
	task := &TranslateSubtitle{
		BaseTask: base.BaseTask{
			StateManager: &manager.StateManager{
				VideoID:    "resume-test",
				CurrentDir: tmpDir,
			},
		},
		App:        &core.AppServer{Logger: zap.NewNop().Sugar()},
		GroupSize:  2,
		MaxWorkers: 1,
	}

	texts := []string{"a", "b", "c", "d"}

	calls := 0
	_, err := task.translateTextsInGroupsWithFunc(sourceSRT, texts, func(group []string) ([]string, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("temporary rate limit")
		}
		return []string{"zh_" + group[0], "zh_" + group[1]}, nil
	})
	if err == nil {
		t.Fatal("expected second group error on first attempt")
	}
	if _, statErr := os.Stat(task.checkpointPath()); statErr != nil {
		t.Fatalf("expected checkpoint file to exist after partial failure: %v", statErr)
	}

	resumedCalls := 0
	got, err := task.translateTextsInGroupsWithFunc(sourceSRT, texts, func(group []string) ([]string, error) {
		resumedCalls++
		return []string{"zh_" + group[0], "zh_" + group[1]}, nil
	})
	if err != nil {
		t.Fatalf("resume failed: %v", err)
	}
	if resumedCalls != 1 {
		t.Fatalf("resumedCalls = %d, want 1 (first group reused from checkpoint)", resumedCalls)
	}
	want := []string{"zh_a", "zh_b", "zh_c", "zh_d"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	task.removeTranslationCheckpoint()
	if _, statErr := os.Stat(task.checkpointPath()); !os.IsNotExist(statErr) {
		t.Fatalf("expected checkpoint file to be removed, err=%v", statErr)
	}
}
