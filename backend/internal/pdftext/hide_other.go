//go:build !windows

package pdftext

import "os/exec"

// hideWindow 非 Windows 平台无需处理控制台窗口。
func hideWindow(cmd *exec.Cmd) {}
