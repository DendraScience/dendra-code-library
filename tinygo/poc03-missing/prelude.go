//go:build tinygo

package main

import "unsafe"

// evaluateBatch is reserved (open decision 11). Not implemented.
// evaluateDatapoints is reserved (Phase 6). Not implemented.

// Option A. The author writes evaluate(in Value, ctx Context) Value.
// This file is the only place that sees guest pointers. evaluate is () -> i32:
// 1 means outHdr holds a sample, 0 means Null().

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

const (
	inStrCap   = 4096
	outStrCap  = 4096
	attrStrCap = 8192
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

// Attributes has one generated method per contract name. This function
// declares none.
type Attributes struct{}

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

// attributeSlot is unused while dendra_attr_len is 0. Its alignment is 8,
// which is what a later prelude's table needs from this export.
type attributeSlot struct {
	Kind    int32
	StrOff  int32
	Num0    float64
	Num1    float64
	StrLen  int32
	UnitLen int32
}

// Package-level storage. The address stays valid for the life of the instance.
// A heap object would not.
var (
	inHdr      inHeader
	outHdr     outHeader
	inStr      [inStrCap]byte
	outStr     [outStrCap]byte
	attrAnchor attributeSlot
	attrStr    [attrStrCap]byte
)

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
func exportAttr() int32 { return int32(uintptr(unsafe.Pointer(&attrAnchor))) }

//export dendra_attr_len
func exportAttrLen() int32 { return 0 }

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
	// Copies. Aliasing inStr would let the next host write mutate a Go string.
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
