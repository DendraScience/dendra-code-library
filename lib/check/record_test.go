package check

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

func recordChecker(t *testing.T) *Checker {
	t.Helper()
	pre, err := prelude.Render(contract.Contract{Type: ProfileRecord, OutputType: "DOUBLE"})
	if err != nil {
		t.Fatal(err)
	}
	k := New("evaluate.go", pre)
	k.Profile = ProfileRecord
	return k
}

func TestRecordRefusals(t *testing.T) {
	body := "func evaluate(in Value, ctx Context) Value {\n%s\n\treturn in\n}\n"
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"for", "package main\nfunc evaluate(in Value, ctx Context) Value {\n\tfor {\n\t\tbreak\n\t}\n\treturn in\n}\n", msgFor},
		{"range", "package main\nfunc evaluate(in Value, ctx Context) Value {\n\tfor range []int{1} {\n\t}\n\treturn in\n}\n", msgFor},
		{"goto", "package main\nfunc evaluate(in Value, ctx Context) Value {\n\tgoto done\ndone:\n\treturn in\n}\n", msgGoto},
		{"function literal", "package main\nfunc evaluate(in Value, ctx Context) Value {\n\t_ = func() {}\n\treturn in\n}\n", msgFuncLit},
		{"make", "package main\n" + strings.Replace(body, "%s", "\t_ = make([]int, 1)", 1), msgMake},
		{"append", "package main\n" + strings.Replace(body, "%s", "\t_ = append([]int{}, 1)", 1), msgAppend},
		{"slice type", "package main\n" + strings.Replace(body, "%s", "\tvar s []int\n\t_ = s", 1), msgSlice},
		{"slice literal", "package main\n" + strings.Replace(body, "%s", "\t_ = []int{1}", 1), msgSlice},
		{"map type", "package main\n" + strings.Replace(body, "%s", "\tvar m map[string]int\n\t_ = m", 1), msgMap},
		{"map literal", "package main\n" + strings.Replace(body, "%s", "\t_ = map[string]int{}", 1), msgMap},
		{"long array", "package main\n" + strings.Replace(body, "%s", "\tvar a [9]int\n\t_ = a", 1), msgArray},
		{"nested array", "package main\n" + strings.Replace(body, "%s", "\tvar a [3][3]int\n\t_ = a", 1), msgArray},
		{"ellipsis array", "package main\n" + strings.Replace(body, "%s", "\t_ = [...]int{1, 2, 3, 4, 5, 6, 7, 8, 9}", 1), msgArray},
		{"unproved array", "package main\n" + strings.Replace(body, "%s", "\tvar n int\n\tvar a [n]int\n\t_ = a", 1), msgArray},
		{"string concat", "package main\n" + strings.Replace(body, "%s", "\t_ = \"a\" + in.String()", 1), msgConcat},
		{"string assign", "package main\n" + strings.Replace(body, "%s", "\ts := \"a\"\n\ts += \"b\"\n\t_ = s", 1), msgConcat},
		{"function value", "package main\nimport \"math\"\n" + strings.Replace(body, "%s", "\tf := math.Abs\n\t_ = f(1)", 1), msgFuncValue},
		{"function type", "package main\n" + strings.Replace(body, "%s", "\tvar f func(float64) float64\n\t_ = f", 1), msgFuncValue},
		{"interface", "package main\ntype box interface{ N() int }\n" + strings.Replace(body, "%s", "\tvar b box\n\t_ = b.N()", 1), "interface"},
		{"calls itself", "package main\nfunc evaluate(in Value, ctx Context) Value {\n\treturn evaluate(in, ctx)\n}\n", "calls itself"},
		{"calls back", "package main\nfunc evaluate(in Value, ctx Context) Value {\n\treturn helper(in, ctx)\n}\nfunc helper(in Value, ctx Context) Value {\n\treturn evaluate(in, ctx)\n}\n", "calls back"},
	}
	k := recordChecker(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := []byte(c.src)
			fromCheck := CheckSource(ProfileRecord, "evaluate.go", src)
			fromBrowser := k.Check(src)
			fromRules := k.Rules(src)
			if !hasMessage(fromBrowser, c.want) {
				t.Errorf("checker: got %+v", fromBrowser)
			}
			if !hasMessage(fromRules, c.want) {
				t.Errorf("rules: got %+v", fromRules)
			}
			// Typed rules are not visible to the parse-only check. The ones
			// that are syntactic must be, so a caller that never typechecks
			// still refuses them.
			syntactic := map[string]bool{
				"for": true, "range": true, "goto": true, "function literal": true,
				"make": true, "append": true, "slice type": true, "slice literal": true,
				"map type": true, "map literal": true, "long array": true,
			}
			if syntactic[c.name] && !hasMessage(fromCheck, c.want) {
				t.Errorf("CheckSource: got %+v", fromCheck)
			}
		})
	}
}

