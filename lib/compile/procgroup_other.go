//go:build !unix

package compile

import (
	"os/exec"
	"time"
)

// killGroup has no process groups to use here. WaitDelay still bounds the
// wait for a child that holds the output pipe after the context ends.
func killGroup(cmd *exec.Cmd) {
	cmd.WaitDelay = 2 * time.Second
}
