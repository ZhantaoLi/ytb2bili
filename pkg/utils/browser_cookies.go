package utils

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var supportedCookieBrowsers = map[string]struct{}{
	"chrome":   {},
	"edge":     {},
	"chromium": {},
	"firefox":  {},
	"brave":    {},
	"safari":   {},
}

// NormalizeCookieFallbackBrowser normalizes a configured browser fallback value.
// Empty string or "auto" maps to "auto"; "none"/"off"/"disabled"/"false" maps to "none".
func NormalizeCookieFallbackBrowser(configured string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(configured))
	switch v {
	case "", "auto":
		return "auto", true
	case "none", "off", "disabled", "false":
		return "none", true
	default:
		if _, ok := supportedCookieBrowsers[v]; ok {
			return v, true
		}
		return "", false
	}
}

// DetectAvailableCookieBrowser returns the browser name to pass to yt-dlp's
// --cookies-from-browser flag, or ("", false) when browser fallback is disabled
// or no supported browser profile directory exists on the current host.
func DetectAvailableCookieBrowser(configured string) (string, bool) {
	homeDir, _ := os.UserHomeDir()
	return detectAvailableCookieBrowser(
		configured,
		runtime.GOOS,
		homeDir,
		os.Getenv("LOCALAPPDATA"),
		os.Getenv("APPDATA"),
		os.Stat,
	)
}

func detectAvailableCookieBrowser(
	configured, goos, homeDir, localAppData, appData string,
	statFn func(string) (os.FileInfo, error),
) (string, bool) {
	if statFn == nil {
		statFn = os.Stat
	}

	normalized, valid := NormalizeCookieFallbackBrowser(configured)
	if !valid || normalized == "none" {
		return "", false
	}
	if normalized != "auto" {
		return normalized, true
	}

	type browserCandidate struct {
		name  string
		paths []string
	}

	var candidates []browserCandidate
	switch goos {
	case "windows":
		if localAppData != "" {
			candidates = append(candidates,
				browserCandidate{
					name:  "chrome",
					paths: []string{filepath.Join(localAppData, "Google", "Chrome", "User Data")},
				},
				browserCandidate{
					name:  "edge",
					paths: []string{filepath.Join(localAppData, "Microsoft", "Edge", "User Data")},
				},
				browserCandidate{
					name:  "brave",
					paths: []string{filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "User Data")},
				},
			)
		}
		if appData != "" {
			candidates = append(candidates, browserCandidate{
				name:  "firefox",
				paths: []string{filepath.Join(appData, "Mozilla", "Firefox", "Profiles")},
			})
		}
	case "darwin":
		if homeDir != "" {
			appSupport := filepath.Join(homeDir, "Library", "Application Support")
			candidates = append(candidates,
				browserCandidate{
					name:  "chrome",
					paths: []string{filepath.Join(appSupport, "Google", "Chrome")},
				},
				browserCandidate{
					name:  "edge",
					paths: []string{filepath.Join(appSupport, "Microsoft Edge")},
				},
				browserCandidate{
					name:  "firefox",
					paths: []string{filepath.Join(appSupport, "Firefox", "Profiles")},
				},
				browserCandidate{
					name:  "brave",
					paths: []string{filepath.Join(appSupport, "BraveSoftware", "Brave-Browser")},
				},
			)
		}
	default: // linux and other unix
		if homeDir != "" {
			candidates = append(candidates,
				browserCandidate{
					name:  "chrome",
					paths: []string{filepath.Join(homeDir, ".config", "google-chrome")},
				},
				browserCandidate{
					name:  "edge",
					paths: []string{filepath.Join(homeDir, ".config", "microsoft-edge")},
				},
				browserCandidate{
					name:  "chromium",
					paths: []string{filepath.Join(homeDir, ".config", "chromium")},
				},
				browserCandidate{
					name:  "firefox",
					paths: []string{filepath.Join(homeDir, ".mozilla", "firefox")},
				},
				browserCandidate{
					name:  "brave",
					paths: []string{filepath.Join(homeDir, ".config", "BraveSoftware", "Brave-Browser")},
				},
			)
		}
	}

	for _, cand := range candidates {
		for _, p := range cand.paths {
			if info, err := statFn(p); err == nil && info.IsDir() {
				return cand.name, true
			}
		}
	}
	return "", false
}
