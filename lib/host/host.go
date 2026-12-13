// Package host loads compiled modules with wazero and calls them. It is the
// one host the API, the code-library server, and the test runners share:
// loading, the ABI and profile checks, attribute binding, the call, and
// what happens when a module traps.
package host

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

// Host owns two wazero runtimes. Load many modules into them. A
// record_evaluate module is compiled into recordRT, which does not watch
// the context: that profile's source check makes every call bounded, and
// the watchdog would otherwise cost a goroutine per call. Every other
// profile is compiled into otherRT, which closes the guest when the
// context is cancelled, so a loop still stops.
type Host struct {
	recordRT wazero.Runtime
	otherRT  wazero.Runtime
	seq      atomic.Int64
	canon    func(string) (string, error)
	closed   atomic.Bool
}

// Options configures a Host.
type Options struct {
	// CanonicalUnit maps a unit name to its canonical form so "m" and "meter"
	// compare equal when binding a value, delta, or range that carries a unit.
	// nil compares the names as written. The magnitudes are not converted.
	CanonicalUnit func(string) (string, error)
}

// New starts both runtimes and defines env.log, the one import a module may
// use, on each. Linear memory cannot grow past abi.MaxMemoryPages on
// either. Load also refuses a module that declares a higher maximum;
// wazero would otherwise clamp it. A caller cannot choose a runtime:
// Load uses the contract's profile.
func New(ctx context.Context, opt Options) (*Host, error) {
	recordRT, err := newRuntime(ctx, false)
	if err != nil {
		return nil, err
	}
	otherRT, err := newRuntime(ctx, true)
	if err != nil {
		_ = recordRT.Close(ctx)
		return nil, err
	}
	return &Host{recordRT: recordRT, otherRT: otherRT, canon: opt.CanonicalUnit}, nil
}

// newRuntime starts one runtime. closeOnDone is false only for
// record_evaluate, whose calls are bounded by the source check.
func newRuntime(ctx context.Context, closeOnDone bool) (wazero.Runtime, error) {
	cfg := wazero.NewRuntimeConfig().
		WithCloseOnContextDone(closeOnDone).
		WithMemoryLimitPages(abi.MaxMemoryPages)
	rt := wazero.NewRuntimeWithConfig(ctx, cfg)
	_, err := rt.NewHostModuleBuilder("env").
		NewFunctionBuilder().
		WithGoModuleFunction(api.GoModuleFunc(hostLog), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}, nil).
		Export("log").
		Instantiate(ctx)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, err
	}
	return rt, nil
}

// Close frees both runtimes and every module in them.
func (h *Host) Close(ctx context.Context) error {
	h.closed.Store(true)
	err1 := h.recordRT.Close(ctx)
	err2 := h.otherRT.Close(ctx)
	return errors.Join(err1, err2)
}

// runtimeFor is the runtime a profile is compiled into. record_evaluate is
// the only profile whose source check guarantees a bounded call, so it is
// the only one that runs without cancellation.
func (h *Host) runtimeFor(p abi.Profile) wazero.Runtime {
	if p == abi.ProfileRecordEvaluate {
		return h.recordRT
	}
	return h.otherRT
}

// Module is compiled WASM that passed the import and export checks for its
// contract's profile. Make instances from it with the profile adapters:
// NewFunction, NewTransform, or harness.Load.
type Module struct {
	h        *Host
	rt       wazero.Runtime
	compiled wazero.CompiledModule
	Contract contract.Contract
}

// Exports each profile must have, all () -> i32 unless listed in params.
// ProfileDatapointEvaluate (FunctionType 2) is absent on purpose: that
// pipeline has no prelude yet, so there is no export list to require.
var requiredExports = map[abi.Profile][]string{
	abi.ProfileRecordEvaluate: {
		"dendra_abi", "dendra_profile", "evaluate",
		"dendra_in", "dendra_in_str", "dendra_out", "dendra_out_str",
		"dendra_attr", "dendra_attr_len", "dendra_attr_str",
	},
	abi.ProfilePayloadTransform: {
		"dendra_abi", "dendra_profile", "transform",
		"dendra_row_in", "dendra_row_in_slots", "dendra_row_in_str",
		"dendra_row_out", "dendra_row_out_slots", "dendra_row_out_str",
		"dendra_attr", "dendra_attr_len", "dendra_attr_str",
	},
	abi.ProfileTestHarness: {
		"dendra_abi", "dendra_profile", "dendra_cases", "dendra_cases_len",
		"dendra_in", "dendra_in_str", "dendra_rule_out", "dendra_out_str",
		"dendra_rule",
	},
}

