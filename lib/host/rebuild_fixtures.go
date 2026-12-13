//go:build ignore

// Rebuilds the wasm fixtures in lib/host/testdata from the author source
// that sits beside each one. Run it from anywhere inside this repo:
//
//	go run ./lib/host/rebuild_fixtures.go
//
// TinyGo 0.43 is required. The command uses lib/compile, so the prelude and
// the flags are the ones a host compiles with. A fixture whose bytes do not
// change is left as it is.
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/dendrascience/dendra-code-library/lib/compile"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

func main() {
	root, err := moduleRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	dir := filepath.Join(root, "lib", "host", "testdata")
	c, err := compile.New("")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(c.Version)
	ctx := context.Background()
	for _, name := range []string{"record_evaluate", "payload_transform", "delta_range", "payload_loop"} {
		if err := rebuild(ctx, c, dir, name); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
			os.Exit(1)
		}
	}
}

func rebuild(ctx context.Context, c *compile.Compiler, dir, name string) error {
	con, err := contract.Read(filepath.Join(dir, name+".contract.json"))
	if err != nil {
		return err
	}
	authorName := name + "." + prelude.AuthorFile(con.Profile())
	src, err := os.ReadFile(filepath.Join(dir, authorName))
	if err != nil {
		return err
	}
	res, err := c.Compile(ctx, con, src)
	if err != nil {
		return err
	}
	if !res.OK() {
		return fmt.Errorf("\n%s", res.Summary())
	}
	out := filepath.Join(dir, name+".wasm")
	old, err := os.ReadFile(out)
	if err == nil && bytes.Equal(old, res.WASM) {
		fmt.Printf("%s unchanged (%d bytes)\n", name, len(res.WASM))
		return nil
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.WriteFile(out, res.WASM, 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d bytes)\n", out, len(res.WASM))
	return nil
}

func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
		if err == nil && strings.Contains(string(b), "module github.com/dendrascience/dendra-code-library") {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("run this from the dendra-code-library repo")
		}
		dir = parent
	}
}
