package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeCookieFallbackBrowser(t *testing.T) {
	cases := []struct {
		in    string
		want  string
		valid bool
	}{
		{"", "auto", true},
		{"auto", "auto", true},
		{"AUTO", "auto", true},
		{"none", "none", true},
		{"off", "none", true},
		{"disabled", "none", true},
		{"chrome", "chrome", true},
		{"Edge", "edge", true},
		{"firefox", "firefox", true},
		{"invalid_browser", "", false},
	}

	for _, tc := range cases {
		got, ok := NormalizeCookieFallbackBrowser(tc.in)
		if got != tc.want || ok != tc.valid {
			t.Fatalf("NormalizeCookieFallbackBrowser(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.valid)
		}
	}
}

func TestDetectAvailableCookieBrowserDisabled(t *testing.T) {
	browser, ok := detectAvailableCookieBrowser("none", "linux", "/home/test", "", "", os.Stat)
	if ok || browser != "" {
		t.Fatalf("expected disabled browser fallback, got (%q, %v)", browser, ok)
	}
}

func TestDetectAvailableCookieBrowserExplicit(t *testing.T) {
	browser, ok := detectAvailableCookieBrowser("edge", "linux", "/nonexistent", "", "", os.Stat)
	if !ok || browser != "edge" {
		t.Fatalf("expected explicit edge browser, got (%q, %v)", browser, ok)
	}
}

func TestDetectAvailableCookieBrowserAutoWindowsEdgeOnly(t *testing.T) {
	tmp := t.TempDir()
	localAppData := filepath.Join(tmp, "Local")
	programFiles := filepath.Join(tmp, "ProgramFiles")
	edgeDir := filepath.Join(localAppData, "Microsoft", "Edge", "User Data")
	if err := os.MkdirAll(edgeDir, 0755); err != nil {
		t.Fatalf("mkdir edge dir: %v", err)
	}
	edgeExe := filepath.Join(programFiles, "Microsoft", "Edge", "Application", "msedge.exe")
	if err := os.MkdirAll(filepath.Dir(edgeExe), 0755); err != nil {
		t.Fatalf("mkdir edge exe dir: %v", err)
	}
	if err := os.WriteFile(edgeExe, []byte("exe"), 0644); err != nil {
		t.Fatalf("write edge exe: %v", err)
	}
	// 残留 Chrome User Data 目录但无 chrome.exe，不应误判为 Chrome 已安装
	chromeLeftover := filepath.Join(localAppData, "Google", "Chrome", "User Data")
	if err := os.MkdirAll(chromeLeftover, 0755); err != nil {
		t.Fatalf("mkdir chrome leftover: %v", err)
	}

	browsers := detectAvailableCookieBrowsers("auto", "windows", tmp, localAppData, filepath.Join(tmp, "Roaming"), programFiles, "", os.Stat)
	if len(browsers) != 1 || browsers[0] != "edge" {
		t.Fatalf("expected auto detection to skip leftover chrome and pick [edge], got %v", browsers)
	}
}

func TestDetectAvailableCookieBrowserAutoNoneInstalled(t *testing.T) {
	tmp := t.TempDir()
	browser, ok := detectAvailableCookieBrowser("auto", "linux", tmp, "", "", os.Stat)
	if ok || browser != "" {
		t.Fatalf("expected no browser detected in empty home dir, got (%q, %v)", browser, ok)
	}
}
