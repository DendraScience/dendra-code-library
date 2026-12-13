package check

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
)

// A record function runs with cancellation off, so the time it takes has to
// be bounded by the source. These rules leave straight-line scalar code:
// if, switch, math, and the prelude's Value and Context. maxRecordArray is
// the longest array an author may write, counting nested arrays as their
// product. A longer table belongs on an attribute.

const maxRecordArray = 8

const msgRecord = "a record function handles one value and returns"

var (
	msgFor       = "for is not allowed; " + msgRecord
	msgGoto      = "goto is not allowed; " + msgRecord
	msgMake      = "make is not allowed; " + msgRecord
	msgAppend    = "append is not allowed; " + msgRecord
	msgSlice     = "slices are not allowed; " + msgRecord
	msgMap       = "maps are not allowed; " + msgRecord
	msgArray     = fmt.Sprintf("arrays longer than %d are not allowed; %s", maxRecordArray, msgRecord)
	msgFuncLit   = "a function literal is not allowed; " + msgRecord
	msgFuncValue = "a function used as a value is not allowed; " + msgRecord
	msgIface     = "an interface is not allowed; " + msgRecord
	msgIfaceCall = "a call through an interface is not allowed; " + msgRecord
	msgConcat    = "string concatenation is not allowed; " + msgRecord
)

func recordSyntax(n ast.Node, line func(token.Pos) int) []Diagnostic {
	var d []Diagnostic
	add := func(pos token.Pos, msg string) {
		d = append(d, Diagnostic{Line: line(pos), Message: msg})
	}
	switch n := n.(type) {
	case *ast.ForStmt, *ast.RangeStmt:
		add(n.Pos(), msgFor)
	case *ast.BranchStmt:
		if n.Tok == token.GOTO {
			add(n.Pos(), msgGoto)
		}
	case *ast.FuncLit:
		add(n.Pos(), msgFuncLit)
	case *ast.CallExpr:
		switch callName(n.Fun) {
		case "make":
			add(n.Pos(), msgMake)
		case "append":
			add(n.Pos(), msgAppend)
		}
	case *ast.ArrayType:
		if n.Len == nil {
			add(n.Pos(), msgSlice)
			break
		}
		if lit, ok := n.Len.(*ast.BasicLit); ok && lit.Kind == token.INT {
			v, err := strconv.ParseInt(lit.Value, 0, 64)
			if err != nil || v > maxRecordArray {
				add(n.Pos(), msgArray)
			}
		}
	case *ast.MapType:
		add(n.Pos(), msgMap)
	case *ast.CompositeLit:
		switch t := n.Type.(type) {
		case *ast.ArrayType:
			if t != nil && t.Len == nil {
				add(n.Pos(), msgSlice)
			}
		case *ast.MapType:
			add(n.Pos(), msgMap)
		}
	}
	return d
}

func callName(fun ast.Expr) string {
	switch fun := fun.(type) {
	case *ast.Ident:
		return fun.Name
	case *ast.ParenExpr:
		return callName(fun.X)
	default:
		return ""
	}
}

