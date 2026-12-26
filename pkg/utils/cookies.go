package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// MaxCookieFileBytes limits the size of cookies files read at runtime or via Web UI.
const MaxCookieFileBytes = 512 * 1024

// YouTubeKeyAuthCookies lists key YouTube/Google authentication cookie names.
var YouTubeKeyAuthCookies = map[string]bool{
	"SID":            true,
	"HSID":           true,
	"SSID":           true,
	"APISID":         true,
	"SAPISID":        true,
	"__Secure-1PSID": true,
	"__Secure-3PSID": true,
	"LOGIN_INFO":     true,
}

// InspectCookiesContent detects whether raw cookie text is "netscape", "header", "empty", or "invalid",
// and returns the cookie count plus sorted key YouTube auth cookie names.
func InspectCookiesContent(raw string) (format string, count int, authNames []string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "empty", 0, []string{}
	}

	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	authSet := map[string]bool{}
	netscapeRows := 0
	hasNetscapeHeader := false

	for _, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "# Netscape HTTP Cookie File") || strings.HasPrefix(s, "# HTTP Cookie File") {
			hasNetscapeHeader = true
			continue
		}
		if strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "#HttpOnly_") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) == 7 {
			netscapeRows++
			name := strings.TrimSpace(parts[5])
			if YouTubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
	}

	if netscapeRows > 0 && (hasNetscapeHeader || len(lines) > 1 || netscapeRows == 1) {
		names := make([]string, 0, len(authSet))
		for k := range authSet {
			names = append(names, k)
		}
		sort.Strings(names)
		return "netscape", netscapeRows, names
	}

	// Fallback check: single-line HTTP Cookie header format
	header := trimmed
	if len(header) >= 7 && strings.EqualFold(header[:7], "cookie:") {
		header = strings.TrimSpace(header[7:])
	}
	if !strings.Contains(header, "\n") && strings.Contains(header, "=") {
		for _, part := range strings.Split(header, ";") {
			part = strings.TrimSpace(part)
			eq := strings.IndexByte(part, '=')
			if eq <= 0 {
				continue
			}
			name := strings.TrimSpace(part[:eq])
			if name == "" {
				continue
			}
			count++
			if YouTubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
		if count > 0 {
			names := make([]string, 0, len(authSet))
			for k := range authSet {
				names = append(names, k)
			}
			sort.Strings(names)
			return "header", count, names
		}
	}

	return "invalid", 0, []string{}
}

// NormalizeCookiesToNetscape converts Netscape or single-line HTTP Cookie header content
// into a clean Netscape 7-column cookie file string.
func NormalizeCookiesToNetscape(raw string, now time.Time) (normalized string, count int, format string, authNames []string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, "empty", nil, fmt.Errorf("cookies 内容不能为空")
	}

	detectedFormat, _, _ := InspectCookiesContent(trimmed)
	authSet := map[string]bool{}

	switch detectedFormat {
	case "netscape":
		var out []string
		out = append(out, "# Netscape HTTP Cookie File")
		for _, line := range strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n") {
			s := strings.TrimSpace(line)
			if s == "" {
				continue
			}
			if strings.HasPrefix(s, "# Netscape HTTP Cookie File") || strings.HasPrefix(s, "# HTTP Cookie File") {
				continue
			}
			if strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "#HttpOnly_") {
				continue
			}
			parts := strings.Split(line, "\t")
			if len(parts) != 7 {
				continue
			}
			out = append(out, line)
			count++
			name := strings.TrimSpace(parts[5])
			if YouTubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
		if count == 0 {
			return "", 0, "invalid", nil, fmt.Errorf("未解析到有效的 Netscape cookie 行")
		}
		normalized = strings.Join(out, "\n") + "\n"

	case "header":
		header := trimmed
		if len(header) >= 7 && strings.EqualFold(header[:7], "cookie:") {
			header = strings.TrimSpace(header[7:])
		}
		exp := fmt.Sprintf("%d", now.Add(30*24*time.Hour).Unix())
		var out []string
		out = append(out, "# Netscape HTTP Cookie File")
		for _, part := range strings.Split(header, ";") {
			part = strings.TrimSpace(part)
			eq := strings.IndexByte(part, '=')
			if eq <= 0 {
				continue
			}
			name := strings.TrimSpace(part[:eq])
			val := strings.TrimSpace(part[eq+1:])
			if name == "" || strings.ContainsAny(name, "\t\r\n") || strings.ContainsAny(val, "\t\r\n") {
				continue
			}
			secure := "FALSE"
			if strings.HasPrefix(name, "__Secure-") ||
				strings.HasPrefix(name, "__Host-") ||
				name == "SSID" || name == "SAPISID" || name == "LOGIN_INFO" || name == "PREF" ||
				strings.Contains(name, "PSID") {
				secure = "TRUE"
			}
			domain := ".youtube.com"
			includeSubdomains := "TRUE"
			if strings.HasPrefix(name, "__Host-") {
				domain = "www.youtube.com"
				includeSubdomains = "FALSE"
			}
			out = append(out, strings.Join([]string{domain, includeSubdomains, "/", secure, exp, name, val}, "\t"))
			count++
			if YouTubeKeyAuthCookies[name] {
				authSet[name] = true
			}
		}
		if count == 0 {
			return "", 0, "invalid", nil, fmt.Errorf("未解析到有效的 Cookie 键值对")
		}
		normalized = strings.Join(out, "\n") + "\n"

	default:
		return "", 0, detectedFormat, nil, fmt.Errorf("无法识别 cookies 格式，请粘贴 Netscape 7 列格式或单行 Cookie 请求头")
	}

	authNames = make([]string, 0, len(authSet))
	for k := range authSet {
		authNames = append(authNames, k)
	}
	sort.Strings(authNames)
	return normalized, count, detectedFormat, authNames, nil
}