func TestRecordAllowsStraightLine(t *testing.T) {
	src := []byte(`package main
import "math"

func evaluate(in Value, ctx Context) Value {
	if in.Null() {
		return Null()
	}
	var coeffs [4]float64
	coeffs[0] = in.Double()
	n := coeffs[0] + math.Pow(in.Double(), 2)
	switch {
	case n < 0:
		return Invalid()
	default:
		return Double(helper(n))
	}
}

func helper(n float64) float64 { return n }
`)
	k := recordChecker(t)
	if d := k.Check(src); len(d) != 0 {
		t.Fatalf("%+v", d)
	}
	if d := k.Rules(src); len(d) != 0 {
		t.Fatalf("rules: %+v", d)
	}
}

func TestOtherProfileKeepsLoops(t *testing.T) {
	src := []byte("package main\nfunc transform(in Row, ctx Context) (Row, bool) {\n\tfor {\n\t}\n}\n")
	if d := CheckSource("payload_transform", "transform.go", src); hasMessage(d, "for is not allowed") {
		t.Fatalf("payload_transform refused a loop: %+v", d)
	}
	pre, err := prelude.Render(contract.Contract{Type: "payload_transform"})
	if err != nil {
		t.Fatal(err)
	}
	k := New("transform.go", pre)
	k.Profile = "payload_transform"
	if d := k.Check(src); hasMessage(d, "for is not allowed") {
		t.Fatalf("checker: %+v", d)
	}
}

func TestRecordCallBackThroughPrelude(t *testing.T) {
	src := []byte("package main\nvar depth int\nfunc evaluate(in Value, ctx Context) Value {\n\tif depth < 40 {\n\t\tdepth++\n\t\texportEvaluate()\n\t\texportEvaluate()\n\t\tdepth--\n\t}\n\treturn in\n}\n")
	k := recordChecker(t)
	d := k.Rules(src)
	if !hasMessage(d, "calls back into evaluate") {
		t.Fatalf("got %+v", d)
	}
	if d[0].Line != 6 {
		t.Fatalf("reported on line %d, want the author's call on line 6", d[0].Line)
	}
}

func TestRecordFanOutIsBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("package main\nfunc h0(x float64) float64 {\n\treturn x + 1\n}\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&b, "func h%d(x float64) float64 {\n\treturn h%d(x) + h%d(x)\n}\n", i, i-1, i-1)
	}
	b.WriteString("func evaluate(in Value, ctx Context) Value {\n\treturn Double(h40(in.Double()))\n}\n")
	k := recordChecker(t)
	if d := k.Rules([]byte(b.String())); !hasMessage(d, "steps per value") {
		t.Fatalf("got %+v", d)
	}
}

func TestRecordGenericRecursion(t *testing.T) {
	src := []byte("package main\nfunc g[T float64](x T) T {\n\treturn g(x)\n}\nfunc evaluate(in Value, ctx Context) Value {\n\treturn Double(g(in.Double()))\n}\n")
	k := recordChecker(t)
	if d := k.Rules(src); !hasMessage(d, "calls itself") {
		t.Fatalf("got %+v", d)
	}
}

// The densest straight-line file the source cap allows (compile.MaxSource,
// 64 KiB) is about one AST node per byte. It must stay under the step
// limit, so only fan-out through helpers reaches it.
func TestRecordLargestStraightLinePasses(t *testing.T) {
	head := "package main\nfunc evaluate(in Value, ctx Context) Value {\n\tb := in.Null()\n\tb = "
	tail := "b\n\tif b {\n\t\treturn Null()\n\t}\n\treturn in\n}\n"
	src := head + strings.Repeat("!", 64<<10-len(head)-len(tail)) + tail
	k := recordChecker(t)
	if d := k.Rules([]byte(src)); len(d) != 0 {
		t.Fatalf("%+v", d)
	}
}
