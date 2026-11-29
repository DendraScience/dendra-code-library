// Demo 2: a friendly ABI for authors.
package authoring_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/compile"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

const rating = "gallery/rating-curve"

// 2.1: the rating curve passes with a generated prelude, and removing an
// attribute from the contract makes the author file fail on that name.
func TestGeneratedPrelude(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, rating)
	cs, err := cases.Read(filepath.Join(rating, "tests.json"))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := cases.Run(k.Ctx, m, cs)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed() {
		t.Fatalf("rating curve:\n%s", rep.Text())
	}

	con, src := readFunction(t, rating)
	con.Attributes = con.Attributes[:2] // drop exponent
	r, err := k.Compiler.Compile(k.Ctx, con, src)
	if err != nil {
		t.Fatal(err)
	}
	if r.OK() || len(r.Diagnostics) != 1 || !strings.Contains(r.Diagnostics[0].Message, "Exponent") {
		t.Fatalf("without exponent: %v", r.Diagnostics)
	}
	t.Logf("without exponent in the contract: %s", r.Diagnostics[0])
}

// The author guide lists every name the author can use for this contract.
func TestAuthorGuide(t *testing.T) {
	con, _ := readFunction(t, rating)
	g := prelude.GuideMarkdown(con)
	for _, want := range []string{"ctx.Attributes.Cr()", "ctx.Attributes.ZeroFlow()", "ctx.Attributes.Exponent()", "Null()", "func evaluate(in Value, ctx Context) Value"} {
		if !strings.Contains(g, want) {
			t.Errorf("guide is missing %s", want)
		}
	}
	t.Logf("author guide for the rating curve:\n%s", g)
}

// 2.2: each mistake gives one clear error on the right author line.
func TestReadableErrors(t *testing.T) {
	k := kit.New(t)
	con, src := readFunction(t, rating)
	good := string(src)
	for _, tc := range []struct {
		name, from, to string
		line           int
		says           string
	}{
		{"typo", "return Double(a.Cr()", "return Dobule(a.Cr()", 14, "undefined: Dobule"},
		{"wrong return type", "return Null()", "return 0.0", 12, "as Value value in return statement"},
		{"forbidden import", `import "math"`, "import (\n\t\"math\"\n\t\"os\"\n)", 5, `import "os" is not allowed`},
		{"export directive", "func evaluate(", "//export evaluate\nfunc evaluate(", 8, "not allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := strings.Replace(good, tc.from, tc.to, 1)
			if bad == good {
				t.Fatal("the edit did not apply")
			}
			r, err := k.Compiler.Compile(k.Ctx, con, []byte(bad))
			if err != nil {
				t.Fatal(err)
			}
			if len(r.Diagnostics) != 1 {
				t.Fatalf("want one diagnostic, got:\n%s", r.Summary())
			}
			d := r.Diagnostics[0]
			if d.Line != tc.line || !strings.Contains(d.Message, tc.says) {
				t.Fatalf("got %q, want line %d saying %q", d, tc.line, tc.says)
			}
			t.Logf("%s", d)
		})
	}
}

// A wrong signature is described in the author's terms, not the prelude's.
func TestWrongSignature(t *testing.T) {
	k := kit.New(t)
	con, src := readFunction(t, rating)
	bad := strings.Replace(string(src), "func evaluate(in Value, ctx Context) Value", "func evaluate(in float64, ctx Context) Value", 1)
	r, err := k.Compiler.Compile(k.Ctx, con, []byte(bad))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Summary(), "must have exactly this signature") {
		t.Fatalf("got:\n%s", r.Summary())
	}
	t.Logf("\n%s", r.Summary())
}

