// Package compile turns a contract and an author file into WASM. Each build
// runs TinyGo offline in its own scratch folder with the pinned flags.
// Problems in the author's code come back as diagnostics on the author's own
// line numbers, never the prelude's.
package compile

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/check"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

// wasmTarget is TinyGo 0.43's wasm-unknown target with one added linker
// flag, --max-memory for abi.MaxMemoryPages. The file is the pin. Compile
// passes it as -target, and the cache key hashes these bytes rather than
// the path of the scratch copy.
//
//go:embed wasm-unknown.json
var wasmTarget []byte

// Flags are the pinned TinyGo flags. The wasm-unknown target defaults to the
// "leaking" collector, which never reuses memory: every STRING input or
// transform row would grow the guest for the life of the instance.
// -gc=conservative keeps memory flat for about 20 ns per call (demo 1.2).
// Compile replaces -target=wasm-unknown with wasm-unknown.json from this
// package, so the linker pin is not TinyGo's own copy of that target.
var Flags = []string{"-target=wasm-unknown", "-scheduler=none", "-gc=conservative", "-no-debug"}

// MaxSource bounds the author file.
const MaxSource = 64 << 10

// MaxWASM bounds the module TinyGo writes.
const MaxWASM = 1 << 20

// Timeout bounds one TinyGo run.
const Timeout = 30 * time.Second

// DataLimit is the writable memory (RLIMIT_DATA) of one TinyGo process,
// in bytes: 512 MiB plus 16 MiB per CPU this process may run on. LLVM
// starts a thread per CPU, and each thread's stack and malloc arena count
// toward the limit. Measured on Linux with TinyGo 0.43: a cold compile
// needs 256 MiB on 1 CPU and 384 MiB on 10. RLIMIT_AS is not used because
// it counts reserved address space, and those per-thread reservations put
// a normal compile above 2 GiB on 10 CPUs. Linux applies the limit with
// ulimit before exec. Other systems ignore it.
func DataLimit() uint64 {
	return 512<<20 + 16<<20*uint64(runtime.NumCPU())
}

// SlotWait is how long a cache miss waits for a compile slot.
const SlotWait = 10 * time.Second

// ErrBusy means every compile slot was taken for SlotWait. The code server
// maps it to ResourceExhausted. A cache hit does not take a slot, so it
// cannot return this error.
var ErrBusy = errors.New("all compile slots are busy")

// ErrTimeout means TinyGo's own time limit was reached. The code server
// matches it with errors.Is and maps it to DeadlineExceeded. A deadline
// already set on the request is a different error, and the server checks
// that one separately.
var ErrTimeout = errors.New("tinygo build timed out")

// callLimits is the limit set for one Compile. Zero fields on Compiler
// mean the package defaults. The values stay local so concurrent calls
// never write the shared Compiler.
type callLimits struct {
	timeout   time.Duration
	maxSource int
	maxWASM   int
	dataLimit uint64
	slotWait  time.Duration
}

// Diagnostic is one problem, on a line of the author file. The rules live in
// check so the browser and this compiler report the same ones.
type Diagnostic = check.Diagnostic

// Result is a finished compile. WASM is nil when there are diagnostics.
type Result struct {
	WASM        []byte
	Hash        string // sha256 of WASM, hex
	Cached      bool
	Diagnostics []Diagnostic
}

// OK reports whether the compile produced a module.
func (r *Result) OK() bool { return len(r.Diagnostics) == 0 && r.WASM != nil }

// Compiler runs TinyGo. It is safe for concurrent use. Zero values of the
// limit fields mean the defaults above. Compile reads those fields and
// does not write them: filling the defaults onto this struct would race
// when two calls run at once. Slots == 0 means unlimited.
type Compiler struct {
	TinyGo   string // path to the tinygo binary
	Version  string // `tinygo version` output, part of the cache key
	CacheDir string // "" disables the cache

	Timeout   time.Duration
	MaxSource int
	MaxWASM   int
	DataLimit uint64
	Slots     int
	SlotWait  time.Duration

	slotOnce sync.Once
	slots    chan struct{}
}

