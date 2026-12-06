package host

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

// Attribute is one datastream attribute value, as the DatastreamAttribute
// oneof holds it. Num is the magnitude of a double or a value_with_unit,
// and the first magnitude of a delta or a range. Num1 is the second.
// Unit is set only when the type carries one.
type Attribute struct {
	Type abi.AttrType
	Bool bool
	Num  float64
	Num1 float64
	Str  string
	Unit string
}

func BoolAttr(v bool) Attribute      { return Attribute{Type: abi.AttrBoolean, Bool: v} }
func DoubleAttr(v float64) Attribute { return Attribute{Type: abi.AttrDouble, Num: v} }
func StringAttr(v string) Attribute  { return Attribute{Type: abi.AttrString, Str: v} }
func UnitAttr(v float64, unit string) Attribute {
	return Attribute{Type: abi.AttrValueWithUnit, Num: v, Unit: unit}
}

// DeltaAttr is a delta_with_unit. first is double_value1 and second is
// double_value2. The host compares unit with the contract and does not
// convert either magnitude.
func DeltaAttr(first, second float64, unit string) Attribute {
	return Attribute{Type: abi.AttrDeltaWithUnit, Num: first, Num1: second, Unit: unit}
}

// RangeAttr is a range_with_unit. first is double_value1 and second is
// double_value2. The host compares unit with the contract and does not
// convert either magnitude.
func RangeAttr(first, second float64, unit string) Attribute {
	return Attribute{Type: abi.AttrRangeWithUnit, Num: first, Num1: second, Unit: unit}
}

// Function is a running record_evaluate module.
type Function struct {
	ctx  context.Context
	m    *Module
	logs LogFunc
	inst *Instance
	out  abi.FieldType

	in, inStr, outPtr, outStr, attr, attrStr uint32

	slots   []byte // the bound attribute slots, rewritten after a trap
	strArea []byte
	hdr     [abi.InHeaderSize]byte
}

// NewFunction starts a record_evaluate instance. logs may be nil.
func (m *Module) NewFunction(ctx context.Context, logs LogFunc) (*Function, error) {
	if p := m.Contract.Profile(); p != abi.ProfileRecordEvaluate {
		return nil, &ProfileError{Want: abi.ProfileRecordEvaluate, Got: p}
	}
	f := &Function{ctx: ctx, m: m, logs: logs, out: m.Contract.Output()}
	if err := f.start(ctx); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *Function) start(ctx context.Context) error {
	inst, err := f.m.instantiate(ctx, f.logs)
	if err != nil {
		return err
	}
	ptrs := map[string]*uint32{
		"dendra_in": &f.in, "dendra_in_str": &f.inStr, "dendra_out": &f.outPtr,
		"dendra_out_str": &f.outStr, "dendra_attr": &f.attr, "dendra_attr_str": &f.attrStr,
	}
	for name, p := range ptrs {
		if *p, err = inst.Ptr(name); err != nil {
			inst.close()
			return err
		}
	}
	n, err := inst.Ptr("dendra_attr_len")
	if err != nil {
		inst.close()
		return err
	}
	if int(n) != len(f.m.Contract.Attributes) {
		inst.close()
		return fmt.Errorf("module has %d attribute slots; its contract declares %d", n, len(f.m.Contract.Attributes))
	}
	f.inst = inst
	if f.slots != nil {
		return f.writeAttributes()
	}
	return nil
}

// Close stops the instance.
func (f *Function) Close() {
	if f.inst != nil {
		f.inst.close()
	}
}

// BindError is an attribute problem found before any value is evaluated. In
// the API it is a plan error, not a missing value per row.
type BindError struct{ Msg string }

func (e *BindError) Error() string { return e.Msg }

// Bind writes the datastream's attributes into guest memory once. Names the
// contract does not declare are ignored. A missing required name, a value of
// another type, or a value, delta, or range in another unit is a *BindError.
// The unit is compared, never converted. Both magnitudes of a delta or a
// range are written; the slot already has room for the second.
func (f *Function) Bind(attrs map[string]Attribute) error {
	slots, area, err := encodeAttributes(f.m.Contract, attrs, f.m.h.canon)
	if err != nil {
		return err
	}
	f.slots, f.strArea = slots, area
	return f.writeAttributes()
}

