// Package library is a code library kept in a folder. It stands in for the
// catalog the API will keep in Mongo, with the same operations: create a
// function, test the working copy, save it as a numbered revision, and
// publish a revision once its tests pass.
//
//	library/
//	  rating-curve/
//	    function.json        name, profile, latest saved and published revision
//	    draft/               the working copy a person edits
//	      evaluate.go  contract.json  tests.json  [tests.go]  [origin.json]
//	    revisions/
//	      1/  the draft's files as saved, plus module.wasm and revision.json
//	      2/  …
//
// Revisions are never changed after they are written. Publishing runs the
// revision's tests against its saved module.wasm, the exact bytes a pipeline
// would load.
package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/compile"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/harness"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

// File names inside a draft or revision folder.
const (
	ContractFile = "contract.json"
	TestsFile    = "tests.json"
	ScriptFile   = "tests.go"
	OriginFile   = "origin.json"
	ModuleFile   = "module.wasm"
	RevisionFile = "revision.json"
	FunctionFile = "function.json"
)

// Function is function.json: what the library knows about one function.
type Function struct {
	Name      string `json:"name"`
	Type      string `json:"type"`      // the profile, as in contract.json
	Latest    int    `json:"latest"`    // newest saved revision, 0 before the first save
	Published int    `json:"published"` // revision pipelines use, 0 before the first publish
}

// Origin records where a draft came from: written by hand, translated from a
// snippet, or generated from a prompt. It is kept for reference only.
type Origin struct {
	Kind  string `json:"kind"`            // "hand", "snippet", or "prompt"
	Text  string `json:"text,omitempty"`  // the snippet or prompt
	Model string `json:"model,omitempty"` // the model that wrote the proposal
}

// Revision is revision.json.
type Revision struct {
	Number  int       `json:"number"`
	Hash    string    `json:"hash"` // sha256 of module.wasm
	Saved   time.Time `json:"saved"`
	Note    string    `json:"note,omitempty"`
	Passed  bool      `json:"tests_passed"` // at save time
	Summary string    `json:"tests_summary"`
}

// Files are the files a person edits.
type Files struct {
	Source   []byte // evaluate.go or transform.go
	Contract contract.Contract
	Tests    []byte // tests.json, as written
	Script   []byte // tests.go, if there is one
	Origin   *Origin
}

// Library is a library folder plus the compiler and host that test it.
type Library struct {
	Root     string
	Compiler *compile.Compiler
	Host     *host.Host
}

var validName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func (l *Library) dir(name string) string      { return filepath.Join(l.Root, name) }
func (l *Library) draftDir(name string) string { return filepath.Join(l.dir(name), "draft") }
func (l *Library) revDir(name string, n int) string {
	return filepath.Join(l.dir(name), "revisions", strconv.Itoa(n))
}

// New creates a function with a starter draft for its profile.
func (l *Library) New(name string, p abi.Profile) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("name %q: use lowercase letters, digits, and dashes, starting with a letter", name)
	}
	if _, err := os.Stat(l.dir(name)); err == nil {
		return fmt.Errorf("%s already exists", name)
	}
	f, err := starter(p)
	if err != nil {
		return err
	}
	f.Origin = &Origin{Kind: "hand"}
	if err := l.WriteDraft(name, f); err != nil {
		return err
	}
	return writeJSON(filepath.Join(l.dir(name), FunctionFile), Function{Name: name, Type: f.Contract.Type})
}

func starter(p abi.Profile) (Files, error) {
	switch p {
	case abi.ProfileRecordEvaluate:
		return Files{
			Contract: contract.Contract{Type: "record_evaluate", OutputType: "DOUBLE"},
			Source:   []byte("package main\n\nfunc evaluate(in Value, ctx Context) Value {\n\treturn in\n}\n"),
			Tests:    []byte("[]\n"),
		}, nil
	case abi.ProfilePayloadTransform:
		return Files{
			Contract: contract.Contract{Type: "payload_transform"},
			Source:   []byte("package main\n\nfunc transform(in Row, ctx Context) (Row, bool) {\n\treturn in, true\n}\n"),
			Tests:    []byte("[]\n"),
		}, nil
	}
	return Files{}, fmt.Errorf("the library holds record_evaluate and payload_transform functions, not %s", p)
}

