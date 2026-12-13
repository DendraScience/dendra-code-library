// Package cases runs saved tests written as a list of cases (tests.json):
// an input, the attributes and time to use, and the output expected. It runs
// them against compiled WASM through the shared host, the same bytes the
// pipeline would run. Turning a FunctionTestCase into one of these cases,
// and back, is dendra-api-services/lib/go/codeproto.
package cases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/host"
)

// Case is one record_evaluate test.
//
//	{"name": "clamps at 100", "input": {"double": 104}, "want": {"double": 100}}
//	{"name": "rating at 3 m", "input": {"double": 3},
//	 "attributes": {"Cr": {"double": 2}, "zero_flow": {"double": 1}, "exponent": {"double": 1}},
//	 "want": {"double": 4}, "tolerance": 1e-9}
//
// "want": null expects no value, and "want": {"special": "invalid"} expects
// Invalid(). "want_error" instead expects the case to be
// refused (a bad attribute) or the function to stop, with an error that
// contains that text.
type Case struct {
	Name       string               `json:"name"`
	Input      abi.Value            `json:"input"`
	Attributes map[string]AttrValue `json:"attributes,omitempty"`
	Time       int64                `json:"time,omitempty"`
	Want       abi.Value            `json:"want"`
	Tolerance  float64              `json:"tolerance,omitempty"`
	WantError  string               `json:"want_error,omitempty"`
}

// Pair is the two magnitudes of a delta or a range. First is the proto's
// double_value1 and Second is double_value2. A test names them that way so
// it does not guess which end of a delta is which. Zero is a real magnitude;
// a missing attribute is a missing Pair, not a pair of zeros.
type Pair struct {
	First  float64 `json:"first"`
	Second float64 `json:"second"`
}

// AttrValue is an attribute as a test writes it: {"double": 2},
// {"boolean": true}, {"string": "x"}, {"value": 2.5, "unit": "meter"},
// {"delta": {"first": 1, "second": 2}, "unit": "meter"}, or
// {"range": {"first": 0, "second": 10}, "unit": "meter"}.
type AttrValue struct {
	Boolean *bool    `json:"boolean,omitempty"`
	Double  *float64 `json:"double,omitempty"`
	String  *string  `json:"string,omitempty"`
	Value   *float64 `json:"value,omitempty"`
	Delta   *Pair    `json:"delta,omitempty"`
	Range   *Pair    `json:"range,omitempty"`
	Unit    string   `json:"unit,omitempty"`
}

// Attribute converts to the host form.
func (a AttrValue) Attribute() (host.Attribute, error) {
	switch {
	case a.Boolean != nil:
		return host.BoolAttr(*a.Boolean), nil
	case a.Double != nil:
		return host.DoubleAttr(*a.Double), nil
	case a.String != nil:
		return host.StringAttr(*a.String), nil
	case a.Value != nil && a.Unit != "":
		return host.UnitAttr(*a.Value, a.Unit), nil
	case a.Delta != nil && a.Unit != "":
		return host.DeltaAttr(a.Delta.First, a.Delta.Second, a.Unit), nil
	case a.Range != nil && a.Unit != "":
		return host.RangeAttr(a.Range.First, a.Range.Second, a.Unit), nil
	}
	return host.Attribute{}, errors.New(`attribute must be {"double": n}, {"boolean": b}, {"string": s}, {"value": n, "unit": u}, {"delta": {"first": n, "second": n}, "unit": u}, or {"range": {"first": n, "second": n}, "unit": u}`)
}

// Attributes converts a case's attributes to the host form.
func Attributes(in map[string]AttrValue) (map[string]host.Attribute, error) {
	out := make(map[string]host.Attribute, len(in))
	for name, a := range in {
		h, err := a.Attribute()
		if err != nil {
			return nil, fmt.Errorf("attribute %s: %w", name, err)
		}
		out[name] = h
	}
	return out, nil
}

// Read loads tests.json.
func Read(path string) ([]Case, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cs []Case
	if err := json.Unmarshal(b, &cs); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cs, nil
}

// JSON writes cases in the indented form saved next to a function.
func JSON(cs []Case) []byte {
	if cs == nil {
		cs = []Case{}
	}
	b, _ := json.MarshalIndent(cs, "", "  ")
	return append(b, '\n')
}

