// Package generate turns a Python snippet or a plain-language prompt into a
// proposal for the code library: either a setting that needs no code (a unit
// conversion, a coalesce of two fields), a refusal with a reason, or a
// compiled TinyGo function with a contract and example tests.
//
// A proposal is a draft for a person to edit. It is never published on its
// own.
//
// The steps, each a separate model call:
//
//  1. Plan: what kind of answer is this? For a function, what contract?
//     A claimed unit conversion is checked with pint before it is believed.
//  2. Tests: example tests from the request and contract, without the code.
//  3. Code: the function, compiled and tested. Compiler errors, and failures
//     of tests whose values the user wrote in the snippet, go back to the
//     model, for up to Limits.Rounds rounds.
//  4. Script (optional): a tests.go test script, again without the code.
//
// Limits on rounds, tokens, and wall time are enforced here, so whatever
// serves this (the API) inherits them. Cancelling ctx stops the generation.
package generate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/fantasy"
	"charm.land/fantasy/object"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/harness"
	"github.com/dendrascience/dendra-code-library/lib/library"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
	"github.com/dendrascience/dendra-code-library/lib/units"
)

// Kind is what a proposal is.
type Kind string

// The kinds of proposal.
const (
	KindFunction    Kind = "function"     // a TinyGo function
	KindUnitSetting Kind = "unit_setting" // no code: set the input unit and the datastream unit
	KindCoalesce    Kind = "coalesce"     // no code: map the fields in order; the first with a value wins
	KindRefuse      Kind = "refuse"       // cannot be a per-value function
)

// Limits bound one generation. Zero fields take the defaults.
type Limits struct {
	Rounds       int           // code rounds, and test-script rounds; default 4
	Tokens       int64         // input plus output tokens across every call; default 200,000
	Wall         time.Duration // default 5 minutes
	OutputTokens int64         // per call, including a reasoning model's thinking; default 16,384
}

func (l Limits) withDefaults() Limits {
	if l.Rounds == 0 {
		l.Rounds = 4
	}
	if l.Tokens == 0 {
		l.Tokens = 200_000
	}
	if l.Wall == 0 {
		l.Wall = 5 * time.Minute
	}
	if l.OutputTokens == 0 {
		l.OutputTokens = 16_384
	}
	return l
}

// LimitError says which limit stopped a generation.
type LimitError struct{ Limit string }

func (e *LimitError) Error() string { return "generation stopped: " + e.Limit + " limit reached" }

// Generator holds what a generation needs.
type Generator struct {
	Model  fantasy.LanguageModel
	Lib    *library.Library // compiles and tests proposals; nothing is written
	Units  *units.Units
	Limits Limits
	Script bool // also write a tests.go test script (demo 5.2)
	// Retry covers rate limits (HTTP 429, honouring Retry-After) and
	// transient failures. Zero means up to 30 retries from 2 s, growing by
	// half each time unless the server's Retry-After says otherwise. Jetstream
	// answers bursts with 429 and "Retry-After: 1" for several seconds.
	// Retries count against the wall-time limit.
	Retry fantasy.RetryOptions
	// Progress, if set, is called before each model call with its step:
	// "plan", "tests", "code", or "script". A step repeats for each retry
	// with feedback.
	Progress func(step string)
}

// Request is a snippet or a prompt.
type Request struct {
	Snippet string // Python
	Prompt  string
}

func (r Request) text() string {
	if r.Snippet != "" {
		return "Python snippet:\n\n```python\n" + strings.TrimSpace(r.Snippet) + "\n```"
	}
	return "Request: " + strings.TrimSpace(r.Prompt)
}

// UnitSetting is a conversion Dendra does itself. Scale and Offset come from
// pint, not the model: datastream = input × Scale + Offset.
type UnitSetting struct {
	InputUnit      string  `json:"input_unit"`
	DatastreamUnit string  `json:"datastream_unit"`
	Scale          float64 `json:"scale"`
	Offset         float64 `json:"offset"`
}

// Call is one model call, for the report.
type Call struct {
	Step    string        `json:"step"`
	Tokens  int64         `json:"tokens"`
	Elapsed time.Duration `json:"elapsed"`
	Retries int           `json:"retries,omitempty"` // rate limits or transient failures, retried
	Reply   string        `json:"reply,omitempty"`   // the model's raw answer
}

