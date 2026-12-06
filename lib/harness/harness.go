// Package harness runs a test script (tests.go, the test_harness profile)
// against a library function. The two are separate modules: the function is
// the same WASM the pipeline runs, and the script only declares cases and
// judges results. The host sits between them.
//
//	script: dendra_cases → the case table (examples and properties)
//	for each example:  host calls the function, compares the result itself
//	for each property: host calls the function on every input, then asks
//	                   the script's rule (dendra_rule) about each result
package harness

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/host"
)

// Contract is the contract every test script compiles under.
var Contract = contract.Contract{Type: "test_harness"}

// Case is one declared case, decoded from the script's table.
type Case struct {
	Property  bool
	Name      string
	HasTime   bool
	Time      int64
	Attrs     []NamedValue
	Input     abi.Value   // example
	Want      int         // example: 0 none, 1 exact, 2 near, 3 null, 4 invalid
	WantValue abi.Value   // example
	Tolerance float64     // example
	Rule      uint32      // property
	Inputs    []abi.Value // property
}

// NamedValue is an attribute set on a case.
type NamedValue struct {
	Name  string
	Value abi.Value
}

const (
	wantNone = iota
	wantExact
	wantNear
	wantNull
	wantInvalid
)

// Run runs the script's cases against the function and reports each one.
func Run(ctx context.Context, fn, script *host.Module) (cases.Report, error) {
	if script.Contract.Profile() != abi.ProfileTestHarness {
		return cases.Report{}, &host.ProfileError{Want: abi.ProfileTestHarness, Got: script.Contract.Profile()}
	}
	si, err := script.Instantiate(ctx, nil)
	if err != nil {
		return cases.Report{}, err
	}
	defer si.Close()
	list, err := Declared(si)
	if err != nil {
		return cases.Report{}, err
	}
	var logs []string
	f, err := fn.NewFunction(ctx, func(l string) { logs = append(logs, l) })
	if err != nil {
		return cases.Report{}, err
	}
	defer f.Close()
	r := &runner{fn: f, con: fn.Contract, script: si}
	if err := r.pointers(); err != nil {
		return cases.Report{}, err
	}
	var rep cases.Report
	for _, c := range list {
		logs = nil
		res := cases.Result{Name: c.Name}
		if c.Property {
			res.Pass, res.Detail = r.property(c)
		} else {
			res.Pass, res.Detail = r.example(c)
		}
		res.Logs = logs
		rep.Results = append(rep.Results, res)
	}
	return rep, nil
}

type runner struct {
	fn     *host.Function
	con    contract.Contract
	script *host.Instance

	in, inStr, out, outStr uint32
}

func (r *runner) pointers() error {
	var err error
	for name, p := range map[string]*uint32{"dendra_in": &r.in, "dendra_in_str": &r.inStr, "dendra_rule_out": &r.out, "dendra_out_str": &r.outStr} {
		if *p, err = r.script.Ptr(name); err != nil {
			return err
		}
	}
	return nil
}

func (r *runner) bind(c Case) error {
	attrs := map[string]host.Attribute{}
	for _, a := range c.Attrs {
		i, ok := r.con.AttrIndex(a.Name)
		if !ok {
			return fmt.Errorf("the function has no attribute %q", a.Name)
		}
		h, err := attribute(r.con.Attributes[i], a.Value)
		if err != nil {
			return err
		}
		attrs[a.Name] = h
	}
	return r.fn.Bind(attrs)
}

// attribute turns a script's Value into the attribute the contract declares.
// A value_with_unit takes the contract's unit.
func attribute(decl contract.Attribute, v abi.Value) (host.Attribute, error) {
	attrType, _ := abi.ParseAttrType(decl.Type)
	switch {
	case attrType == abi.AttrBoolean && v.Type == abi.FieldTypeBoolean:
		return host.BoolAttr(v.Bits != 0), nil
	case attrType == abi.AttrString && v.Type == abi.FieldTypeString:
		return host.StringAttr(v.Str), nil
	case attrType == abi.AttrDouble || attrType == abi.AttrValueWithUnit:
		f, ok := v.Float()
		if !ok {
			break
		}
		if attrType == abi.AttrDouble {
			return host.DoubleAttr(f), nil
		}
		return host.UnitAttr(f, decl.UnitName), nil
	}
	return host.Attribute{}, fmt.Errorf("attribute %q is a %s; the script set %s", decl.Name, decl.Type, v.Text())
}

func (r *runner) example(c Case) (bool, string) {
	if c.Want == wantNone {
		return false, "this example has no expectation; end it with .Want, .WantNear, .WantNull, or .WantInvalid"
	}
	if err := r.bind(c); err != nil {
		return false, err.Error()
	}
	got, err := r.fn.Evaluate(c.Input, c.Time)
	if errors.Is(err, host.ErrNullInput) || errors.Is(err, host.ErrSpecialInput) {
		return false, err.Error()
	}
	if err != nil {
		return false, fmt.Sprintf("input  %s\n%s", c.Input.Text(), err)
	}
	var ok bool
	var want string
	switch c.Want {
	case wantNull:
		ok, want = got.IsNull(), "null"
	case wantInvalid:
		ok, want = got.IsInvalid(), "invalid"
	case wantExact:
		ok, want = got.Equal(c.WantValue, cases.Tolerance(0, c.WantValue)), c.WantValue.Text()
	case wantNear:
		ok, want = got.Equal(c.WantValue, c.Tolerance), fmt.Sprintf("%s ± %g", c.WantValue.Text(), c.Tolerance)
	}
	if ok {
		return true, ""
	}
	return false, fmt.Sprintf("input  %s\nwant   %s\ngot    %s", c.Input.Text(), want, got.Text())
}