// Result is one case's outcome.
type Result struct {
	Name   string   `json:"name"`
	Pass   bool     `json:"pass"`
	Detail string   `json:"detail,omitempty"` // why it failed, for a person
	Logs   []string `json:"logs,omitempty"`
	// Actual is what a record_evaluate function returned, including Null()
	// and Invalid(). A trap or a refused bind leaves it null and sets Error.
	// A payload_transform row has no single value, so Actual stays empty
	// and Detail carries the row.
	Actual abi.Value `json:"actual,omitempty"`
	// Error is set when the guest trapped or the call was refused. A value
	// that simply does not match leaves Error empty: Actual is that value,
	// and Detail says how it differed.
	Error string `json:"error,omitempty"`
}

// Report is every case's outcome.
type Report struct {
	Results []Result `json:"results"`
}

// Passed reports whether every case passed. An empty report has not passed.
func (r Report) Passed() bool {
	if len(r.Results) == 0 {
		return false
	}
	for _, x := range r.Results {
		if !x.Pass {
			return false
		}
	}
	return true
}

// Failed counts failing cases.
func (r Report) Failed() int {
	n := 0
	for _, x := range r.Results {
		if !x.Pass {
			n++
		}
	}
	return n
}

// Text is the report for a person: one line per case, details under failures.
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d passed, %d failed\n", len(r.Results)-r.Failed(), r.Failed())
	for _, x := range r.Results {
		mark := "ok  "
		if !x.Pass {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "  %s %s\n", mark, x.Name)
		if !x.Pass && x.Detail != "" {
			for _, line := range strings.Split(x.Detail, "\n") {
				fmt.Fprintf(&b, "         %s\n", line)
			}
		}
		for _, l := range x.Logs {
			fmt.Fprintf(&b, "         log: %s\n", l)
		}
	}
	return b.String()
}

// Run runs record_evaluate cases against a loaded module.
func Run(ctx context.Context, m *host.Module, cs []Case) (Report, error) {
	var logs []string
	fn, err := m.NewFunction(ctx, func(l string) { logs = append(logs, l) })
	if err != nil {
		return Report{}, err
	}
	defer fn.Close()
	var rep Report
	for _, c := range cs {
		// A record call cannot be stopped once it has started. The
		// deadline is checked here, before the next call.
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		logs = nil
		res := runOne(fn, c)
		res.Logs = logs
		rep.Results = append(rep.Results, res)
	}
	return rep, nil
}

func runOne(fn *host.Function, c Case) Result {
	res := Result{Name: c.Name}
	attrs, err := Attributes(c.Attributes)
	if err != nil {
		res.Detail, res.Error = err.Error(), err.Error()
		return res
	}
	got, err := abi.Null(), fn.Bind(attrs)
	if err == nil {
		got, err = fn.Evaluate(c.Input, c.Time)
	}
	if c.WantError != "" {
		switch {
		case err == nil:
			res.Actual = got
			res.Detail = fmt.Sprintf("input  %s\nwant   an error containing %q\ngot    %s", c.Input.Text(), c.WantError, got.Text())
		case !strings.Contains(err.Error(), c.WantError):
			res.Error = err.Error()
			res.Detail = fmt.Sprintf("input  %s\nwant   an error containing %q\ngot    %s", c.Input.Text(), c.WantError, err)
		default:
			res.Pass = true
		}
		return res
	}
	if err != nil {
		res.Error = err.Error()
		res.Detail = fmt.Sprintf("input  %s\n%s", c.Input.Text(), err)
		return res
	}
	res.Actual = got
	if got.Equal(c.Want, Tolerance(c.Tolerance, c.Want)) {
		res.Pass = true
		return res
	}
	res.Detail = fmt.Sprintf("input  %s\nwant   %s\ngot    %s", c.Input.Text(), c.Want.Text(), got.Text())
	return res
}

// Tolerance is the tolerance a comparison uses: the given one, or 1e-9
// relative to the expected value.
func Tolerance(tol float64, want abi.Value) float64 {
	if tol > 0 {
		return tol
	}
	return 1e-9 * math.Max(1, math.Abs(want.Num))
}