// Proposal is what a generation returns.
type Proposal struct {
	Kind     Kind
	Reason   string // the model's one sentence, or why a check overruled it
	Name     string // suggested library name
	Setting  *UnitSetting
	Fields   []string      // coalesce order
	Files    library.Files // for a function: source, contract, tests, script, origin
	Report   library.Report
	Rounds   int // code rounds used
	Notes    []string
	Calls    []Call
	Tokens   int64
	Elapsed  time.Duration
	Stopped  error // a limit or cancellation; the proposal is whatever was reached
	ModelID  string
	Feedback []string // what was sent back to the model each round, for the report
}

// Compiled reports whether the proposal is a function that compiled.
func (p *Proposal) Compiled() bool { return p.Kind == KindFunction && p.Report.WASM != nil }

// Generate makes a proposal. An error means no proposal at all (the model
// could not be reached, or the plan never made sense). A limit or a cancel
// mid-way returns the proposal so far with Stopped set.
func (g *Generator) Generate(ctx context.Context, req Request) (*Proposal, error) {
	if (req.Snippet == "") == (req.Prompt == "") {
		return nil, errors.New("give a snippet or a prompt")
	}
	s := &session{g: g, lim: g.Limits.withDefaults(), start: time.Now()}
	ctx, cancel := context.WithTimeout(ctx, s.lim.Wall)
	defer cancel()

	p := &Proposal{ModelID: g.Model.Provider() + "/" + g.Model.Model()}
	origin := &library.Origin{Kind: "prompt", Text: req.Prompt, Model: p.ModelID}
	if req.Snippet != "" {
		origin = &library.Origin{Kind: "snippet", Text: req.Snippet, Model: p.ModelID}
	}
	defer func() {
		p.Calls, p.Tokens, p.Elapsed = s.calls, s.tokens, time.Since(s.start)
	}()

	pl, con, err := s.plan(ctx, req)
	if err != nil {
		return p, err
	}
	p.Name, p.Reason = pl.Name, pl.Reason
	switch Kind(pl.Kind) {
	case KindRefuse:
		p.Kind = KindRefuse
		return p, nil
	case KindCoalesce:
		if len(pl.Fields) >= 2 {
			p.Kind, p.Fields = KindCoalesce, pl.Fields
			return p, nil
		}
		p.Notes = append(p.Notes, "The model said coalesce but named fewer than two fields; writing a function instead.")
	case KindUnitSetting:
		setting, why := s.checkSetting(req, pl)
		if setting != nil {
			p.Kind, p.Setting = KindUnitSetting, setting
			return p, nil
		}
		p.Reason = "Not a plain unit conversion: " + why + "."
		p.Notes = append(p.Notes, "The model said unit conversion, but "+why+". Writing a function instead.")
	}

	p.Kind = KindFunction
	p.Files = library.Files{Contract: con, Origin: origin}
	p.Notes = append(p.Notes, contractNotes(con)...)

	tests, trusted, notes, err := s.tests(ctx, req, con)
	p.Notes = append(p.Notes, notes...)
	if err != nil {
		return p, s.stop(p, err)
	}
	p.Files.Tests = cases.JSON(tests)

	if err := s.code(ctx, req, p, tests, trusted); err != nil {
		return p, s.stop(p, err)
	}
	if g.Script {
		if err := s.script(ctx, req, p); err != nil {
			return p, s.stop(p, err)
		}
	}
	p.Report, err = g.Lib.TestFiles(ctx, p.Files)
	return p, err
}

// RegenerateScript writes a new tests.go for an existing function, from its
// origin and contract. The function's code is not shown to the model.
func (g *Generator) RegenerateScript(ctx context.Context, f library.Files) ([]byte, []Call, error) {
	if f.Origin == nil || f.Origin.Text == "" {
		return nil, nil, errors.New("the function has no snippet or prompt in origin.json to write tests from")
	}
	req := Request{Prompt: f.Origin.Text}
	if f.Origin.Kind == "snippet" {
		req = Request{Snippet: f.Origin.Text}
	}
	s := &session{g: g, lim: g.Limits.withDefaults(), start: time.Now()}
	ctx, cancel := context.WithTimeout(ctx, s.lim.Wall)
	defer cancel()
	p := &Proposal{Files: f}
	err := s.script(ctx, req, p)
	return p.Files.Script, s.calls, err
}

