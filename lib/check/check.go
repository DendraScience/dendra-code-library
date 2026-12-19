// Package check checks an author file without TinyGo. The caller passes the
// author file's name and the prelude the compiler will compile with it;
// this package does not render a prelude, so it cannot disagree with the
// server. The author file and that prelude are one package whose only
// import is math, so go/types can check them with a stub math package and
// no file system. The same checker answers completion and hover questions,
// and it applies the source rules the code server applies before it compiles.
//
// It is built for js/wasm and runs in a web worker; it also runs natively,
// which is how it is tested.
package check

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"sort"
	"strings"
)

//go:generate go run ./gen

//go:embed mathstub.go.txt
var mathStub string

// Diag is one problem on a line of the author file. Line 0 means the problem
// is not on a particular line.
type Diag = Diagnostic

// Member is one name that can follow "x." at the cursor.
type Member struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`   // method, field, func, const
	Detail string `json:"detail"` // the signature or type
	Doc    string `json:"doc,omitempty"`
}

// Checker holds one rendered prelude and the name of the author file
// checked against it.
type Checker struct {
	AuthorName string
	// Profile is the function's profile, such as record_evaluate. Empty
	// applies the rules every profile shares. record_evaluate also refuses
	// loops and work that grows with the data, which is what lets that
	// profile run without cancellation.
	Profile string
	// Attributes are the contract's attribute accessor names (such as Cr and
	// ZeroFlow), used to suggest valid attributes in rewritten diagnostics.
	Attributes []string
	prelude    []byte
	math       *types.Package
	mathFset   *token.FileSet
}

// New checks files named authorName against prelude. prelude is the source
// the compiler places in front of the author file. New copies those bytes.
// This package does not render a prelude: the caller has already rendered
// the one the compiler will use.
func New(authorName string, prelude []byte) *Checker {
	return &Checker{AuthorName: authorName, prelude: bytes.Clone(prelude)}
}

// Prelude is the source the author file is checked against.
func (k *Checker) Prelude() []byte { return k.prelude }

type checked struct {
	fset    *token.FileSet
	author  *ast.File
	prelude *ast.File
	info    *types.Info
	pkg     *types.Package
	parse   []Diag
	rules   []Diag
	diags   []Diag
}

func (k *Checker) run(src []byte) checked {
	c := checked{fset: token.NewFileSet()}
	c.info = &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
	}
	var perr error
	c.author, perr = parser.ParseFile(c.fset, k.AuthorName, src, parser.AllErrors|parser.ParseComments)
	if perr != nil {
		var list scanner.ErrorList
		// Errors after the first syntax error are mostly the parser losing
		// its place, so only the first is shown.
		if errors.As(perr, &list) && len(list) > 0 {
			e := list[0]
			c.parse = append(c.parse, Diag{Line: e.Pos.Line, Column: e.Pos.Column, Message: e.Msg})
		} else {
			c.parse = append(c.parse, Diag{Message: perr.Error()})
		}
		c.diags = append(c.diags, c.parse...)
	}
	if c.author == nil {
		return c
	}
	c.prelude, _ = parser.ParseFile(c.fset, "prelude.go", k.prelude, parser.ParseComments)
	if perr == nil {
		c.rules = CheckSource(k.Profile, k.AuthorName, src)
		c.diags = append(c.diags, c.rules...)
	}
	seen := map[string]bool{}
	conf := types.Config{
		Importer: (*stubImporter)(k),
		Error: func(err error) {
			if perr != nil {
				return // parse errors already say what's wrong
			}
			te, ok := err.(types.Error)
			if !ok {
				return
			}
			pos := c.fset.Position(te.Pos)
			var d Diag
			switch pos.Filename {
			case k.AuthorName:
				if strings.HasPrefix(te.Msg, "could not import") {
					return // CheckSource reports the import in author terms
				}
				d = Diag{Line: pos.Line, Column: pos.Column, Message: te.Msg}
			case "prelude.go":
				d = PreludeProblem(te.Msg, k.AuthorName, src)
			default:
				return
			}
			if key := d.String(); !seen[key] {
				seen[key] = true
				c.diags = append(c.diags, d)
			}
		},
	}
	c.pkg, _ = conf.Check("main", c.fset, []*ast.File{c.prelude, c.author}, c.info)
	if perr == nil && k.Profile == ProfileRecord {
		for _, extra := range recordTyped(k.AuthorName, c) {
			if hasDiag(c.rules, extra) {
				continue
			}
			c.rules = append(c.rules, extra)
			c.diags = append(c.diags, extra)
		}
	}
	return c
}

func hasDiag(list []Diag, d Diag) bool {
	for _, have := range list {
		if have.String() == d.String() {
			return true
		}
	}
	return false
}

// Check returns the author file's problems, in author terms: the source
// rules and the type checker's own errors.
func (k *Checker) Check(src []byte) []Diag {
	return Rewrite(sortedDiags(k.run(src).diags), src, k.Attributes)
}

// Rules returns the source-rule problems and nothing else. A type error
// stays with the compiler, which reports it on the author's line. A file
// that does not parse returns that parse error, so the compiler does not
// have to.
func (k *Checker) Rules(src []byte) []Diag {
	c := k.run(src)
	if len(c.rules) > 0 {
		return Rewrite(sortedDiags(c.rules), src, k.Attributes)
	}
	return Rewrite(sortedDiags(c.parse), src, k.Attributes)
}

func sortedDiags(d []Diag) []Diag {
	sort.SliceStable(d, func(i, j int) bool { return d[i].Line < d[j].Line })
	return d
}

const probe = "Zprobe__"

// Members lists what can follow the "x." that ends just before the
// identifier being typed at offset (a byte offset into src).
func (k *Checker) Members(src []byte, offset int) []Member {
	if offset < 0 || offset > len(src) {
		return nil
	}
	start := offset
	for start > 0 && isIdent(src[start-1]) {
		start--
	}
	if start == 0 || src[start-1] != '.' {
		return nil
	}
	end := offset
	for end < len(src) && isIdent(src[end]) {
		end++
	}
	probed := make([]byte, 0, len(src)+len(probe))
	probed = append(probed, src[:start]...)
	probed = append(probed, probe...)
	probed = append(probed, src[end:]...)

	c := k.run(probed)
	if c.author == nil || c.pkg == nil {
		return nil
	}
	var sel *ast.SelectorExpr
	ast.Inspect(c.author, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok && s.Sel.Name == probe {
			sel = s
		}
		return sel == nil
	})
	if sel == nil {
		return nil
	}
	docs := k.docs(c)
	if id, ok := sel.X.(*ast.Ident); ok {
		if pn, ok := c.info.Uses[id].(*types.PkgName); ok {
			return scopeMembers(pn.Imported())
		}
	}
	tv, ok := c.info.Types[sel.X]
	if !ok || tv.Type == nil {
		return nil
	}
	return typeMembers(tv.Type, docs)
}

func isIdent(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func qualifier(p *types.Package) string {
	if p.Name() == "main" {
		return ""
	}
	return p.Name()
}

func scopeMembers(p *types.Package) []Member {
	var out []Member
	for _, name := range p.Scope().Names() {
		obj := p.Scope().Lookup(name)
		if !obj.Exported() {
			continue
		}
		m := Member{Name: name}
		switch o := obj.(type) {
		case *types.Func:
			m.Kind, m.Detail = "func", strings.TrimPrefix(types.TypeString(o.Type(), qualifier), "func")
		case *types.Const:
			m.Kind, m.Detail = "const", o.Val().ExactString()
			if len(m.Detail) > 24 {
				m.Detail = m.Detail[:24] + "…"
			}
		default:
			continue
		}
		out = append(out, m)
	}
	return out
}

func typeMembers(t types.Type, docs map[string]string) []Member {
	var out []Member
	ms := types.NewMethodSet(t)
	for i := range ms.Len() {
		f := ms.At(i).Obj()
		if !f.Exported() {
			continue
		}
		out = append(out, Member{
			Name:   f.Name(),
			Kind:   "method",
			Detail: strings.TrimPrefix(types.TypeString(f.Type(), qualifier), "func"),
			Doc:    docs[recvName(f)+"."+f.Name()],
		})
	}
	if st, ok := t.Underlying().(*types.Struct); ok {
		for i := range st.NumFields() {
			f := st.Field(i)
			if f.Exported() {
				out = append(out, Member{Name: f.Name(), Kind: "field", Detail: types.TypeString(f.Type(), qualifier), Doc: docs[typeName(t)+"."+f.Name()]})
			}
		}
	}
	return out
}

func recvName(f types.Object) string {
	sig, ok := f.Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return ""
	}
	return typeName(sig.Recv().Type())
}

func typeName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := t.(*types.Named); ok {
		return n.Obj().Name()
	}
	return ""
}

// docs maps "Type.Method", "Type.Field", and top-level names in the prelude
// to their doc comments.
func (k *Checker) docs(c checked) map[string]string {
	out := map[string]string{}
	if c.prelude == nil {
		return out
	}
	for _, d := range c.prelude.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Doc == nil {
				continue
			}
			key := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) == 1 {
				key = exprName(d.Recv.List[0].Type) + "." + key
			}
			out[key] = strings.TrimSpace(d.Doc.Text())
		case *ast.GenDecl:
			for _, s := range d.Specs {
				ts, ok := s.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				for _, f := range st.Fields.List {
					if f.Doc == nil {
						continue
					}
					for _, n := range f.Names {
						out[ts.Name.Name+"."+n.Name] = strings.TrimSpace(f.Doc.Text())
					}
				}
			}
		}
	}
	return out
}

func exprName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.StarExpr:
		return exprName(e.X)
	}
	return ""
}

// Hover describes the name under offset: its declaration and, for a
// prelude name, its doc comment.
func (k *Checker) Hover(src []byte, offset int) string {
	c := k.run(src)
	if c.author == nil {
		return ""
	}
	var id *ast.Ident
	ast.Inspect(c.author, func(n ast.Node) bool {
		if i, ok := n.(*ast.Ident); ok {
			s, e := c.fset.Position(i.Pos()).Offset, c.fset.Position(i.End()).Offset
			if offset >= s && offset <= e {
				id = i
			}
		}
		return true
	})
	if id == nil {
		return ""
	}
	obj := c.info.Uses[id]
	if obj == nil {
		obj = c.info.Defs[id]
	}
	if obj == nil {
		return ""
	}
	sig := types.ObjectString(obj, qualifier)
	docs := k.docs(c)
	doc := docs[obj.Name()]
	if f, ok := obj.(*types.Func); ok {
		if r := recvName(f); r != "" {
			doc = docs[r+"."+f.Name()]
		}
	}
	if v, ok := obj.(*types.Var); ok && v.IsField() {
		for key, d := range docs {
			if strings.HasSuffix(key, "."+v.Name()) {
				doc = d
			}
		}
	}
	if doc == "" {
		return sig
	}
	return sig + "\n\n" + doc
}

type stubImporter Checker

func (s *stubImporter) Import(path string) (*types.Package, error) {
	if path == "unsafe" {
		return types.Unsafe, nil // the prelude's; CheckSource keeps it out of the author file
	}
	if path != "math" {
		return nil, fmt.Errorf("import %q is not allowed", path)
	}
	if s.math == nil {
		s.mathFset = token.NewFileSet()
		f, err := parser.ParseFile(s.mathFset, "math.go", mathStub, 0)
		if err != nil {
			return nil, err
		}
		if s.math, err = (&types.Config{}).Check("math", s.mathFset, []*ast.File{f}, nil); err != nil {
			return nil, err
		}
	}
	return s.math, nil
}
