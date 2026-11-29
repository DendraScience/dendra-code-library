// Command gen writes mathstub.go.txt: the exported declarations of the
// standard math package, with function bodies removed.
package main

import (
	"bytes"
	"go/ast"
	"go/build"
	"go/format"
	"go/parser"
	"go/token"
	"log"
	"os"
	"path/filepath"
)

func main() {
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH = "js", "wasm"
	pkg, err := ctx.Import("math", "", 0)
	if err != nil {
		log.Fatal(err)
	}
	fset := token.NewFileSet()
	var out ast.File
	out.Name = ast.NewIdent("math")
	for _, name := range pkg.GoFiles {
		f, err := parser.ParseFile(fset, filepath.Join(pkg.Dir, name), nil, 0)
		if err != nil {
			log.Fatal(err)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.IsExported() {
					d.Body, d.Doc = nil, nil
					out.Decls = append(out.Decls, d)
				}
			case *ast.GenDecl:
				if d.Tok != token.CONST {
					continue
				}
				var specs []ast.Spec
				for _, s := range d.Specs {
					vs := s.(*ast.ValueSpec)
					if len(vs.Values) > 0 {
						vs.Doc, vs.Comment = nil, nil
						specs = append(specs, vs)
					}
				}
				if len(specs) > 0 {
					out.Decls = append(out.Decls, &ast.GenDecl{Tok: token.CONST, Lparen: 1, Specs: specs})
				}
			}
		}
	}
	var b bytes.Buffer
	if err := format.Node(&b, token.NewFileSet(), &out); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("mathstub.go.txt", b.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}
