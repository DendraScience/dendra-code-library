// Demo 4.2 and 4.3: proposals from a Python snippet or a prompt, against a
// scripted model. Demo 4.4 (live models) is in eval_test.go.
package library_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/generate"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/library"
	"github.com/dendrascience/dendra-code-library/lib/pipeline"
)

// expect is a scripted case's expect.json.
type expect struct {
	Kind     generate.Kind         `json:"kind"`
	Rounds   int                   `json:"rounds"`
	Passed   bool                  `json:"passed"`
	Setting  *generate.UnitSetting `json:"setting"`
	Fields   []string              `json:"fields"`
	Reason   string                `json:"reason"`
	Notes    []string              `json:"notes"`
	Feedback []string              `json:"feedback"`
}

func newGenerator(t testing.TB, k *kit.Kit, m *generate.Scripted) *generate.Generator {
	return &generate.Generator{
		Model: m,
		Lib:   &library.Library{Root: t.TempDir(), Compiler: k.Compiler, Host: k.Host},
		Units: k.Units,
	}
}

func TestScripted(t *testing.T) {
	k := kit.New(t)
	dirs, err := filepath.Glob("testdata/scripted/*")
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no scripted cases: %v", err)
	}
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			req, m, err := generate.LoadScripted(dir)
			if err != nil {
				t.Fatal(err)
			}
			var want expect
			kit.ReadJSON(t, filepath.Join(dir, "expect.json"), &want)
			g := newGenerator(t, k, m)
			g.Script = len(m.Replies["script"]) > 0
			p, err := g.Generate(k.Ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("\n%s", p.Text())
			check(t, p, want)
			independent(t, m, p)
		})
	}
}

func check(t *testing.T, p *generate.Proposal, want expect) {
	t.Helper()
	if p.Kind != want.Kind {
		t.Fatalf("kind %s, want %s", p.Kind, want.Kind)
	}
	if want.Rounds != 0 && p.Rounds != want.Rounds {
		t.Errorf("rounds %d, want %d", p.Rounds, want.Rounds)
	}
	if p.Kind == generate.KindFunction && p.Report.Passed() != want.Passed {
		t.Errorf("tests passed %v, want %v:\n%s", p.Report.Passed(), want.Passed, p.Report.Text())
	}
	if want.Setting != nil && (p.Setting == nil || *p.Setting != *want.Setting) {
		t.Errorf("setting %+v, want %+v", p.Setting, want.Setting)
	}
	if want.Fields != nil && strings.Join(p.Fields, ",") != strings.Join(want.Fields, ",") {
		t.Errorf("fields %v, want %v", p.Fields, want.Fields)
	}
	if !strings.Contains(p.Reason, want.Reason) {
		t.Errorf("reason %q does not mention %q", p.Reason, want.Reason)
	}
	notes := strings.Join(p.Notes, "\n")
	for _, n := range want.Notes {
		if !strings.Contains(notes, n) {
			t.Errorf("notes are missing %q:\n%s", n, notes)
		}
	}
	feedback := strings.Join(p.Feedback, "\n")
	for _, f := range want.Feedback {
		if !strings.Contains(feedback, f) {
			t.Errorf("feedback to the model is missing %q:\n%s", f, feedback)
		}
	}
	if len(want.Feedback) == 0 && feedback != "" {
		t.Errorf("unexpected feedback to the model:\n%s", feedback)
	}
}

// The tests and script steps never see the generated code, and the code
// step never sees the drafted tests.
func independent(t *testing.T, m *generate.Scripted, p *generate.Proposal) {
	t.Helper()
	if p.Kind != generate.KindFunction {
		return
	}
	for _, seen := range m.Seen {
		prompt := seen.System + seen.User
		switch seen.Step {
		case "tests", "script":
			if strings.Contains(prompt, "func evaluate(in Value, ctx Context) Value {") {
				t.Errorf("the %s step was shown the function's code", seen.Step)
			}
		case "code":
			if strings.Contains(prompt, `"from_snippet"`) || strings.Contains(prompt, `"want"`) {
				t.Errorf("the code step was shown the drafted tests")
			}
		}
	}
}

