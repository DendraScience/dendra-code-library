// Package kit sets up the building blocks a demo test needs: a compiler with
// a shared cache, a host, and the unit registry.
package kit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/compile"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/units"
)

// Kit is the shared setup.
type Kit struct {
	Ctx      context.Context
	Compiler *compile.Compiler
	Host     *host.Host
	Units    *units.Units
}

// CacheDir is where compiled modules are cached between runs.
func CacheDir() string { return filepath.Join(os.TempDir(), "dendra-code-library-cache") }

// New builds a Kit and closes its host when the test ends.
func New(t testing.TB) *Kit {
	t.Helper()
	k, err := Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Close)
	return k
}

// Open builds a Kit outside a test. Call Close when done.
func Open(ctx context.Context) (*Kit, error) {
	c, err := compile.New(CacheDir())
	if err != nil {
		return nil, err
	}
	u, err := units.New()
	if err != nil {
		return nil, err
	}
	h, err := host.New(ctx, host.Options{CanonicalUnit: u.Canonical})
	if err != nil {
		return nil, err
	}
	return &Kit{Ctx: ctx, Compiler: c, Host: h, Units: u}, nil
}

// Close releases the host.
func (k *Kit) Close() { _ = k.Host.Close(k.Ctx) }

// LoadDir compiles a function folder and loads it. Diagnostics fail the test.
func (k *Kit) LoadDir(t testing.TB, dir string) *host.Module {
	t.Helper()
	con, r, err := k.Compiler.CompileDir(k.Ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK() {
		t.Fatalf("%s does not compile:\n%s", dir, r.Summary())
	}
	return k.Load(t, r.WASM, con)
}

// Load loads compiled WASM. Load errors fail the test.
func (k *Kit) Load(t testing.TB, wasm []byte, con contract.Contract) *host.Module {
	t.Helper()
	m, err := k.Host.Load(k.Ctx, wasm, con)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(k.Ctx) })
	return m
}

// ReadJSON decodes a file into v, failing the test on error.
func ReadJSON(t testing.TB, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}
