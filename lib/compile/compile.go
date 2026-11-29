// Package compile turns a contract and an author file into WASM. Each build
// runs TinyGo offline in its own scratch folder with the pinned flags.
// Problems in the author's code come back as diagnostics on the author's own
// line numbers, never the prelude's.
package compile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

// Flags are the pinned TinyGo flags. The wasm-unknown target defaults to the
// "leaking" collector, which never reuses memory: every STRING input or
// transform row would grow the guest for the life of the instance.
// -gc=conservative keeps memory flat for about 20 ns per call (demo 1.2).
var Flags = []string{"-target=wasm-unknown", "-scheduler=none", "-gc=conservative", "-no-debug"}

// MaxSource bounds the author file.
const MaxSource = 64 << 10

// Timeout bounds one TinyGo run.
const Timeout = 2 * time.Minute

// Diagnostic is one problem, on a line of the author file. Line 0 means the
// problem is not on a particular line.
type Diagnostic struct {
	Line    int    `json:"line"`
	Column  int    `json:"column,omitempty"`
	Message string `json:"message"`
}

func (d Diagnostic) String() string {
	if d.Line == 0 {
		return d.Message
	}
	return fmt.Sprintf("line %d: %s", d.Line, d.Message)
}

// Result is a finished compile. WASM is nil when there are diagnostics.
type Result struct {
	WASM        []byte
	Hash        string // sha256 of WASM, hex
	Cached      bool
	Diagnostics []Diagnostic
}

// OK reports whether the compile produced a module.
func (r *Result) OK() bool { return len(r.Diagnostics) == 0 && r.WASM != nil }

// Compiler runs TinyGo. It is safe for concurrent use.
type Compiler struct {
	TinyGo   string // path to the tinygo binary
	Version  string // `tinygo version` output, part of the cache key
	CacheDir string // "" disables the cache
}

// New finds TinyGo on PATH. cacheDir may be "".
func New(cacheDir string) (*Compiler, error) {
	bin, err := exec.LookPath("tinygo")
	if err != nil {
		return nil, errors.New("tinygo is not on PATH; install TinyGo 0.43 (see README)")
	}
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		return nil, fmt.Errorf("tinygo version: %w", err)
	}
	if cacheDir != "" {
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return nil, err
		}
	}
	return &Compiler{TinyGo: bin, Version: strings.TrimSpace(string(out)), CacheDir: cacheDir}, nil
}

// Compile builds one module. err is for problems with the build machinery;
// problems with the author's code are diagnostics.
func (c *Compiler) Compile(ctx context.Context, con contract.Contract, author []byte) (*Result, error) {
	if err := con.Check(); err != nil {
		return &Result{Diagnostics: []Diagnostic{{Message: err.Error()}}}, nil
	}
	if len(author) > MaxSource {
		return &Result{Diagnostics: []Diagnostic{{Message: fmt.Sprintf("the file is %d bytes; the limit is %d", len(author), MaxSource)}}}, nil
	}
	authorName := prelude.AuthorFile(con.Profile())
	if d := checkSource(authorName, author); len(d) > 0 {
		return &Result{Diagnostics: d}, nil
	}
	pre, err := prelude.Render(con)
	if err != nil {
		return nil, err
	}

	key := c.cacheKey(con.Profile(), pre, author)
	if wasm, ok := c.cached(key); ok {
		return &Result{WASM: wasm, Hash: hashOf(wasm), Cached: true}, nil
	}

	dir, err := os.MkdirTemp("", "codelib-build-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	files := map[string][]byte{
		"go.mod":     []byte("module guest\n\ngo 1.24\n"),
		"prelude.go": pre,
		authorName:   author,
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return nil, err
		}
	}

	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	args := append([]string{"build", "-o", "module.wasm"}, Flags...)
	args = append(args, ".")
	cmd := exec.CommandContext(ctx, c.TinyGo, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local", "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("tinygo build timed out after %s", Timeout)
	}
	if err != nil {
		d := diagnostics(out, authorName, author)
		if len(d) == 0 {
			return nil, fmt.Errorf("tinygo build failed without a diagnostic: %v\n%s", err, out)
		}
		return &Result{Diagnostics: d}, nil
	}
	wasm, err := os.ReadFile(filepath.Join(dir, "module.wasm"))
	if err != nil {
		return nil, err
	}
	c.store(key, wasm)
	return &Result{WASM: wasm, Hash: hashOf(wasm)}, nil
}

// CompileDir compiles a function folder: contract.json plus the profile's
// author file (evaluate.go, transform.go, or tests.go).
func (c *Compiler) CompileDir(ctx context.Context, dir string) (contract.Contract, *Result, error) {
	con, err := contract.Read(filepath.Join(dir, "contract.json"))
	if err != nil {
		return con, nil, err
	}
	src, err := os.ReadFile(filepath.Join(dir, prelude.AuthorFile(con.Profile())))
	if err != nil {
		return con, nil, err
	}
	r, err := c.Compile(ctx, con, src)
	return con, r, err
}

// CheckSource enforces the author rules TinyGo would not: package main, only
// "math" may be imported, no //export or //go: directives. It needs no
// toolchain, so the editor runs it in the browser too.
func CheckSource(name string, src []byte) []Diagnostic { return checkSource(name, src) }