// The whole journey: a snippet becomes a saved, published revision, and the
// demo 1.1 pipeline runs it over demo 1's records with the same results as
// the hand-written function.
func TestSnippetToDatapoints(t *testing.T) {
	k := kit.New(t)
	req, m, err := generate.LoadScripted("testdata/scripted/snippet-air-temp")
	if err != nil {
		t.Fatal(err)
	}
	g := newGenerator(t, k, m)
	p, err := g.Generate(k.Ctx, req)
	if err != nil || !p.Compiled() || !p.Report.Passed() {
		t.Fatalf("proposal: %v\n%s", err, p.Text())
	}
	lib := g.Lib
	if err := lib.New("air-temp", abi.ProfileRecordEvaluate); err != nil {
		t.Fatal(err)
	}
	if err := lib.WriteDraft("air-temp", p.Files); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lib.Save(k.Ctx, "air-temp", "generated"); err != nil {
		t.Fatal(err)
	}
	if _, rep, err := lib.Publish(k.Ctx, "air-temp", 0); err != nil {
		t.Fatalf("%v\n%s", err, rep.Text())
	}
	mod, files, err := lib.Published(k.Ctx, "air-temp")
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close(k.Ctx)
	if files.Origin == nil || files.Origin.Kind != "snippet" || !strings.Contains(files.Origin.Text, "corrected_air_temp") {
		t.Errorf("origin not kept with the revision: %+v", files.Origin)
	}

	fn, err := mod.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	runDemo1(t, k, &pipeline.Function{
		Call: fn, InputUnit: mod.Contract.InputUnitName, OutputUnit: mod.Contract.OutputUnitName,
		Attributes: map[string]host.Attribute{"offset": host.DoubleAttr(0.5)},
	})
}

// runDemo1 runs demo 1.1's fixture and compares with its expected output.
func runDemo1(t *testing.T, k *kit.Kit, fn *pipeline.Function) {
	t.Helper()
	dir := filepath.Join("..", "1-pipeline", "testdata")
	var cfg pipeline.Config
	var records []pipeline.Record
	var want struct {
		Datapoints []struct {
			Time   int64                `json:"time"`
			Values map[string]abi.Value `json:"values"`
		} `json:"datapoints"`
		Errors []struct {
			Time   int64  `json:"time"`
			Output string `json:"output"`
		} `json:"errors"`
	}
	kit.ReadJSON(t, filepath.Join(dir, "config.json"), &cfg)
	kit.ReadJSON(t, filepath.Join(dir, "records.json"), &records)
	kit.ReadJSON(t, filepath.Join(dir, "expected.json"), &want)
	table := pipeline.TableOf(records)
	plan := pipeline.NewPlan(cfg, table.Fields, fn, k.Units)
	if p := plan.Problems(); len(p) > 0 {
		t.Fatalf("planning problems: %+v", p)
	}
	outputs := plan.Outputs()
	dst := make([]abi.Value, len(outputs))
	page := plan.NewPage()
	for i, row := range table.Rows {
		plan.Datapoint(row, dst, page)
		for j, name := range outputs {
			if !dst[j].Equal(want.Datapoints[i].Values[name], 1e-9) {
				t.Errorf("record %d %s: got %s, want %s", i+1, name, dst[j].Text(), want.Datapoints[i].Values[name].Text())
			}
		}
	}
	errs := page.Errors
	if len(errs) != len(want.Errors) {
		t.Fatalf("errors %+v, want %d", errs, len(want.Errors))
	}
	t.Logf("%d records → datapoints match demo 1.1's expected output; %d field errors where the sensor failed", len(table.Rows), len(errs))
}

// The generator enforces its own limits, so whatever serves it inherits them.
func TestLimits(t *testing.T) {
	k := kit.New(t)
	load := func(t *testing.T, name string) (generate.Request, *generate.Generator) {
		req, m, err := generate.LoadScripted(filepath.Join("testdata/scripted", name))
		if err != nil {
			t.Fatal(err)
		}
		return req, newGenerator(t, k, m)
	}

	t.Run("rounds", func(t *testing.T) {
		req, g := load(t, "snippet-compile-fix")
		g.Limits.Rounds = 1
		p, err := g.Generate(k.Ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if p.Rounds != 1 || p.Compiled() {
			t.Fatalf("rounds %d, compiled %v; want 1 round and the compile error left for the user", p.Rounds, p.Compiled())
		}
		if !strings.Contains(p.Report.Text(), "does not compile") {
			t.Errorf("report:\n%s", p.Report.Text())
		}
	})

	t.Run("tokens", func(t *testing.T) {
		req, g := load(t, "snippet-rating-curve")
		g.Limits.Tokens = 1
		p, err := g.Generate(k.Ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		var le *generate.LimitError
		if !errors.As(p.Stopped, &le) || le.Limit != "token" || len(p.Calls) != 1 {
			t.Fatalf("stopped %v after %d calls; want the token limit after the plan call", p.Stopped, len(p.Calls))
		}
		t.Log(p.Stopped)
	})

	t.Run("wall time", func(t *testing.T) {
		req, g := load(t, "snippet-rating-curve")
		g.Limits.Wall = 1
		_, err := g.Generate(k.Ctx, req)
		var le *generate.LimitError
		if !errors.As(err, &le) || le.Limit != "wall time" {
			t.Fatalf("err %v, want the wall-time limit", err)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		req, g := load(t, "snippet-rating-curve")
		ctx, cancel := context.WithCancel(k.Ctx)
		cancel()
		if _, err := g.Generate(ctx, req); !errors.Is(err, context.Canceled) {
			t.Fatalf("err %v, want context.Canceled", err)
		}
	})
}