// session is one generation's running totals.
type session struct {
	g      *Generator
	lim    Limits
	start  time.Time
	tokens int64
	calls  []Call
}

// stop turns a limit or cancel into the proposal's Stopped field and keeps
// whatever was reached. Other errors pass through.
func (s *session) stop(p *Proposal, err error) error {
	var le *LimitError
	if errors.As(err, &le) || errors.Is(err, context.Canceled) {
		p.Stopped = err
		p.Report, _ = s.g.Lib.TestFiles(context.Background(), p.Files)
		return nil
	}
	return err
}

func ask[T any](ctx context.Context, s *session, step, system, user string) (T, error) {
	var zero T
	if s.tokens >= s.lim.Tokens {
		return zero, &LimitError{"token"}
	}
	if s.g.Progress != nil {
		s.g.Progress(step)
	}
	temp := 0.2
	start := time.Now()
	retries := 0
	opts := s.g.Retry
	if opts.MaxRetries == 0 {
		opts = fantasy.RetryOptions{MaxRetries: 30, InitialDelayIn: 2 * time.Second, BackoffFactor: 1.5}
	}
	opts.OnRetry = func(*fantasy.ProviderError, time.Duration) { retries++ }
	res, err := fantasy.RetryWithExponentialBackoffRespectingRetryHeaders[*fantasy.ObjectResult[T]](opts)(ctx, func() (*fantasy.ObjectResult[T], error) {
		return object.Generate[T](ctx, s.g.Model, fantasy.ObjectCall{
			Prompt:          fantasy.Prompt{fantasy.NewSystemMessage(system), fantasy.NewUserMessage(user)},
			SchemaName:      step,
			MaxOutputTokens: &s.lim.OutputTokens,
			Temperature:     &temp,
		})
	})
	c := Call{Step: step, Elapsed: time.Since(start), Retries: retries}
	if res != nil {
		c.Tokens = res.Usage.InputTokens + res.Usage.OutputTokens
		c.Reply = res.RawText
	}
	s.tokens += c.Tokens
	s.calls = append(s.calls, c)
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return zero, &LimitError{"wall time"}
		}
		return zero, ctx.Err()
	}
	if err != nil {
		return zero, fmt.Errorf("%s: %w", step, err)
	}
	return res.Object, nil
}

// Plan.

type plan struct {
	Kind       string     `json:"kind" enum:"function,unit_setting,coalesce,refuse"`
	Reason     string     `json:"reason" description:"one sentence for the user"`
	Name       string     `json:"name" description:"lowercase library name with dashes"`
	FromUnit   string     `json:"from_unit" description:"unit_setting: pint name of the unit the value is in"`
	ToUnit     string     `json:"to_unit" description:"unit_setting: pint name of the unit wanted"`
	Fields     []string   `json:"fields" description:"coalesce: input names, first choice first"`
	InputUnit  string     `json:"input_unit" description:"function: pint name of the input's unit, or empty"`
	OutputUnit string     `json:"output_unit" description:"function: pint name of the result's unit, or empty"`
	OutputType string     `json:"output_type" enum:"DOUBLE,INTEGER,BOOLEAN,STRING"`
	Attributes []planAttr `json:"attributes"`
}

type planAttr struct {
	Name     string `json:"name"`
	Kind     string `json:"kind" enum:"double_value,value_with_unit,boolean_value,string_value"`
	Required bool   `json:"required"`
	UnitName string `json:"unit_name" description:"value_with_unit only: pint unit name"`
}

// plan asks what the request needs. A function's contract must check; one
// retry gets the problem as feedback.
func (s *session) plan(ctx context.Context, req Request) (plan, contract.Contract, error) {
	user := req.text()
	for attempt := 0; ; attempt++ {
		pl, err := ask[plan](ctx, s, "plan", planSystem, user)
		if err != nil {
			return pl, contract.Contract{}, err
		}
		if Kind(pl.Kind) != KindFunction && Kind(pl.Kind) != KindUnitSetting {
			return pl, contract.Contract{}, nil
		}
		con, problem := s.contractOf(pl)
		if problem == "" && Kind(pl.Kind) == KindFunction && req.Snippet != "" {
			problem = attributesMatchSnippet(req.Snippet, pl.Attributes)
		}
		if problem == "" {
			return pl, con, nil
		}
		if attempt == 1 {
			return pl, con, fmt.Errorf("the model's contract does not check: %s", problem)
		}
		user = req.text() + "\n\nYour previous answer had a problem: " + problem + "\nAnswer again."
	}
}

