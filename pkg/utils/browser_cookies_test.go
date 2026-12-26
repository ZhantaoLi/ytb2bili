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
	edgeDir := filepath.Join(localAppData, "Microsoft", "Edge", "User Data")
	if err := os.MkdirAll(edgeDir, 0755); err != nil {
		t.Fatalf("mkdir edge dir: %v", err)
	}

	browser, ok := detectAvailableCookieBrowser("auto", "windows", tmp, localAppData, filepath.Join(tmp, "Roaming"), os.Stat)
	if !ok || browser != "edge" {
		t.Fatalf("expected auto detection to pick edge when Chrome is absent, got (%q, %v)", browser, ok)
	}
}

func TestDetectAvailableCookieBrowserAutoNoneInstalled(t *testing.T) {
	tmp := t.TempDir()
	browser, ok := detectAvailableCookieBrowser("auto", "linux", tmp, "", "", os.Stat)
	if ok || browser != "" {
		t.Fatalf("expected no browser detected in empty home dir, got (%q, %v)", browser, ok)
	}
}
