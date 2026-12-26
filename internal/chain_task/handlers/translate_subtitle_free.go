package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	defaultGoogleGTXURL       = "https://translate.googleapis.com/translate_a/single"
	defaultMyMemoryURL        = "https://api.mymemory.translated.net/get"
	defaultGoogleTranslateURL = "https://translate.google.com/m"

	googleGTXBatchMaxRunes = 1800
	myMemoryBatchMaxBytes  = 400
)

var (
	freeTranslateHTTPClient   = &http.Client{Timeout: 20 * time.Second}
	freeProxyClientsMu        sync.RWMutex
	freeProxyClients          = map[string]*http.Client{}
	freeGoogleGTXURL          = defaultGoogleGTXURL
	freeMyMemoryURL           = defaultMyMemoryURL
	freeGoogleTranslateURL    = defaultGoogleTranslateURL
	freeTranslateRequestDelay = 150 * time.Millisecond
	googleResultPattern       = regexp.MustCompile(`(?s)class="(?:t0|result-container)">(.*?)<`)
)

// freeProvidersError records the failure details of every attempted free translation provider.
type freeProvidersError struct {
	Details []string
}

func (e *freeProvidersError) Error() string {
	return "free translate providers failed: " + strings.Join(e.Details, "; ")
}

func (t *TranslateSubtitle) freeHTTPClient() (*http.Client, bool) {
	if t != nil && t.App != nil && t.App.Config != nil {
		proxyCfg := t.App.Config.GetProxyConfig()
		proxyHost := strings.TrimSpace(proxyCfg.ProxyHost)
		if proxyCfg.UseProxy && proxyHost != "" {
			if proxyURL, err := url.Parse(proxyHost); err == nil && proxyURL.Host != "" {
				freeProxyClientsMu.RLock()
				cached, ok := freeProxyClients[proxyHost]
				freeProxyClientsMu.RUnlock()
				if ok {
					return cached, true
				}

				var transport *http.Transport
				if base, ok := http.DefaultTransport.(*http.Transport); ok {
					transport = base.Clone()
				} else {
					transport = &http.Transport{}
				}
				transport.Proxy = http.ProxyURL(proxyURL)
				client := &http.Client{
					Timeout:   20 * time.Second,
					Transport: transport,
				}
				freeProxyClientsMu.Lock()
				freeProxyClients[proxyHost] = client
				freeProxyClientsMu.Unlock()
				return client, true
			}
		}
	}
	return freeTranslateHTTPClient, false
}

func (t *TranslateSubtitle) translateGroupWithFreeProviders(texts []string) ([]string, error) {
	type providerAttempt struct {
		name string
		fn   func([]string) ([]string, error)
	}

	attempts := []providerAttempt{
		{name: "google_gtx", fn: t.translateGroupWithGoogleGTX},
		{name: "mymemory", fn: t.translateGroupWithMyMemory},
		{name: "google_m", fn: t.translateGroupWithGoogleMobile},
	}

	var failures []string
	for _, attempt := range attempts {
		translated, err := attempt.fn(texts)
		if err == nil {
			return translated, nil
		}
		summary := summarizeFreeProviderError(attempt.name, err)
		failures = append(failures, summary)
		if t != nil && t.App != nil && t.App.Logger != nil {
			t.App.Logger.Warnf("⚠️ 免费翻译源 %s 失败: %v", attempt.name, err)
		}
	}

	return nil, &freeProvidersError{Details: failures}
}

func summarizeFreeProviderError(provider string, err error) string {
	msg := strings.TrimSpace(err.Error())
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(msg, "status 429") || strings.Contains(lower, "too many requests"):
		return provider + ": HTTP 429(触发限流/反爬)"
	case strings.Contains(msg, "status 404"):
		return provider + ": HTTP 404(上游端点失效)"
	case strings.Contains(lower, "quota") || strings.Contains(lower, "mymemory warning"):
		return provider + ": 免费额度已用尽"
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return provider + ": 请求超时"
	default:
		if len(msg) > 80 {
			msg = msg[:80] + "..."
		}
		return provider + ": " + msg
	}
}