// FindLatestCookiesFile searches for the active cookies file in priority order:
// 1. <dataPath>/cookies/cookies_*.txt (newest ModTime)
// 2. <dir(configPath)>/cookies.txt
// 3. ./cookies.txt
func FindLatestCookiesFile(dataPath, configPath string) string {
	if strings.TrimSpace(dataPath) != "" {
		cookiesDir := filepath.Join(dataPath, "cookies")
		if absDir, err := filepath.Abs(cookiesDir); err == nil {
			cookiesDir = absDir
		}
		if entries, err := os.ReadDir(cookiesDir); err == nil {
			var latestFile string
			var latestTime int64
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				name := entry.Name()
				if !strings.HasPrefix(name, "cookies_") || !strings.HasSuffix(name, ".txt") {
					continue
				}
				if info, err := entry.Info(); err == nil && info.ModTime().UnixNano() > latestTime {
					latestTime = info.ModTime().UnixNano()
					latestFile = filepath.Join(cookiesDir, name)
				}
			}
			if latestFile != "" {
				return latestFile
			}
		}
	}

	if strings.TrimSpace(configPath) != "" {
		configDir := filepath.Dir(configPath)
		candidate := filepath.Join(configDir, "cookies.txt")
		if absPath, err := filepath.Abs(candidate); err == nil {
			candidate = absPath
		}
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}

	if _, err := os.Stat("cookies.txt"); err == nil {
		if absPath, err := filepath.Abs("cookies.txt"); err == nil {
			return absPath
		}
		return "cookies.txt"
	}

	return ""
}

// PrepareYtDlpCookiesFile inspects a cookies file on disk and returns a Netscape-format path
// safe to pass to `yt-dlp --cookies`.
//   - "netscape": returns the file path directly with a no-op cleanup.
//   - "header": converts to Netscape 7-column format in a 0600 temporary file and returns a cleanup func.
//   - "empty" / "invalid": returns a sanitized error (never echoing raw cookie content) so callers skip it.
func PrepareYtDlpCookiesFile(path string) (usablePath string, cleanup func(), format string, err error) {
	noop := func() {}
	trimmedPath := strings.TrimSpace(path)
	if trimmedPath == "" {
		return "", noop, "empty", fmt.Errorf("cookies 文件路径为空")
	}

	info, err := os.Stat(trimmedPath)
	if err != nil {
		return "", noop, "invalid", fmt.Errorf("无法读取 cookies 文件 %s: %w", trimmedPath, err)
	}
	if info.IsDir() {
		return "", noop, "invalid", fmt.Errorf("cookies 路径 %s 是目录而非文件", trimmedPath)
	}
	if info.Size() > MaxCookieFileBytes {
		return "", noop, "invalid", fmt.Errorf("cookies 文件 %s 超过大小上限 (%d bytes)，已跳过", trimmedPath, MaxCookieFileBytes)
	}

	data, err := os.ReadFile(trimmedPath)
	if err != nil {
		return "", noop, "invalid", fmt.Errorf("读取 cookies 文件 %s 失败: %w", trimmedPath, err)
	}

	detectedFormat, _, _ := InspectCookiesContent(string(data))
	switch detectedFormat {
	case "netscape":
		absPath := trimmedPath
		if resolved, absErr := filepath.Abs(trimmedPath); absErr == nil {
			absPath = resolved
		}
		return absPath, noop, "netscape", nil

	case "header":
		normalized, _, _, _, normErr := NormalizeCookiesToNetscape(string(data), time.Now())
		if normErr != nil {
			return "", noop, "invalid", fmt.Errorf("cookies 文件 %s 转换失败 (%s)，已跳过", trimmedPath, detectedFormat)
		}
		tmpFile, createErr := os.CreateTemp("", "ytb2bili-cookies-*.txt")
		if createErr != nil {
			return "", noop, "header", fmt.Errorf("创建临时 cookies 文件失败: %w", createErr)
		}
		tmpPath := tmpFile.Name()
		if chmodErr := os.Chmod(tmpPath, 0600); chmodErr != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			return "", noop, "header", fmt.Errorf("收紧临时 cookies 文件权限失败: %w", chmodErr)
		}
		if _, writeErr := tmpFile.WriteString(normalized); writeErr != nil {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
			return "", noop, "header", fmt.Errorf("写入临时 cookies 文件失败: %w", writeErr)
		}
		if closeErr := tmpFile.Close(); closeErr != nil {
			_ = os.Remove(tmpPath)
			return "", noop, "header", fmt.Errorf("关闭临时 cookies 文件失败: %w", closeErr)
		}
		_ = HardenSecretPath(tmpPath, false)
		return tmpPath, func() { _ = os.Remove(tmpPath) }, "header", nil

	default:
		return "", noop, detectedFormat, fmt.Errorf("cookies 文件 %s 格式无效 (%s)，已跳过", trimmedPath, detectedFormat)
	}
}
