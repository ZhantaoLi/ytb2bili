package handlers

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ZhantaoLi/ytb2bili/internal/core/types"
)

const maxCachedProxyTransports = 16

var (
	proxyTransportMu    sync.RWMutex
	proxyTransportCache = make(map[string]*http.Transport)
	proxyTransportOrder = make([]string, 0, maxCachedProxyTransports)
)

func getPooledProxyTransport(proxyRaw string) *http.Transport {
	proxyURL, err := url.Parse(proxyRaw)
	if err != nil || proxyURL.Host == "" {
		return nil
	}

	proxyTransportMu.RLock()
	if tr, ok := proxyTransportCache[proxyRaw]; ok {
		proxyTransportMu.RUnlock()
		return tr
	}
	proxyTransportMu.RUnlock()

	proxyTransportMu.Lock()
	defer proxyTransportMu.Unlock()
	if tr, ok := proxyTransportCache[proxyRaw]; ok {
		return tr
	}
	if len(proxyTransportOrder) >= maxCachedProxyTransports {
		oldest := proxyTransportOrder[0]
		proxyTransportOrder = proxyTransportOrder[1:]
		if oldTr, ok := proxyTransportCache[oldest]; ok {
			oldTr.CloseIdleConnections()
			delete(proxyTransportCache, oldest)
		}
	}

	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
		tr.Proxy = http.ProxyURL(proxyURL)
	} else {
		tr = &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
		}
	}
	proxyTransportCache[proxyRaw] = tr
	proxyTransportOrder = append(proxyTransportOrder, proxyRaw)
	return tr
}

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
// the target URL points to a loopback address (such as local Ollama or DeepLX),
// reusing pooled transports per proxy URL to avoid connection-pool leaks.
func newProxyAwareHTTPClient(proxyCfg types.ProxyConfig, targetURL string, timeout time.Duration) *http.Client {
	client := &http.Client{Timeout: timeout}
	if !proxyCfg.UseProxy {
		return client
	}
	proxyRaw := strings.TrimSpace(proxyCfg.ProxyHost)
	if proxyRaw == "" || isLoopbackURL(targetURL) {
		return client
	}
	if tr := getPooledProxyTransport(proxyRaw); tr != nil {
		client.Transport = tr
	}
	return client
}
