// Demo 4.4: how good are real models? Each spec is generated live and scored
// against hand-written reference tests, never the model's own.
//
// Skipped unless LLM_LIVE=1. Reads LLM_BASE_URL, LLM_API_KEY, LLM_MODEL from
// the environment or from the file named by LLM_ENV_FILE (default
// ../../../dendra-agent/.env). EVAL_OUT names a file for the results table.
package library_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/fantasy"

	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/generate"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/library"
	"github.com/dendrascience/dendra-code-library/lib/units"
)

type evalExpect struct {
	Kind    generate.Kind `json:"kind"`
	Setting *struct {
		InputUnit      string `json:"input_unit"`
		DatastreamUnit string `json:"datastream_unit"`
	} `json:"setting"`
	Fields []string `json:"fields"`
}

type evalCase struct {
	Group   string // "snippet" or "prompt"
	Name    string // spec folder
	Variant string // snippet.py, snippet-doctest.py, prompt.txt
	Req     generate.Request
	Want    evalExpect
	Ref     []cases.Case
}

type outcome struct {
	evalCase
	Got       generate.Kind
	KindOK    bool
	Compiled  bool
	RefPassed int
	RefTotal  int
	Rounds    int
	Tokens    int64
	Elapsed   time.Duration
	Problem   string
	Proposal  string
}

