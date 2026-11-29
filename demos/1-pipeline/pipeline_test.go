// Demo 1.1: a WASM function inside the records → datapoints pipeline.
package pipeline_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/pipeline"
)

type expected struct {
	Datapoints []struct {
		Time   int64                `json:"time"`
		Values map[string]abi.Value `json:"values"`
	} `json:"datapoints"`
	Errors []struct {
		Time   int64  `json:"time"`
		Output string `json:"output"`
	} `json:"errors"`
}

func TestPipelineWithFunction(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, "testdata/function")
	fn, err := m.NewFunction(k.Ctx, nil) // the pipeline drops logs
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	run(t, k, fixtureFunction(fn, m.Contract), readConfig(t), "testdata/expected.json")
}

func TestPipelineWithoutFunction(t *testing.T) {
	run(t, kit.New(t), nil, readConfig(t), "testdata/expected-no-function.json")
}

// The function returns °C. A datastream in kelvin gets the same °F query
// results, because the host converts the function's output unit: changing
// the datastream's unit doesn't break the function.
func TestOutputUnitConverted(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, "testdata/function")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	cfg := readConfig(t)
	cfg.DatastreamUnit = "kelvin"
	run(t, k, fixtureFunction(fn, m.Contract), cfg, "testdata/expected.json")
}

// One library rating curve, returning m³/s, serves a datastream in m³/s and
// one in ft³/s without a fork.
func TestOneRatingCurveTwoUnits(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, "../2-authoring/gallery/rating-curve")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	table := pipeline.TableOf([]pipeline.Record{{Time: 1, Fields: map[string]abi.Value{"Stage": abi.Double(3)}}})
	discharge := func(datastreamUnit string) float64 {
		cfg := pipeline.Config{
			Outputs:        []pipeline.Output{{Name: "Avg", Mappings: []pipeline.Mapping{{Field: "Stage", Unit: "meter"}}}},
			DatastreamUnit: datastreamUnit,
		}
		plan := pipeline.NewPlan(cfg, table.Fields, &pipeline.Function{
			Call: fn, InputUnit: m.Contract.InputUnitName, OutputUnit: m.Contract.OutputUnitName,
			Attributes: map[string]host.Attribute{"Cr": host.DoubleAttr(2), "zero_flow": host.DoubleAttr(1), "exponent": host.DoubleAttr(1)},
		}, k.Units)
		if p := plan.Problems(); len(p) > 0 {
			t.Fatalf("%s: %+v", datastreamUnit, p)
		}
		dst := make([]abi.Value, 1)
		plan.Datapoint(table.Rows[0], dst, plan.NewPage())
		return dst[0].Num
	}
	si, us := discharge("meter ** 3 / second"), discharge("foot ** 3 / second")
	if si != 4 || us < 141.25 || us > 141.27 {
		t.Fatalf("got %g m³/s and %g ft³/s, want 4 and about 141.26", si, us)
	}
	t.Logf("stage 3 m → %g m³/s, or %g ft³/s from the same function", si, us)
}

// Invalid() reaches the datapoint as a value, not a gap and not an error:
// the output unit conversion leaves it alone, and the page records no field
// error for it, while the samples around it are still converted.
func TestInvalidReachesTheDatapoint(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, "../2-authoring/gallery/rh-max")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	table := pipeline.TableOf([]pipeline.Record{
		{Time: 1, Fields: map[string]abi.Value{"RH": abi.Double(50)}},
		{Time: 2, Fields: map[string]abi.Value{"RH": abi.Double(110)}},
		{Time: 3, Fields: map[string]abi.Value{"RH": abi.Double(104)}},
	})
	cfg := pipeline.Config{
		Outputs:        []pipeline.Output{{Name: "Avg", Mappings: []pipeline.Mapping{{Field: "RH"}}}},
		DatastreamUnit: "dimensionless",
	}
	plan := pipeline.NewPlan(cfg, table.Fields, &pipeline.Function{Call: fn, OutputUnit: "percent"}, k.Units)
	if p := plan.Problems(); len(p) > 0 {
		t.Fatalf("planning problems: %+v", p)
	}
	page := plan.NewPage()
	dst := make([]abi.Value, 1)
	want := []abi.Value{abi.Double(0.5), abi.Invalid(), abi.Double(1)}
	for i, row := range table.Rows {
		plan.Datapoint(row, dst, page)
		if !dst[0].Equal(want[i], 1e-12) {
			t.Errorf("record %d: got %s, want %s", i+1, dst[0].Text(), want[i].Text())
		}
	}
	if len(page.Errors) != 0 {
		t.Fatalf("Invalid() is not an error; got field errors %+v", page.Errors)
	}
}