func paceFreeTranslateRequest(idx int) {
	if idx > 0 && freeTranslateRequestDelay > 0 {
		time.Sleep(freeTranslateRequestDelay)
	}
}

func (t *TranslateSubtitle) translateGroupWithGoogleGTX(texts []string) ([]string, error) {
	batches := splitTextBatchesByRunes(texts, googleGTXBatchMaxRunes)
	translated := make([]string, 0, len(texts))

	for batchIdx, batch := range batches {
		paceFreeTranslateRequest(batchIdx)
		if len(batch) == 1 {
			one, err := t.translateOneWithGoogleGTX(batch[0])
			if err != nil {
				return nil, err
			}
			translated = append(translated, one)
			continue
		}

		// Replace embedded newlines in individual cues so splitting on '\n' is unambiguous.
		sanitized := make([]string, len(batch))
		for i, line := range batch {
			sanitized[i] = strings.ReplaceAll(strings.ReplaceAll(line, "\r\n", " "), "\n", " ")
		}
		joined := strings.Join(sanitized, "\n")
		out, err := t.translateOneWithGoogleGTX(joined)
		if err != nil {
			return nil, err
		}
		parts := strings.Split(out, "\n")
		if len(parts) == len(batch) {
			for _, p := range parts {
				translated = append(translated, strings.TrimSpace(p))
			}
			continue
		}

		// Line count mismatch on batch: fall back to per-line requests for this sub-batch.
		for j, line := range batch {
			paceFreeTranslateRequest(j + 1)
			one, lineErr := t.translateOneWithGoogleGTX(line)
			if lineErr != nil {
				return nil, lineErr
			}
			translated = append(translated, one)
		}
	}

	return translated, nil
}

func (t *TranslateSubtitle) translateOneWithGoogleGTX(text string) (string, error) {
	endpoint, err := url.Parse(freeGoogleGTXURL)
	if err != nil {
		return "", err
	}
	query := endpoint.Query()
	query.Set("client", "gtx")
	query.Set("sl", "auto")
	query.Set("tl", t.freeTargetLanguage("google"))
	query.Set("dt", "t")
	query.Set("q", truncateForFreeTranslator(text))
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequest(http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", freeTranslateUserAgent())

	client, _ := t.freeHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("google gtx status %d: %s", resp.StatusCode, truncateErrorSnippet(body))
	}

	var raw []interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("google gtx parse error: %w", err)
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("google gtx empty payload")
	}
	segments, ok := raw[0].([]interface{})
	if !ok {
		return "", fmt.Errorf("google gtx unexpected payload structure")
	}

	var b strings.Builder
	for _, seg := range segments {
		arr, ok := seg.([]interface{})
		if !ok || len(arr) == 0 {
			continue
		}
		if s, ok := arr[0].(string); ok {
			b.WriteString(s)
		}
	}
	result := strings.TrimSpace(b.String())
	if result == "" {
		return "", fmt.Errorf("google gtx empty translation")
	}
	return result, nil
}

func (t *TranslateSubtitle) translateGroupWithMyMemory(texts []string) ([]string, error) {
	batches := splitTextBatchesByBytes(texts, myMemoryBatchMaxBytes)
	translated := make([]string, 0, len(texts))

	for batchIdx, batch := range batches {
		paceFreeTranslateRequest(batchIdx)
		if len(batch) == 1 {
			one, err := t.translateOneWithMyMemory(batch[0])
			if err != nil {
				return nil, err
			}
			translated = append(translated, one)
			continue
		}

		sanitized := make([]string, len(batch))
		for i, line := range batch {
			sanitized[i] = strings.ReplaceAll(strings.ReplaceAll(line, "\r\n", " "), "\n", " ")
		}
		out, err := t.translateOneWithMyMemory(strings.Join(sanitized, "\n"))
		if err != nil {
			return nil, err
		}
		parts := strings.Split(out, "\n")
		if len(parts) == len(batch) {
			for _, p := range parts {
				translated = append(translated, strings.TrimSpace(p))
			}
			continue
		}

		for j, line := range batch {
			paceFreeTranslateRequest(j + 1)
			one, lineErr := t.translateOneWithMyMemory(line)
			if lineErr != nil {
				return nil, lineErr
			}
			translated = append(translated, one)
		}
	}

	return translated, nil
}

