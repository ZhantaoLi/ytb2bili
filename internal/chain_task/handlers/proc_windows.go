//go:build windows

package handlers

import (
	"os/exec"
	"strconv"
	"time"
)

func configureProcessTreeKill(cmd *exec.Cmd) {
	cmd.WaitDelay = 5 * time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		// 终止进程树（包括 yt-dlp 派生的 ffmpeg / JS 运行时子进程）
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		return cmd.Process.Kill()
	}
}
