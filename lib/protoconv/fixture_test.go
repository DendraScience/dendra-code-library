package protoconv

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"
	timev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/timeseries/v3alpha1"

	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/host"
)

// The record_evaluate fixture is a compiled guest. This loads it and runs
// the same cases through the proto conversion, so it does not need TinyGo.
func TestRunTestCasesFixture(t *testing.T) {
	ctx := context.Background()
	h, err := host.New(ctx, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })

	const prefix = "../host/testdata/record_evaluate"
	var con contract.Contract
	b, err := os.ReadFile(prefix + ".contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &con); err != nil {
		t.Fatal(err)
	}
	wasm, err := os.ReadFile(prefix + ".wasm")
	if err != nil {
		t.Fatal(err)
	}
	m, err := h.Load(ctx, wasm, con)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(ctx) })

	cs, err := cases.Read(prefix + ".tests.json")
	if err != nil {
		t.Fatal(err)
	}
	tcs := make([]*codev3.FunctionTestCase, len(cs))
	for i, c := range cs {
		tcs[i], err = TestCase(c)
		if err != nil {
			t.Fatal(err)
		}
	}
	results, err := RunTestCases(ctx, m, tcs)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != len(tcs) {
		t.Fatalf("got %d results for %d cases", len(results), len(tcs))
	}
	for _, r := range results {
		if !r.GetPassed() {
			t.Fatalf("%s failed: %s", r.GetName(), r.GetError())
		}
		if r.GetRecordEvaluate().GetValue() == nil {
			t.Fatalf("%s: actual value is not set", r.GetName())
		}
	}
}

// A failing comparison still carries the value the function returned.
func TestRunTestCasesReportsActualOnFailure(t *testing.T) {
	ctx := context.Background()
	h, err := host.New(ctx, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })

	const prefix = "../host/testdata/record_evaluate"
	var con contract.Contract
	b, err := os.ReadFile(prefix + ".contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &con); err != nil {
		t.Fatal(err)
	}
	wasm, err := os.ReadFile(prefix + ".wasm")
	if err != nil {
		t.Fatal(err)
	}
	m, err := h.Load(ctx, wasm, con)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close(ctx) })

	// 50 passes through unchanged. 104 is clamped to 100, so a want of 0 fails
	// and the result still reports 100.
	pass := recordCase("passes through", 50, 50)
	fail := recordCase("clamped, not the wanted value", 104, 0)
	results, err := RunTestCases(ctx, m, []*codev3.FunctionTestCase{pass, fail})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("got %d results", len(results))
	}
	if !results[0].GetPassed() || results[0].GetRecordEvaluate().GetValue().GetDv() != 50 {
		t.Fatalf("pass: %+v", results[0].GetRecordEvaluate())
	}
	got := results[1].GetRecordEvaluate()
	if results[1].GetPassed() || results[1].GetError() != "" || got.GetValue().GetDv() != 100 || got.GetWant().GetDv() != 0 {
		t.Fatalf("fail: passed=%v error=%q value=%v want=%v", results[1].GetPassed(), results[1].GetError(), got.GetValue(), got.GetWant())
	}
}

func recordCase(name string, input, want float64) *codev3.FunctionTestCase {
	return &codev3.FunctionTestCase{
		Name: name,
		Example: &codev3.FunctionTestCase_RecordEvaluate_{
			RecordEvaluate: &codev3.FunctionTestCase_RecordEvaluate{
				Input: &codev3.RecordEvaluateInput{Value: &timev3.FieldValue{Value: &timev3.FieldValue_Dv{Dv: input}}},
				Want:  &timev3.FieldValue{Value: &timev3.FieldValue_Dv{Dv: want}},
			},
		},
	}
}