func (s *session) contractOf(pl plan) (contract.Contract, string) {
	con := contract.Contract{Type: "record_evaluate", OutputType: pl.OutputType, InputUnitName: pl.InputUnit, OutputUnitName: pl.OutputUnit}
	if con.OutputType == "" {
		con.OutputType = "DOUBLE"
	}
	for _, u := range []struct {
		field string
		name  *string
	}{{"input_unit", &con.InputUnitName}, {"output_unit", &con.OutputUnitName}} {
		if *u.name == "" {
			continue
		}
		canon, err := s.g.Units.Canonical(*u.name)
		if err != nil {
			return con, fmt.Sprintf("%s %q is not a unit pint knows", u.field, *u.name)
		}
		*u.name = canon
	}
	for _, a := range pl.Attributes {
		ca := contract.Attribute{Name: a.Name, Kind: a.Kind, Required: a.Required}
		if a.Kind == "value_with_unit" {
			canon, err := s.g.Units.Canonical(a.UnitName)
			if err != nil {
				return con, fmt.Sprintf("attribute %s: unit_name %q is not a unit pint knows", a.Name, a.UnitName)
			}
			ca.UnitName = canon
		}
		con.Attributes = append(con.Attributes, ca)
	}
	if err := con.Check(); err != nil {
		return con, err.Error()
	}
	return con, ""
}

var pyDefRE = regexp.MustCompile(`(?m)^\s*def\s+\w+\s*\(([^)]*)\)`)

// pythonParams returns the parameter names of the snippet's first function,
// without annotations, defaults, self, or *args and **kwargs. ok is false when
// the snippet has no def to read.
func pythonParams(snippet string) (names []string, ok bool) {
	m := pyDefRE.FindStringSubmatch(snippet)
	if m == nil {
		return nil, false
	}
	for _, p := range strings.Split(m[1], ",") {
		p = strings.TrimSpace(p)
		if i := strings.IndexAny(p, ":="); i >= 0 {
			p = strings.TrimSpace(p[:i])
		}
		if p == "" || p == "self" || strings.HasPrefix(p, "*") || p == "/" {
			continue
		}
		names = append(names, p)
	}
	return names, true
}

// attributesMatchSnippet checks a translation's attributes against the
// snippet: they are exactly the parameters after the first, by name.
// Constants in the body stay in the code. It returns the problem, or "".
func attributesMatchSnippet(snippet string, attrs []planAttr) string {
	params, ok := pythonParams(snippet)
	if !ok || len(params) == 0 {
		return ""
	}
	want := params[1:]
	got := make([]string, len(attrs))
	for i, a := range attrs {
		got[i] = a.Name
	}
	ws, gs := append([]string{}, want...), append([]string{}, got...)
	sort.Strings(ws)
	sort.Strings(gs)
	if strings.Join(ws, ",") == strings.Join(gs, ",") {
		return ""
	}
	if len(want) == 0 {
		return fmt.Sprintf("the snippet's function takes only the input (%s), so the function has no attributes; you gave %s. Numbers written in the body stay in the code as constants", params[0], strings.Join(got, ", "))
	}
	return fmt.Sprintf("the attributes must be exactly the snippet's parameters after the first, with the same names: %s; you gave %s. Numbers written in the body stay in the code as constants", strings.Join(want, ", "), strings.Join(got, ", "))
}

func contractNotes(con contract.Contract) []string {
	var out []string
	if con.InputUnitName != "" {
		out = append(out, fmt.Sprintf("Input unit %s was read from the request; confirm it.", con.InputUnitName))
	}
	if con.OutputUnitName != "" {
		out = append(out, fmt.Sprintf("Output unit %s was read from the request; confirm it. Dendra converts it to the datastream's unit.", con.OutputUnitName))
	}
	if len(con.Attributes) > 0 {
		names := make([]string, len(con.Attributes))
		for i, a := range con.Attributes {
			names[i] = a.Name
		}
		out = append(out, "Attributes "+strings.Join(names, ", ")+" come from the request; confirm the names.")
	}
	return out
}