func (t *TranslateSubtitle) translateOneWithMyMemory(text string) (string, error) {
	endpoint, err := url.Parse(freeMyMemoryURL)
	if err != nil {
		return "", err
	}
	srcLang := detectSourceLanguageFromTexts([]string{text}, t.freeSourceLanguage())
	query := endpoint.Query()
	query.Set("q", truncateForMyMemory(text))
	query.Set("langpair", srcLang+"|"+t.freeTargetLanguage("google"))
	endpoint.RawQuery = query.Encode()

	doReq := func(client *http.Client) ([]byte, int, error) {
		req, reqErr := http.NewRequest(http.MethodGet, endpoint.String(), nil)
		if reqErr != nil {
			return nil, 0, reqErr
		}
		req.Header.Set("User-Agent", freeTranslateUserAgent())
		resp, doErr := client.Do(req)
		if doErr != nil {
			return nil, 0, doErr
		}
		defer resp.Body.Close()
		body, readErr := io.ReadAll(resp.Body)
		return body, resp.StatusCode, readErr
	}

	client, isProxied := t.freeHTTPClient()
	body, statusCode, err := doReq(client)
	if err != nil && isProxied {
		// MyMemory is generally reachable directly; retry once without proxy on transport failure.
		body, statusCode, err = doReq(freeTranslateHTTPClient)
	}
	if err != nil {
		return "", err
	}
	if statusCode < http.StatusOK || statusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("mymemory status %d: %s", statusCode, truncateErrorSnippet(body))
	}

	var payload struct {
		ResponseData struct {
			TranslatedText string `json:"translatedText"`
		} `json:"responseData"`
		ResponseStatus  interface{} `json:"responseStatus"`
		ResponseDetails string      `json:"responseDetails"`
		QuotaFinished   bool        `json:"quotaFinished"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", fmt.Errorf("mymemory parse error: %w", err)
	}
	if payload.QuotaFinished {
		return "", fmt.Errorf("mymemory quota finished")
	}
	if statusFloat, ok := payload.ResponseStatus.(float64); ok && int(statusFloat) != http.StatusOK {
		return "", fmt.Errorf("mymemory status %d: %s", int(statusFloat), strings.TrimSpace(payload.ResponseDetails))
	}
	result := strings.TrimSpace(html.UnescapeString(payload.ResponseData.TranslatedText))
	if result == "" {
		return "", fmt.Errorf("mymemory empty translation")
	}
	if strings.Contains(strings.ToUpper(result), "MYMEMORY WARNING:") {
		return "", fmt.Errorf("mymemory quota exceeded: %s", result)
	}
	return result, nil
}

func (t *TranslateSubtitle) translateGroupWithGoogleMobile(texts []string) ([]string, error) {
	translated := make([]string, 0, len(texts))
	for i, text := range texts {
		paceFreeTranslateRequest(i)
		result, err := t.translateOneWithGoogleMobile(text)
		if err != nil {
			return nil, fmt.Errorf("google mobile item %d failed: %w", i+1, err)
		}
		translated = append(translated, result)
	}
	return translated, nil
}

func (t *TranslateSubtitle) translateOneWithGoogleMobile(text string) (string, error) {
	endpoint, err := url.Parse(freeGoogleTranslateURL)
	if err != nil {
		return "", err
	}
	query := endpoint.Query()
	query.Set("tl", t.freeTargetLanguage("google"))
	query.Set("sl", "auto")
	query.Set("q", truncateForFreeTranslator(text))
	endpoint.RawQuery = query.Encode()

	req, err := http.NewRequest(http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", freeTranslateUserAgent())

	client, _ := t.freeHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("google translate status %d: %s", resp.StatusCode, truncateErrorSnippet(body))
	}

	matches := googleResultPattern.FindSubmatch(body)
	if len(matches) < 2 {
		return "", fmt.Errorf("google translate result not found")
	}
	result := strings.TrimSpace(html.UnescapeString(string(matches[1])))
	if result == "" {
		return "", fmt.Errorf("google translate result is empty")
	}
	return result, nil
}

func detectSourceLanguageFromTexts(texts []string, fallback string) string {
	var hangul, kana, cyrillic int
	for _, s := range texts {
		for _, r := range s {
			switch {
			case unicode.Is(unicode.Hangul, r):
				hangul++
			case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
				kana++
			case unicode.Is(unicode.Cyrillic, r):
				cyrillic++
			}
		}
	}
	switch {
	case hangul >= 3 && hangul >= kana && hangul >= cyrillic:
		return "ko"
	case kana >= 3 && kana >= hangul && kana >= cyrillic:
		return "ja"
	case cyrillic >= 4:
		return "ru"
	default:
		if strings.TrimSpace(fallback) != "" {
			return fallback
		}
		return "en"
	}
}

func (t *TranslateSubtitle) freeSourceLanguage() string {
	if t != nil && t.App != nil && t.App.Config != nil {
		if cfg := t.App.Config.GetDeepLXConfig(); strings.TrimSpace(cfg.SourceLang) != "" {
			lang := strings.ToLower(strings.TrimSpace(cfg.SourceLang))
			if lang != "auto" {
				return lang
			}
		}
		if cfg := t.App.Config.GetWhisperConfig(); strings.TrimSpace(cfg.Language) != "" {
			lang := strings.ToLower(strings.TrimSpace(cfg.Language))
			if lang != "auto" {
				return lang
			}
		}
	}
	return "en"
}

func (t *TranslateSubtitle) freeTargetLanguage(provider string) string {
	target := "ZH"
	if t != nil && t.App != nil && t.App.Config != nil {
		if cfg := t.App.Config.GetDeepLXConfig(); strings.TrimSpace(cfg.TargetLang) != "" {
			target = strings.ToUpper(strings.TrimSpace(cfg.TargetLang))
		}
	}

	switch provider {
	case "google":
		switch target {
		case "ZH", "ZH-CN", "ZH-HANS":
			return "zh-CN"
		case "ZH-TW", "ZH-HANT":
			return "zh-TW"
		default:
			return strings.ToLower(target)
		}
	default:
		switch target {
		case "ZH", "ZH-CN", "ZH-HANS":
			return "zh-Hans"
		case "ZH-TW", "ZH-HANT":
			return "zh-Hant"
		default:
			return strings.ToLower(target)
		}
	}
}

func splitTextBatchesByRunes(texts []string, maxRunes int) [][]string {
	var batches [][]string
	var cur []string
	curRunes := 0
	for _, text := range texts {
		rLen := len([]rune(text)) + 1
		if len(cur) > 0 && curRunes+rLen > maxRunes {
			batches = append(batches, cur)
			cur = nil
			curRunes = 0
		}
		cur = append(cur, text)
		curRunes += rLen
	}
	if len(cur) > 0 {
		batches = append(batches, cur)
	}
	return batches
}

func splitTextBatchesByBytes(texts []string, maxBytes int) [][]string {
	var batches [][]string
	var cur []string
	curBytes := 0
	for _, text := range texts {
		bLen := len(text) + 1
		if len(cur) > 0 && curBytes+bLen > maxBytes {
			batches = append(batches, cur)
			cur = nil
			curBytes = 0
		}
		cur = append(cur, text)
		curBytes += bLen
	}
	if len(cur) > 0 {
		batches = append(batches, cur)
	}
	return batches
}

func truncateForFreeTranslator(text string) string {
	runes := []rune(text)
	if len(runes) <= 5000 {
		return text
	}
	return string(runes[:5000])
}

func truncateForMyMemory(text string) string {
	if len(text) <= 480 {
		return text
	}
	runes := []rune(text)
	var b strings.Builder
	for _, r := range runes {
		if b.Len()+len(string(r)) > 480 {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

func truncateErrorSnippet(body []byte) string {
	s := strings.TrimSpace(string(body))
	if len(s) > 120 {
		return s[:120] + "..."
	}
	return s
}

func freeTranslateUserAgent() string {
	return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
}

func isFreeProvidersError(err error) (*freeProvidersError, bool) {
	var fe *freeProvidersError
	if errors.As(err, &fe) {
		return fe, true
	}
	return nil, false
}
