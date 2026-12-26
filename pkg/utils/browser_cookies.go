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

// DetectAvailableCookieBrowser returns the highest-priority browser name to pass to yt-dlp's
// --cookies-from-browser flag, or ("", false) when browser fallback is disabled
// or no supported browser is installed on the current host.
func DetectAvailableCookieBrowser(configured string) (string, bool) {
	browsers := DetectAvailableCookieBrowsers(configured)
	if len(browsers) == 0 {
		return "", false
	}
	return browsers[0], true
}

// DetectAvailableCookieBrowsers returns all detected browser candidates in priority order
// so downloaders can fall through to secondary browsers if the first fails (e.g. DPAPI lock).
func DetectAvailableCookieBrowsers(configured string) []string {
	homeDir, _ := os.UserHomeDir()
	return detectAvailableCookieBrowsers(
		configured,
		runtime.GOOS,
		homeDir,
		os.Getenv("LOCALAPPDATA"),
		os.Getenv("APPDATA"),
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		os.Stat,
	)
}

func detectAvailableCookieBrowser(
	configured, goos, homeDir, localAppData, appData string,
	statFn func(string) (os.FileInfo, error),
) (string, bool) {
	browsers := detectAvailableCookieBrowsers(
		configured,
		goos,
		homeDir,
		localAppData,
		appData,
		os.Getenv("ProgramFiles"),
		os.Getenv("ProgramFiles(x86)"),
		statFn,
	)
	if len(browsers) == 0 {
		return "", false
	}
	return browsers[0], true
}

func detectAvailableCookieBrowsers(
	configured, goos, homeDir, localAppData, appData, programFiles, programFilesX86 string,
	statFn func(string) (os.FileInfo, error),
) []string {
	if statFn == nil {
		statFn = os.Stat
	}

	normalized, valid := NormalizeCookieFallbackBrowser(configured)
	if !valid || normalized == "none" {
		return nil
	}
	if normalized != "auto" {
		return []string{normalized}
	}

	type browserCandidate struct {
		name         string
		profileDirs  []string
		executables  []string // On Windows, require at least one executable to exist so uninstalled leftover User Data dirs are ignored
	}

	var candidates []browserCandidate
	switch goos {
	case "windows":
		var exeRoots []string
		for _, r := range []string{programFiles, programFilesX86, localAppData} {
			if strings.TrimSpace(r) != "" {
				exeRoots = append(exeRoots, r)
			}
		}
		buildExePaths := func(rel ...string) []string {
			var out []string
			for _, root := range exeRoots {
				parts := append([]string{root}, rel...)
				out = append(out, filepath.Join(parts...))
			}
			return out
		}
		if localAppData != "" {
			candidates = append(candidates,
				browserCandidate{
					name:        "chrome",
					profileDirs: []string{filepath.Join(localAppData, "Google", "Chrome", "User Data")},
					executables: buildExePaths("Google", "Chrome", "Application", "chrome.exe"),
				},
				browserCandidate{
					name:        "edge",
					profileDirs: []string{filepath.Join(localAppData, "Microsoft", "Edge", "User Data")},
					executables: buildExePaths("Microsoft", "Edge", "Application", "msedge.exe"),
				},
				browserCandidate{
					name:        "brave",
					profileDirs: []string{filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "User Data")},
					executables: buildExePaths("BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				},
			)
		}
		if appData != "" {
			candidates = append(candidates, browserCandidate{
				name:        "firefox",
				profileDirs: []string{filepath.Join(appData, "Mozilla", "Firefox", "Profiles")},
				executables: buildExePaths("Mozilla Firefox", "firefox.exe"),
			})
		}
	case "darwin":
		if homeDir != "" {
			appSupport := filepath.Join(homeDir, "Library", "Application Support")
			candidates = append(candidates,
				browserCandidate{
					name:        "chrome",
					profileDirs: []string{filepath.Join(appSupport, "Google", "Chrome")},
				},
				browserCandidate{
					name:        "edge",
					profileDirs: []string{filepath.Join(appSupport, "Microsoft Edge")},
				},
				browserCandidate{
					name:        "firefox",
					profileDirs: []string{filepath.Join(appSupport, "Firefox", "Profiles")},
				},
				browserCandidate{
					name:        "brave",
					profileDirs: []string{filepath.Join(appSupport, "BraveSoftware", "Brave-Browser")},
				},
			)
		}
	default: // linux and other unix
		if homeDir != "" {
			candidates = append(candidates,
				browserCandidate{
					name:        "chrome",
					profileDirs: []string{filepath.Join(homeDir, ".config", "google-chrome")},
				},
				browserCandidate{
					name:        "edge",
					profileDirs: []string{filepath.Join(homeDir, ".config", "microsoft-edge")},
				},
				browserCandidate{
					name:        "chromium",
					profileDirs: []string{filepath.Join(homeDir, ".config", "chromium")},
				},
				browserCandidate{
					name:        "firefox",
					profileDirs: []string{filepath.Join(homeDir, ".mozilla", "firefox")},
				},
				browserCandidate{
					name:        "brave",
					profileDirs: []string{filepath.Join(homeDir, ".config", "BraveSoftware", "Brave-Browser")},
				},
			)
		}
	}

	var matched []string
	for _, cand := range candidates {
		hasProfile := false
		for _, p := range cand.profileDirs {
			if info, err := statFn(p); err == nil && info.IsDir() {
				hasProfile = true
				break
			}
		}
		if !hasProfile {
			continue
		}
		if len(cand.executables) > 0 {
			hasExe := false
			for _, exe := range cand.executables {
				if info, err := statFn(exe); err == nil && !info.IsDir() {
					hasExe = true
					break
				}
			}
			if !hasExe {
				continue
			}
		}
		matched = append(matched, cand.name)
	}
	return matched
}