func (r *runner) property(c Case) (bool, string) {
	if len(c.Inputs) == 0 {
		return false, "this rule has no inputs"
	}
	if err := r.bind(c); err != nil {
		return false, err.Error()
	}
	for _, in := range c.Inputs {
		out, err := r.fn.Evaluate(in, c.Time)
		if errors.Is(err, host.ErrNullInput) || errors.Is(err, host.ErrSpecialInput) {
			return false, err.Error()
		}
		if err != nil {
			return false, fmt.Sprintf("the function stopped at input %s: %v", in.Text(), err)
		}
		if err := r.write(r.in, r.inStr, in, c.Time); err != nil {
			return false, err.Error()
		}
		if err := r.write(r.out, r.outStr, out, c.Time); err != nil {
			return false, err.Error()
		}
		holds, err := r.script.Call("dendra_rule", uint64(c.Rule))
		if err != nil {
			return false, fmt.Sprintf("the rule itself stopped at input %s: %v", in.Text(), err)
		}
		if holds != 1 {
			return false, fmt.Sprintf("broke at input %s\ngot    %s\n(%d inputs checked)", in.Text(), out.Text(), len(c.Inputs))
		}
	}
	return true, ""
}

// write puts a Value in the 32-byte input-header layout. A special value is
// Type 0 with its kind in Bits.
func (r *runner) write(hdr, str uint32, v abi.Value, t int64) error {
	var h [abi.InHeaderSize]byte
	bits := v.Bits
	if v.IsSpecial() {
		bits = int64(v.Special)
	}
	binary.LittleEndian.PutUint32(h[abi.InOffType:], uint32(v.Type))
	binary.LittleEndian.PutUint64(h[abi.InOffBits:], uint64(bits))
	binary.LittleEndian.PutUint64(h[abi.InOffNum:], math.Float64bits(v.Num))
	binary.LittleEndian.PutUint64(h[abi.InOffTime:], uint64(t))
	mem := r.script.Memory()
	if v.Type == abi.FieldTypeString {
		if len(v.Str) > abi.InStrCap {
			return errors.New("string longer than 4096 bytes")
		}
		binary.LittleEndian.PutUint32(h[abi.InOffStrLen:], uint32(len(v.Str)))
		mem.WriteString(str, v.Str)
	}
	if !mem.Write(hdr, h[:]) {
		return errors.New("write rule value")
	}
	return nil
}

// Declared runs the script's tests(t) and decodes the case table.
func Declared(si *host.Instance) ([]Case, error) {
	ptr, err := si.Call("dendra_cases")
	if err != nil {
		return nil, fmt.Errorf("the test script stopped while declaring its cases: %w", err)
	}
	n, err := si.Call("dendra_cases_len")
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, errors.New("the test script declares no cases")
	}
	b, ok := si.Memory().Read(ptr, n)
	if !ok {
		return nil, errors.New("the case table is outside guest memory")
	}
	d := &decoder{b: b}
	list := make([]Case, d.u32())
	for i := range list {
		c := &list[i]
		c.Property = d.u8() == 2
		c.Name = d.str()
		c.HasTime = d.u8() == 1
		c.Time = int64(d.u64())
		c.Attrs = make([]NamedValue, d.u32())
		for j := range c.Attrs {
			c.Attrs[j] = NamedValue{Name: d.str(), Value: d.value()}
		}
		if c.Property {
			c.Rule = d.u32()
			c.Inputs = make([]abi.Value, d.u32())
			for j := range c.Inputs {
				c.Inputs[j] = d.value()
			}
			continue
		}
		c.Input = d.value()
		c.Want = int(d.u8())
		c.WantValue = d.value()
		c.Tolerance = math.Float64frombits(d.u64())
	}
	if d.err != nil {
		return nil, fmt.Errorf("the case table is malformed: %w", d.err)
	}
	if len(list) == 0 {
		return nil, errors.New("the test script declares no cases")
	}
	return list, nil
}

type decoder struct {
	b   []byte
	err error
}

func (d *decoder) take(n int) []byte {
	if d.err != nil || n > len(d.b) || n < 0 {
		d.err = errors.New("truncated")
		return make([]byte, max(n, 0))
	}
	out := d.b[:n]
	d.b = d.b[n:]
	return out
}

func (d *decoder) u8() byte    { return d.take(1)[0] }
func (d *decoder) u32() uint32 { return binary.LittleEndian.Uint32(d.take(4)) }
func (d *decoder) u64() uint64 { return binary.LittleEndian.Uint64(d.take(8)) }
func (d *decoder) str() string { return string(d.take(int(d.u32()))) }
func (d *decoder) value() abi.Value {
	t := abi.FieldType(d.u8())
	bits := int64(d.u64())
	num := math.Float64frombits(d.u64())
	s := d.str()
	if t == 0 {
		if bits != 0 && !abi.SpecialValue(bits).Known() && d.err == nil {
			d.err = fmt.Errorf("unknown special value %d", bits)
		}
		return abi.Value{Special: abi.SpecialValue(bits)}
	}
	return abi.Value{Type: t, Bits: bits, Num: num, Str: s}
}
