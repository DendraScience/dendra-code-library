// Demo 5.1: the test harness, with hand-written scripts.
package tests_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/harness"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/kit"
)

var scripted = []string{"rh-max", "rating-curve", "range-finder"}

func gallery(name string) string { return filepath.Join("..", "2-authoring", "gallery", name) }

func TestHandWrittenScripts(t *testing.T) {
	k := kit.New(t)
	for _, name := range scripted {
		t.Run(name, func(t *testing.T) {
			fn := k.LoadDir(t, gallery(name))
			script := loadScript(t, k, filepath.Join("scripts", name, "tests.go"))
			rep, err := harness.Run(k.Ctx, fn, script)
			if err != nil {
				t.Fatal(err)
			}
			if !rep.Passed() {
				t.Fatalf("\n%s", rep.Text())
			}
			t.Logf("\n%s", rep.Text())
		})
	}
}

// A broken function gives a report a person can act on without reading the
// harness code.
func TestBrokenFunctionReport(t *testing.T) {
	k := kit.New(t)
	fn := mutant(t, k, Mutant{Function: "rh-max", Replace: "return Double(100)", With: "return Double(108)"})
	rep, err := harness.Run(k.Ctx, fn, loadScript(t, k, "scripts/rh-max/tests.go"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Passed() {
		t.Fatal("the broken function passed")
	}
	text := rep.Text()
	for _, want := range []string{"FAIL clamps at 100", "want   100 (DOUBLE)", "got    108 (DOUBLE)", "FAIL never above 100", "broke at input 100.5 (DOUBLE)"} {
		if !strings.Contains(text, want) {
			t.Errorf("report is missing %q", want)
		}
	}
	t.Logf("report for rh-max clamping to 108 instead of 100:\n%s", text)
}

// A script that names an attribute the function does not have says so.
func TestUnknownAttribute(t *testing.T) {
	k := kit.New(t)
	fn := k.LoadDir(t, gallery("range-finder"))
	src := `package main

func tests(t *T) {
	t.Example("typo in the name", Double(1)).Attr("hieght", Double(3)).Want(Double(2))
}
`
	rep, err := harness.Run(k.Ctx, fn, compileScript(t, k, []byte(src)))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Passed() || !strings.Contains(rep.Text(), `the function has no attribute "hieght"`) {
		t.Fatalf("\n%s", rep.Text())
	}
}

// TestNullInput: the pipeline never calls a record function without a
// sample, so a script that tests a Null() input is told so instead of
// judging the function on a call that can't happen.
func TestNullInput(t *testing.T) {
	k := kit.New(t)
	fn := k.LoadDir(t, gallery("range-finder"))
	src := `package main

func tests(t *T) {
	t.Example("missing in, missing out", Null()).Attr("height", Double(3)).WantNull()
	t.Property("missing stays missing", Values(Double(1), Null()), func(in, out Value) bool {
		return true
	}).Attr("height", Double(3))
}
`
	rep, err := harness.Run(k.Ctx, fn, compileScript(t, k, []byte(src)))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rep.Results {
		if r.Pass || !strings.Contains(r.Detail, "never called without a sample") {
			t.Fatalf("\n%s", rep.Text())
		}
	}
}

// Score is how many hand-made broken copies a script catches.
type Score struct {
	Caught, Made int
	Survivors    []string
	FalseAlarm   bool
	Report       string // the correct function's report, when it failed
}

// Mutant is one hand-made broken copy of a gallery function.
type Mutant struct {
	Function string `json:"function"`
	Name     string `json:"name"`
	Replace  string `json:"replace"`
	With     string `json:"with"`
}

func readMutants(t testing.TB) []Mutant {
	var ms []Mutant
	kit.ReadJSON(t, "mutants.json", &ms)
	return ms
}

func TestHandWrittenScriptsCatchMutants(t *testing.T) {
	k := kit.New(t)
	ms := readMutants(t)
	var table strings.Builder
	table.WriteString("\n| Function | Broken copies caught | False alarm | Survivors |\n| --- | --- | --- | --- |\n")
	for _, name := range scripted {
		script := loadScript(t, k, filepath.Join("scripts", name, "tests.go"))
		s := score(t, k, name, script, ms)
		fmt.Fprintf(&table, "| %s | %d of %d | %v | %s |\n", name, s.Caught, s.Made, s.FalseAlarm, strings.Join(s.Survivors, ", "))
		if s.FalseAlarm {
			t.Errorf("%s: the hand-written script fails the correct function", name)
		}
	}
	t.Log(table.String())
}

func score(t *testing.T, k *kit.Kit, name string, script *host.Module, ms []Mutant) Score {
	t.Helper()
	s, err := scoreScript(t, k, name, script, ms)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// scoreScript runs a script against the correct function and each broken
// copy of it. A script the harness cannot run is an error, not a score.
func scoreScript(t *testing.T, k *kit.Kit, name string, script *host.Module, ms []Mutant) (Score, error) {
	t.Helper()
	var s Score
	rep, err := harness.Run(k.Ctx, k.LoadDir(t, gallery(name)), script)
	if err != nil {
		return s, err
	}
	s.FalseAlarm = !rep.Passed()
	if s.FalseAlarm {
		s.Report = rep.Text()
	}
	for _, m := range ms {
		if m.Function != name {
			continue
		}
		s.Made++
		rep, err := harness.Run(k.Ctx, mutant(t, k, m), script)
		if err != nil {
			return s, err
		}
		if rep.Passed() {
			s.Survivors = append(s.Survivors, m.Name)
		} else {
			s.Caught++
		}
	}
	return s, nil
}

func mutant(t testing.TB, k *kit.Kit, m Mutant) *host.Module {
	t.Helper()
	dir := gallery(m.Function)
	con, err := contract.Read(filepath.Join(dir, "contract.json"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(dir, "evaluate.go"))
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(src), m.Replace, m.With, 1)
	if broken == string(src) {
		t.Fatalf("mutant %q of %s did not apply", m.Name, m.Function)
	}
	r, err := k.Compiler.Compile(k.Ctx, con, []byte(broken))
	if err != nil || !r.OK() {
		t.Fatalf("mutant %q: %v %s", m.Name, err, r.Summary())
	}
	return k.Load(t, r.WASM, con)
}

func loadScript(t testing.TB, k *kit.Kit, path string) *host.Module {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return compileScript(t, k, src)
}

func compileScript(t testing.TB, k *kit.Kit, src []byte) *host.Module {
	t.Helper()
	r, err := k.Compiler.Compile(k.Ctx, harness.Contract, src)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK() {
		t.Fatalf("script does not compile:\n%s", r.Summary())
	}
	return k.Load(t, r.WASM, harness.Contract)
}