// New finds TinyGo on PATH. cacheDir may be "". The limit fields start at
// the package defaults; a caller may overwrite them before Compile.
func New(cacheDir string) (*Compiler, error) {
	bin, err := exec.LookPath("tinygo")
	if err != nil {
		return nil, errors.New("tinygo is not on PATH; install TinyGo 0.43 (see README)")
	}
	out, err := exec.Command(bin, "version").Output()
	if err != nil {
		return nil, fmt.Errorf("tinygo version: %w", err)
	}
	if cacheDir != "" {
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			return nil, err
		}
	}
	return &Compiler{
		TinyGo:    bin,
		Version:   strings.TrimSpace(string(out)),
		CacheDir:  cacheDir,
		Timeout:   Timeout,
		MaxSource: MaxSource,
		MaxWASM:   MaxWASM,
		DataLimit: DataLimit(),
		SlotWait:  SlotWait,
	}, nil
}

func (c *Compiler) limits() callLimits {
	lim := callLimits{
		timeout:   c.Timeout,
		maxSource: c.MaxSource,
		maxWASM:   c.MaxWASM,
		dataLimit: c.DataLimit,
		slotWait:  c.SlotWait,
	}
	if lim.timeout <= 0 {
		lim.timeout = Timeout
	}
	if lim.maxSource <= 0 {
		lim.maxSource = MaxSource
	}
	if lim.maxWASM <= 0 {
		lim.maxWASM = MaxWASM
	}
	if lim.dataLimit == 0 {
		lim.dataLimit = DataLimit()
	}
	if lim.slotWait <= 0 {
		lim.slotWait = SlotWait
	}
	// The slot channel is published once. sync.Once makes that write safe
	// for the callers that share this Compiler.
	c.slotOnce.Do(func() {
		if c.Slots > 0 {
			c.slots = make(chan struct{}, c.Slots)
		}
	})
	return lim
}

// Compile builds one module. err is for problems with the build machinery,
// including ErrBusy and ErrTimeout. Problems with the author's code, a
// data-limit failure, or the module TinyGo produced, are diagnostics and
// are not cached.
func (c *Compiler) Compile(ctx context.Context, con contract.Contract, author []byte) (*Result, error) {
	lim := c.limits()
	if err := con.Check(); err != nil {
		return &Result{Diagnostics: []Diagnostic{{Message: err.Error()}}}, nil
	}
	if len(author) > lim.maxSource {
		return &Result{Diagnostics: []Diagnostic{{Message: fmt.Sprintf("the file is %d bytes; the limit is %d", len(author), lim.maxSource)}}}, nil
	}
	authorName := prelude.AuthorFile(con.Profile())
	pre, err := prelude.Render(con)
	if err != nil {
		return nil, err
	}
	attrs := make([]string, len(con.Attributes))
	for i, a := range con.Attributes {
		attrs[i] = contract.AccessorName(a.Name)
	}
	// Rules are the source check, including the record-only rules once the
	// profile is known. A type error is left for TinyGo, which reports it
	// on the author's line.
	k := check.New(authorName, pre)
	k.Profile = con.Profile().String()
	k.Attributes = attrs
	if d := k.Rules(author); len(d) > 0 {
		return &Result{Diagnostics: d}, nil
	}

	key := c.cacheKey(con.Profile(), pre, author)
	if wasm, ok := c.cached(key); ok {
		return &Result{WASM: wasm, Hash: hashOf(wasm), Cached: true}, nil
	}
	if err := c.acquire(ctx, lim.slotWait); err != nil {
		return nil, err
	}
	defer c.release()

	dir, err := os.MkdirTemp("", "codelib-build-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	targetPath := filepath.Join(dir, "wasm-unknown.json")
	files := map[string][]byte{
		"go.mod":            []byte("module guest\n\ngo 1.24\n"),
		"prelude.go":        pre,
		authorName:          author,
		"wasm-unknown.json": wasmTarget,
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			return nil, err
		}
	}

	ctx, cancel := context.WithTimeout(ctx, lim.timeout)
	defer cancel()
	args := []string{"build", "-o", "module.wasm"}
	for _, flag := range Flags {
		if flag == "-target=wasm-unknown" || strings.HasPrefix(flag, "-target=") {
			flag = "-target=" + targetPath
		}
		args = append(args, flag)
	}
	args = append(args, ".")
	cmd := c.command(ctx, lim.dataLimit, args)
	cmd.Dir = dir
	cmd.Env = childEnv()
	out, err := cmd.CombinedOutput()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%w after %s", ErrTimeout, lim.timeout)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		// A data-limit failure has no author line. It is a diagnostic, not
		// a broken build, and it is not cached: a higher limit may compile it.
		if d, ok := dataLimitDiagnostic(out, lim.dataLimit); ok {
			return &Result{Diagnostics: []Diagnostic{d}}, nil
		}
		d := diagnostics(out, authorName, author)
		if len(d) == 0 {
			return nil, fmt.Errorf("tinygo build failed without a diagnostic: %v\n%s", err, out)
		}
		return &Result{Diagnostics: check.Rewrite(d, author, attrs)}, nil
	}
	wasm, err := os.ReadFile(filepath.Join(dir, "module.wasm"))
	if err != nil {
		return nil, err
	}
	if len(wasm) > lim.maxWASM {
		return &Result{Diagnostics: []Diagnostic{{Message: fmt.Sprintf("the compiled module is %d bytes; the limit is %d", len(wasm), lim.maxWASM)}}}, nil
	}
	if d, ok := inspectModule(ctx, wasm, con.Profile()); ok {
		return &Result{Diagnostics: []Diagnostic{d}}, nil
	}
	c.store(key, wasm)
	return &Result{WASM: wasm, Hash: hashOf(wasm)}, nil
}

