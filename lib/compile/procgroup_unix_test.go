//go:build unix

package compile

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A timed-out build kills TinyGo's children too. The fake tinygo starts a
// child that holds the output pipe; without the group kill, Compile would
// wait for that child, not the timeout.
func TestTimeoutKillsChildren(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	script := filepath.Join(dir, "tinygo")
	body := "#!/bin/sh\nsleep 30 &\necho $! > " + pidFile + "\nwait\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	c.TinyGo = script
	c.Timeout = 300 * time.Millisecond

	start := time.Now()
	_, err = c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("want a timeout, got %v", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("Compile returned after %s; the child held it past the timeout", took)
	}

	b, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("child %d is still running", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The TinyGo child gets the toolchain variables, not the server's secrets.
func TestChildEnvDropsSecrets(t *testing.T) {
	t.Setenv("APIKEY_TEST_SECRET", "not-for-tinygo")
	env := strings.Join(childEnv(), "\n")
	if strings.Contains(env, "APIKEY_TEST_SECRET") {
		t.Fatal("the child environment includes a service key")
	}
	if !strings.Contains(env, "PATH=") || !strings.Contains(env, "GOPROXY=off") {
		t.Fatalf("the child environment is missing PATH or GOPROXY: %s", env)
	}
}
