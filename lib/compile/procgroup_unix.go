//go:build unix

package compile

import (
	"os/exec"
	"syscall"
	"time"
)

// killGroup runs TinyGo in its own process group and kills the whole group
// when the context ends. TinyGo starts child processes; exec.CommandContext
// kills only the direct child, and CombinedOutput waits for every process
// holding the output pipe, so a surviving child would hold the compile
// slot past the timeout. WaitDelay bounds that wait if a child escapes.
func killGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
}
