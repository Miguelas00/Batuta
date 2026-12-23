//go:build !windows

package provider

import (
	"os/exec"
	"syscall"
	"time"
)

// KillGroupOnCancel hace que, al cancelar, se mate el proceso y todos sus
// hijos (p.ej. los tests que lanzó `go test` o los procesos de una CLI), no
// solo el primero. Sin esto se quedaban huérfanos y cmd.Wait podía colgarse.
func KillGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return KillGroup(cmd)
	}
	cmd.WaitDelay = 5 * time.Second
}

// KillGroup mata el proceso y todos sus hijos.
func KillGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