func encodeAttributes(c contract.Contract, attrs map[string]Attribute, canon func(string) (string, error)) ([]byte, []byte, error) {
	slots := make([]byte, len(c.Attributes)*abi.SlotSize)
	var area []byte
	for i, decl := range c.Attributes {
		a, ok := attrs[decl.Name]
		if !ok {
			if decl.Required {
				return nil, nil, &BindError{fmt.Sprintf("attribute %q is required by the function and the datastream does not set it", decl.Name)}
			}
			continue
		}
		want, _ := abi.ParseAttrType(decl.Type)
		if a.Type != want {
			return nil, nil, &BindError{fmt.Sprintf("attribute %q is a %s; the function expects a %s", decl.Name, a.Type, want)}
		}
		s := slots[i*abi.SlotSize : (i+1)*abi.SlotSize]
		binary.LittleEndian.PutUint32(s[abi.SlotOffKind:], uint32(a.Type))
		switch a.Type {
		case abi.AttrBoolean:
			if a.Bool {
				binary.LittleEndian.PutUint64(s[abi.SlotOffNum0:], math.Float64bits(1))
			}
		case abi.AttrDouble:
			binary.LittleEndian.PutUint64(s[abi.SlotOffNum0:], math.Float64bits(a.Num))
		case abi.AttrString:
			binary.LittleEndian.PutUint32(s[abi.SlotOffStrOff:], uint32(len(area)))
			binary.LittleEndian.PutUint32(s[abi.SlotOffStrLen:], uint32(len(a.Str)))
			area = append(area, a.Str...)
		case abi.AttrValueWithUnit, abi.AttrDeltaWithUnit, abi.AttrRangeWithUnit:
			same, err := sameUnit(a.Unit, decl.UnitName, canon)
			if err != nil {
				return nil, nil, &BindError{fmt.Sprintf("attribute %q: %v", decl.Name, err)}
			}
			if !same {
				return nil, nil, &BindError{fmt.Sprintf("attribute %q is in %q; the function expects %q", decl.Name, a.Unit, decl.UnitName)}
			}
			binary.LittleEndian.PutUint64(s[abi.SlotOffNum0:], math.Float64bits(a.Num))
			if a.Type != abi.AttrValueWithUnit {
				binary.LittleEndian.PutUint64(s[abi.SlotOffNum1:], math.Float64bits(a.Num1))
			}
			binary.LittleEndian.PutUint32(s[abi.SlotOffStrOff:], uint32(len(area)))
			binary.LittleEndian.PutUint32(s[abi.SlotOffUnitLen:], uint32(len(a.Unit)))
			area = append(area, a.Unit...)
		}
		if len(area) > abi.AttrStrCap {
			return nil, nil, &BindError{fmt.Sprintf("attribute text is over %d bytes", abi.AttrStrCap)}
		}
	}
	return slots, area, nil
}

func sameUnit(got, want string, canon func(string) (string, error)) (bool, error) {
	if got == want {
		return true, nil
	}
	if canon == nil {
		return false, nil
	}
	g, err := canon(got)
	if err != nil {
		return false, err
	}
	w, err := canon(want)
	if err != nil {
		return false, err
	}
	return g == w, nil
}

func (f *Function) writeAttributes() error {
	mem := f.inst.mem
	if len(f.slots) > 0 && !mem.Write(f.attr, f.slots) {
		return errors.New("write attribute slots")
	}
	if !mem.Write(f.attrStr, make([]byte, abi.AttrStrCap)) {
		return errors.New("clear attribute strings")
	}
	if len(f.strArea) > 0 && !mem.Write(f.attrStr, f.strArea) {
		return errors.New("write attribute strings")
	}
	return nil
}

