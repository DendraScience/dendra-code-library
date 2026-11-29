// Demo 5.2: the generator writes the test script, without seeing the code,
// and the script is scored against the same hand-made broken copies as 5.1.
package tests_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/fantasy"

	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/generate"
	"github.com/dendrascience/dendra-code-library/lib/harness"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/library"
)

// genCase is one gallery function and what the generator is told about it.
type genCase struct {
	Function string
	Kind     string // "snippet" or "prompt"
	Source   string // file with the snippet or prompt
	Scripted string // canned replies for the offline run
}

const testdata = "../4-library/testdata"

var genCases = []genCase{
	{"rh-max", "prompt", testdata + "/prompts/humidity/prompt.txt", testdata + "/scripted/prompt-humidity"},
	{"rh-max", "snippet", testdata + "/specs/rh-max/snippet.py", ""},
	{"rating-curve", "snippet", testdata + "/specs/rating-curve/snippet.py", testdata + "/scripted/snippet-rating-curve"},
	{"range-finder", "prompt", testdata + "/prompts/range-finder/prompt.txt", testdata + "/scripted/prompt-range-finder"},
	{"range-finder", "snippet", testdata + "/specs/range-finder/snippet.py", ""},
}

func TestGeneratedScripts(t *testing.T) {
	k := kit.New(t)
	var table strings.Builder
	table.WriteString("\n| Function | From | Broken copies caught | False alarm | Survivors | Examples | Properties |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, c := range genCases {
		if c.Scripted == "" {
			continue
		}
		_, m, err := generate.LoadScripted(c.Scripted)
		if err != nil {
			t.Fatal(err)
		}
		row, err := runGenerated(t, k, m, c)
		if err != nil {
			t.Fatalf("%s from a %s: %v", c.Function, c.Kind, err)
		}
		table.WriteString(row.line())
		if row.FalseAlarm || row.Caught != row.Made {
			t.Errorf("%s: scripted script caught %d of %d (false alarm %v)", c.Function, row.Caught, row.Made, row.FalseAlarm)
		}
	}
	t.Log(table.String())
}

func TestGeneratedScriptsLive(t *testing.T) {
	if os.Getenv("LLM_LIVE") != "1" {
		t.Skip("set LLM_LIVE=1 to run against a live model")
	}
	k := kit.New(t)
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
	model, err := cfg.LanguageModel(k.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	runs := 1
	if n := os.Getenv("RUNS"); n != "" {
		fmt.Sscan(n, &runs)
	}
	var table, scripts strings.Builder
	fmt.Fprintf(&table, "\nModel: %s/%s\n\n| Function | From | Broken copies caught | False alarm | Survivors | Examples | Properties |\n| --- | --- | --- | --- | --- | --- | --- |\n", model.Provider(), model.Model())
	for _, c := range genCases {
		for i := 0; i < runs; i++ {
			row, err := runGenerated(t, k, model, c)
			if err != nil {
				fmt.Fprintf(&table, "| %s | %s | – | – | %s | | |\n", c.Function, c.Kind, strings.ReplaceAll(err.Error(), "\n", " "))
				continue
			}
			table.WriteString(row.line())
			fmt.Fprintf(&scripts, "\n### %s from a %s\n\n```go\n%s```\n", c.Function, c.Kind, row.Script)
		}
	}
	t.Log(table.String())
	if out := os.Getenv("EVAL_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(table.String()+"\n## Scripts\n"+scripts.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type genRow struct {
	genCase
	Score
	Examples, Properties int
	Script               []byte
}

func (r genRow) line() string {
	return fmt.Sprintf("| %s | %s | %d of %d | %v | %s | %d | %d |\n", r.Function, r.Kind, r.Caught, r.Made, r.FalseAlarm, strings.Join(r.Survivors, ", "), r.Examples, r.Properties)
}

// runGenerated asks the model for a test script from the snippet or prompt
// and the gallery function's contract, then scores it.
func runGenerated(t *testing.T, k *kit.Kit, model fantasy.LanguageModel, c genCase) (genRow, error) {
	t.Helper()
	row := genRow{genCase: c}
	text, err := os.ReadFile(c.Source)
	if err != nil {
		return row, err
	}
	con, err := contract.Read(filepath.Join(gallery(c.Function), "contract.json"))
	if err != nil {
		return row, err
	}
	g := &generate.Generator{
		Model: model,
		Lib:   &library.Library{Root: t.TempDir(), Compiler: k.Compiler, Host: k.Host},
		Units: k.Units,
	}
	script, _, err := g.RegenerateScript(k.Ctx, library.Files{
		Contract: con,
		Origin:   &library.Origin{Kind: c.Kind, Text: strings.TrimSpace(string(text))},
	})
	row.Script = script
	if err != nil {
		return row, err
	}
	r, err := k.Compiler.Compile(k.Ctx, harness.Contract, script)
	if err != nil {
		return row, err
	}
	if !r.OK() {
		return row, fmt.Errorf("script does not compile after the generator's rounds: %s", r.Summary())
	}
	sm := k.Load(t, r.WASM, harness.Contract)
	inst, err := sm.Instantiate(k.Ctx, nil)
	if err != nil {
		return row, err
	}
	declared, err := harness.Declared(inst)
	inst.Close()
	if err != nil {
		return row, err
	}
	for _, d := range declared {
		if d.Property {
			row.Properties++
		} else {
			row.Examples++
		}
	}
	row.Score, err = scoreScript(t, k, c.Function, sm, readMutants(t))
	return row, err
}
