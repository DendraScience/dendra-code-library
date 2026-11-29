//go:build tinygo

package main

import "unsafe"

// evaluateBatch is reserved (open decision 11). Not implemented.
// evaluateDatapoints is reserved (Phase 6). Not implemented.

// Option A. Attribute slots are a package-level table. The host writes them
// once per segment. Names are accessors on Context.Attributes, not call
// arguments.

// FieldType uses the metadata names and numbers. Null() has no type.
type FieldType int32

const (
	FieldTypeBoolean  FieldType = 1
	FieldTypeInteger  FieldType = 2
	FieldTypeDouble   FieldType = 3
	FieldTypeString   FieldType = 4
	FieldTypeDate     FieldType = 5
	FieldTypeTime     FieldType = 6
	FieldTypeDatetime FieldType = 7
)

// outputType is the function's declared output type. A sample of any other
// type traps. The host reads the one view this type selects.
const outputType = FieldTypeDouble

// DatastreamAttribute oneof field numbers. 0 is a missing name.
const (
	kindBoolean       int32 = 1
	kindDouble        int32 = 2
	kindString        int32 = 3
	kindDeltaWithUnit int32 = 4
	kindRangeWithUnit int32 = 5
	kindValueWithUnit int32 = 6
)

const (
	inStrCap   = 4096
	outStrCap  = 4096
	attrStrCap = 8192
	attrN      = 5
)

// Value is one sample slot. typ 0 is Null(): no sample, payload ignored.
// Double(0), Boolean(false), and String("") are samples.
type Value struct {
	typ  FieldType
	bits int64
	num  float64
	str  string
}

func Null() Value               { return Value{} }
func Boolean(v bool) Value      { return Value{typ: FieldTypeBoolean, bits: boolBits(v)} }
func Integer(v int64) Value     { return Value{typ: FieldTypeInteger, bits: v} }
func Double(v float64) Value    { return Value{typ: FieldTypeDouble, num: v} }
func String(v string) Value     { return Value{typ: FieldTypeString, str: v} }
func Time(v int64) Value        { return Value{typ: FieldTypeDatetime, bits: v} }
func (v Value) Null() bool      { return v.typ == 0 }
func (v Value) Type() FieldType { return v.typ }
func (v Value) Boolean() bool   { return v.typ == FieldTypeBoolean && v.bits != 0 }
func (v Value) Integer() int64 {
	if v.typ != FieldTypeInteger {
		return 0
	}
	return v.bits
}
func (v Value) Double() float64 {
	if v.typ != FieldTypeDouble {
		return 0
	}
	return v.num
}
func (v Value) String() string {
	if v.typ != FieldTypeString {
		return ""
	}
	return v.str
}
func (v Value) Time() int64 {
	if !isTime(v.typ) {
		return 0
	}
	return v.bits
}

// Attributes has one method per contract name, in contract order.
type Attributes struct{}

func (Attributes) Cr() Value       { return attrAt(0) }
func (Attributes) ZeroFlow() Value { return attrAt(1) }
func (Attributes) Exponent() Value { return attrAt(2) }
func (Attributes) Shift() Value    { return attrAt(3) }
func (Attributes) Site() Value     { return attrAt(4) }

type Context struct {
	TimeUnixMilli int64
	Attributes    Attributes
}

type inHeader struct {
	Type   int32
	StrLen int32
	Bits   int64
	Num    float64
	Time   int64
}

type outHeader struct {
	Bits   int64
	Num    float64
	StrLen int32
	_      int32
}

type attributeSlot struct {
	Kind    int32
	StrOff  int32
	Num0    float64
	Num1    float64
	StrLen  int32
	UnitLen int32
}

var (
	inHdr     inHeader
	outHdr    outHeader
	inStr     [inStrCap]byte
	outStr    [outStrCap]byte
	attrSlots [attrN]attributeSlot
	attrStr   [attrStrCap]byte
)

// attrAt reads one slot as a Value. A value_with_unit reads as its magnitude:
// the host checks unit_name against the contract when it binds the slot, so
// the guest never compares unit strings. Delta and range have no Value arm.
func attrAt(i int) Value {
	s := attrSlots[i]
	switch s.Kind {
	case 0:
		return Null()
	case kindBoolean:
		return Boolean(s.Num0 != 0)
	case kindDouble, kindValueWithUnit:
		return Double(s.Num0)
	case kindString:
		return String(attrText(s.StrOff, s.StrLen))
	default:
		panic("attribute kind")
	}
}

func attrText(off, n int32) string {
	if n == 0 {
		return ""
	}
	if off < 0 || n < 0 || int(off)+int(n) > len(attrStr) {
		panic("attribute string")
	}
	// Copies. A later host write must not mutate a Go string the author kept.
	return string(attrStr[off : off+n])
}

//export dendra_abi
func exportABI() int32 { return 1 }

//export dendra_in
func exportIn() int32 { return int32(uintptr(unsafe.Pointer(&inHdr))) }

//export dendra_in_str
func exportInStr() int32 { return int32(uintptr(unsafe.Pointer(&inStr))) }

//export dendra_out
func exportOut() int32 { return int32(uintptr(unsafe.Pointer(&outHdr))) }

//export dendra_out_str
func exportOutStr() int32 { return int32(uintptr(unsafe.Pointer(&outStr))) }

//export dendra_attr
func exportAttr() int32 { return int32(uintptr(unsafe.Pointer(&attrSlots[0]))) }

//export dendra_attr_len
func exportAttrLen() int32 { return attrN }

//export dendra_attr_str
func exportAttrStr() int32 { return int32(uintptr(unsafe.Pointer(&attrStr))) }

//export evaluate
func exportEvaluate() int32 {
	v := evaluate(readInput(), Context{TimeUnixMilli: inHdr.Time})
	if v.Null() {
		return 0
	}
	writeOutput(v)
	return 1
}

// readInput builds the one live arm. The other arms stay zero, so a stale
// Bits from the previous row cannot leak into this row's Value.
func readInput() Value {
	switch t := FieldType(inHdr.Type); t {
	case 0:
		return Null()
	case FieldTypeBoolean:
		return Boolean(inHdr.Bits != 0)
	case FieldTypeInteger:
		return Integer(inHdr.Bits)
	case FieldTypeDouble:
		return Double(inHdr.Num)
	case FieldTypeString:
		return String(inString(inHdr.StrLen))
	case FieldTypeDate, FieldTypeTime, FieldTypeDatetime:
		return Value{typ: t, bits: inHdr.Bits}
	default:
		panic("field type")
	}
}

func writeOutput(v Value) {
	if v.typ != outputType && !(isTime(outputType) && isTime(v.typ)) {
		panic("output type")
	}
	switch {
	case v.typ == FieldTypeDouble:
		outHdr.Num = v.num
	case v.typ == FieldTypeString:
		n := len(v.str)
		if n > len(outStr) {
			panic("output string exceeds cap")
		}
		copy(outStr[:n], v.str)
		outHdr.StrLen = int32(n)
	default:
		outHdr.Bits = v.bits
	}
}

func inString(n int32) string {
	if n == 0 {
		return ""
	}
	if n < 0 || int(n) > len(inStr) {
		panic("input string length")
	}
	return string(inStr[:n])
}

func boolBits(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func isTime(t FieldType) bool {
	return t == FieldTypeDate || t == FieldTypeTime || t == FieldTypeDatetime
}
