package handlers

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/chain_task/manager"
	"github.com/ZhantaoLi/ytb2bili/internal/core"
	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
	"go.uber.org/zap"
)

func TestFormatDownloadErrorIncludesYtDlpStderr(t *testing.T) {
	stderrLines := []string{
		"[youtube] w_O6bZo1rVU: Downloading webpage",
		"ERROR: [youtube] w_O6bZo1rVU: Sign in to confirm you're not a bot. Use --cookies-from-browser or --cookies for the authentication.",
	}

	got := formatDownloadError(errors.New("exit status 1"), stderrLines)

	if !strings.Contains(got, "Sign in to confirm") {
		t.Fatalf("formatted error should include yt-dlp stderr, got %q", got)
	}
	if !strings.Contains(got, "需要 YouTube cookies") {
		t.Fatalf("formatted error should include actionable cookies hint, got %q", got)
	}
}

func TestAppendYtDlpRuntimeArgsUsesNodeWhenAvailable(t *testing.T) {
	args := []string{"yt-dlp", "--cookies", "cookies.txt"}
	lookPath := func(name string) (string, error) {
		if name != "node" {
			return "", fmt.Errorf("unexpected runtime lookup: %s", name)
		}
		return `D:\ProgramData\nodejs\node.exe`, nil
	}

	got := appendYtDlpRuntimeArgs(args, lookPath)
	joined := strings.Join(got, " ")

	if strings.Contains(joined, "--js-runtimes") {
		t.Fatalf("yt-dlp args should not use removed plural js runtime option, got %q", joined)
	}
	if !strings.Contains(joined, "--js-runtime node:D:\\ProgramData\\nodejs\\node.exe") {
		t.Fatalf("yt-dlp args should include node js runtime, got %q", joined)
	}
	if !strings.Contains(joined, "--remote-components ejs:github") {
		t.Fatalf("yt-dlp args should enable EJS challenge solver download, got %q", joined)
	}
}

func TestBuildYtDlpAuthAttemptsFallsBackToChromeCookies(t *testing.T) {
	attempts := buildYtDlpAuthAttemptsFromCookies(`D:\tmp\cookies.txt`)

	if len(attempts) != 2 {
		t.Fatalf("expected cookies file plus Chrome fallback, got %d attempts", len(attempts))
	}
	if strings.Join(attempts[0].args, " ") != `--cookies D:\tmp\cookies.txt` {
		t.Fatalf("first attempt should use cookies file, got %#v", attempts[0].args)
	}
	if strings.Join(attempts[1].args, " ") != "--cookies-from-browser chrome" {
		t.Fatalf("second attempt should use Chrome cookies, got %#v", attempts[1].args)
	}
}

func TestBuildYtDlpAuthAttemptsUsesChromeWhenNoCookiesFile(t *testing.T) {
	attempts := buildYtDlpAuthAttemptsFromCookies("")

	if len(attempts) != 1 {
		t.Fatalf("expected only Chrome cookies attempt, got %d attempts", len(attempts))
	}
	if strings.Join(attempts[0].args, " ") != "--cookies-from-browser chrome" {
		t.Fatalf("attempt should use Chrome cookies, got %#v", attempts[0].args)
	}
}

func TestIsYouTubeAuthChallenge(t *testing.T) {
	lines := []string{
		"ERROR: [youtube] gOepkI6OfD8: Sign in to confirm you're not a bot.",
	}

	if !isYouTubeAuthChallenge(lines) {
		t.Fatal("expected YouTube bot/login challenge to be detected")
	}
}

func TestShouldReplaceDownloadFailureKeepsYouTubeAuthChallengeOverDPAPI(t *testing.T) {
	current := []string{
		"ERROR: [youtube] SRx8YiEwvoM: Sign in to confirm you're not a bot. Use --cookies-from-browser or --cookies for the authentication.",
	}
	candidate := []string{
		"ERROR: Failed to decrypt with DPAPI. See https://github.com/yt-dlp/yt-dlp/issues/10927 for more info",
	}

	if shouldReplaceDownloadFailure(current, candidate) {
		t.Fatal("DPAPI fallback error should not replace the more actionable YouTube cookies challenge")
	}
}

func TestDefaultYtDlpFormatCapsVideoHeight(t *testing.T) {
	if !strings.Contains(defaultYtDlpFormat, "height<=1080") {
		t.Fatalf("default format should avoid unexpectedly large 4K downloads, got %q", defaultYtDlpFormat)
	}
}

func TestNormalizeExecutablePathReturnsAbsolutePath(t *testing.T) {
	got := normalizeExecutablePath(filepath.Join("data", "tools", "yt-dlp", "yt-dlp.exe"))

	if !filepath.IsAbs(got) {
		t.Fatalf("expected absolute executable path, got %q", got)
	}
}