// recordTyped reports the record rules that need types: string
// concatenation, functions used as values, interfaces, array lengths that
// are not an integer literal, a cycle through the author's functions, and a
// call tree too large to bound.
// The prelude is not judged. Syntactic rules already ran.
func recordTyped(authorName string, c checked) []Diagnostic {
	if c.author == nil || c.info == nil {
		return nil
	}
	var d []Diagnostic
	add := func(pos token.Pos, msg string) {
		diag := Diagnostic{Line: c.fset.Position(pos).Line, Message: msg}
		for _, have := range d {
			if have.String() == diag.String() {
				return
			}
		}
		d = append(d, diag)
	}
	inAuthor := func(pos token.Pos) bool {
		return pos.IsValid() && c.fset.Position(pos).Filename == authorName
	}

	callFuns := map[ast.Expr]bool{}
	selNames := map[*ast.Ident]bool{}
	ast.Inspect(c.author, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			callFuns[unparen(n.Fun)] = true
		case *ast.SelectorExpr:
			// The name in x.F is not itself a value; the selector is.
			selNames[n.Sel] = true
		}
		return true
	})

	ast.Inspect(c.author, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BinaryExpr:
			if n.Op == token.ADD && (isString(c.info, n.X) || isString(c.info, n.Y)) {
				add(n.Pos(), msgConcat)
			}
		case *ast.AssignStmt:
			if n.Tok == token.ADD_ASSIGN && len(n.Lhs) == 1 && isString(c.info, n.Lhs[0]) {
				add(n.Pos(), msgConcat)
			}
		case *ast.ArrayType:
			if n.Len == nil {
				break
			}
			tv, ok := c.info.Types[n]
			prod, proved := int64(0), false
			if ok && tv.Type != nil {
				prod, proved = arrayProduct(tv.Type)
			}
			if !proved || prod > maxRecordArray {
				add(n.Pos(), msgArray)
			}
		case *ast.CallExpr:
			sel, ok := unparen(n.Fun).(*ast.SelectorExpr)
			if !ok {
				break
			}
			if s, ok := c.info.Selections[sel]; ok && types.IsInterface(s.Recv().Underlying()) {
				add(n.Pos(), msgIfaceCall)
			}
		}
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		tv, ok := c.info.Types[e]
		if !ok || tv.Type == nil {
			return true
		}
		if tv.IsType() && types.IsInterface(tv.Type.Underlying()) {
			add(e.Pos(), msgIface)
		}
		if _, isSig := tv.Type.Underlying().(*types.Signature); isSig && !tv.IsType() && !callFuns[unparen(e)] {
			if id, ok := unparen(e).(*ast.Ident); ok {
				if _, defined := c.info.Defs[id]; defined || selNames[id] {
					return true
				}
			}
			add(e.Pos(), msgFuncValue)
		}
		return true
	})

	// A function type that is not a declared function. FuncDecl and FuncLit
	// carry a FuncType too; those are the declaration, already allowed or
	// already refused as a literal.
	skipType := map[token.Pos]bool{}
	ast.Inspect(c.author, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if n.Type != nil {
				skipType[n.Type.Pos()] = true
			}
		case *ast.FuncLit:
			if n.Type != nil {
				skipType[n.Type.Pos()] = true
			}
		case *ast.FuncType:
			if !skipType[n.Pos()] {
				add(n.Pos(), msgFuncValue)
			}
		}
		return true
	})

	d = append(d, recordCalls(c, inAuthor)...)
	return d
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

