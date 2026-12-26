package utils

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNormalizeCookiesToNetscape_HeaderEdgeCases(t *testing.T) {
	now := time.Unix(1700000000, 0)
	raw := "Cookie: SID=abc=def; __Secure-1PSID=sec_val; __Host-GAPS=host_val; PREF=tz=Asia.Shanghai&f4=4000000"

	normalized, count, format, authNames, err := NormalizeCookiesToNetscape(raw, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if format != "header" {
		t.Fatalf("format = %q, want header", format)
	}
	if count != 4 {
		t.Fatalf("count = %d, want 4", count)
	}
	if len(authNames) != 2 || authNames[0] != "SID" || authNames[1] != "__Secure-1PSID" {
		t.Fatalf("authNames = %v, want [SID __Secure-1PSID]", authNames)
	}
	if !strings.Contains(normalized, "\tSID\tabc=def\n") {
		t.Fatalf("value containing '=' should be preserved intact, got:\n%s", normalized)
	}
	if !strings.Contains(normalized, ".youtube.com\tTRUE\t/\tTRUE\t") || !strings.Contains(normalized, "\t__Secure-1PSID\tsec_val\n") {
		t.Fatalf("__Secure- cookie should be marked secure=TRUE on .youtube.com, got:\n%s", normalized)
	}
	if !strings.Contains(normalized, "www.youtube.com\tFALSE\t/\tTRUE\t") || !strings.Contains(normalized, "\t__Host-GAPS\thost_val\n") {
		t.Fatalf("__Host- cookie should use host-only www.youtube.com and FALSE subdomain, got:\n%s", normalized)
	}
	if !strings.Contains(normalized, "\tPREF\ttz=Asia.Shanghai&f4=4000000\n") {
		t.Fatalf("PREF value with '=' should be preserved, got:\n%s", normalized)
	}
}

func TestPrepareYtDlpCookiesFile_NetscapePassthrough(t *testing.T) {
	tmpDir := t.TempDir()
	cookieFile := filepath.Join(tmpDir, "cookies.txt")
	content := "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1900000000\tSID\ttest_sid\n"
	if err := os.WriteFile(cookieFile, []byte(content), 0600); err != nil {
		t.Fatalf("write netscape cookies: %v", err)
	}

	usablePath, cleanup, format, err := PrepareYtDlpCookiesFile(cookieFile)
	if err != nil {
		t.Fatalf("PrepareYtDlpCookiesFile() error = %v", err)
	}
	defer cleanup()

	if format != "netscape" {
		t.Fatalf("format = %q, want netscape", format)
	}
	if usablePath != cookieFile {
		t.Fatalf("usablePath = %q, want original %q", usablePath, cookieFile)
	}
	cleanup()
	if _, statErr := os.Stat(cookieFile); statErr != nil {
		t.Fatalf("cleanup should not delete original netscape cookies file: %v", statErr)
	}
}

func TestPrepareYtDlpCookiesFile_HeaderCreatesTempAndCleansUp(t *testing.T) {
	tmpDir := t.TempDir()
	cookieFile := filepath.Join(tmpDir, "cookies.txt")
	raw := "Cookie: SID=sid_val=1; __Secure-3PSID=sec3_val; __Host-1PLSID=host_val"
	if err := os.WriteFile(cookieFile, []byte(raw), 0600); err != nil {
		t.Fatalf("write header cookies: %v", err)
	}

	usablePath, cleanup, format, err := PrepareYtDlpCookiesFile(cookieFile)
	if err != nil {
		t.Fatalf("PrepareYtDlpCookiesFile() error = %v", err)
	}
	if format != "header" {
		t.Fatalf("format = %q, want header", format)
	}
	if usablePath == "" || usablePath == cookieFile {
		t.Fatalf("usablePath = %q, want distinct temp file path", usablePath)
	}

	info, err := os.Stat(usablePath)
	if err != nil {
		t.Fatalf("stat temp cookies file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("temp cookies perm = %o, want 0600", info.Mode().Perm())
	}

	converted, err := os.ReadFile(usablePath)
	if err != nil {
		t.Fatalf("read temp cookies file: %v", err)
	}
	text := string(converted)
	if !strings.HasPrefix(text, "# Netscape HTTP Cookie File\n") {
		t.Fatalf("temp file missing Netscape header:\n%s", text)
	}
	if !strings.Contains(text, "\tSID\tsid_val=1\n") {
		t.Fatalf("temp file missing converted SID row:\n%s", text)
	}
	if !strings.Contains(text, "www.youtube.com\tFALSE\t/\tTRUE\t") {
		t.Fatalf("temp file missing __Host- host-only row:\n%s", text)
	}

	cleanup()
	if _, err := os.Stat(usablePath); !os.IsNotExist(err) {
		t.Fatalf("expected temp cookies file %s to be removed on cleanup, err=%v", usablePath, err)
	}
}

func TestPrepareYtDlpCookiesFile_InvalidDoesNotLeakSecret(t *testing.T) {
	tmpDir := t.TempDir()
	cookieFile := filepath.Join(tmpDir, "cookies.txt")
	secret := "SUPER_SENSITIVE_SESSION_TOKEN_987654"
	if err := os.WriteFile(cookieFile, []byte("not a valid cookie line\n"+secret+"\n"), 0600); err != nil {
		t.Fatalf("write invalid cookies: %v", err)
	}

	usablePath, cleanup, format, err := PrepareYtDlpCookiesFile(cookieFile)
	defer cleanup()

	if err == nil {
		t.Fatal("expected error for invalid cookies file")
	}
	if usablePath != "" {
		t.Fatalf("usablePath = %q, want empty", usablePath)
	}
	if format != "invalid" {
		t.Fatalf("format = %q, want invalid", format)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked raw cookie content: %v", err)
	}
}
