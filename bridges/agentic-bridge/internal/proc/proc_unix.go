//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// ConfigureGroup places the child process in its own process group so cancel
// kills the entire spawned subtree without touching the parent bridge process.
func ConfigureGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// KillTree forcefully terminates the child process and all descendants in its group.
func KillTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		if err := syscall.Kill(-pid, syscall.SIGKILL); err == nil {
			return
		}
	}
	_ = cmd.Process.Kill()
}