// childEnv passes TinyGo only what it needs to find its toolchain and its
// cache. The server's environment holds service keys; the TinyGo child
// does not get them.
func childEnv() []string {
	env := []string{"GOPROXY=off", "GOFLAGS=-mod=mod", "GOTOOLCHAIN=local", "GOWORK=off"}
	for _, name := range []string{"PATH", "HOME", "TMPDIR", "GOCACHE", "XDG_CACHE_HOME", "TINYGOROOT", "GOROOT"} {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

func (c *Compiler) acquire(ctx context.Context, slotWait time.Duration) error {
	if c.slots == nil {
		return nil
	}
	timer := time.NewTimer(slotWait)
	defer timer.Stop()
	select {
	case c.slots <- struct{}{}:
		return nil
	case <-timer.C:
		return ErrBusy
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Compiler) release() {
	if c.slots == nil {
		return
	}
	<-c.slots
}

// entryExport is the export that shows a module is the profile it claims.
// A test harness does not export the author's tests function. The prelude
// exports dendra_cases, and that is what the host calls.
func entryExport(p abi.Profile) (string, bool) {
	switch p {
	case abi.ProfileRecordEvaluate:
		return "evaluate", true
	case abi.ProfilePayloadTransform:
		return "transform", true
	case abi.ProfileTestHarness:
		return "dendra_cases", true
	default:
		return "", false
	}
}

// inspectModule checks the module TinyGo wrote, without instantiating it.
// The host's full export list and the ABI identity calls are stage 6a.
// ok is true when d is a problem.
func inspectModule(ctx context.Context, wasm []byte, profile abi.Profile) (Diagnostic, bool) {
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return Diagnostic{Message: fmt.Sprintf("the compiled module is not valid: %v", err)}, true
	}
	defer compiled.Close(ctx)

	for _, f := range compiled.ImportedFunctions() {
		mod, name, _ := f.Import()
		if mod != "env" || name != "log" || !i32Pair(f) {
			return Diagnostic{Message: fmt.Sprintf("the module imports %s.%s; only env.log (i32, i32) is allowed", mod, name)}, true
		}
	}
	if len(compiled.ImportedMemories()) != 0 {
		return Diagnostic{Message: "the module imports a memory; only env.log (i32, i32) is allowed"}, true
	}

	entry, ok := entryExport(profile)
	if !ok {
		return Diagnostic{Message: fmt.Sprintf("the module's profile %s has no entry export", profile)}, true
	}
	exports := compiled.ExportedFunctions()
	for _, name := range []string{"dendra_abi", "dendra_profile", entry} {
		if _, ok := exports[name]; !ok {
			return Diagnostic{Message: fmt.Sprintf("the module is missing export %s", name)}, true
		}
	}

	mems := compiled.ExportedMemories()
	if len(mems) == 0 {
		return Diagnostic{Message: "the module exports no memory, so it has no maximum"}, true
	}
	for name, mem := range mems {
		max, limited := mem.Max()
		if !limited {
			return Diagnostic{Message: fmt.Sprintf("exported memory %s has no maximum", name)}, true
		}
		if max > abi.MaxMemoryPages {
			return Diagnostic{Message: fmt.Sprintf("exported memory %s allows %d pages; the limit is %d", name, max, abi.MaxMemoryPages)}, true
		}
	}
	return Diagnostic{}, false
}

func i32Pair(f api.FunctionDefinition) bool {
	return len(f.ParamTypes()) == 2 && f.ParamTypes()[0] == api.ValueTypeI32 && f.ParamTypes()[1] == api.ValueTypeI32 && len(f.ResultTypes()) == 0
}

// CompileDir compiles a function folder: contract.json plus the profile's
// author file (evaluate.go, transform.go, or tests.go).
func (c *Compiler) CompileDir(ctx context.Context, dir string) (contract.Contract, *Result, error) {
	con, err := contract.Read(filepath.Join(dir, "contract.json"))
	if err != nil {
		return con, nil, err
	}
	src, err := os.ReadFile(filepath.Join(dir, prelude.AuthorFile(con.Profile())))
	if err != nil {
		return con, nil, err
	}
	r, err := c.Compile(ctx, con, src)
	return con, r, err
}

// CheckSource enforces the author rules. It is the same function the browser
// checker runs. profile selects the record-only rules; pass the contract
// profile's name, or "" for the rules every profile shares.
func CheckSource(profile, name string, src []byte) []Diagnostic {
	return check.CheckSource(profile, name, src)
}

// PreludeProblem restates a problem reported inside the prelude in terms of
// the author's file, usually the entry point's name or signature.
func PreludeProblem(msg, authorName string, author []byte) Diagnostic {
	return check.PreludeProblem(msg, authorName, author)
}

// diagLine matches "path/file.go:12:5: message".
var diagLine = regexp.MustCompile(`^(?:\./)?([^\s:]+\.go):(\d+):(\d+): (.*)$`)

// diagnostics turns TinyGo's output into author-line diagnostics. A problem
// reported inside the prelude almost always means the author's function has
// the wrong name or signature, so it is described in those terms.
func diagnostics(out []byte, authorName string, author []byte) []Diagnostic {
	var d []Diagnostic
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		m := diagLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		file := filepath.Base(m[1])
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		msg := strings.TrimSpace(m[4])
		var diag Diagnostic
		switch file {
		case authorName:
			diag = Diagnostic{Line: ln, Column: col, Message: msg}
		case "prelude.go":
			diag = check.PreludeProblem(msg, authorName, author)
		default:
			continue
		}
		if k := diag.String(); !seen[k] {
			seen[k] = true
			d = append(d, diag)
		}
	}
	return d
}

func (c *Compiler) cacheKey(p abi.Profile, pre, author []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%x\x00%d\x00", c.Version, strings.Join(Flags, " "), prelude.Version, sha256.Sum256(wasmTarget), p)
	h.Write(pre)
	h.Write([]byte{0})
	h.Write(author)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *Compiler) cached(key string) ([]byte, bool) {
	if c.CacheDir == "" {
		return nil, false
	}
	b, err := os.ReadFile(filepath.Join(c.CacheDir, key+".wasm"))
	return b, err == nil
}

func (c *Compiler) store(key string, wasm []byte) {
	if c.CacheDir == "" {
		return
	}
	// Two compiles of the same input share a key. A fixed temp name would
	// let them write one file at the same time.
	f, err := os.CreateTemp(c.CacheDir, key+"-*.tmp")
	if err != nil {
		return
	}
	name := f.Name()
	_, werr := f.Write(wasm)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		return
	}
	if err := os.Rename(name, filepath.Join(c.CacheDir, key+".wasm")); err != nil {
		_ = os.Remove(name)
	}
}

// dataLimitDiagnostic reports a compile the data limit stopped. TinyGo's
// own text is a Go stack trace. That is not an author error, and it must
// not be handed back as a server failure.
func dataLimitDiagnostic(out []byte, limit uint64) (Diagnostic, bool) {
	s := string(out)
	if !strings.Contains(s, "runtime: out of memory") &&
		!strings.Contains(s, "cannot allocate memory") &&
		!strings.Contains(s, "pthread_create failed") {
		return Diagnostic{}, false
	}
	return Diagnostic{Message: fmt.Sprintf("the function needs more memory to compile than the limit allows (%d MiB)", limit>>20)}, true
}

func hashOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Summary is the diagnostics as text, one per line.
func (r *Result) Summary() string {
	var b bytes.Buffer
	for _, d := range r.Diagnostics {
		b.WriteString(d.String())
		b.WriteByte('\n')
	}
	return b.String()
}
