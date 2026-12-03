package protoconv

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"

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
	rep, err := RunTestCases(ctx, m, tcs, m.Contract.Output())
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed() {
		t.Fatal(rep.Text())
	}
}
