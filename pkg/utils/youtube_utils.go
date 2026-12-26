package utils

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// extractBvidFromURL 从 B站 URL 中提取 BVID
// 支持的URL格式:
// https://www.bilibili.com/video/BV1234567890
// https://bilibili.com/video/BV1234567890
// https://b23.tv/BV1234567890
// BV1234567890
func ExtractBvidFromURL(url string) string {
	if url == "" {
		return ""
	}

	// 如果直接就是BVID格式，直接返回
	if strings.HasPrefix(url, "BV") && len(url) >= 10 {
		// 简单验证BVID格式 (BV + 10位字符)
		bvidPattern := regexp.MustCompile(`^BV[0-9A-Za-z]{10}`)
		if bvidPattern.MatchString(url) {
			return url[:12] // BV + 10位字符 = 12位
		}
	}

	// 从完整URL中提取BVID
	// 匹配 /video/BV 或 /BV 后面的12位字符
	bvidPattern := regexp.MustCompile(`(?:video/|/)?(BV[0-9A-Za-z]{10})`)
	matches := bvidPattern.FindStringSubmatch(url)
	if len(matches) >= 2 {
		return matches[1]
	}

	return ""
}

var (
	biliPagePattern   = regexp.MustCompile(`^[0-9]+$`)
	safeVideoIDRegexp = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)
)

func extractBiliVideoID(videoURL string) string {
	// 去掉前缀 ":"
	videoURL = strings.TrimPrefix(videoURL, ":")

	// 解析 URL
	parsedURL, err := url.Parse(videoURL)
	if err != nil {
		fmt.Printf("URL 解析失败: %v\n", err)
		return ""
	}

	// 提取路径中的视频 ID（兼容 /video/BV... 和短链 b23.tv/BV...）
	trimmedPath := strings.Trim(parsedURL.Path, "/")
	if trimmedPath == "" {
		return ""
	}
	pathSegments := strings.Split(trimmedPath, "/")
	var videoID string
	if len(pathSegments) >= 2 && pathSegments[0] == "video" {
		videoID = strings.TrimSpace(pathSegments[1])
	} else if len(pathSegments) >= 1 && strings.EqualFold(parsedURL.Hostname(), "b23.tv") {
		videoID = strings.TrimSpace(pathSegments[0])
	} else if len(pathSegments) >= 2 {
		videoID = strings.TrimSpace(pathSegments[1])
	}
	if videoID == "" || !safeVideoIDRegexp.MatchString(videoID) {
		return ""
	}
	// 仅允许纯数字分页参数，避免路径穿越或特殊字符注入
	if page := strings.TrimSpace(parsedURL.Query().Get("p")); page != "" && biliPagePattern.MatchString(page) {
		videoID += "_p" + page
	}
	return videoID
}

// ExtractVideoID 从 YouTube URL 中提取视频 Id
func extractYoutTuBeVideoID(url string) (string, error) {
	pattern := `(?:v=|\/)([0-9A-Za-z_-]{11})`
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", err
	}
	match := re.FindStringSubmatch(url)
	if len(match) > 1 {
		return match[1], nil
	}
	return "", errors.New("Invalid YouTube URL")
}

func ExtractVideoID(videoURL string) string {
	videoURL = strings.TrimSpace(videoURL)
	if videoURL == "" {
		return ""
	}

	// 支持直接传入 11 位 YouTube 视频 ID 或 B站 BV 号
	if len(videoURL) == 11 && safeVideoIDRegexp.MatchString(videoURL) && !strings.Contains(videoURL, "/") {
		return videoURL
	}
	if bvid := ExtractBvidFromURL(videoURL); bvid != "" && strings.HasPrefix(videoURL, "BV") && len(videoURL) == 12 {
		return bvid
	}
	if douyinShare := ExtractDouyinShareURL(videoURL); douyinShare != "" {
		videoURL = douyinShare
	}

	parsedURL, err := url.Parse(videoURL)
	if err != nil || parsedURL.Host == "" {
		fmt.Printf("URL 解析失败: %v\n", err)
		return ""
	}
	scheme := strings.ToLower(parsedURL.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}

	host := parsedURL.Hostname()
	if HostMatchesDomain(host, "youtube.com") || HostMatchesDomain(host, "youtu.be") {
		videoId, _ := extractYoutTuBeVideoID(videoURL)
		return videoId
	} else if HostMatchesDomain(host, "bilibili.com") || HostMatchesDomain(host, "b23.tv") {
		return extractBiliVideoID(videoURL)
	} else if HostMatchesDomain(host, "douyin.com") || HostMatchesDomain(host, "iesdouyin.com") {
		return extractDouyinVideoID(parsedURL)
	}
	return ""
}

func extractDouyinVideoID(parsedURL *url.URL) string {
	if modalID := strings.TrimSpace(parsedURL.Query().Get("modal_id")); modalID != "" && safeVideoIDRegexp.MatchString(modalID) {
		return "dy_" + modalID
	}
	parts := strings.Split(strings.Trim(parsedURL.Path, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		return ""
	}
	var rawID string
	for i := 0; i < len(parts)-1; i++ {
		if parts[i] == "video" {
			rawID = parts[i+1]
			break
		}
	}
	if rawID == "" {
		rawID = parts[len(parts)-1]
	}
	rawID = strings.TrimSpace(strings.TrimRight(rawID, ".,;!?"))
	if rawID == "" || !safeVideoIDRegexp.MatchString(rawID) {
		return ""
	}
	return "dy_" + rawID
}

var douyinSharePrefixes = []string{
	"https://v.douyin.com/",
	"http://v.douyin.com/",
	"https://www.douyin.com/",
	"http://www.douyin.com/",
	"https://douyin.com/",
	"http://douyin.com/",
	"https://www.iesdouyin.com/",
	"http://www.iesdouyin.com/",
	"https://iesdouyin.com/",
	"http://iesdouyin.com/",
}

// ExtractDouyinShareURL extracts a clean Douyin URL from copied share text.
func ExtractDouyinShareURL(raw string) string {
	for _, prefix := range douyinSharePrefixes {
		idx := strings.Index(raw, prefix)
		if idx < 0 {
			continue
		}
		candidate := raw[idx:]
		for i, r := range candidate {
			if r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == '"' || r == '\'' || r == '<' || r == '>' {
				candidate = candidate[:i]
				break
			}
		}
		candidate = strings.TrimRight(candidate, ",，。；;!！?？)）]】>》")
		if candidate != "" {
			return candidate
		}
	}
	return ""
}
