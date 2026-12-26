package utils

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// HostMatchesDomain 判断 hostname 是否精确等于 domain 或为其子域名（大小写不敏感）。
func HostMatchesDomain(hostname, domain string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	d := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
	if h == "" || d == "" {
		return false
	}
	return h == d || strings.HasSuffix(h, "."+d)
}

// IsLinkLocalOrMetadataIP 判断 IP 是否属于链路本地/云元数据网段（如 169.254.0.0/16、fe80::/10）。
func IsLinkLocalOrMetadataIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast()
}

// IsBlockedSSRFIP 判断 IP 是否属于禁止外呼的内网/环回/未指定/链路本地地址。
func IsBlockedSSRFIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsPrivate() || ip.IsMulticast() || IsLinkLocalOrMetadataIP(ip) {
		return true
	}
	// CGNAT 100.64.0.0/10
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	return false
}

// ValidatePublicHTTPURL 校验外呼 URL 仅使用 http/https，且不指向环回、内网或链路本地元数据地址。
func ValidatePublicHTTPURL(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, fmt.Errorf("URL 不能为空")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("URL 格式无效: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("仅支持 http/https 协议")
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	if host == "" {
		return nil, fmt.Errorf("URL 缺少有效主机名")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, fmt.Errorf("禁止访问本地或内网主机: %s", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if IsBlockedSSRFIP(ip) {
			return nil, fmt.Errorf("禁止访问内网或环回 IP: %s", host)
		}
		return parsed, nil
	}
	if ips, lookupErr := net.LookupIP(host); lookupErr == nil {
		for _, ip := range ips {
			if IsBlockedSSRFIP(ip) {
				return nil, fmt.Errorf("目标域名解析到内网或环回地址: %s", host)
			}
		}
	}
	return parsed, nil
}

// ValidatePlatformVideoURL 校验视频链接属于受支持的外部视频平台（YouTube / Bilibili / Douyin）且非内网地址。
func ValidatePlatformVideoURL(rawURL string) (platform string, parsed *url.URL, err error) {
	parsed, err = ValidatePublicHTTPURL(rawURL)
	if err != nil {
		return "", nil, err
	}
	host := parsed.Hostname()
	switch {
	case HostMatchesDomain(host, "youtube.com") || HostMatchesDomain(host, "youtu.be"):
		return "youtube", parsed, nil
	case HostMatchesDomain(host, "bilibili.com") || HostMatchesDomain(host, "b23.tv"):
		return "bilibili", parsed, nil
	case HostMatchesDomain(host, "douyin.com") || HostMatchesDomain(host, "iesdouyin.com"):
		return "douyin", parsed, nil
	default:
		return "", nil, fmt.Errorf("不支持的视频平台域名: %s（仅支持 YouTube / Bilibili / 抖音）", host)
	}
}
