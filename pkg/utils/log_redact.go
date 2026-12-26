package utils

import (
	"io"
	"regexp"
)

var (
	// 匹配查询串或 key=value 形式的敏感参数
	sensitiveLogParamPattern = regexp.MustCompile(`(?i)\b(access_key|sign|csrf|bili_jct|sessdata|auth_code|access_token|refresh_token|api_key|cookie|password|secret|app_secret|cos_secret_key|jwt_secret|session_secret|x-cos-security-token|q-signature|dedeuserid|sapisid)=([^&\s"',;]+)`)
	// 匹配 Authorization / Bearer 凭据
	sensitiveBearerPattern = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*bearer\s+|bearer\s+)([^\s"',;]+)`)
	// 匹配 HTTP Cookie / Set-Cookie 头值
	sensitiveCookieHeaderPattern = regexp.MustCompile(`(?i)\b(set-cookie|cookie)\s*:\s*([^\r\n]+)`)
	// 匹配 JSON 键值形式的敏感字段
	sensitiveJSONSecretPattern = regexp.MustCompile(`(?i)"(api_key|password|secret|app_secret|cos_secret_key|jwt_secret|session_secret|access_token|refresh_token|token|cookie|authorization)"\s*:\s*"([^"]+)"`)
	// 匹配 URL 中内嵌的用户名密码（如代理地址 http://user:pass@host:port）
	sensitiveURLCredPattern = regexp.MustCompile(`(?i)\b((?:https?|socks5h?)://)([^:@/\s]+):([^@/\s]+)@`)
)

// RedactSensitiveLogText masks sensitive credential values in log lines.
func RedactSensitiveLogText(text string) string {
	text = sensitiveURLCredPattern.ReplaceAllString(text, `$1***:***@`)
	text = sensitiveBearerPattern.ReplaceAllString(text, `$1[REDACTED]`)
	text = sensitiveCookieHeaderPattern.ReplaceAllString(text, `$1: [REDACTED]`)
	text = sensitiveJSONSecretPattern.ReplaceAllString(text, `"$1":"[REDACTED]"`)
	text = sensitiveLogParamPattern.ReplaceAllString(text, `$1=[REDACTED]`)
	return text
}

type redactingWriter struct {
	dst io.Writer
}

// NewRedactingWriter wraps dst so every written log chunk has sensitive credentials redacted.
func NewRedactingWriter(dst io.Writer) io.Writer {
	if dst == nil {
		return io.Discard
	}
	return &redactingWriter{dst: dst}
}

func (w *redactingWriter) Write(p []byte) (int, error) {
	redacted := []byte(RedactSensitiveLogText(string(p)))
	if _, err := w.dst.Write(redacted); err != nil {
		return 0, err
	}
	// Per io.Writer contract, report len(p) bytes consumed on success.
	return len(p), nil
}
