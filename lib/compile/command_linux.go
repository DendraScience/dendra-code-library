//go:build linux

package compile

import (
	"context"
	"os/exec"
	"strconv"
)

// command starts TinyGo under ulimit -v so RLIMIT_AS applies before exec.
// ulimit's unit is KiB. Go's os/exec has no field that sets an rlimit in
// the child, and a limit set in this process would bound the server too.
func (c *Compiler) command(ctx context.Context, args []string) *exec.Cmd {
	kb := c.AddressLimit / 1024
	if kb < 1 {
		kb = 1
	}
	script := "ulimit -v " + strconv.FormatUint(kb, 10) + ` && exec "$0" "$@"`
	argv := append([]string{"-c", script, c.TinyGo}, args...)
	return exec.CommandContext(ctx, "/bin/sh", argv...)
}
