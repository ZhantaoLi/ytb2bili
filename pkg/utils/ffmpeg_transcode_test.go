package utils

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranscodeVideoWithOptions_Validation(t *testing.T) {
	err := TranscodeVideoWithOptions(context.Background(), "", VideoTranscodeOptions{})
	if err == nil || !strings.Contains(err.Error(), "input path") {
		t.Fatalf("expected input path error, got %v", err)
	}

	err = TranscodeVideoWithOptions(context.Background(), "", VideoTranscodeOptions{
		InputPath: "in.mp4",
	})
	if err == nil || !strings.Contains(err.Error(), "output path") {
		t.Fatalf("expected output path error, got %v", err)
	}

	err = TranscodeVideoWithOptions(context.Background(), filepath.Join(t.TempDir(), "missing-ffmpeg"), VideoTranscodeOptions{
		InputPath:  "in.mp4",
		OutputPath: "out.mp4",
	})
	if err == nil || !strings.Contains(err.Error(), "ffmpeg not found") {
		t.Fatalf("expected ffmpeg not found error, got %v", err)
	}
}
