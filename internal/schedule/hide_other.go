//go:build !windows

package schedule

import "os/exec"

func hide(cmd *exec.Cmd) {}