// ErrNullInput is returned for a Null input. The pipeline skips the call
// when coalesce finds no sample, so a function never sees one.
var ErrNullInput = errors.New("a record function is never called without a sample, so the input can't be Null()")

// ErrSpecialInput is returned for an Invalid() (or other special) input. A
// record function reads from a table, and a table never stores one.
var ErrSpecialInput = errors.New("a record function reads from a table, which never stores Invalid(), so the input can't be Invalid()")

// ErrNotFinite is returned when the function returns NaN or ±Inf. The value
// is empty, and the error is what tells it apart from a gap in the data.
var ErrNotFinite = errors.New("the function returned NaN or Inf; return Null() for no sample, or Invalid() when the value can't be computed")

// Evaluate calls the function once. A trap returns *TrapError, and the
// instance is replaced, with the same attributes, so the next call works.
func (f *Function) Evaluate(in abi.Value, timeUnixMilli int64) (abi.Value, error) {
	if in.IsNull() {
		return abi.Null(), ErrNullInput
	}
	if in.IsSpecial() {
		return abi.Null(), ErrSpecialInput
	}
	h := f.hdr[:]
	binary.LittleEndian.PutUint32(h[abi.InOffType:], uint32(in.Type))
	binary.LittleEndian.PutUint32(h[abi.InOffStrLen:], 0)
	binary.LittleEndian.PutUint64(h[abi.InOffBits:], uint64(in.Bits))
	binary.LittleEndian.PutUint64(h[abi.InOffNum:], math.Float64bits(in.Num))
	binary.LittleEndian.PutUint64(h[abi.InOffTime:], uint64(timeUnixMilli))
	mem := f.inst.mem
	if in.Type == abi.FieldTypeString {
		if len(in.Str) > abi.InStrCap {
			return abi.Null(), fmt.Errorf("input string is %d bytes; the limit is %d", len(in.Str), abi.InStrCap)
		}
		binary.LittleEndian.PutUint32(h[abi.InOffStrLen:], uint32(len(in.Str)))
		if !mem.WriteString(f.inStr, in.Str) {
			return abi.Null(), errors.New("write input string")
		}
	}
	if !mem.Write(f.in, h) {
		return abi.Null(), errors.New("write input header")
	}
	ok, err := f.inst.call("evaluate")
	if err != nil {
		if rerr := f.restart(); rerr != nil {
			return abi.Null(), errors.Join(err, rerr)
		}
		return abi.Null(), err
	}
	switch ok {
	case abi.EvalNull:
		return abi.Null(), nil
	case abi.EvalSample:
	case abi.EvalSpecial:
		bits, _ := mem.ReadUint64Le(f.outPtr + abi.OutOffBits)
		if s := abi.SpecialValue(bits); s.Known() {
			return abi.Value{Special: s}, nil
		}
		return abi.Null(), fmt.Errorf("evaluate returned special value %d, which this host doesn't know", int64(bits))
	default:
		return abi.Null(), fmt.Errorf("evaluate returned %d; want 0, 1, or 2", ok)
	}
	switch {
	case f.out == abi.FieldTypeDouble:
		v, _ := mem.ReadFloat64Le(f.outPtr + abi.OutOffNum)
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return abi.Null(), ErrNotFinite
		}
		return abi.Double(v), nil
	case f.out == abi.FieldTypeString:
		n, _ := mem.ReadUint32Le(f.outPtr + abi.OutOffStrLen)
		if n > abi.OutStrCap {
			return abi.Null(), fmt.Errorf("output string length %d is over the cap", n)
		}
		b, _ := mem.Read(f.outStr, n)
		return abi.String(string(b)), nil
	default:
		bits, _ := mem.ReadUint64Le(f.outPtr + abi.OutOffBits)
		return abi.Value{Type: f.out, Bits: int64(bits)}, nil
	}
}

func (f *Function) restart() error {
	f.inst.close()
	f.inst = nil
	return f.start(f.ctx)
}

// MemoryBytes is the size of the guest's linear memory.
func (f *Function) MemoryBytes() uint32 { return f.inst.mem.Size() }
