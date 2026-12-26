package utils

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

func TestRedactSensitiveLogTextMasksBilibiliSubmitParams(t *testing.T) {
	raw := "Submit URL params: access_key=secret_access_123456&appkey=4409e2ce8ffd12b8&build=1053010&sign=deadbeef9876543210&ts=1700000000"
	got := RedactSensitiveLogText(raw)

	if strings.Contains(got, "secret_access_123456") || strings.Contains(got, "deadbeef9876543210") {
		t.Fatalf("redacted output leaked secret: %q", got)
	}
	for _, want := range []string{
		"access_key=[REDACTED]",
		"sign=[REDACTED]",
		"appkey=4409e2ce8ffd12b8",
		"build=1053010",
		"ts=1700000000",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("redacted output %q missing %q", got, want)
		}
	}
}

func TestNewRedactingWriterWithStdlibLogger(t *testing.T) {
	var buf bytes.Buffer
	w := NewRedactingWriter(&buf)
	logger := log.New(w, "", 0)

	logger.Printf("Submit URL params: access_key=my_ak&sign=my_sig&SESSDATA=my_sess&bili_jct=my_csrf")
	out := buf.String()

	for _, secret := range []string{"my_ak", "my_sig", "my_sess", "my_csrf"} {
		if strings.Contains(out, secret) {
			t.Fatalf("logger output leaked %q: %q", secret, out)
		}
	}
	if !strings.Contains(out, "access_key=[REDACTED]&sign=[REDACTED]&SESSDATA=[REDACTED]&bili_jct=[REDACTED]") {
		t.Fatalf("unexpected redacted logger output: %q", out)
	}

	input := []byte("access_key=short\n")
	n, err := w.Write(input)
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}
	if n != len(input) {
		t.Fatalf("Write() returned n=%d, want %d", n, len(input))
	}
}
