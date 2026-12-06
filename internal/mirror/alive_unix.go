//go:build !windows

package mirror

import "syscall"

// processAlive — жив ли процесс (сигнал 0 ничего не делает, только проверяет).
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
