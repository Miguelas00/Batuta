//go:build windows

package provider

import (
	"os/exec"
	"time"
)

// KillGroupOnCancel: en Windows solo se mata el proceso principal.
func KillGroupOnCancel(cmd *exec.Cmd) { cmd.WaitDelay = 5 * time.Second }

// KillGroup: en Windows solo se mata el proceso principal.
func KillGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
