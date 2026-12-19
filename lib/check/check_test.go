package check

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

const gallery = "../../demos/2-authoring/gallery"

func load(t testing.TB, name string) (*Checker, []byte) {
	t.Helper()
	var c contract.Contract
	b, err := os.ReadFile(filepath.Join(gallery, name, "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	pre, err := prelude.Render(c)
	if err != nil {
		t.Fatal(err)
	}
	k := New(prelude.AuthorFile(c.Profile()), pre)
	k.Profile = c.Type
	for _, a := range c.Attributes {
		k.Attributes = append(k.Attributes, contract.AccessorName(a.Name))
	}
	src, err := os.ReadFile(filepath.Join(gallery, name, "evaluate.go"))
	if err != nil {
		t.Fatal(err)
	}
	return k, src
}

// Every gallery function checks clean: the browser agrees with TinyGo.
func TestGalleryClean(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join(gallery, "*", "contract.json"))
	if len(dirs) == 0 {
		t.Fatal("no gallery")
	}
	for _, d := range dirs {
		name := filepath.Base(filepath.Dir(d))
		k, src := load(t, name)
		if d := k.Check(src); len(d) != 0 {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

func TestMistakes(t *testing.T) {
	k, src := load(t, "rating-curve")
	for _, c := range []struct{ name, from, to, want, orig string }{
		{"misspelled attribute", "a.Cr()", "a.CR()", "Did you mean Cr?", "but does have method Cr"},
		{"python power", "math.Pow(stage-a.ZeroFlow().Double(), a.Exponent().Double())", "(stage-a.ZeroFlow().Double()) ** a.Exponent().Double()", "no ** operator", "cannot indirect"},
		{"number returned as Value", "return Null()", "return 0.0", "return Double(…)", "as Value value in return statement"},
		{"import", `import "math"`, `import "strings"`, `import "strings" is not allowed`, ""},
		{"directive", "func evaluate", "//export evaluate\nfunc evaluate", "compiler directives", ""},
		{"wrong signature", "func evaluate(in Value, ctx Context) Value", "func evaluate(in float64, ctx Context) Value", "must have exactly this signature", ""},
		{"python colon", "if stage < a.ZeroFlow().Double() {", "if stage < a.ZeroFlow().Double():", "colon after if", "illegal label declaration"},
		{"None", "return Null()", "return None", "Null()", "undefined: None"},
	} {
		start := time.Now()
		d := k.Check([]byte(strings.Replace(string(src), c.from, c.to, 1)))
		i := slices.IndexFunc(d, func(x Diag) bool { return strings.Contains(x.Message, c.want) })
		if i < 0 {
			t.Errorf("%s: %+v", c.name, d)
			continue
		}
		if c.orig == "" && d[i].Original != "" {
			t.Errorf("%s: unexpected original %q", c.name, d[i].Original)
		}
		if c.orig != "" && !strings.Contains(d[i].Original, c.orig) {
			t.Errorf("%s: original %q, want %q", c.name, d[i].Original, c.orig)
		}
		t.Logf("%-24s %5s  %s", c.name, time.Since(start).Round(100*time.Microsecond), d[i])
	}
}

func names(ms []Member) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Name)
	}
	return out
}

func TestMembers(t *testing.T) {
	k, src := load(t, "rating-curve")
	// a is ctx.Attributes, so "a.Ex" completes from its type, not its text.
	ms := k.Members([]byte(strings.Replace(string(src), "stage := in.Double()", "stage := a.Ex", 1)), strings.Index(string(src), "stage := in.Double()")+len("stage := a.Ex"))
	if got := names(ms); !slices.Equal(got, []string{"Cr", "Exponent", "ZeroFlow"}) {
		t.Fatalf("a.: %v", got)
	}
	if !strings.Contains(ms[0].Doc, `attribute "Cr"`) {
		t.Errorf("Cr doc: %q", ms[0].Doc)
	}
	pos := strings.Index(string(src), "in.Double()") + len("in.")
	if got := names(k.Members(src, pos)); !slices.Contains(got, "Double") || !slices.Contains(got, "Null") {
		t.Errorf("in.: %v", got)
	}
	ctxSrc := strings.Replace(string(src), "a := ctx.Attributes", "a := ctx.Attributes\n\t_ = ctx.T", 1)
	pos = strings.Index(ctxSrc, "ctx.T") + len("ctx.T")
	if got := names(k.Members([]byte(ctxSrc), pos)); !slices.Equal(got, []string{"TimeUnixMilli", "Attributes"}) {
		t.Errorf("ctx.: %v", got)
	}
	pos = strings.Index(string(src), "math.Pow") + len("math.P")
	mm := k.Members(src, pos)
	i := slices.IndexFunc(mm, func(m Member) bool { return m.Name == "Pow" })
	if i < 0 || mm[i].Detail != "(x float64, y float64) float64" {
		t.Errorf("math.: %v", mm)
	}
}

func TestDeltaRangeTypes(t *testing.T) {
	c := contract.Contract{
		Type:       "record_evaluate",
		OutputType: "DOUBLE",
		Attributes: []contract.Attribute{
			{Name: "span", Type: "delta_with_unit", Required: true, UnitName: "meter"},
			{Name: "band", Type: "range_with_unit", Required: true, UnitName: "degree_Celsius"},
			{Name: "offset", Type: "delta_with_unit", UnitName: "meter"},
		},
	}
	pre, err := prelude.Render(c)
	if err != nil {
		t.Fatal(err)
	}
	k := New("evaluate.go", pre)
	k.Profile = ProfileRecord
	src := []byte(`package main

func evaluate(in Value, ctx Context) Value {
	span := ctx.Attributes.Span()
	band := ctx.Attributes.Band()
	sum := span.First().Double() + band.Second().Double()
	offset := ctx.Attributes.Offset()
	if !offset.Null() {
		sum += offset.First().Double()
	}
	return Double(sum)
}
`)
	if d := k.Check(src); len(d) != 0 {
		t.Fatalf("%+v", d)
	}
	// A Range is not a Value, so .Double() is not a method on it.
	bad := []byte("package main\n\nfunc evaluate(in Value, ctx Context) Value {\n\treturn ctx.Attributes.Band().Double()\n}\n")
	d := k.Check(bad)
	if len(d) == 0 || !strings.Contains(d[0].Message, "Double") {
		t.Fatalf("got %+v", d)
	}
	probe := []byte(strings.Replace(string(bad), "Band().Double()", "Band().F", 1))
	pos := strings.Index(string(probe), "Band().F") + len("Band().F")
	got := names(k.Members(probe, pos))
	if !slices.Equal(got, []string{"First", "Null", "Second"}) {
		t.Fatalf("band.: %v", got)
	}
}

func TestHover(t *testing.T) {
	k, src := load(t, "rating-curve")
	pos := strings.Index(string(src), "ZeroFlow()") + 2
	h := k.Hover(src, pos)
	if !strings.Contains(h, "func (Attributes).ZeroFlow() Value") || !strings.Contains(h, `attribute "zero_flow"`) {
		t.Errorf("hover: %q", h)
	}
}

func BenchmarkCheck(b *testing.B) {
	k, src := load(b, "rating-curve")
	for b.Loop() {
		k.Check(src)
	}
}