// liveModel connects to the LLM_* endpoint, or skips the test.
func liveModel(t *testing.T, ctx context.Context) fantasy.LanguageModel {
	t.Helper()
	if os.Getenv("LLM_LIVE") != "1" {
		t.Skip("set LLM_LIVE=1 to run against a live model")
	}
	path := os.Getenv("LLM_ENV_FILE")
	if path == "" {
		path = filepath.Join("..", "..", "..", "dendra-agent", ".env")
	}
	if err := generate.LoadEnvFile(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	cfg, err := generate.LiveFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	m, err := cfg.LanguageModel(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func loadEvalCases(t *testing.T) []evalCase {
	var out []evalCase
	for _, group := range []struct{ dir, name string }{{"testdata/specs", "snippet"}, {"testdata/prompts", "prompt"}} {
		dirs, _ := filepath.Glob(filepath.Join(group.dir, "*"))
		for _, dir := range dirs {
			var want evalExpect
			kit.ReadJSON(t, filepath.Join(dir, "expect.json"), &want)
			var ref []cases.Case
			if _, err := os.Stat(filepath.Join(dir, "reference.json")); err == nil {
				kit.ReadJSON(t, filepath.Join(dir, "reference.json"), &ref)
			}
			for _, variant := range []string{"snippet.py", "snippet-doctest.py", "prompt.txt"} {
				b, err := os.ReadFile(filepath.Join(dir, variant))
				if err != nil {
					continue
				}
				c := evalCase{Group: group.name, Name: filepath.Base(dir), Variant: variant, Want: want, Ref: ref}
				if variant == "prompt.txt" {
					c.Req.Prompt = strings.TrimSpace(string(b))
				} else {
					c.Req.Snippet = string(b)
				}
				out = append(out, c)
			}
		}
	}
	return out
}

func TestLiveEval(t *testing.T) {
	k := kit.New(t)
	model := liveModel(t, k.Ctx)
	all := loadEvalCases(t)
	results := make([]outcome, len(all))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 2) // Jetstream rate-limits bursts
	for i, c := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			g := &generate.Generator{
				Model: model,
				Lib:   &library.Library{Root: t.TempDir(), Compiler: k.Compiler, Host: k.Host},
				Units: k.Units,
			}
			results[i] = score(k, g, c)
		}()
	}
	wg.Wait()
	table := evalTable(model.Provider()+"/"+model.Model(), results)
	t.Log("\n" + table)
	if out := os.Getenv("EVAL_OUT"); out != "" {
		var details strings.Builder
		for _, r := range results {
			fmt.Fprintf(&details, "\n### %s / %s\n\n", r.Name, r.Variant)
			if r.Problem != "" {
				fmt.Fprintf(&details, "Problem: %s\n\n", r.Problem)
			}
			fmt.Fprintf(&details, "```text\n%s```\n", r.Proposal)
		}
		if err := os.WriteFile(out, []byte(table+"\n## Proposals\n"+details.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func score(k *kit.Kit, g *generate.Generator, c evalCase) outcome {
	o := outcome{evalCase: c, RefTotal: len(c.Ref)}
	p, err := g.Generate(k.Ctx, c.Req)
	if p != nil {
		o.Got, o.Rounds, o.Tokens, o.Elapsed = p.Kind, p.Rounds, p.Tokens, p.Elapsed
		o.Proposal = p.Text()
	}
	if err != nil {
		o.Problem = err.Error()
		return o
	}
	if p.Stopped != nil {
		o.Problem = p.Stopped.Error()
	}
	o.KindOK = p.Kind == c.Want.Kind
	switch {
	case !o.KindOK:
	case c.Want.Setting != nil:
		o.KindOK = p.Setting != nil && sameUnit(k.Units, p.Setting.InputUnit, c.Want.Setting.InputUnit) && sameUnit(k.Units, p.Setting.DatastreamUnit, c.Want.Setting.DatastreamUnit)
	case c.Want.Fields != nil:
		o.KindOK = strings.Join(p.Fields, ",") == strings.Join(c.Want.Fields, ",")
	}
	if p.Kind != generate.KindFunction || !p.Compiled() || len(c.Ref) == 0 {
		return o
	}
	o.Compiled = true
	m, err := k.Host.Load(k.Ctx, p.Report.WASM, p.Files.Contract)
	if err != nil {
		o.Problem = err.Error()
		return o
	}
	defer m.Close(k.Ctx)
	var ref []cases.Case
	var notes []string
	for _, rc := range c.Ref {
		ac, n := adapt(rc, p.Files.Contract, k.Units, c.Group == "prompt")
		ref = append(ref, ac)
		notes = append(notes, n...)
	}
	rep, err := cases.Run(k.Ctx, m, ref)
	if err != nil {
		o.Problem = err.Error()
		return o
	}
	o.RefPassed = len(rep.Results) - rep.Failed()
	o.Proposal += "\nReference tests: " + rep.Text()
	for _, n := range notes {
		o.Proposal += "Reference note: " + n + "\n"
	}
	return o
}

func sameUnit(u *units.Units, a, b string) bool {
	ca, err1 := u.Canonical(a)
	cb, err2 := u.Canonical(b)
	return err1 == nil && err2 == nil && ca == cb
}

// adapt fits a reference test to the contract the model chose. The reference
// says what the function does, not how its attributes are encoded: a height
// of 3.5 m is given as a plain number to a double_value attribute, and in the
// contract's unit to a value_with_unit one. For prompts, where the model
// names the attributes, a name that contains (or is contained in) exactly one
// contract name matches it.
func adapt(c cases.Case, con contract.Contract, u *units.Units, loose bool) (cases.Case, []string) {
	out := c
	out.Attributes = map[string]cases.AttrValue{}
	var notes []string
	for name, v := range c.Attributes {
		decl, ok := findAttr(con, name, loose)
		if !ok {
			out.Attributes[name] = v
			continue
		}
		if decl.Name != name {
			notes = append(notes, fmt.Sprintf("%s: reference attribute %s matched the contract's %s", c.Name, name, decl.Name))
		}
		num := v.Double
		if v.Value != nil {
			num = v.Value
		}
		switch {
		case decl.Type == "double_value" && num != nil:
			out.Attributes[decl.Name] = cases.AttrValue{Double: num}
		case decl.Type == "value_with_unit" && num != nil:
			val := *num
			if v.Unit != "" && v.Unit != decl.UnitName {
				conv, err := u.Converter(v.Unit, decl.UnitName)
				if err == nil {
					val, _ = conv.Convert(val)
				}
			}
			out.Attributes[decl.Name] = cases.AttrValue{Value: &val, Unit: decl.UnitName}
		default:
			out.Attributes[decl.Name] = v
		}
	}
	return out, notes
}

func findAttr(con contract.Contract, name string, loose bool) (contract.Attribute, bool) {
	for _, a := range con.Attributes {
		if a.Name == name {
			return a, true
		}
	}
	for _, a := range con.Attributes {
		if strings.EqualFold(a.Name, name) {
			return a, true
		}
	}
	if !loose {
		return contract.Attribute{}, false
	}
	var found []contract.Attribute
	for _, a := range con.Attributes {
		an, n := strings.ToLower(a.Name), strings.ToLower(name)
		if strings.Contains(an, n) || strings.Contains(n, an) {
			found = append(found, a)
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	return contract.Attribute{}, false
}

func evalTable(model string, rs []outcome) string {
	sort.SliceStable(rs, func(i, j int) bool {
		if rs[i].Group != rs[j].Group {
			return rs[i].Group > rs[j].Group
		}
		return rs[i].Name+rs[i].Variant < rs[j].Name+rs[j].Variant
	})
	var b strings.Builder
	fmt.Fprintf(&b, "Model: %s\n\n", model)
	b.WriteString("| Case | Input | Wanted | Got | Answer right | Compiled | Reference tests | Rounds | Tokens | Time | Problem |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	type total struct {
		n, kind, fns, compiled, refFull, rounds int
		tokens                                  int64
		elapsed                                 time.Duration
	}
	totals := map[string]*total{"snippet": {}, "prompt": {}}
	for _, r := range rs {
		tt := totals[r.Group]
		tt.n++
		tt.tokens += r.Tokens
		tt.elapsed += r.Elapsed
		ref := "–"
		if r.Want.Kind == generate.KindFunction {
			tt.fns++
			tt.rounds += r.Rounds
			ref = fmt.Sprintf("%d / %d", r.RefPassed, r.RefTotal)
			if r.Compiled {
				tt.compiled++
			}
			if r.Compiled && r.RefPassed == r.RefTotal {
				tt.refFull++
			}
		}
		if r.KindOK {
			tt.kind++
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s | %d | %d | %s | %s |\n",
			r.Name, r.Variant, r.Want.Kind, r.Got, yes(r.KindOK), yes(r.Compiled || r.Want.Kind != generate.KindFunction), ref,
			r.Rounds, r.Tokens, r.Elapsed.Round(time.Second), strings.ReplaceAll(r.Problem, "|", "/"))
	}
	b.WriteString("\n| Group | Answer type right | Functions compiled | Functions passing every reference test | Mean code rounds | Tokens | Time |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, g := range []string{"snippet", "prompt"} {
		tt := totals[g]
		mean := 0.0
		if tt.fns > 0 {
			mean = float64(tt.rounds) / float64(tt.fns)
		}
		fmt.Fprintf(&b, "| %ss | %d / %d | %d / %d | %d / %d | %.1f | %d | %s |\n", g, tt.kind, tt.n, tt.compiled, tt.fns, tt.refFull, tt.fns, mean, tt.tokens, tt.elapsed.Round(time.Second))
	}
	return b.String()
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
