// Package abi holds the host side of the guest ABI: field types, the Value a
// function reads and returns, attribute kinds, profiles, and the byte layout
// of the headers in guest memory. The guest side is the generated prelude
// (package prelude). Both follow dendra-api-services/docs/code-library/guest-abi.md.
package abi

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	metadatav3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/metadata/v3alpha1"
)

// Version is what dendra_abi must return.
const Version = 1

// FieldType is the metadata FieldType. 0 is Null() or a special value.
// Authors and contract.json use the short names (DOUBLE, INTEGER, ...);
// those are String and ParseFieldType, not the proto enum's own names.
type FieldType metadatav3.FieldType

const (
	FieldTypeBoolean  FieldType = FieldType(metadatav3.FieldType_FIELD_TYPE_BOOLEAN)
	FieldTypeInteger  FieldType = FieldType(metadatav3.FieldType_FIELD_TYPE_INTEGER)
	FieldTypeDouble   FieldType = FieldType(metadatav3.FieldType_FIELD_TYPE_DOUBLE)
	FieldTypeString   FieldType = FieldType(metadatav3.FieldType_FIELD_TYPE_STRING)
	FieldTypeDate     FieldType = FieldType(metadatav3.FieldType_FIELD_TYPE_DATE)
	FieldTypeTime     FieldType = FieldType(metadatav3.FieldType_FIELD_TYPE_TIME)
	FieldTypeDatetime FieldType = FieldType(metadatav3.FieldType_FIELD_TYPE_DATETIME)
)

var fieldTypeNames = map[FieldType]string{
	FieldTypeBoolean:  "BOOLEAN",
	FieldTypeInteger:  "INTEGER",
	FieldTypeDouble:   "DOUBLE",
	FieldTypeString:   "STRING",
	FieldTypeDate:     "DATE",
	FieldTypeTime:     "TIME",
	FieldTypeDatetime: "DATETIME",
}

func (t FieldType) String() string {
	if n, ok := fieldTypeNames[t]; ok {
		return n
	}
	return "FieldType(" + strconv.Itoa(int(t)) + ")"
}

// ParseFieldType reads a contract output_type such as "DOUBLE".
func ParseFieldType(s string) (FieldType, error) {
	for t, n := range fieldTypeNames {
		if n == s {
			return t, nil
		}
	}
	return 0, fmt.Errorf("unknown field type %q (want BOOLEAN, INTEGER, DOUBLE, STRING, DATE, TIME, or DATETIME)", s)
}

// IsTime reports whether t is one of the three date/time types. They share
// one int64 payload and are interchangeable as output.
func (t FieldType) IsTime() bool {
	return t == FieldTypeDate || t == FieldTypeTime || t == FieldTypeDatetime
}

// SpecialValue is a result a function returns in place of a sample. It is
// never stored in a table, only returned in a datapoint. 0 is not special.
type SpecialValue int32

const (
	// SpecialValueInvalid is Invalid(): the function ran, but the value
	// can't be computed for this input (out of range, a failed reading).
	SpecialValueInvalid SpecialValue = 1
)

var specialValueNames = map[SpecialValue]string{
	SpecialValueInvalid: "invalid",
}

func (s SpecialValue) String() string {
	if n, ok := specialValueNames[s]; ok {
		return n
	}
	return "SpecialValue(" + strconv.Itoa(int(s)) + ")"
}

// Known reports whether s is a special value this ABI defines.
func (s SpecialValue) Known() bool {
	_, ok := specialValueNames[s]
	return ok
}

// Value is one sample, no sample (Null), or a special value. Only the arm
// that matches Type is meaningful. A special value has no Type.
type Value struct {
	Type    FieldType
	Bits    int64        // BOOLEAN (0/1), INTEGER, and the date/time types
	Num     float64      // DOUBLE
	Str     string       // STRING
	Special SpecialValue // set only when Type is 0
}

func Null() Value                { return Value{} }
func Invalid() Value             { return Value{Special: SpecialValueInvalid} }
func Boolean(v bool) Value       { return Value{Type: FieldTypeBoolean, Bits: boolBits(v)} }
func Integer(v int64) Value      { return Value{Type: FieldTypeInteger, Bits: v} }
func Double(v float64) Value     { return Value{Type: FieldTypeDouble, Num: v} }
func String(v string) Value      { return Value{Type: FieldTypeString, Str: v} }
func Time(unixMilli int64) Value { return Value{Type: FieldTypeDatetime, Bits: unixMilli} }

func (v Value) IsNull() bool    { return v.Type == 0 && v.Special == 0 }
func (v Value) IsSpecial() bool { return v.Type == 0 && v.Special != 0 }
func (v Value) IsInvalid() bool { return v.Type == 0 && v.Special == SpecialValueInvalid }

