package subtitle

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestBuildCommandArgsIncludesRuntimeProxyAndCookies(t *testing.T) {
	d := NewYtdlpSubtitleDownloaderWithOptions(nil, YtdlpSubtitleOptions{
		ProxyURL: "http://127.0.0.1:7890",
		LookPath: func(name string) (string, error) {
			if name == "node" {
				return "/usr/local/bin/node", nil
			}
			return "", fmt.Errorf("not found")
		},
	})

	args := d.buildCommandArgs([]string{"--dump-json", "--skip-download"}, "https://www.youtube.com/watch?v=abc", "/tmp/cookies.txt")
	joined := strings.Join(args, " ")

	for _, want := range []string{
		"--dump-json",
		"--skip-download",
		"--js-runtime node:/usr/local/bin/node",
		"--remote-components ejs:github",
		"--proxy http://127.0.0.1:7890",
		"--cookies /tmp/cookies.txt",
		"-- https://www.youtube.com/watch?v=abc",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("args %q missing %q", joined, want)
		}
	}
}

func TestResolveYtDlpPathFromDirAndFile(t *testing.T) {
	tmpDir := t.TempDir()
	binName := "yt-dlp"
	if runtime.GOOS == "windows" {
		binName = "yt-dlp.exe"
	}
	fakeBin := filepath.Join(tmpDir, binName)
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\necho 2026.12.12\n"), 0755); err != nil {
		t.Fatalf("write fake yt-dlp: %v", err)
	}

	dDir := NewYtdlpSubtitleDownloaderWithOptions(nil, YtdlpSubtitleOptions{YtDlpPath: tmpDir})
	gotDir, err := dDir.resolveYtDlpPath()
	if err != nil {
		t.Fatalf("resolveYtDlpPath(dir) error = %v", err)
	}
	if gotDir != fakeBin {
		t.Fatalf("resolveYtDlpPath(dir) = %q, want %q", gotDir, fakeBin)
	}

	dFile := NewYtdlpSubtitleDownloaderWithOptions(nil, YtdlpSubtitleOptions{YtDlpPath: fakeBin})
	gotFile, err := dFile.resolveYtDlpPath()
	if err != nil {
		t.Fatalf("resolveYtDlpPath(file) error = %v", err)
	}
	if gotFile != fakeBin {
		t.Fatalf("resolveYtDlpPath(file) = %q, want %q", gotFile, fakeBin)
	}
}

func TestPrepareCookiesConvertsHeaderAndCleansUp(t *testing.T) {
	tmpDir := t.TempDir()
	cookieFile := filepath.Join(tmpDir, "cookies.txt")
	if err := os.WriteFile(cookieFile, []byte("Cookie: SID=abc; __Secure-1PSID=def"), 0600); err != nil {
		t.Fatalf("write header cookies: %v", err)
	}

	d := NewYtdlpSubtitleDownloaderWithOptions(nil, YtdlpSubtitleOptions{CookiesPath: cookieFile})
	usable, cleanup := d.prepareCookies()
	if usable == "" || usable == cookieFile {
		cleanup()
		t.Fatalf("expected converted temp cookies path, got %q", usable)
	}
	data, err := os.ReadFile(usable)
	if err != nil {
		cleanup()
		t.Fatalf("read converted cookies: %v", err)
	}
	if !strings.HasPrefix(string(data), "# Netscape HTTP Cookie File\n") {
		cleanup()
		t.Fatalf("missing Netscape header: %s", string(data))
	}
	cleanup()
	if _, err := os.Stat(usable); !os.IsNotExist(err) {
		t.Fatalf("expected temp cookies file to be removed, err=%v", err)
	}
}