// Returning the wrong type stops the function with a reason a person can read.
func TestWrongOutputType(t *testing.T) {
	k := kit.New(t)
	con, src := readFunction(t, rating)
	bad := strings.Replace(string(src), "return Null()", "return Integer(0)", 1)
	r, err := k.Compiler.Compile(k.Ctx, con, []byte(bad))
	if err != nil || !r.OK() {
		t.Fatalf("%v %s", err, r.Summary())
	}
	rep, err := cases.Run(k.Ctx, k.Load(t, r.WASM, con), []cases.Case{{
		Name:       "below zero flow",
		Input:      abi.Double(0.1),
		Attributes: map[string]cases.AttrValue{"Cr": {Double: ptr(1.0)}, "zero_flow": {Double: ptr(1.0)}, "exponent": {Double: ptr(1.0)}},
		WantError:  "the contract's output_type is DOUBLE",
	}})
	if err != nil || !rep.Passed() {
		t.Fatalf("%v\n%s", err, rep.Text())
	}
}

// A wrong accessor, or an accessor on a Null() attribute, stops the function
// with a reason instead of handing back a zero that looks like data. Double()
// still reads an INTEGER. NaN is an error, not an empty value.
func TestStrictAccessors(t *testing.T) {
	k := kit.New(t)
	con, src := readFunction(t, rating)
	con.Attributes[1].Required = false // zero_flow
	r, err := k.Compiler.Compile(k.Ctx, con, src)
	if err != nil || !r.OK() {
		t.Fatalf("%v %s", err, r.Summary())
	}
	all := map[string]cases.AttrValue{"Cr": {Double: ptr(1.0)}, "zero_flow": {Double: ptr(1.0)}, "exponent": {Double: ptr(1.0)}}
	noZeroFlow := map[string]cases.AttrValue{"Cr": {Double: ptr(1.0)}, "exponent": {Double: ptr(1.0)}}
	nan := map[string]cases.AttrValue{"Cr": {Double: ptr(0.0)}, "zero_flow": {Double: ptr(1.0)}, "exponent": {Double: ptr(-1.0)}}
	rep, err := cases.Run(k.Ctx, k.Load(t, r.WASM, con), []cases.Case{
		{Name: "optional attribute not set", Input: abi.Double(3), Attributes: noZeroFlow, WantError: "Double() called on Null(); check Null() first"},
		{Name: "wrong accessor", Input: abi.String("3"), Attributes: all, WantError: "Double() called on a value of type STRING"},
		{Name: "integer read as double", Input: abi.Integer(3), Attributes: all, Want: abi.Double(2)},
		{Name: "NaN", Input: abi.Double(1), Attributes: nan, WantError: "NaN or Inf"},
	})
	if err != nil || !rep.Passed() {
		t.Fatalf("%v\n%s", err, rep.Text())
	}
}

func ptr[T any](v T) *T { return &v }

// An identical second compile is served from the cache.
func TestCompileCache(t *testing.T) {
	dir := t.TempDir()
	c, err := compile.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	k := kit.New(t)
	con, src := readFunction(t, rating)
	first, err := c.Compile(k.Ctx, con, src)
	if err != nil || !first.OK() || first.Cached {
		t.Fatalf("first: %+v %v", first, err)
	}
	second, err := c.Compile(k.Ctx, con, src)
	if err != nil || !second.OK() || !second.Cached || second.Hash != first.Hash {
		t.Fatalf("second: cached=%v hash %s vs %s, %v", second.Cached, second.Hash, first.Hash, err)
	}
}

// 2.3: every gallery function compiles and passes its saved tests.
func TestGallery(t *testing.T) {
	k := kit.New(t)
	dirs, err := filepath.Glob("gallery/*/contract.json")
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no gallery functions: %v", err)
	}
	for _, c := range dirs {
		dir := filepath.Dir(c)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			m := k.LoadDir(t, dir)
			cs, err := cases.Read(filepath.Join(dir, "tests.json"))
			if err != nil {
				t.Fatal(err)
			}
			rep, err := cases.Run(k.Ctx, m, cs)
			if err != nil {
				t.Fatal(err)
			}
			if !rep.Passed() {
				t.Fatalf("\n%s", rep.Text())
			}
			t.Logf("%s", strings.SplitN(rep.Text(), "\n", 2)[0])
		})
	}
}

func readFunction(t *testing.T, dir string) (contract.Contract, []byte) {
	t.Helper()
	con, err := contract.Read(filepath.Join(dir, "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "evaluate.go"))
	if err != nil {
		t.Fatal(err)
	}
	return con, src
}
