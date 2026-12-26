package utils

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"go.uber.org/zap"
)

// ExecutableLookPath abstracts exec.LookPath for testing.
type ExecutableLookPath func(string) (string, error)

// YtDlpManager detects an already-installed yt-dlp binary on the host.
// Runtime auto-download is intentionally disabled; yt-dlp must be installed manually.
type YtDlpManager struct {
	logger     *zap.SugaredLogger
	installDir string
	binaryPath string
}

// NewYtDlpManager creates a yt-dlp detector.
// installDir may be empty (defaults to ~/opt/yt-dlp), a directory containing yt-dlp(.exe),
// or a direct path to the yt-dlp executable file.
func NewYtDlpManager(logger *zap.SugaredLogger, installDir string) *YtDlpManager {
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}

	trimmed := strings.TrimSpace(installDir)
	binaryName := "yt-dlp"
	if runtime.GOOS == "windows" {
		binaryName = "yt-dlp.exe"
	}

	var binaryPath string
	if trimmed != "" {
		if info, err := os.Stat(trimmed); err == nil && !info.IsDir() {
			binaryPath = trimmed
			trimmed = filepath.Dir(trimmed)
		} else {
			binaryPath = filepath.Join(trimmed, binaryName)
		}
	} else {
		homeDir, _ := os.UserHomeDir()
		trimmed = filepath.Join(homeDir, "opt", "yt-dlp")
		binaryPath = filepath.Join(trimmed, binaryName)
	}

	return &YtDlpManager{
		logger:     logger,
		installDir: trimmed,
		binaryPath: binaryPath,
	}
}

// IsInstalled checks whether yt-dlp is installed in the configured directory, common system locations, or PATH.
func (m *YtDlpManager) IsInstalled() bool {
	possiblePaths := []string{
		m.binaryPath, // 配置目录 / 默认 ~/opt/yt-dlp/yt-dlp(.exe)
	}
	if runtime.GOOS != "windows" {
		if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
			possiblePaths = append(possiblePaths, filepath.Join(homeDir, ".local", "bin", "yt-dlp"))
		}
		possiblePaths = append(possiblePaths,
			"/usr/local/bin/yt-dlp",    // Homebrew macOS / 手动安装
			"/opt/homebrew/bin/yt-dlp", // Homebrew Apple Silicon
			"/usr/bin/yt-dlp",          // 系统包管理器安装
		)
	} else {
		possiblePaths = append(possiblePaths, "C:\\Program Files\\yt-dlp\\yt-dlp.exe")
	}

	for _, path := range possiblePaths {
		if path == "" {
			continue
		}
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			m.binaryPath = path
			m.logger.Debugf("找到 yt-dlp: %s", path)
			return true
		}
	}

	if path, err := exec.LookPath("yt-dlp"); err == nil {
		m.binaryPath = path
		m.logger.Debugf("通过 PATH 找到 yt-dlp: %s", path)
		return true
	}

	return false
}

// GetBinaryPath returns the detected yt-dlp binary path.
func (m *YtDlpManager) GetBinaryPath() string {
	return m.binaryPath
}

// GetVersion runs `yt-dlp --version` with a short timeout and returns the trimmed version string.
func (m *YtDlpManager) GetVersion() (string, error) {
	if !m.IsInstalled() {
		return "", fmt.Errorf("yt-dlp 未安装")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.binaryPath, "--version")
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("获取 yt-dlp 版本失败: %w", err)
	}
	return strings.TrimSpace(string(output)), nil
}

// NormalizeExecutablePath returns an absolute path when possible.
func NormalizeExecutablePath(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absPath
}

// ResolveYtDlpBinary resolves the host yt-dlp binary path using YtDlpManager.
func ResolveYtDlpBinary(logger *zap.SugaredLogger, installDir string) (string, error) {
	manager := NewYtDlpManager(logger, installDir)
	if manager.IsInstalled() {
		return NormalizeExecutablePath(manager.GetBinaryPath()), nil
	}
	return "", fmt.Errorf("未找到 yt-dlp，请手动安装 yt-dlp 并加入 PATH，或将 yt_dlp_path 配置为 yt-dlp 安装目录（默认依次搜索 yt_dlp_path、~/opt/yt-dlp/、~/.local/bin/、系统常见路径与 PATH）")
}

// AppendYtDlpRuntimeArgs appends Node.js JS runtime arguments for YouTube challenge solving when node is available.
func AppendYtDlpRuntimeArgs(args []string, lookPath ExecutableLookPath) []string {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	nodePath, err := lookPath("node")
	if err != nil || nodePath == "" {
		return args
	}
	return append(args,
		"--js-runtime", "node:"+nodePath,
		"--remote-components", "ejs:github",
	)
}
