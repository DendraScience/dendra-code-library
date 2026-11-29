// Demo 1.2: a large fetch, with and without a function.
package pipeline_test

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/pipeline"
)

// barNsPerValue is the agreed starting bar: the function may add at most
// this much time per value.
const barNsPerValue = 250

func largeConfig() pipeline.Config {
	out := func(name string) pipeline.Output {
		return pipeline.Output{Name: name, Mappings: []pipeline.Mapping{{Field: "Stage_" + name, Unit: "foot"}}}
	}
	// Stage is logged in feet. The rating curve wants metres; discharge is
	// stored and queried in m³/s. Without a function, stage goes to metres.
	return pipeline.Config{Outputs: []pipeline.Output{out("Avg"), out("Min"), out("Max")}}
}

func largeTable(n int) pipeline.Table {
	t := pipeline.Table{Fields: []string{"Stage_Avg", "Stage_Max", "Stage_Min"}, Rows: make([]pipeline.Row, n)}
	backing := make([]abi.Value, 3*n)
	for i := range t.Rows {
		s := 3 + float64(i%1000)/100 // 3 to 13 ft
		v := backing[3*i : 3*i+3]
		v[0], v[1], v[2] = abi.Double(s), abi.Double(s+0.2), abi.Double(s-0.2)
		t.Rows[i] = pipeline.Row{Time: 1_700_000_000_000 + int64(i)*600_000, Values: v}
	}
	return t
}

func records() int {
	if s := os.Getenv("RECORDS"); s != "" {
		n, err := strconv.Atoi(s)
		if err == nil && n > 0 {
			return n
		}
	}
	return 1_000_000
}

func TestLargeFetch(t *testing.T) {
	if testing.Short() {
		t.Skip("large fetch skipped in -short mode")
	}
	k := kit.New(t)
	m := k.LoadDir(t, "../2-authoring/gallery/rating-curve")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()

	n := records()
	table := largeTable(n)
	cfg := largeConfig()

	withPlan := pipeline.NewPlan(cfg, table.Fields, &pipeline.Function{
		Call: fn, InputUnit: "meter",
		Attributes: map[string]host.Attribute{"Cr": host.DoubleAttr(4.2), "zero_flow": host.DoubleAttr(0.3), "exponent": host.DoubleAttr(1.6)},
	}, k.Units)
	noFnCfg := cfg
	noFnCfg.DatastreamUnit = "meter"
	withoutPlan := pipeline.NewPlan(noFnCfg, table.Fields, nil, k.Units)
	for _, p := range [][]pipeline.Problem{withPlan.Problems(), withoutPlan.Problems()} {
		if len(p) > 0 {
			t.Fatalf("planning problems: %+v", p)
		}
	}

	memBefore := fn.MemoryBytes()
	without := timeRun(t, withoutPlan, table)
	with := timeRun(t, withPlan, table)
	memAfter := fn.MemoryBytes()

	dst := make([]abi.Value, 3)
	row := table.Rows[0]
	page := withPlan.NewPage()
	allocs := testing.AllocsPerRun(1000, func() { withPlan.Datapoint(row, dst, page) })

	values := float64(3 * n)
	added := with - without
	perValue := float64(added.Nanoseconds()) / values
	callNs := callCost(t, fn)

	report := fmt.Sprintf(`
| Measure | Result |
| --- | --- |
| Records (×3 values) | %d |
| Total time without the function | %s |
| Total time with the function | %s |
| Added time per value | %.0f ns (bar: %d ns) |
| One Evaluate call, alone | %.0f ns |
| Allocations per datapoint (3 values) | %.0f |
| Guest memory before / after | %d / %d bytes |
| Go | %s %s/%s, %d CPUs |
`, n, without.Round(time.Millisecond), with.Round(time.Millisecond), perValue, barNsPerValue,
		callNs, allocs, memBefore, memAfter, runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
	t.Log(report)

	if memAfter != memBefore {
		t.Errorf("guest memory grew from %d to %d bytes", memBefore, memAfter)
	}
	if allocs != 0 {
		t.Errorf("%.0f allocations per datapoint; want 0 for numbers", allocs)
	}
	if perValue > barNsPerValue {
		t.Errorf("added %.0f ns per value; the bar is %d ns", perValue, barNsPerValue)
	}
}

func timeRun(t *testing.T, p *pipeline.Plan, table pipeline.Table) time.Duration {
	t.Helper()
	dst := make([]abi.Value, len(p.Outputs()))
	runtime.GC()
	start := time.Now()
	page := p.NewPage()
	for _, row := range table.Rows {
		p.Datapoint(row, dst, page)
	}
	elapsed := time.Since(start)
	if len(page.Errors) > 0 {
		t.Fatalf("unexpected field error: %+v", page.Errors[0])
	}
	return elapsed
}

func callCost(t *testing.T, fn *host.Function) float64 {
	t.Helper()
	const calls = 1_000_000
	in := abi.Double(2.5)
	start := time.Now()
	for i := 0; i < calls; i++ {
		if _, err := fn.Evaluate(in, 0); err != nil {
			t.Fatal(err)
		}
	}
	return float64(time.Since(start).Nanoseconds()) / calls
}

// A STRING input is copied into a Go string on every call. With the target's
// default "leaking" collector that grew guest memory by about 20 bytes per
// call; the pinned -gc=conservative flag reuses it. Memory must stay flat.
func TestStringInputMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("skipped in -short mode")
	}
	k := kit.New(t)
	m := k.LoadDir(t, "../2-authoring/gallery/status-codes")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fn.Close()
	const calls = 200_000
	before := fn.MemoryBytes()
	in := abi.String("OVR")
	for i := 0; i < calls; i++ {
		if _, err := fn.Evaluate(in, 0); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	after := fn.MemoryBytes()
	t.Logf("\n| STRING inputs | Guest memory before | after | growth per call |\n| --- | --- | --- | --- |\n| %d | %d | %d | %.1f bytes |\n",
		calls, before, after, float64(after-before)/calls)
	if after != before {
		t.Errorf("guest memory grew from %d to %d bytes over %d string inputs", before, after, calls)
	}
}

// BenchmarkEvaluate is one call through the host, for comparing ABI options.
func BenchmarkEvaluate(b *testing.B) {
	k := kit.New(b)
	m := k.LoadDir(b, "../2-authoring/gallery/rating-curve")
	fn, err := m.NewFunction(k.Ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer fn.Close()
	_ = fn.Bind(map[string]host.Attribute{"Cr": host.DoubleAttr(4.2), "zero_flow": host.DoubleAttr(0.3), "exponent": host.DoubleAttr(1.6)})
	in := abi.Double(2.5)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := fn.Evaluate(in, 0); err != nil {
			b.Fatal(err)
		}
	}
}
