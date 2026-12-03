package protoconv

import (
	"os/exec"
	"strings"
	"testing"
)

// TestDependencies fails when a product package imports anything outside
// the set stage 2c allows. It follows dendra-search's deps_test: go list
// -deps, so a transitive import counts.
//
// abi and check import the standard library only. check is handed a
// rendered prelude, so it does not import contract or prelude.
// contract and prelude may import abi, contract, and prelude.
// host, cases, and compile may also import wazero and the other core
// packages. protoconv may also import the BSR modules and the protobuf
// runtime. The BSR stubs pull in google.golang.org/genproto; this package
// does not import it itself.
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
		{mod + "protoconv", with(core,
			wazero,
			"buf.build/gen/go/dendrascience",
			"google.golang.org/protobuf",
			"google.golang.org/genproto/googleapis/api",
		)},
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
				if allowed(line, c.allow) {
					continue
				}
				t.Errorf("import %s is outside the allowed set", line)
			}
		})
	}

	// genproto rides along with the BSR module. Importing it from this
	// package would be a choice, not a consequence of that module.
	direct, err := exec.Command("go", "list", "-f", "{{join .Imports \"\\n\"}}", mod+"protoconv").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, direct)
	}
	for _, line := range strings.Split(string(direct), "\n") {
		if strings.Contains(line, "genproto") {
			t.Errorf("protoconv imports %s directly; only the BSR module may pull genproto in", line)
		}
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