// A function that fails on every value doesn't stall the page. After
// FunctionErrorsPerPage traps on one output, the rest of that output's
// values on the page are skipped and counted, and the next page tries the
// function again.
func TestFunctionSkippedForRestOfPage(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, "testdata/function")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	const rows = 1000
	records := make([]pipeline.Record, rows)
	for i := range records {
		records[i] = pipeline.Record{Time: int64(i), Fields: map[string]abi.Value{"T": abi.Double(150)}} // °F, over 60 °C: traps
	}
	table := pipeline.TableOf(records)
	cfg := pipeline.Config{
		Outputs:        []pipeline.Output{{Name: "Max", Mappings: []pipeline.Mapping{{Field: "T", Unit: "degF"}}}},
		DatastreamUnit: "degC",
	}
	plan := pipeline.NewPlan(cfg, table.Fields, fixtureFunction(fn, m.Contract), k.Units)
	dst := make([]abi.Value, 1)
	for pageNo := range 2 {
		page := plan.NewPage()
		start := time.Now()
		for _, row := range table.Rows {
			plan.Datapoint(row, dst, page)
			if !dst[0].IsNull() {
				t.Fatalf("got %s, want empty", dst[0].Text())
			}
		}
		elapsed := time.Since(start)
		if len(page.Errors) != 2 {
			t.Fatalf("page %d errors: %+v", pageNo, page.Errors)
		}
		trap, skipped := page.Errors[0], page.Errors[1]
		if !strings.HasPrefix(trap.Message, "function stopped") || trap.Count != pipeline.FunctionErrorsPerPage || trap.From != 0 {
			t.Errorf("trap entry: %+v", trap)
		}
		if !strings.HasPrefix(skipped.Message, "not computed") || skipped.Count != rows-pipeline.FunctionErrorsPerPage || skipped.To != rows-1 {
			t.Errorf("skipped entry: %+v", skipped)
		}
		t.Logf("page %d: %d values in %s; %d × %q, then %d × %q", pageNo, rows, elapsed.Round(time.Microsecond), trap.Count, trap.Message, skipped.Count, skipped.Message)
	}
}

func fixtureFunction(fn *host.Function, c contract.Contract) *pipeline.Function {
	return &pipeline.Function{
		Call:       fn,
		InputUnit:  c.InputUnitName,
		OutputUnit: c.OutputUnitName,
		Attributes: map[string]host.Attribute{"offset": host.DoubleAttr(0.5)},
	}
}

func readConfig(t *testing.T) pipeline.Config {
	var cfg pipeline.Config
	kit.ReadJSON(t, "testdata/config.json", &cfg)
	return cfg
}