var i32Params = map[string]int{"dendra_rule": 1}

// Load compiles wasm and checks it against the contract: only env.log may be
// imported, the profile's exports must be present with the right shapes, and
// the module must report ABI version 1 and the contract's profile. Every
// exported memory must declare a maximum no higher than abi.MaxMemoryPages.
func (h *Host) Load(ctx context.Context, wasm []byte, c contract.Contract) (*Module, error) {
	if err := c.Check(); err != nil {
		return nil, err
	}
	if err := checkMemoryMaximum(ctx, wasm); err != nil {
		return nil, err
	}
	rt := h.runtimeFor(c.Profile())
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, fmt.Errorf("not a valid module: %w", err)
	}
	m := &Module{h: h, rt: rt, compiled: compiled, Contract: c}
	if err := m.check(ctx); err != nil {
		_ = compiled.Close(ctx)
		return nil, err
	}
	return m, nil
}

// checkMemoryMaximum reads the maximum the binary declares. The host runtime
// caps memory at abi.MaxMemoryPages, and wazero then rewrites a higher
// declaration down to that cap, so this compile uses the default limit.
// A missing maximum or one above the cap is refused. The compiled module
// is thrown away; Load compiles again on the host runtime.
func checkMemoryMaximum(ctx context.Context, wasm []byte) error {
	rt := wazero.NewRuntime(ctx)
	defer func() { _ = rt.Close(ctx) }()
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return fmt.Errorf("not a valid module: %w", err)
	}
	defer func() { _ = compiled.Close(ctx) }()

	mems := compiled.ExportedMemories()
	if len(mems) == 0 {
		return errors.New("the module exports no memory, so it has no maximum")
	}
	for name, mem := range mems {
		max, limited := mem.Max()
		if !limited {
			return fmt.Errorf("exported memory %s has no maximum", name)
		}
		if max > abi.MaxMemoryPages {
			return fmt.Errorf("exported memory %s allows %d pages; the limit is %d", name, max, abi.MaxMemoryPages)
		}
	}
	return nil
}

func (m *Module) check(ctx context.Context) error {
	for _, f := range m.compiled.ImportedFunctions() {
		mod, name, _ := f.Import()
		if mod != "env" || name != "log" {
			return fmt.Errorf("module imports %s.%s; only env.log is allowed", mod, name)
		}
		if !slices.Equal(f.ParamTypes(), []api.ValueType{api.ValueTypeI32, api.ValueTypeI32}) || len(f.ResultTypes()) != 0 {
			return errors.New("module imports env.log with the wrong signature; want (i32, i32)")
		}
	}
	want := m.Contract.Profile()
	exports := m.compiled.ExportedFunctions()
	for _, name := range []string{"dendra_abi", "dendra_profile"} {
		if def, ok := exports[name]; !ok || len(def.ParamTypes()) != 0 || !slices.Equal(def.ResultTypes(), []api.ValueType{api.ValueTypeI32}) {
			return fmt.Errorf("module has no %s() -> i32 export, so it cannot say what it is; rebuild it with the current prelude", name)
		}
	}
	if err := m.checkIdentity(ctx, want); err != nil {
		return err
	}
	for _, name := range requiredExports[want] {
		def, ok := exports[name]
		if !ok {
			return fmt.Errorf("module is missing export %s, which a %s module must have", name, want)
		}
		params := make([]api.ValueType, i32Params[name])
		for i := range params {
			params[i] = api.ValueTypeI32
		}
		if !slices.Equal(def.ParamTypes(), params) || !slices.Equal(def.ResultTypes(), []api.ValueType{api.ValueTypeI32}) {
			return fmt.Errorf("export %s has params %v and results %v; want %d i32 params and one i32 result",
				name, def.ParamTypes(), def.ResultTypes(), len(params))
		}
	}
	return nil
}

// checkIdentity asks the module its ABI version and profile.
func (m *Module) checkIdentity(ctx context.Context, want abi.Profile) error {
	inst, err := m.instantiate(ctx, nil)
	if err != nil {
		return err
	}
	defer inst.close()
	ver, err := inst.call("dendra_abi")
	if err != nil {
		return err
	}
	if ver != abi.Version {
		return fmt.Errorf("module speaks ABI version %d; this host speaks %d", ver, abi.Version)
	}
	got, err := inst.call("dendra_profile")
	if err != nil {
		return err
	}
	if abi.Profile(got) != want {
		return &ProfileError{Want: want, Got: abi.Profile(got)}
	}
	return nil
}

// ProfileError is a module used where its profile does not fit, such as a
// record function attached to an integration.
type ProfileError struct{ Want, Got abi.Profile }

