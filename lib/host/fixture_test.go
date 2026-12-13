package host_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/host"
)

// The wasm files are compiled guests. These tests only load them, so they
// do not need TinyGo. The author source sits beside each wasm.
// go run ./lib/host/rebuild_fixtures.go rebuilds them.
func TestRecordEvaluateFixture(t *testing.T) {
	ctx := context.Background()
	h := newHost(t, ctx)
	m := loadFixture(t, ctx, h, "testdata/record_evaluate")
	cs, err := cases.Read("testdata/record_evaluate.tests.json")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := cases.Run(ctx, m, cs)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed() {
		t.Fatal(rep.Text())
	}
}

func TestRecordCallDoesNotAllocate(t *testing.T) {
	ctx := context.Background()
	h := newHost(t, ctx)
	m := loadFixture(t, ctx, h, "testdata/record_evaluate")
	fn, err := m.NewFunction(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fn.Close)
	in := abi.Double(50)
	if _, err := fn.Evaluate(in, 0); err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(200, func() {
		_, _ = fn.Evaluate(in, 0)
	})
	if allocs != 0 {
		t.Fatalf("%v allocations per call; a record call runs without cancellation", allocs)
	}
}

func TestRunStopsBeforeTheNextCase(t *testing.T) {
	ctx := context.Background()
	h := newHost(t, ctx)
	m := loadFixture(t, ctx, h, "testdata/record_evaluate")
	cs, err := cases.Read("testdata/record_evaluate.tests.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) < 2 {
		t.Fatal("need two cases")
	}
	// The first Err check is the one before the first case. After that the
	// context is done, so the second case is not started. A record call
	// itself does not watch the context.
	done := &stopAfter{Context: ctx, after: 1}
	rep, err := cases.Run(done, m, cs)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if len(rep.Results) != 1 {
		t.Fatalf("ran %d cases, want the first only", len(rep.Results))
	}
}

// stopAfter reports the context done once Err has been called after times.
// Instantiate and the calls do not poll it: record_evaluate runs without
// cancellation, so the case runner's own checks are the ones that count.
type stopAfter struct {
	context.Context
	after int
	n     int
}

func (s *stopAfter) Err() error {
	s.n++
	if s.n > s.after {
		return context.DeadlineExceeded
	}
	return nil
}

func TestDeltaRangeFixture(t *testing.T) {
	ctx := context.Background()
	h := newHost(t, ctx)
	m := loadFixture(t, ctx, h, "testdata/delta_range")
	cs, err := cases.Read("testdata/delta_range.tests.json")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := cases.Run(ctx, m, cs)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed() {
		t.Fatal(rep.Text())
	}
	for _, r := range rep.Results {
		if r.Actual.IsNull() {
			t.Fatalf("%s: actual value is not set", r.Name)
		}
	}
}

func TestDeltaRangeUnitMismatch(t *testing.T) {
	ctx := context.Background()
	h := newHost(t, ctx)
	m := loadFixture(t, ctx, h, "testdata/delta_range")
	fn, err := m.NewFunction(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fn.Close)

	err = fn.Bind(map[string]host.Attribute{
		"span": host.DeltaAttr(2, 3, "foot"),
		"band": host.RangeAttr(4, 5, "degree_Celsius"),
	})
	if err == nil || !strings.Contains(err.Error(), `"span"`) || !strings.Contains(err.Error(), "foot") || !strings.Contains(err.Error(), "meter") {
		t.Fatalf("delta unit: %v", err)
	}
	err = fn.Bind(map[string]host.Attribute{
		"span": host.DeltaAttr(2, 3, "meter"),
		"band": host.RangeAttr(4, 5, "kelvin"),
	})
	if err == nil || !strings.Contains(err.Error(), `"band"`) || !strings.Contains(err.Error(), "kelvin") || !strings.Contains(err.Error(), "degree_Celsius") {
		t.Fatalf("range unit: %v", err)
	}
	err = fn.Bind(map[string]host.Attribute{
		"span": host.DoubleAttr(2),
		"band": host.RangeAttr(4, 5, "degree_Celsius"),
	})
	if err == nil || !strings.Contains(err.Error(), `"span"`) || !strings.Contains(err.Error(), "double_value") {
		t.Fatalf("delta kind: %v", err)
	}
}

func TestPayloadLoopStopsOnCancel(t *testing.T) {
	ctx := context.Background()
	h := newHost(t, ctx)
	m := loadFixture(t, ctx, h, "testdata/payload_loop")
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	tr, err := m.NewTransform(callCtx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tr.Close)
	done := make(chan error, 1)
	go func() {
		_, _, err := tr.Run(nil, 0)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the loop did not stop after the context was cancelled")
	}
}

func TestPayloadTransformFixture(t *testing.T) {
	ctx := context.Background()
	h := newHost(t, ctx)
	m := loadFixture(t, ctx, h, "testdata/payload_transform")
	cs, err := cases.ReadRows("testdata/payload_transform.tests.json")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := cases.RunRows(ctx, m, cs)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Passed() {
		t.Fatal(rep.Text())
	}
}

func newHost(t *testing.T, ctx context.Context) *host.Host {
	t.Helper()
	h, err := host.New(ctx, host.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })
	return h
}

func loadFixture(t *testing.T, ctx context.Context, h *host.Host, prefix string) *host.Module {
	t.Helper()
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
	return m
}
