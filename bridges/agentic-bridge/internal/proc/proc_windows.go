//go:build windows

package proc

import (
	"os/exec"
	"strconv"
	"syscall"
)

// ConfigureGroup isolates the spawned process on Windows.
func ConfigureGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

// KillTree forcefully terminates the child process and all spawned descendants via taskkill.
func KillTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	if pid > 0 {
		killCmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
		if err := killCmd.Run(); err == nil {
			return
		}
	}
	_ = cmd.Process.Kill()
}