func isString(info *types.Info, e ast.Expr) bool {
	tv, ok := info.Types[e]
	if !ok || tv.Type == nil {
		return false
	}
	b, ok := tv.Type.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

// arrayProduct is the number of elements in t, including nested arrays.
// proved is false when t is not an array type.
func arrayProduct(t types.Type) (int64, bool) {
	prod := int64(1)
	saw := false
	for {
		a, ok := t.Underlying().(*types.Array)
		if !ok {
			return prod, saw
		}
		saw = true
		n := a.Len()
		if n <= 0 || prod > (1<<63-1)/n {
			return maxRecordArray + 1, true
		}
		prod *= n
		t = a.Elem()
	}
}

// maxRecordSteps bounds the work in one record call, counted as AST nodes
// in evaluate plus, for every call site, the nodes of the function it calls
// (recursively). A loop-free call graph can still fan out: forty helpers
// that each call the next one twice run 2^40 calls. The prelude's functions
// are in the graph, so a call back into evaluate through an export is a
// cycle. The limit is several times the largest straight-line file the
// source cap allows, so only fan-out reaches it.
const maxRecordSteps = 200_000

type callEdge struct {
	callee *types.Func
	pos    token.Pos
}

// recordCalls refuses a cycle among the author's and the prelude's
// functions that passes through an author function, and a call tree whose
// total size passes maxRecordSteps.
func recordCalls(c checked, inAuthor func(token.Pos) bool) []Diagnostic {
	edges := map[*types.Func][]callEdge{}
	weight := map[*types.Func]int64{}
	var authorFuncs []*types.Func
	var entry *types.Func
	files := []*ast.File{c.author}
	if c.prelude != nil {
		files = append(files, c.prelude)
	}
	for _, file := range files {
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Name == nil || fd.Body == nil {
				continue
			}
			obj, _ := c.info.Defs[fd.Name].(*types.Func)
			if obj == nil {
				continue
			}
			if inAuthor(obj.Pos()) {
				authorFuncs = append(authorFuncs, obj)
				if fd.Recv == nil && fd.Name.Name == "evaluate" {
					entry = obj
				}
			}
			var nodes int64
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if n == nil {
					return false
				}
				nodes++
				if call, ok := n.(*ast.CallExpr); ok {
					if callee := resolveFunc(c.info, call.Fun); callee != nil {
						edges[obj] = append(edges[obj], callEdge{callee: callee, pos: call.Pos()})
					}
				}
				return true
			})
			weight[obj] = nodes
		}
	}

	var d []Diagnostic
	seen := map[string]bool{}
	onStack := map[*types.Func]bool{}
	done := map[*types.Func]bool{}
	cyclic := false
	// path holds the call sites from the first author function down to the
	// current one, so a cycle is reported on an author line.
	var path []callEdge
	var dfs func(*types.Func)
	dfs = func(f *types.Func) {
		if done[f] {
			return
		}
		onStack[f] = true
		for _, e := range edges[f] {
			if _, declared := weight[e.callee]; !declared {
				continue
			}
			if !onStack[e.callee] {
				path = append(path, callEdge{callee: f, pos: e.pos})
				dfs(e.callee)
				path = path[:len(path)-1]
				continue
			}
			cyclic = true
			msg := fmt.Sprintf("%s calls %s, which calls back; %s", f.Name(), e.callee.Name(), msgRecord)
			if e.callee == f {
				msg = fmt.Sprintf("%s calls itself; %s", f.Name(), msgRecord)
			}
			pos := e.pos
			if !inAuthor(pos) {
				for i := len(path) - 1; i >= 0; i-- {
					if inAuthor(path[i].pos) {
						pos = path[i].pos
						msg = fmt.Sprintf("%s calls %s, which calls back into %s; %s", path[i].callee.Name(), nextName(path, i, f), e.callee.Name(), msgRecord)
						break
					}
				}
			}
			diag := Diagnostic{Line: c.fset.Position(pos).Line, Message: msg}
			if !seen[diag.String()] {
				seen[diag.String()] = true
				d = append(d, diag)
			}
		}
		onStack[f] = false
		done[f] = true
	}
	for _, f := range authorFuncs {
		dfs(f)
	}
	if cyclic || entry == nil {
		return d
	}

	cost := map[*types.Func]int64{}
	var total func(*types.Func) int64
	total = func(f *types.Func) int64 {
		if n, ok := cost[f]; ok {
			return n
		}
		n := weight[f]
		for _, e := range edges[f] {
			if _, declared := weight[e.callee]; !declared {
				continue
			}
			n += total(e.callee)
			if n > maxRecordSteps {
				n = maxRecordSteps + 1
				break
			}
		}
		cost[f] = n
		return n
	}
	if n := total(entry); n > maxRecordSteps {
		d = append(d, Diagnostic{
			Line:    c.fset.Position(entry.Pos()).Line,
			Message: fmt.Sprintf("evaluate does more than %d steps per value once every call is counted; %s", maxRecordSteps, msgRecord),
		})
	}
	return d
}

// nextName is the function called from path[i], which is the next frame
// on the path or, at the end of it, the current function.
func nextName(path []callEdge, i int, cur *types.Func) string {
	if i+1 < len(path) {
		return path[i+1].callee.Name()
	}
	return cur.Name()
}

func resolveFunc(info *types.Info, fun ast.Expr) *types.Func {
	var f *types.Func
	switch fun := unparen(fun).(type) {
	case *ast.Ident:
		f, _ = info.Uses[fun].(*types.Func)
	case *ast.SelectorExpr:
		if s, ok := info.Selections[fun]; ok {
			f, _ = s.Obj().(*types.Func)
		} else {
			f, _ = info.Uses[fun.Sel].(*types.Func)
		}
	case *ast.IndexExpr:
		return resolveFunc(info, fun.X)
	case *ast.IndexListExpr:
		return resolveFunc(info, fun.X)
	}
	if f == nil {
		return nil
	}
	return f.Origin()
}
