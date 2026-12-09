//go:build !linux

package compile

import (
	"context"
	"os/exec"
)

// command starts TinyGo directly. RLIMIT_DATA is a Linux limit; macOS does
// not enforce it, so this build does not pretend the limit was applied.
func (c *Compiler) command(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.TinyGo, args...)
	killGroup(cmd)
	return cmd
}

// CheckDataLimit returns nil on systems other than Linux, where there is
// no limit to confirm. These builds are for development, not hosting.
func CheckDataLimit() error { return nil }