func (e *ProfileError) Error() string {
	return fmt.Sprintf("module is a %s module (profile %d) but is being loaded as %s (profile %d)",
		e.Got, int32(e.Got), e.Want, int32(e.Want))
}

// Close frees the compiled module.
func (m *Module) Close(ctx context.Context) error { return m.compiled.Close(ctx) }

// LogFunc receives each line a module logs. nil drops them.
type LogFunc func(line string)

// Instance is one running copy of a module. Profile adapters wrap it; the
// test harness uses it directly.
type Instance struct {
	ctx   context.Context
	mod   api.Module
	mem   api.Memory
	sink  *logSink
	fns   map[string]api.Function
	stack [8]uint64
}

type logSink struct {
	forward   LogFunc
	lastTrap  string
	lastLines []string
}

type sinkKey struct{}

func hostLog(ctx context.Context, mod api.Module, stack []uint64) {
	s, _ := ctx.Value(sinkKey{}).(*logSink)
	if s == nil {
		return
	}
	ptr, n := uint32(stack[0]), uint32(stack[1])
	if n > abi.LogCap {
		n = abi.LogCap
	}
	b, ok := mod.Memory().Read(ptr, n)
	if !ok {
		return
	}
	line := string(b)
	if reason, ok := strings.CutPrefix(line, "trap: "); ok {
		s.lastTrap = reason
		return
	}
	if s.forward != nil {
		s.forward(line)
	}
}

func (m *Module) instantiate(ctx context.Context, logs LogFunc) (*Instance, error) {
	if m.h.closed.Load() {
		return nil, errors.New("host is closed")
	}
	sink := &logSink{forward: logs}
	ictx := context.WithValue(ctx, sinkKey{}, sink)
	name := fmt.Sprintf("guest-%d", m.h.seq.Add(1))
	// TinyGo's c-shared build exports _initialize, which sets up the heap and
	// runs package initializers. Skipping it lets the first allocations land
	// on the stack.
	var start []string
	if _, ok := m.compiled.ExportedFunctions()["_initialize"]; ok {
		start = []string{"_initialize"}
	}
	mod, err := m.rt.InstantiateModule(ictx, m.compiled, wazero.NewModuleConfig().WithName(name).WithStartFunctions(start...))
	if err != nil {
		return nil, fmt.Errorf("instantiate: %w", err)
	}
	return &Instance{ctx: ictx, mod: mod, mem: mod.Memory(), sink: sink, fns: map[string]api.Function{}}, nil
}

// Instantiate starts a copy of the module. logs may be nil.
func (m *Module) Instantiate(ctx context.Context, logs LogFunc) (*Instance, error) {
	return m.instantiate(ctx, logs)
}

func (in *Instance) close() { _ = in.mod.Close(in.ctx) }

// Close stops the instance.
func (in *Instance) Close() { in.close() }

// Memory is the instance's linear memory.
func (in *Instance) Memory() api.Memory { return in.mem }

// Call runs an export that returns one i32. A trap comes back as *TrapError.
func (in *Instance) Call(name string, params ...uint64) (uint32, error) {
	return in.call(name, params...)
}

func (in *Instance) call(name string, params ...uint64) (uint32, error) {
	fn, ok := in.fns[name]
	if !ok {
		// wazero builds a call engine per ExportedFunction; look each up once.
		if fn = in.mod.ExportedFunction(name); fn == nil {
			return 0, fmt.Errorf("export %s is missing", name)
		}
		in.fns[name] = fn
	}
	copy(in.stack[:], params)
	if err := fn.CallWithStack(in.ctx, in.stack[:]); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return 0, err
		}
		return 0, in.trap(err)
	}
	return uint32(in.stack[0]), nil
}

// TrapError is a module that stopped mid-call: a panic in the author's code,
// a wrong output type, or a broken ABI rule. The prelude logs a reason before
// it traps when it can.
type TrapError struct {
	Reason string
	Err    error
}

func (e *TrapError) Error() string { return "function stopped: " + e.Reason }
func (e *TrapError) Unwrap() error { return e.Err }

func (in *Instance) trap(err error) error {
	reason := in.sink.lastTrap
	in.sink.lastTrap = ""
	if reason == "" {
		reason = strings.SplitN(err.Error(), "\n", 2)[0]
		if strings.Contains(reason, "unreachable") {
			reason = "the code panicked (" + reason + ")"
		}
	}
	return &TrapError{Reason: reason, Err: err}
}

// Ptr calls a pointer export such as dendra_in.
func (in *Instance) Ptr(name string) (uint32, error) { return in.call(name) }
