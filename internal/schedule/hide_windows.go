package schedule

import (
	"os/exec"
	"syscall"
)

// hide не даёт мелькать окну консоли PowerShell.
func hide(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow, HideWindow: true}
}
