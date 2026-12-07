//go:build !linux

package compile

import (
	"context"
	"os/exec"
)

// command starts TinyGo directly. RLIMIT_AS is a Linux limit; macOS does
// not enforce it, so this build does not pretend the limit was applied.
func (c *Compiler) command(ctx context.Context, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, c.TinyGo, args...)
}
