package utils

import (
	"io"
	"regexp"
)

// sensitiveLogParamPattern matches sensitive query-string and key=value secrets
// (such as bilibili-go-sdk's `Submit URL params: access_key=...&sign=...`)
// and replaces only the value portion while keeping key names and non-sensitive params intact.
var sensitiveLogParamPattern = regexp.MustCompile(`(?i)\b(access_key|sign|csrf|bili_jct|sessdata|auth_code|access_token|refresh_token|api_key)=([^&\s"',;]+)`)

// RedactSensitiveLogText masks sensitive credential values in log lines.
func RedactSensitiveLogText(text string) string {
	return sensitiveLogParamPattern.ReplaceAllString(text, `$1=[REDACTED]`)
}

type redactingWriter struct {
	dst io.Writer
}

// NewRedactingWriter wraps dst so every written log chunk has sensitive query/kv credentials redacted.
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