// checkSetting believes a unit conversion only when pint can convert between
// the two units and, for a snippet, the snippet's own numbers give pint's
// factor. A prompt ("inches to millimeters") has no numbers to check; the
// units are the claim.
func (s *session) checkSetting(req Request, pl plan) (*UnitSetting, string) {
	from, err1 := s.g.Units.Canonical(pl.FromUnit)
	to, err2 := s.g.Units.Canonical(pl.ToUnit)
	if err1 != nil || err2 != nil {
		return nil, fmt.Sprintf("pint does not know %q or %q", pl.FromUnit, pl.ToUnit)
	}
	lin, err := s.g.Units.Linear(from, to)
	if err != nil {
		return nil, fmt.Sprintf("pint cannot convert %s to %s", from, to)
	}
	if req.Snippet != "" && !factorInText(req.Snippet, lin) {
		return nil, fmt.Sprintf("the snippet's numbers do not give %s to %s (pint: × %s + %s)", from, to, fmtNum(lin.Scale), fmtNum(lin.Offset))
	}
	return &UnitSetting{InputUnit: from, DatastreamUnit: to, Scale: lin.Scale, Offset: lin.Offset}, ""
}

var numberRE = regexp.MustCompile(`\d+(?:\.\d+)?(?:[eE][-+]?\d+)?`)

// factorInText reports whether the text's numbers give the conversion. Each
// number is a factor, inverted when it follows "/". The scale must be one
// factor or the product of two (5 / 9), so v / 0.3048 is metres to feet, not
// feet to metres. A non-zero offset must be a number, before or after
// scaling (the 32 in (f - 32) * 5 / 9).
func factorInText(text string, lin units.Linear) bool {
	var lits, factors []float64
	for _, loc := range numberRE.FindAllStringIndex(text, -1) {
		v, err := strconv.ParseFloat(text[loc[0]:loc[1]], 64)
		if err != nil || v == 0 {
			continue
		}
		lits = append(lits, v)
		op := strings.TrimRight(text[:loc[0]], " \t(")
		if strings.HasSuffix(op, "/") {
			v = 1 / v
		}
		factors = append(factors, v)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-3*math.Max(math.Abs(a), math.Abs(b)) }
	scaleOK := false
	for i, a := range factors {
		if near(a, lin.Scale) {
			scaleOK = true
		}
		for _, b := range factors[i+1:] {
			if near(a*b, lin.Scale) {
				scaleOK = true
			}
		}
	}
	if !scaleOK {
		return false
	}
	if math.Abs(lin.Offset) < 1e-9 {
		return true
	}
	for _, a := range lits {
		if near(a, math.Abs(lin.Offset)) || near(a, math.Abs(lin.Offset/lin.Scale)) {
			return true
		}
	}
	return false
}

func fmtNum(v float64) string { return strconv.FormatFloat(v, 'g', 6, 64) }

// Tests.

type testDraft struct {
	Cases []draftCase `json:"cases"`
}

type draftCase struct {
	Name        string      `json:"name" description:"what the test shows, in a few words"`
	Input       float64     `json:"input"`
	Attributes  []draftAttr `json:"attributes"`
	Want        float64     `json:"want"`
	WantNull    bool        `json:"want_null" description:"true when the function should return no value"`
	WantInvalid bool        `json:"want_invalid" description:"true when the function should return Invalid(): the value can't be computed for this input"`
	Tolerance   float64     `json:"tolerance"`
	FromSnippet bool        `json:"from_snippet" description:"true when the values are written in the snippet (doctest or assert)"`
}

type draftAttr struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// attributeSentence names the contract's attributes for the tests and script
// steps. Without it, models set the input as an attribute too.
func attributeSentence(con contract.Contract) string {
	if len(con.Attributes) == 0 {
		return "The function has no attributes: the input is the only value a test gives it. Do not set any attributes."
	}
	names := make([]string, len(con.Attributes))
	for i, a := range con.Attributes {
		names[i] = a.Name
	}
	return "The only attribute names are: " + strings.Join(names, ", ") + ". The input is not an attribute."
}

