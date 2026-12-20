//go:build windows

package provider

import (
	"os/exec"
	"time"
)

// KillGroupOnCancel: en Windows solo se mata el proceso principal.
func KillGroupOnCancel(cmd *exec.Cmd) { cmd.WaitDelay = 5 * time.Second }
