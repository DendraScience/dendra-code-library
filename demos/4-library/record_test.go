package library_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/generate"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/library"
)

// TestRecordScripted re-records one scripted case from a live model, so the
// offline tests replay real replies after a request or prompt changes.
//
//	LLM_LIVE=1 RECORD=prompt-humidity go test -run TestRecordScripted ./demos/4-library
//
// It rewrites that folder's reply files and expect.json, and keeps its
// prompt.txt or snippet.py.
func TestRecordScripted(t *testing.T) {
	name := os.Getenv("RECORD")
	if name == "" {
		t.Skip("set RECORD to a folder under testdata/scripted")
	}
	k := kit.New(t)
	rec := &generate.Recorder{LanguageModel: liveModel(t, k.Ctx)}
	dir := filepath.Join("testdata", "scripted", name)
	req, _, err := generate.LoadScripted(dir)
	if err != nil {
		t.Fatal(err)
	}
	if req.Prompt == "" && req.Snippet == "" {
		t.Fatalf("%s has no prompt.txt or snippet.py", dir)
	}
	g := &generate.Generator{
		Model:  rec,
		Lib:    &library.Library{Root: t.TempDir(), Compiler: k.Compiler, Host: k.Host},
		Units:  k.Units,
		Script: true,
	}
	p, err := g.Generate(k.Ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("\n%s", p.Text())
	if err := generate.WriteScripted(dir, rec.Replies); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"kind": p.Kind, "rounds": p.Rounds}
	if p.Kind == generate.KindFunction {
		want["passed"] = p.Report.Passed()
	}
	if len(p.Feedback) > 0 {
		want["feedback"] = p.Feedback
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "expect.json"), append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