func TestRunCommandWithTimeoutStopsLongRunningProcess(t *testing.T) {
	if os.Getenv("YTB2BILI_TIMEOUT_HELPER") == "1" {
		time.Sleep(time.Second)
		return
	}

	command := []string{os.Args[0], "-test.run=TestRunCommandWithTimeoutStopsLongRunningProcess"}
	_, err := runCommandWithTimeout(
		command,
		"",
		20*time.Millisecond,
		[]string{"YTB2BILI_TIMEOUT_HELPER=1"},
		func(reader io.Reader) {
			_, _ = io.Copy(io.Discard, reader)
		},
		func(reader io.Reader) []string {
			_, _ = io.Copy(io.Discard, reader)
			return nil
		},
	)

	if err == nil {
		t.Fatal("runCommandWithTimeout() error = nil, want timeout error")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("runCommandWithTimeout() error = %q, want timed out", err)
	}
}

func TestParseYtDlpMetadataIgnoresLeadingWarnings(t *testing.T) {
	raw := []byte("WARNING: Your yt-dlp version is older than 90 days!\nWARNING: To suppress this warning, add --no-update.\n{\"title\":\"GLM 5.2 vs Claude Was Crazy\",\"description\":\"sample desc\",\"uploader\":\"creator\",\"duration\":943}\n")

	metadata, err := parseYtDlpMetadata(raw)
	if err != nil {
		t.Fatalf("parseYtDlpMetadata() error = %v", err)
	}
	if metadata.Title != "GLM 5.2 vs Claude Was Crazy" {
		t.Fatalf("title = %q, want parsed title", metadata.Title)
	}
	if metadata.Description != "sample desc" {
		t.Fatalf("description = %q, want parsed description", metadata.Description)
	}
	if metadata.Duration != 943 {
		t.Fatalf("duration = %d, want 943", metadata.Duration)
	}
}

func TestResolveDouyinURLFallback(t *testing.T) {
	cases := []struct {
		videoID string
		want    string
	}{
		{"dy_7400123456789012345", "https://www.douyin.com/video/7400123456789012345"},
		{"dy_iRNBho6u", "https://v.douyin.com/iRNBho6u/"},
		{"dQw4w9WgXcQ", ""},
	}
	for _, tc := range cases {
		task := NewDownloadVideo("download", nil, &manager.StateManager{VideoID: tc.videoID}, nil, nil)
		if got := task.resolveDouyinURL(); got != tc.want {
			t.Fatalf("resolveDouyinURL(%q) = %q, want %q", tc.videoID, got, tc.want)
		}
	}
}

func TestBuildYtDlpAuthAttempts_ConvertsHeaderCookiesAndCleansUp(t *testing.T) {
	tmpDir := t.TempDir()
	cookieFile := filepath.Join(tmpDir, "cookies.txt")
	if err := os.WriteFile(cookieFile, []byte("Cookie: SID=abc=123; __Secure-1PSID=sec; __Host-GAPS=host"), 0600); err != nil {
		t.Fatalf("write header cookies: %v", err)
	}

	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmpDir, "config.toml")
	cfg.DataPath = filepath.Join(tmpDir, "data")
	cfg.CookieFallbackBrowser = "chrome"
	task := NewDownloadVideo("download", &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()}, &manager.StateManager{VideoID: "dQw4w9WgXcQ"}, nil, nil)

	attempts, cleanup := task.buildYtDlpAuthAttempts()
	if len(attempts) != 2 || len(attempts[0].args) != 2 || attempts[0].args[0] != "--cookies" {
		cleanup()
		t.Fatalf("expected converted cookies attempt + Chrome fallback, got %#v", attempts)
	}
	tmpCookiesPath := attempts[0].args[1]
	if tmpCookiesPath == cookieFile {
		cleanup()
		t.Fatal("expected a converted temp file path rather than raw header cookies.txt")
	}
	data, err := os.ReadFile(tmpCookiesPath)
	if err != nil {
		cleanup()
		t.Fatalf("read converted temp cookies: %v", err)
	}
	if !strings.HasPrefix(string(data), "# Netscape HTTP Cookie File\n") {
		cleanup()
		t.Fatalf("converted temp file missing Netscape header:\n%s", string(data))
	}

	cleanup()
	if _, err := os.Stat(tmpCookiesPath); !os.IsNotExist(err) {
		t.Fatalf("expected temp cookies file to be removed after cleanup, err=%v", err)
	}
}

func TestBuildYtDlpAuthAttempts_SkipsInvalidCookiesFile(t *testing.T) {
	tmpDir := t.TempDir()
	cookieFile := filepath.Join(tmpDir, "cookies.txt")
	if err := os.WriteFile(cookieFile, []byte("invalid content without equals or tabs\n"), 0600); err != nil {
		t.Fatalf("write invalid cookies: %v", err)
	}

	cfg := types.NewDefaultConfig()
	cfg.Path = filepath.Join(tmpDir, "config.toml")
	cfg.DataPath = filepath.Join(tmpDir, "data")
	cfg.CookieFallbackBrowser = "none"
	task := NewDownloadVideo("download", &core.AppServer{Config: cfg, Logger: zap.NewNop().Sugar()}, &manager.StateManager{VideoID: "dQw4w9WgXcQ"}, nil, nil)

	attempts, cleanup := task.buildYtDlpAuthAttempts()
	defer cleanup()

	if len(attempts) != 1 || len(attempts[0].args) != 0 {
		t.Fatalf("expected invalid cookies with browser fallback disabled to fall back to unauthenticated direct attempt, got %#v", attempts)
	}
}
