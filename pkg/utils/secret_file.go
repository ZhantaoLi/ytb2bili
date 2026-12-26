package utils

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// HardenSecretPath 收紧敏感文件或目录权限（Unix 0600/0700；Windows 额外调用 System32 icacls 限制当前用户）。
func HardenSecretPath(targetPath string, isDir bool) error {
	mode := os.FileMode(0600)
	if isDir {
		mode = 0700
	}
	if err := os.Chmod(targetPath, mode); err != nil && runtime.GOOS != "windows" {
		return err
	}
	if runtime.GOOS != "windows" {
		return nil
	}

	user := strings.TrimSpace(os.Getenv("USERNAME"))
	if user == "" {
		return nil
	}
	if domain := strings.TrimSpace(os.Getenv("USERDOMAIN")); domain != "" {
		user = domain + `\` + user
	}

	grant := user + ":F"
	if isDir {
		grant = user + ":(OI)(CI)F"
	}

	icaclsBin := "icacls"
	if sysRoot := strings.TrimSpace(os.Getenv("SystemRoot")); sysRoot != "" {
		candidate := filepath.Join(sysRoot, "System32", "icacls.exe")
		if _, err := os.Stat(candidate); err == nil {
			icaclsBin = candidate
		}
	}

	args := []string{targetPath, "/inheritance:r", "/grant:r", grant}
	if out, err := exec.Command(icaclsBin, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("icacls %s 失败: %w (%s)", targetPath, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// WriteSecretFileAtomic 以原子方式写入敏感文件（父目录 0700，写入前先 Chmod 0600，Sync 后 Rename，Windows 加固 ACL）。
func WriteSecretFileAtomic(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	_ = HardenSecretPath(dir, true)

	tmpFile, err := os.CreateTemp(dir, ".secret-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0600); err != nil && runtime.GOOS != "windows" {
		_ = tmpFile.Close()
		return err
	}
	if _, err := tmpFile.Write(data); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	_ = HardenSecretPath(tmpPath, false)

	if err := os.Rename(tmpPath, targetPath); err != nil {
		// Windows 上覆盖已存在文件时 Rename 可能失败，先删除旧文件再重试
		if runtime.GOOS == "windows" {
			_ = os.Remove(targetPath)
			if retryErr := os.Rename(tmpPath, targetPath); retryErr != nil {
				return retryErr
			}
		} else {
			return err
		}
	}
	cleanupTmp = false
	_ = HardenSecretPath(targetPath, false)
	return nil
}
