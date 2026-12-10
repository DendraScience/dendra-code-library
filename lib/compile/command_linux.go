//go:build linux

package compile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// ignoreRlimitData is the kernel switch that turns RLIMIT_DATA into a
// warning. The parameter exists from Linux 4.7, the release that made the
// limit count private writable mmap, which is how Go, glibc malloc, and
// LLVM allocate. Before 4.7 the limit covered brk only and bounded nothing.
const ignoreRlimitData = "/sys/module/kernel/parameters/ignore_rlimit_data"

// command starts TinyGo under ulimit -d so RLIMIT_DATA applies before exec.
// ulimit's unit is KiB. dataLimit is this call's limit: Compiler.DataLimit
// stays zero when the caller left the default unset. Go's os/exec has no
// field that sets an rlimit in the child, and a limit set in this process
// would bound the server too.
func (c *Compiler) command(ctx context.Context, dataLimit uint64, args []string) *exec.Cmd {
	kb := dataLimit / 1024
	if kb < 1 {
		kb = 1
	}
	script := "ulimit -d " + strconv.FormatUint(kb, 10) + ` && exec "$0" "$@"`
	argv := append([]string{"-c", script, c.TinyGo}, args...)
	cmd := exec.CommandContext(ctx, "/bin/sh", argv...)
	killGroup(cmd)
	return cmd
}

// CheckDataLimit reports whether this kernel enforces DataLimit. A server
// should call it at startup and refuse to run if it fails: without the
// limit, one hostile compile can exhaust the container's memory.
func CheckDataLimit() error {
	return checkDataLimit(ignoreRlimitData)
}

func checkDataLimit(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s is missing: the kernel is older than Linux 4.7, where RLIMIT_DATA does not limit mmap, so the compile memory limit would not apply", path)
	}
	if err != nil {
		return fmt.Errorf("cannot read %s to confirm the compile memory limit applies: %w", path, err)
	}
	switch strings.TrimSpace(string(b)) {
	case "N", "0":
		return nil
	case "Y", "1":
		return fmt.Errorf("%s is set: the kernel only warns when a process exceeds RLIMIT_DATA, so the compile memory limit would not apply", path)
	default:
		return fmt.Errorf("%s has unexpected value %q", path, strings.TrimSpace(string(b)))
	}
}
