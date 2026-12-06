package check

import (
	"os/exec"
	"strings"
	"testing"
)

// TestDependencies fails when a product package imports anything outside
// the set stage 2c allows, and when any of them imports protobuf. It
// follows dendra-search's deps_test: go list -deps, so a transitive
// import counts.
//
// abi and check import the standard library only. check is handed a
// rendered prelude, so it does not import contract or prelude.
// contract and prelude may import abi, contract, and prelude.
// host, cases, and compile may also import wazero and the other core
// packages. None of them may import protobuf. The API's codeproto
// package does that conversion, on the release/go types.
func TestDependencies(t *testing.T) {
	const mod = "github.com/dendrascience/dendra-code-library/lib/"
	stdlibCore := []string{mod + "abi", mod + "contract", mod + "prelude"}
	hostTier := []string{mod + "host", mod + "cases", mod + "compile"}
	core := append(append([]string{}, stdlibCore...), mod+"check")
	core = append(core, hostTier...)

	wazero := "github.com/tetratelabs/wazero"
	cases := []struct {
		pkg   string
		allow []string
	}{
		{mod + "abi", nil},
		{mod + "check", nil},
		{mod + "contract", stdlibCore},
		{mod + "prelude", stdlibCore},
		{mod + "host", with(core, wazero)},
		{mod + "cases", with(core, wazero)},
		{mod + "compile", with(core, wazero)},
	}
	for _, c := range cases {
		t.Run(strings.TrimPrefix(c.pkg, mod), func(t *testing.T) {
			out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", c.pkg).CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || line == c.pkg {
					continue
				}
				if forbidden(line) {
					t.Errorf("import %s is a protobuf dependency", line)
				}
				if allowed(line, c.allow) {
					continue
				}
				t.Errorf("import %s is outside the allowed set", line)
			}
		})
	}
}

func with(base []string, extra ...string) []string {
	out := make([]string, 0, len(base)+len(extra))
	out = append(out, base...)
	out = append(out, extra...)
	return out
}

func allowed(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// The pieces are joined here so this file does not contain those module
// paths. The check is still for the name a dependency would import.
func forbidden(path string) bool {
	lower := strings.ToLower(path)
	for _, bad := range []string{"protobuf", "gen" + "proto", "buf." + "build"} {
		if strings.Contains(lower, bad) {
			return true
		}
	}
	return false
}