// tests drafts example tests. Trusted are the names of tests whose values
// came from the user's snippet; only those are fed back to the code step.
func (s *session) tests(ctx context.Context, req Request, con contract.Contract) ([]cases.Case, map[string]bool, []string, error) {
	user := req.text() + "\n\nContract:\n" + string(con.JSON()) + "\n" + attributeSentence(con)
	d, err := ask[testDraft](ctx, s, "tests", testsSystem, user)
	if err != nil {
		return nil, nil, nil, err
	}
	var out []cases.Case
	var notes []string
	trusted := map[string]bool{}
	for _, dc := range d.Cases {
		c, problem := caseOf(dc, con)
		if problem != "" {
			notes = append(notes, fmt.Sprintf("Dropped test %q: %s.", dc.Name, problem))
			continue
		}
		if req.Snippet != "" && dc.FromSnippet {
			trusted[c.Name] = true
		}
		out = append(out, c)
	}
	return out, trusted, notes, nil
}

func caseOf(dc draftCase, con contract.Contract) (cases.Case, string) {
	c := cases.Case{Name: dc.Name, Input: abi.Double(dc.Input), Tolerance: dc.Tolerance, Want: abi.Double(dc.Want)}
	switch {
	case dc.WantNull && dc.WantInvalid:
		return c, "it expects both no value and Invalid()"
	case dc.WantNull:
		c.Want = abi.Null()
	case dc.WantInvalid:
		c.Want = abi.Invalid()
	}
	if c.Name == "" {
		c.Name = fmt.Sprintf("input %s", fmtNum(dc.Input))
	}
	for _, a := range dc.Attributes {
		i, ok := con.AttrIndex(a.Name)
		if !ok {
			return c, fmt.Sprintf("the contract has no attribute %q", a.Name)
		}
		decl := con.Attributes[i]
		v := a.Value
		var av cases.AttrValue
		switch decl.Kind {
		case "double_value":
			av.Double = &v
		case "value_with_unit":
			av.Value, av.Unit = &v, decl.UnitName
		case "boolean_value":
			b := v != 0
			av.Boolean = &b
		default:
			return c, fmt.Sprintf("attribute %s is a %s; generated tests set numbers only", a.Name, decl.Kind)
		}
		if c.Attributes == nil {
			c.Attributes = map[string]cases.AttrValue{}
		}
		c.Attributes[a.Name] = av
	}
	return c, ""
}

// Code.

type sourceReply struct {
	Source string `json:"source" description:"the complete Go file"`
}

func (s *session) code(ctx context.Context, req Request, p *Proposal, tests []cases.Case, trusted map[string]bool) error {
	system := codeSystemHead + prelude.GuideMarkdown(p.Files.Contract) + codeSystemRules
	base := req.text() + "\n\nContract:\n" + string(p.Files.Contract.JSON())
	user := base
	var trustedCases []cases.Case
	for _, c := range tests {
		if trusted[c.Name] {
			trustedCases = append(trustedCases, c)
		}
	}
	for round := 1; round <= s.lim.Rounds; round++ {
		p.Rounds = round
		r, err := ask[sourceReply](ctx, s, "code", system, user)
		if err != nil {
			return err
		}
		p.Files.Source = []byte(stripFence(r.Source))
		feedback, err := s.check(ctx, p.Files, trustedCases)
		if err != nil {
			return err
		}
		if feedback == "" {
			return nil
		}
		p.Feedback = append(p.Feedback, feedback)
		user = base + "\n\nYour previous file:\n\n```go\n" + string(p.Files.Source) + "\n```\n\n" + feedback + "\n\nFix it and return the whole file."
	}
	return nil
}

// check compiles the source and runs the trusted tests. It returns what to
// tell the model, or "" when there is nothing to fix.
func (s *session) check(ctx context.Context, f library.Files, trusted []cases.Case) (string, error) {
	r, err := s.g.Lib.Compiler.Compile(ctx, f.Contract, f.Source)
	if err != nil {
		return "", err
	}
	if !r.OK() {
		var b strings.Builder
		b.WriteString("It does not compile:\n")
		for _, d := range r.Diagnostics {
			b.WriteString("- " + d.String() + "\n")
		}
		return b.String(), nil
	}
	if len(trusted) == 0 {
		return "", nil
	}
	m, err := s.g.Lib.Host.Load(ctx, r.WASM, f.Contract)
	if err != nil {
		return "", err
	}
	defer m.Close(ctx)
	rep, err := cases.Run(ctx, m, trusted)
	if err != nil {
		return "", err
	}
	if rep.Passed() {
		return "", nil
	}
	return "It compiles, but these examples from the snippet fail:\n" + rep.Text(), nil
}

// Script.

