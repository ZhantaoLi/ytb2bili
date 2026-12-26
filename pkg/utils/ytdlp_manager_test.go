package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNewYtDlpManager_DirectoryAndDirectFile(t *testing.T) {
	tmpDir := t.TempDir()
	binName := "yt-dlp"
	if runtime.GOOS == "windows" {
		binName = "yt-dlp.exe"
	}
	fakeBin := filepath.Join(tmpDir, binName)
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\necho 2026.12.12\n"), 0755); err != nil {
		t.Fatalf("write fake yt-dlp: %v", err)
	}

	// Pass directory
	mDir := NewYtDlpManager(nil, tmpDir)
	if !mDir.IsInstalled() {
		t.Fatal("expected IsInstalled() = true for install directory")
	}
	if mDir.GetBinaryPath() != fakeBin {
		t.Fatalf("GetBinaryPath() = %q, want %q", mDir.GetBinaryPath(), fakeBin)
	}

	// Pass direct executable path
	mFile := NewYtDlpManager(nil, fakeBin)
	if !mFile.IsInstalled() {
		t.Fatal("expected IsInstalled() = true for direct binary path")
	}
	if mFile.GetBinaryPath() != fakeBin {
		t.Fatalf("GetBinaryPath() = %q, want %q", mFile.GetBinaryPath(), fakeBin)
	}

	resolved, err := ResolveYtDlpBinary(nil, tmpDir)
	if err != nil {
		t.Fatalf("ResolveYtDlpBinary() error = %v", err)
	}
	if resolved != fakeBin {
		t.Fatalf("ResolveYtDlpBinary() = %q, want %q", resolved, fakeBin)
	}
}

func TestAppendYtDlpRuntimeArgs(t *testing.T) {
	args := []string{"yt-dlp", "--skip-download"}
	withNode := AppendYtDlpRuntimeArgs(args, func(name string) (string, error) {
		if name == "node" {
			return "/usr/bin/node", nil
		}
		return "", fmt.Errorf("not found")
	})
	joined := strings.Join(withNode, " ")
	if !strings.Contains(joined, "--js-runtime node:/usr/bin/node") || !strings.Contains(joined, "--remote-components ejs:github") {
		t.Fatalf("expected node runtime args, got %q", joined)
	}

	withoutNode := AppendYtDlpRuntimeArgs(args, func(string) (string, error) {
		return "", fmt.Errorf("not found")
	})
	if len(withoutNode) != len(args) {
		t.Fatalf("expected unchanged args when node missing, got %v", withoutNode)
	}
}