// PreludeProblem restates a problem reported inside the prelude in terms of
// the author's file, usually the entry point's name or signature.
func PreludeProblem(msg, authorName string, author []byte) Diagnostic {
	return preludeProblem(msg, authorName, author)
}

// checkSource enforces the author rules before TinyGo runs: package main,
// only "math" may be imported, no //export or //go: directives.
func checkSource(name string, src []byte) []Diagnostic {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		var list []Diagnostic
		var el interface{ Unwrap() []error }
		if errors.As(err, &el) {
			for _, e := range el.Unwrap() {
				list = append(list, parseDiag(e.Error(), name))
			}
		}
		if len(list) == 0 {
			list = append(list, parseDiag(err.Error(), name))
		}
		return list
	}
	var d []Diagnostic
	if f.Name.Name != "main" {
		d = append(d, Diagnostic{Line: fset.Position(f.Name.Pos()).Line, Message: "the file must start with `package main`"})
	}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path != "math" {
			d = append(d, Diagnostic{
				Line:    fset.Position(imp.Pos()).Line,
				Message: fmt.Sprintf("import %q is not allowed; only \"math\" can be imported", path),
			})
		}
	}
	for _, cg := range f.Comments {
		for _, cm := range cg.List {
			if strings.HasPrefix(cm.Text, "//export") || strings.HasPrefix(cm.Text, "//go:") {
				d = append(d, Diagnostic{
					Line:    fset.Position(cm.Pos()).Line,
					Message: "compiler directives such as //export are not allowed; the prelude owns the exports",
				})
			}
		}
	}
	return d
}

func parseDiag(msg, name string) Diagnostic {
	if m := diagLine.FindStringSubmatch(msg); m != nil && filepath.Base(m[1]) == name {
		line, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		return Diagnostic{Line: line, Column: col, Message: strings.TrimSpace(m[4])}
	}
	return Diagnostic{Message: msg}
}

// diagLine matches "path/file.go:12:5: message".
var diagLine = regexp.MustCompile(`^(?:\./)?([^\s:]+\.go):(\d+):(\d+): (.*)$`)

// diagnostics turns TinyGo's output into author-line diagnostics. A problem
// reported inside the prelude almost always means the author's function has
// the wrong name or signature, so it is described in those terms.
func diagnostics(out []byte, authorName string, author []byte) []Diagnostic {
	var d []Diagnostic
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		m := diagLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		file := filepath.Base(m[1])
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		msg := strings.TrimSpace(m[4])
		var diag Diagnostic
		switch file {
		case authorName:
			diag = Diagnostic{Line: ln, Column: col, Message: msg}
		case "prelude.go":
			diag = preludeProblem(msg, authorName, author)
		default:
			continue
		}
		if k := diag.String(); !seen[k] {
			seen[k] = true
			d = append(d, diag)
		}
	}
	return d
}

var entryPoints = map[string]string{
	"evaluate.go":  "func evaluate(in Value, ctx Context) Value",
	"transform.go": "func transform(in Row, ctx Context) (Row, bool)",
	"tests.go":     "func tests(t *T)",
}

func preludeProblem(msg, authorName string, author []byte) Diagnostic {
	want := entryPoints[authorName]
	fn := strings.TrimSuffix(authorName, ".go")
	line := funcLine(author, fn)
	switch {
	case strings.Contains(msg, "undefined: "+fn):
		return Diagnostic{Message: fmt.Sprintf("the file must define `%s`", want)}
	case line > 0:
		return Diagnostic{Line: line, Message: fmt.Sprintf("`%s` must have exactly this signature: `%s`", fn, want)}
	case strings.Contains(msg, "redeclared"):
		return Diagnostic{Message: "a name in the file is already defined by the prelude: " + msg}
	default:
		return Diagnostic{Message: "the prelude did not compile with this file: " + msg}
	}
}

func funcLine(src []byte, name string) int {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return 0
	}
	for _, decl := range f.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == name {
			return fset.Position(fd.Pos()).Line
		}
	}
	return 0
}

func (c *Compiler) cacheKey(p abi.Profile, pre, author []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00", c.Version, strings.Join(Flags, " "), prelude.Version, p)
	h.Write(pre)
	h.Write([]byte{0})
	h.Write(author)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *Compiler) cached(key string) ([]byte, bool) {
	if c.CacheDir == "" {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(c.CacheDir, key+".wasm"))
	return b, err == nil
}

func (c *Compiler) store(key string, wasm []byte) {
	if c.CacheDir == "" {
		return
	}
	tmp := filepath.Join(c.CacheDir, key+".tmp")
	if os.WriteFile(tmp, wasm, 0o644) == nil {
		_ = os.Rename(tmp, filepath.Join(c.CacheDir, key+".wasm"))
	}
}

func hashOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Summary is the diagnostics as text, one per line.
func (r *Result) Summary() string {
	var b bytes.Buffer
	for _, d := range r.Diagnostics {
		b.WriteString(d.String())
		b.WriteByte('\n')
	}
	return b.String()
}
