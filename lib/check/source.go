package check

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Diagnostic is one problem, on a line of the author file. Line 0 means the
// problem is not on a particular line. Original holds Go's wording when a
// rewrite replaced Message, and is empty otherwise.
type Diagnostic struct {
	Line     int    `json:"line"`
	Column   int    `json:"column,omitempty"`
	Message  string `json:"message"`
	Original string `json:"original,omitempty"`
}

func (d Diagnostic) String() string {
	if d.Line == 0 {
		return d.Message
	}
	return fmt.Sprintf("line %d: %s", d.Line, d.Message)
}

// ProfileRecord is the record_evaluate profile. It matches abi.Profile's
// String for that profile; lib/check does not import abi, and lib/compile
// checks the two strings still agree. Only this profile gets the loop-free
// rules. Every other profile keeps the rules below and may still loop.
const ProfileRecord = "record_evaluate"

// CheckSource enforces the author rules before anything is compiled. The
// file must be package main, may import only math, and may not start a
// goroutine, use a channel or select, or define init. Compiler directives
// and cgo are refused. profile is ProfileRecord or empty (or another
// profile's name): the loop-free rules run only for ProfileRecord. The
// caller passes one author file; keeping the build to that one file is
// the compiler's job.
func CheckSource(profile, name string, src []byte) []Diagnostic {
	return checkSource(profile, name, src)
}

// Imports that are refused by name. Anything else except math gets the
// generic message. Each named package is one a function must never reach,
// even if a later review allows another standard-library package.
var refusedImports = map[string]string{
	"unsafe":  `import "unsafe" is not allowed`,
	"syscall": `import "syscall" is not allowed`,
	"os":      `import "os" is not allowed; a function cannot use files or the process`,
	"net":     `import "net" is not allowed; a function cannot use the network`,
	"runtime": `import "runtime" is not allowed`,
	"reflect": `import "reflect" is not allowed`,
	"embed":   `import "embed" is not allowed`,
	"C":       `import "C" is not allowed; cgo is not available`,
}

const (
	msgGo        = "go is not allowed; a function handles one value and then returns"
	msgSelect    = "select is not allowed; a function handles one value and then returns"
	msgChannel   = "channels are not allowed; a function handles one value and then returns"
	msgInit      = "init() is not allowed; the prelude owns initialization"
	msgDirective = "compiler directives such as //export are not allowed; the prelude owns the exports"
)

func checkSource(profile, name string, src []byte) []Diagnostic {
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
	line := func(pos token.Pos) int { return fset.Position(pos).Line }
	if f.Name.Name != "main" {
		d = append(d, Diagnostic{Line: line(f.Name.Pos()), Message: "the file must start with `package main`"})
	}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		if path == "math" {
			continue
		}
		msg, ok := refusedImports[path]
		if !ok {
			msg = fmt.Sprintf("import %q is not allowed; only \"math\" can be imported", path)
		}
		d = append(d, Diagnostic{Line: line(imp.Pos()), Message: msg})
	}
	for _, cg := range f.Comments {
		for _, cm := range cg.List {
			if strings.HasPrefix(cm.Text, "//export") || strings.HasPrefix(cm.Text, "//go:") ||
				strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(cm.Text, "//")), "+build") {
				d = append(d, Diagnostic{Line: line(cm.Pos()), Message: msgDirective})
			}
		}
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Recv == nil && n.Name.Name == "init" {
				d = append(d, Diagnostic{Line: line(n.Pos()), Message: msgInit})
			}
		case *ast.GoStmt:
			d = append(d, Diagnostic{Line: line(n.Pos()), Message: msgGo})
		case *ast.SelectStmt:
			d = append(d, Diagnostic{Line: line(n.Pos()), Message: msgSelect})
		case *ast.SendStmt:
			d = append(d, Diagnostic{Line: line(n.Pos()), Message: msgChannel})
		case *ast.ChanType:
			d = append(d, Diagnostic{Line: line(n.Pos()), Message: msgChannel})
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				d = append(d, Diagnostic{Line: line(n.Pos()), Message: msgChannel})
			}
		}
		if profile == ProfileRecord {
			d = append(d, recordSyntax(n, line)...)
		}
		return true
	})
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

var entryPoints = map[string]string{
	"evaluate.go":  "func evaluate(in Value, ctx Context) Value",
	"transform.go": "func transform(in Row, ctx Context) (Row, bool)",
	"tests.go":     "func tests(t *T)",
}

// PreludeProblem restates a problem reported inside the prelude in terms of
// the author's file, usually the entry point's name or signature.
func PreludeProblem(msg, authorName string, author []byte) Diagnostic {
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