func (s *session) script(ctx context.Context, req Request, p *Proposal) error {
	system := scriptSystemHead + prelude.GuideMarkdown(harness.Contract) + scriptSystemRules
	base := req.text() + "\n\nThe function's contract:\n" + string(p.Files.Contract.JSON()) + "\n" + attributeSentence(p.Files.Contract)
	user := base
	for round := 1; round <= s.lim.Rounds; round++ {
		r, err := ask[sourceReply](ctx, s, "script", system, user)
		if err != nil {
			return err
		}
		p.Files.Script = []byte(stripFence(r.Source))
		res, err := s.g.Lib.Compiler.Compile(ctx, harness.Contract, p.Files.Script)
		if err != nil {
			return err
		}
		if res.OK() {
			return nil
		}
		var b strings.Builder
		b.WriteString("It does not compile:\n")
		for _, d := range res.Diagnostics {
			b.WriteString("- " + d.String() + "\n")
		}
		p.Feedback = append(p.Feedback, "tests.go: "+b.String())
		user = base + "\n\nYour previous script:\n\n```go\n" + string(p.Files.Script) + "\n```\n\n" + b.String() + "\nFix it and return the whole file."
	}
	return nil
}

func stripFence(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s) + "\n"
}

// Text is the proposal for a person.
func (p *Proposal) Text() string {
	var b strings.Builder
	switch p.Kind {
	case KindRefuse:
		fmt.Fprintf(&b, "Not a per-value function: %s\n", p.Reason)
	case KindCoalesce:
		fmt.Fprintf(&b, "No code needed. Map these fields to the output, in this order; the first with a value wins: %s\n", strings.Join(p.Fields, ", "))
	case KindUnitSetting:
		st := p.Setting
		fmt.Fprintf(&b, "No code needed. This is a unit conversion Dendra does itself:\n")
		fmt.Fprintf(&b, "  set the field mapping's input unit to %s\n  set the datastream's unit to %s\n", st.InputUnit, st.DatastreamUnit)
		fmt.Fprintf(&b, "  (pint: %s = %s × %s + %s)\n", st.DatastreamUnit, st.InputUnit, fmtNum(st.Scale), fmtNum(st.Offset))
	case KindFunction:
		fmt.Fprintf(&b, "Proposed function %q (%s)\n", p.Name, p.Reason)
		fmt.Fprintf(&b, "\n--- %s\n%s\n--- contract.json\n%s", prelude.AuthorFile(p.Files.Contract.Profile()), p.Files.Source, p.Files.Contract.JSON())
		if len(p.Files.Script) > 0 {
			fmt.Fprintf(&b, "\n--- tests.go\n%s", p.Files.Script)
		}
		fmt.Fprintf(&b, "\n--- tests\n%s", p.Report.Text())
		fmt.Fprintf(&b, "\nCode rounds: %d\n", p.Rounds)
	}
	for _, n := range p.Notes {
		fmt.Fprintf(&b, "Note: %s\n", n)
	}
	for i, f := range p.Feedback {
		fmt.Fprintf(&b, "Sent back to the model after round %d:\n%s\n", i+1, strings.TrimRight(f, "\n"))
	}
	if p.Stopped != nil {
		fmt.Fprintf(&b, "Stopped early: %v\n", p.Stopped)
	}
	fmt.Fprintf(&b, "Model %s: %d calls, %d tokens, %s\n", p.ModelID, len(p.Calls), p.Tokens, p.Elapsed.Round(time.Millisecond))
	return b.String()
}

// MarshalJSON keeps the report readable when a proposal is printed as JSON.
func (p *Proposal) MarshalJSON() ([]byte, error) {
	type out struct {
		Kind    Kind         `json:"kind"`
		Reason  string       `json:"reason"`
		Name    string       `json:"name,omitempty"`
		Setting *UnitSetting `json:"setting,omitempty"`
		Fields  []string     `json:"fields,omitempty"`
		Source  string       `json:"source,omitempty"`
		Tests   string       `json:"tests,omitempty"`
		Rounds  int          `json:"rounds,omitempty"`
		Notes   []string     `json:"notes,omitempty"`
		Calls   []Call       `json:"calls"`
	}
	return json.Marshal(out{p.Kind, p.Reason, p.Name, p.Setting, p.Fields, string(p.Files.Source), p.Report.Summary(), p.Rounds, p.Notes, p.Calls})
}