// WriteDraft replaces a function's draft. The function folder is created if
// needed; function.json is left alone.
func (l *Library) WriteDraft(name string, f Files) error {
	if err := f.Contract.Check(); err != nil {
		return err
	}
	return writeFiles(l.draftDir(name), f)
}

// ReadDraft reads a function's draft.
func (l *Library) ReadDraft(name string) (Files, error) {
	if _, err := l.Function(name); err != nil {
		return Files{}, err
	}
	return readFiles(l.draftDir(name))
}

// Function reads function.json.
func (l *Library) Function(name string) (Function, error) {
	var fn Function
	b, err := os.ReadFile(filepath.Join(l.dir(name), FunctionFile))
	if errors.Is(err, os.ErrNotExist) {
		return fn, fmt.Errorf("no function named %q in %s", name, l.Root)
	}
	if err != nil {
		return fn, err
	}
	return fn, json.Unmarshal(b, &fn)
}

// List returns every function, by name.
func (l *Library) List() ([]Function, error) {
	entries, err := os.ReadDir(l.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Function
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		fn, err := l.Function(e.Name())
		if err != nil {
			continue
		}
		out = append(out, fn)
	}
	return out, nil
}

// Revisions returns a function's saved revisions, oldest first.
func (l *Library) Revisions(name string) ([]Revision, error) {
	entries, err := os.ReadDir(filepath.Join(l.dir(name), "revisions"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Revision
	for _, e := range entries {
		var r Revision
		b, err := os.ReadFile(filepath.Join(l.dir(name), "revisions", e.Name(), RevisionFile))
		if err != nil {
			continue
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// ReadRevision returns a saved revision's files and its module.
func (l *Library) ReadRevision(name string, n int) (Files, []byte, error) {
	dir := l.revDir(name, n)
	f, err := readFiles(dir)
	if err != nil {
		return Files{}, nil, fmt.Errorf("%s revision %d: %w", name, n, err)
	}
	wasm, err := os.ReadFile(filepath.Join(dir, ModuleFile))
	return f, wasm, err
}

// Report is what testing a draft or revision found.
type Report struct {
	Diagnostics []compile.Diagnostic // the function did not compile
	ScriptDiags []compile.Diagnostic // tests.go did not compile
	Cases       *cases.Report        // tests.json
	Script      *cases.Report        // tests.go
	WASM        []byte
	Hash        string
}

// Passed reports whether everything compiled, there was at least one test,
// and every test passed.
func (r Report) Passed() bool {
	if len(r.Diagnostics) > 0 || len(r.ScriptDiags) > 0 {
		return false
	}
	if r.Cases == nil && r.Script == nil {
		return false
	}
	return (r.Cases == nil || r.Cases.Passed()) && (r.Script == nil || r.Script.Passed())
}

// Text is the report for a person.
func (r Report) Text() string {
	var s string
	if len(r.Diagnostics) > 0 {
		s += "does not compile:\n"
		for _, d := range r.Diagnostics {
			s += "  " + d.String() + "\n"
		}
		return s
	}
	if len(r.ScriptDiags) > 0 {
		s += "tests.go does not compile:\n"
		for _, d := range r.ScriptDiags {
			s += "  " + d.String() + "\n"
		}
	}
	if r.Cases != nil {
		s += "tests.json: " + r.Cases.Text()
	}
	if r.Script != nil {
		s += "tests.go: " + r.Script.Text()
	}
	if r.Cases == nil && r.Script == nil && len(r.ScriptDiags) == 0 {
		s += "no tests: add cases to tests.json or write tests.go\n"
	}
	return s
}

// Summary is one line: "5 passed, 0 failed" or why there is no result.
func (r Report) Summary() string {
	switch {
	case len(r.Diagnostics) > 0:
		return "does not compile"
	case len(r.ScriptDiags) > 0:
		return "tests.go does not compile"
	case r.Cases == nil && r.Script == nil:
		return "no tests"
	}
	pass, fail := 0, 0
	for _, rep := range []*cases.Report{r.Cases, r.Script} {
		if rep != nil {
			fail += rep.Failed()
			pass += len(rep.Results) - rep.Failed()
		}
	}
	return fmt.Sprintf("%d passed, %d failed", pass, fail)
}

// Test compiles a function's draft and runs its tests.
func (l *Library) Test(ctx context.Context, name string) (Report, error) {
	f, err := l.ReadDraft(name)
	if err != nil {
		return Report{}, err
	}
	return l.TestFiles(ctx, f)
}

// TestFiles compiles files and runs their tests. Nothing is written.
func (l *Library) TestFiles(ctx context.Context, f Files) (Report, error) {
	r, err := l.Compiler.Compile(ctx, f.Contract, f.Source)
	if err != nil {
		return Report{}, err
	}
	if !r.OK() {
		return Report{Diagnostics: r.Diagnostics}, nil
	}
	return l.testModule(ctx, f, r.WASM, r.Hash)
}

func (l *Library) testModule(ctx context.Context, f Files, wasm []byte, hash string) (Report, error) {
	rep := Report{WASM: wasm, Hash: hash}
	m, err := l.Host.Load(ctx, wasm, f.Contract)
	if err != nil {
		return rep, err
	}
	defer m.Close(ctx)
	if err := l.runCases(ctx, m, f, &rep); err != nil {
		return rep, err
	}
	if len(f.Script) == 0 {
		return rep, nil
	}
	if f.Contract.Profile() != abi.ProfileRecordEvaluate {
		return rep, errors.New("tests.go is for record_evaluate functions")
	}
	sr, err := l.Compiler.Compile(ctx, harness.Contract, f.Script)
	if err != nil {
		return rep, err
	}
	if !sr.OK() {
		rep.ScriptDiags = sr.Diagnostics
		return rep, nil
	}
	sm, err := l.Host.Load(ctx, sr.WASM, harness.Contract)
	if err != nil {
		return rep, err
	}
	defer sm.Close(ctx)
	script, err := harness.Run(ctx, m, sm)
	if err != nil {
		return rep, fmt.Errorf("tests.go: %w", err)
	}
	rep.Script = &script
	return rep, nil
}

func (l *Library) runCases(ctx context.Context, m *host.Module, f Files, rep *Report) error {
	switch f.Contract.Profile() {
	case abi.ProfileRecordEvaluate:
		var cs []cases.Case
		if err := json.Unmarshal(f.Tests, &cs); err != nil {
			return fmt.Errorf("tests.json: %w", err)
		}
		if len(cs) == 0 {
			return nil
		}
		r, err := cases.Run(ctx, m, cs)
		rep.Cases = &r
		return err
	case abi.ProfilePayloadTransform:
		var cs []cases.RowCase
		if err := json.Unmarshal(f.Tests, &cs); err != nil {
			return fmt.Errorf("tests.json: %w", err)
		}
		if len(cs) == 0 {
			return nil
		}
		r, err := cases.RunRows(ctx, m, cs)
		rep.Cases = &r
		return err
	}
	return fmt.Errorf("cannot test a %s function", f.Contract.Type)
}

// Save compiles the draft and writes it as the next revision. A draft that
// does not compile is not saved. A draft whose tests fail is saved (people
// save work in progress) but cannot be published.
func (l *Library) Save(ctx context.Context, name, note string) (Revision, Report, error) {
	fn, err := l.Function(name)
	if err != nil {
		return Revision{}, Report{}, err
	}
	f, err := l.ReadDraft(name)
	if err != nil {
		return Revision{}, Report{}, err
	}
	rep, err := l.TestFiles(ctx, f)
	if err != nil {
		return Revision{}, rep, err
	}
	if len(rep.Diagnostics) > 0 {
		return Revision{}, rep, errors.New("not saved: the draft does not compile")
	}
	rev := Revision{
		Number:  fn.Latest + 1,
		Hash:    rep.Hash,
		Saved:   time.Now().UTC().Truncate(time.Second),
		Note:    note,
		Passed:  rep.Passed(),
		Summary: rep.Summary(),
	}
	dir := l.revDir(name, rev.Number)
	if err := writeFiles(dir, f); err != nil {
		return Revision{}, rep, err
	}
	if err := os.WriteFile(filepath.Join(dir, ModuleFile), rep.WASM, 0o644); err != nil {
		return Revision{}, rep, err
	}
	if err := writeJSON(filepath.Join(dir, RevisionFile), rev); err != nil {
		return Revision{}, rep, err
	}
	fn.Latest = rev.Number
	return rev, rep, writeJSON(filepath.Join(l.dir(name), FunctionFile), fn)
}

// Publish makes a saved revision the one pipelines use (0 means the latest).
// Its tests are rerun against its saved module.wasm and must all pass.
func (l *Library) Publish(ctx context.Context, name string, n int) (Revision, Report, error) {
	fn, err := l.Function(name)
	if err != nil {
		return Revision{}, Report{}, err
	}
	if n == 0 {
		n = fn.Latest
	}
	if n == 0 {
		return Revision{}, Report{}, fmt.Errorf("%s has no saved revision; run save first", name)
	}
	f, wasm, err := l.ReadRevision(name, n)
	if err != nil {
		return Revision{}, Report{}, err
	}
	var rev Revision
	b, err := os.ReadFile(filepath.Join(l.revDir(name, n), RevisionFile))
	if err != nil {
		return rev, Report{}, err
	}
	if err := json.Unmarshal(b, &rev); err != nil {
		return rev, Report{}, err
	}
	rep, err := l.testModule(ctx, f, wasm, rev.Hash)
	if err != nil {
		return rev, rep, err
	}
	if !rep.Passed() {
		return rev, rep, fmt.Errorf("not published: revision %d tests: %s", n, rep.Summary())
	}
	fn.Published = n
	return rev, rep, writeJSON(filepath.Join(l.dir(name), FunctionFile), fn)
}

// Published loads the published revision's module, ready for a pipeline.
func (l *Library) Published(ctx context.Context, name string) (*host.Module, Files, error) {
	fn, err := l.Function(name)
	if err != nil {
		return nil, Files{}, err
	}
	if fn.Published == 0 {
		return nil, Files{}, fmt.Errorf("%s has no published revision", name)
	}
	f, wasm, err := l.ReadRevision(name, fn.Published)
	if err != nil {
		return nil, Files{}, err
	}
	m, err := l.Host.Load(ctx, wasm, f.Contract)
	return m, f, err
}

func writeFiles(dir string, f Files) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	write := func(name string, b []byte) error { return os.WriteFile(filepath.Join(dir, name), b, 0o644) }
	if err := write(prelude.AuthorFile(f.Contract.Profile()), f.Source); err != nil {
		return err
	}
	if err := write(ContractFile, f.Contract.JSON()); err != nil {
		return err
	}
	tests := f.Tests
	if len(tests) == 0 {
		tests = []byte("[]\n")
	}
	if err := write(TestsFile, tests); err != nil {
		return err
	}
	if len(f.Script) > 0 {
		if err := write(ScriptFile, f.Script); err != nil {
			return err
		}
	} else if err := os.Remove(filepath.Join(dir, ScriptFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if f.Origin != nil {
		return writeJSON(filepath.Join(dir, OriginFile), f.Origin)
	}
	return nil
}

func readFiles(dir string) (Files, error) {
	var f Files
	var err error
	if f.Contract, err = contract.Read(filepath.Join(dir, ContractFile)); err != nil {
		return f, err
	}
	if f.Source, err = os.ReadFile(filepath.Join(dir, prelude.AuthorFile(f.Contract.Profile()))); err != nil {
		return f, err
	}
	if f.Tests, err = os.ReadFile(filepath.Join(dir, TestsFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return f, err
	}
	if f.Script, err = os.ReadFile(filepath.Join(dir, ScriptFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return f, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, OriginFile)); err == nil {
		f.Origin = &Origin{}
		if err := json.Unmarshal(b, f.Origin); err != nil {
			return f, fmt.Errorf("%s: %w", OriginFile, err)
		}
	}
	return f, nil
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