func run(t *testing.T, k *kit.Kit, fn *pipeline.Function, cfg pipeline.Config, expectedPath string) {
	t.Helper()
	var records []pipeline.Record
	var want expected
	kit.ReadJSON(t, "testdata/records.json", &records)
	kit.ReadJSON(t, expectedPath, &want)

	table := pipeline.TableOf(records)
	plan := pipeline.NewPlan(cfg, table.Fields, fn, k.Units)
	if p := plan.Problems(); len(p) > 0 {
		t.Fatalf("planning problems: %+v", p)
	}
	outputs := plan.Outputs()
	dst := make([]abi.Value, len(outputs))
	page := plan.NewPage()
	if len(table.Rows) != len(want.Datapoints) {
		t.Fatalf("%d records, %d expected datapoints", len(table.Rows), len(want.Datapoints))
	}
	for i, row := range table.Rows {
		plan.Datapoint(row, dst, page)
		w := want.Datapoints[i]
		if w.Time != row.Time {
			t.Fatalf("record %d: time %d, expected %d", i+1, row.Time, w.Time)
		}
		for j, name := range outputs {
			if !dst[j].Equal(w.Values[name], 1e-9) {
				t.Errorf("record %d %s: got %s, want %s", i+1, name, dst[j].Text(), w.Values[name].Text())
			}
		}
	}
	errs := page.Errors
	if len(errs) != len(want.Errors) {
		t.Fatalf("errors %+v, want %+v", errs, want.Errors)
	}
	for i, e := range errs {
		if e.From != want.Errors[i].Time || e.To != e.From || e.Count != 1 || e.Output != want.Errors[i].Output || !strings.HasPrefix(e.Message, "function stopped") {
			t.Errorf("error %d: %+v, want time %d output %s", i, e, want.Errors[i].Time, want.Errors[i].Output)
		}
		t.Logf("field error: record time %d, %s: %s", e.From, e.Output, e.Message)
	}
}

// The pipeline drops logs. The test runner keeps them, on the same module.
func TestLogsKeptByTestRunner(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, "testdata/function")
	rep, err := cases.Run(k.Ctx, m, []cases.Case{{
		Name:       "below range is missing",
		Input:      abi.Double(-45),
		Attributes: map[string]cases.AttrValue{"offset": {Double: ptr(0.5)}},
		Want:       abi.Null(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed() || len(rep.Results[0].Logs) != 1 {
		t.Fatalf("report:\n%s", rep.Text())
	}
	t.Logf("report:\n%s", rep.Text())
}

// A config that doesn't fit never fails the fetch. Each problem is reported
// once, against the outputs it affects; those are empty, the rest compute.
func TestProblemsAreRecoverable(t *testing.T) {
	k := kit.New(t)
	m := k.LoadDir(t, "testdata/function")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	var records []pipeline.Record
	kit.ReadJSON(t, "testdata/records.json", &records)
	table := pipeline.TableOf(records)

	for _, c := range []struct {
		name    string
		edit    func(*pipeline.Config, *pipeline.Function)
		broken  []string // outputs that must be empty on every record
		problem string
	}{
		{"missing required attribute", func(_ *pipeline.Config, f *pipeline.Function) {
			f.Attributes = nil
		}, []string{"Avg", "Min", "Max"}, `attribute "offset" is required`},
		{"output unit that can't become the datastream unit", func(_ *pipeline.Config, f *pipeline.Function) {
			f.OutputUnit = "meter"
		}, []string{"Avg", "Min", "Max"}, "the function returns meter"},
		{"one mapping in the wrong kind of unit", func(cfg *pipeline.Config, _ *pipeline.Function) {
			cfg.Outputs[1].Mappings[0].Unit = "meter"
		}, []string{"Min"}, "mapping AirTF_Min"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := readConfig(t)
			f := fixtureFunction(fn, m.Contract)
			c.edit(&cfg, f)
			plan := pipeline.NewPlan(cfg, table.Fields, f, k.Units)
			probs := plan.Problems()
			if len(probs) != 1 || !strings.Contains(probs[0].Message, c.problem) {
				t.Fatalf("problems %+v, want one containing %q", probs, c.problem)
			}
			t.Logf("problem: output %q: %s", probs[0].Output, probs[0].Message)
			outputs := plan.Outputs()
			dst := make([]abi.Value, len(outputs))
			computed := 0
			page := plan.NewPage()
			for _, row := range table.Rows {
				plan.Datapoint(row, dst, page)
				for j, name := range outputs {
					if slices.Contains(c.broken, name) {
						if !dst[j].IsNull() {
							t.Fatalf("%s should be empty, got %s", name, dst[j].Text())
						}
					} else if !dst[j].IsNull() {
						computed++
					}
				}
			}
			if len(c.broken) < len(outputs) && computed == 0 {
				t.Fatal("the outputs without a problem computed nothing")
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }
