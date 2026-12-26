package utils

import (
	"strings"
	"testing"
)

func TestRedactSensitiveLogTextExpandedPatterns(t *testing.T) {
	raw := `proxy=http://alice:supersecret@127.0.0.1:7890 Authorization: Bearer tok_12345 Cookie: SESSDATA=abc; bili_jct=def {"api_key":"sk-99999","password":"pw"}`
	redacted := RedactSensitiveLogText(raw)
	for _, secret := range []string{"supersecret", "tok_12345", "SESSDATA=abc", "sk-99999", `"pw"`} {
		if strings.Contains(redacted, secret) {
			t.Fatalf("secret %q leaked in redacted output: %s", secret, redacted)
		}
	}
	if !strings.Contains(redacted, "http://***:***@127.0.0.1:7890") {
		t.Fatalf("expected URL credentials redacted, got: %s", redacted)
	}
}

func TestExtractVideoIDRejectsSpoofedDomains(t *testing.T) {
	if id := ExtractVideoID("https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ"); id != "" {
		t.Fatalf("spoofed youtube domain should return empty id, got %q", id)
	}
	if id := ExtractVideoID("https://evil-douyin.com/video/7123456789012345678"); id != "" {
		t.Fatalf("spoofed douyin domain should return empty id, got %q", id)
	}
	if id := ExtractVideoID("https://www.youtube.com/watch?v=dQw4w9WgXcQ"); id != "dQw4w9WgXcQ" {
		t.Fatalf("valid youtube URL got %q, want dQw4w9WgXcQ", id)
	}
}
