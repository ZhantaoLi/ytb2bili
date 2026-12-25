package handlers

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
)

func isLoopbackURL(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// newProxyAwareHTTPClient creates an HTTP client that honors ProxyConfig unless
// the target URL points to a loopback address (such as local Ollama or DeepLX).
func newProxyAwareHTTPClient(proxyCfg types.ProxyConfig, targetURL string, timeout time.Duration) *http.Client {
	client := &http.Client{Timeout: timeout}
	if !proxyCfg.UseProxy {
		return client
	}
	proxyRaw := strings.TrimSpace(proxyCfg.ProxyHost)
	if proxyRaw == "" || isLoopbackURL(targetURL) {
		return client
	}
	proxyURL, err := url.Parse(proxyRaw)
	if err != nil || proxyURL.Host == "" {
		return client
	}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr := base.Clone()
		tr.Proxy = http.ProxyURL(proxyURL)
		client.Transport = tr
	} else {
		client.Transport = &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		}
	}
	return client
}