// Float widens INTEGER and DOUBLE to float64. ok is false for other types.
func (v Value) Float() (f float64, ok bool) {
	switch v.Type {
	case FieldTypeDouble:
		return v.Num, true
	case FieldTypeInteger:
		return float64(v.Bits), true
	}
	return 0, false
}

// Equal compares type and payload. Doubles compare within tol.
func (v Value) Equal(o Value, tol float64) bool {
	if v.Type != o.Type {
		return v.Type.IsTime() && o.Type.IsTime() && v.Bits == o.Bits
	}
	switch v.Type {
	case 0:
		return v.Special == o.Special
	case FieldTypeDouble:
		if math.IsNaN(v.Num) || math.IsNaN(o.Num) {
			return math.IsNaN(v.Num) && math.IsNaN(o.Num)
		}
		return math.Abs(v.Num-o.Num) <= tol
	case FieldTypeString:
		return v.Str == o.Str
	default:
		return v.Bits == o.Bits
	}
}

// Text is the short human form used in test reports: "104 (DOUBLE)", "null",
// "invalid".
func (v Value) Text() string {
	switch v.Type {
	case 0:
		if v.Special != 0 {
			return v.Special.String()
		}
		return "null"
	case FieldTypeBoolean:
		return strconv.FormatBool(v.Bits != 0) + " (BOOLEAN)"
	case FieldTypeDouble:
		return strconv.FormatFloat(v.Num, 'g', -1, 64) + " (DOUBLE)"
	case FieldTypeString:
		return strconv.Quote(v.Str) + " (STRING)"
	default:
		return strconv.FormatInt(v.Bits, 10) + " (" + v.Type.String() + ")"
	}
}

// JSON form used by fixtures and saved tests. A sample is an object with one
// key naming its type: {"double": 2.5}, {"integer": 3}, {"boolean": true},
// {"string": "x"}, {"datetime": 1577836800000} (also "date", "time"). Null is
// JSON null. A special value is {"special": "invalid"}.
type valueJSON struct {
	Boolean  *bool    `json:"boolean,omitempty"`
	Integer  *int64   `json:"integer,omitempty"`
	Double   *float64 `json:"double,omitempty"`
	String   *string  `json:"string,omitempty"`
	Date     *int64   `json:"date,omitempty"`
	Time     *int64   `json:"time,omitempty"`
	Datetime *int64   `json:"datetime,omitempty"`
	Special  *string  `json:"special,omitempty"`
}

func (v Value) MarshalJSON() ([]byte, error) {
	var j valueJSON
	switch v.Type {
	case 0:
		if v.Special == 0 {
			return []byte("null"), nil
		}
		if !v.Special.Known() {
			return nil, fmt.Errorf("value has unknown special value %d", v.Special)
		}
		s := v.Special.String()
		j.Special = &s
	case FieldTypeBoolean:
		b := v.Bits != 0
		j.Boolean = &b
	case FieldTypeInteger:
		j.Integer = &v.Bits
	case FieldTypeDouble:
		j.Double = &v.Num
	case FieldTypeString:
		j.String = &v.Str
	case FieldTypeDate:
		j.Date = &v.Bits
	case FieldTypeTime:
		j.Time = &v.Bits
	case FieldTypeDatetime:
		j.Datetime = &v.Bits
	default:
		return nil, fmt.Errorf("value has unknown type %d", v.Type)
	}
	return json.Marshal(j)
}

func (v *Value) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*v = Null()
		return nil
	}
	var j valueJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	n := 0
	set := func(x Value) { *v = x; n++ }
	if j.Boolean != nil {
		set(Boolean(*j.Boolean))
	}
	if j.Integer != nil {
		set(Integer(*j.Integer))
	}
	if j.Double != nil {
		set(Double(*j.Double))
	}
	if j.String != nil {
		set(String(*j.String))
	}
	if j.Date != nil {
		set(Value{Type: FieldTypeDate, Bits: *j.Date})
	}
	if j.Time != nil {
		set(Value{Type: FieldTypeTime, Bits: *j.Time})
	}
	if j.Datetime != nil {
		set(Value{Type: FieldTypeDatetime, Bits: *j.Datetime})
	}
	if j.Special != nil {
		s, err := ParseSpecialValue(*j.Special)
		if err != nil {
			return err
		}
		set(Value{Special: s})
	}
	if n != 1 {
		return fmt.Errorf("value %s must be null or have exactly one of boolean, integer, double, string, date, time, datetime, special", b)
	}
	return nil
}

// ParseSpecialValue reads a special value's JSON name, such as "invalid".
func ParseSpecialValue(s string) (SpecialValue, error) {
	for k, n := range specialValueNames {
		if n == s {
			return k, nil
		}
	}
	return 0, fmt.Errorf("unknown special value %q (want invalid)", s)
}

func boolBits(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
