package abi

import (
	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"
)

// Profile says what kind of module a guest is. The guest returns it from
// dendra_profile and the host refuses a module loaded under the wrong one.
// The three catalog profiles are FunctionType numbers. test_harness is not a
// catalog function type; it is the module a test script compiles to, so it
// takes a number outside the FunctionType range. datapoint_evaluate is
// reserved: the number is assigned, and nothing here compiles or runs it.
type Profile int32

const (
	ProfileRecordEvaluate    Profile = Profile(codev3.FunctionType_FUNCTION_TYPE_RECORD_EVALUATE)
	ProfileDatapointEvaluate Profile = Profile(codev3.FunctionType_FUNCTION_TYPE_DATAPOINT_EVALUATE)
	ProfilePayloadTransform  Profile = Profile(codev3.FunctionType_FUNCTION_TYPE_PAYLOAD_TRANSFORM)
	ProfileTestHarness       Profile = 100
)

var profileNames = map[Profile]string{
	ProfileRecordEvaluate:    "record_evaluate",
	ProfileDatapointEvaluate: "datapoint_evaluate",
	ProfilePayloadTransform:  "payload_transform",
	ProfileTestHarness:       "test_harness",
}

func (p Profile) String() string {
	if n, ok := profileNames[p]; ok {
		return n
	}
	return "unknown profile"
}

// ParseProfile reads a contract "type" such as "record_evaluate".
func ParseProfile(s string) (Profile, bool) {
	for p, n := range profileNames {
		if n == s {
			return p, true
		}
	}
	return 0, false
}

// AttrKind is the AttributeType number, which is also the DatastreamAttribute
// oneof field number. 0 is a missing name. Delta and range are numbered so a
// proto spec can name them; ParseAttrKind still rejects them, because a
// function cannot read those arms yet.
type AttrKind int32

const (
	AttrBoolean       AttrKind = AttrKind(codev3.AttributeType_ATTRIBUTE_TYPE_BOOLEAN)
	AttrDouble        AttrKind = AttrKind(codev3.AttributeType_ATTRIBUTE_TYPE_DOUBLE)
	AttrString        AttrKind = AttrKind(codev3.AttributeType_ATTRIBUTE_TYPE_STRING)
	AttrDeltaWithUnit AttrKind = AttrKind(codev3.AttributeType_ATTRIBUTE_TYPE_DELTA_WITH_UNIT)
	AttrRangeWithUnit AttrKind = AttrKind(codev3.AttributeType_ATTRIBUTE_TYPE_RANGE_WITH_UNIT)
	AttrValueWithUnit AttrKind = AttrKind(codev3.AttributeType_ATTRIBUTE_TYPE_VALUE_WITH_UNIT)
)

var attrKindNames = map[AttrKind]string{
	AttrBoolean:       "boolean_value",
	AttrDouble:        "double_value",
	AttrString:        "string_value",
	AttrDeltaWithUnit: "delta_with_unit",
	AttrRangeWithUnit: "range_with_unit",
	AttrValueWithUnit: "value_with_unit",
}

func (k AttrKind) String() string {
	if n, ok := attrKindNames[k]; ok {
		return n
	}
	return "unknown attribute kind"
}

// ParseAttrKind reads a contract attribute kind such as "double_value".
// Delta and range are not readable by a function, so they are not accepted.
func ParseAttrKind(s string) (AttrKind, bool) {
	switch s {
	case "boolean_value":
		return AttrBoolean, true
	case "double_value":
		return AttrDouble, true
	case "string_value":
		return AttrString, true
	case "value_with_unit":
		return AttrValueWithUnit, true
	}
	return 0, false
}

// Byte layout of the headers in guest memory. All little-endian.
const (
	// evaluate's result: no sample, a sample in the output header, or a
	// special value whose SpecialValue is in the output header's Bits.
	EvalNull    = 0
	EvalSample  = 1
	EvalSpecial = 2

	// Input header, 32 bytes: Type i32, StrLen i32, Bits i64, Num f64, Time i64.
	// Type 0 with Bits 0 is Null(); Type 0 with Bits set is that SpecialValue.
	InHeaderSize = 32
	InOffType    = 0
	InOffStrLen  = 4
	InOffBits    = 8
	InOffNum     = 16
	InOffTime    = 24

	// Output header, 24 bytes: Bits i64, Num f64, StrLen i32, pad.
	OutHeaderSize = 24
	OutOffBits    = 0
	OutOffNum     = 8
	OutOffStrLen  = 16

	// Attribute slot, 32 bytes: Kind i32, StrOff i32, Num0 f64, Num1 f64,
	// StrLen i32, UnitLen i32. A string's text, or a unit name, sits at StrOff
	// in the attribute string area; a unit follows the string's text.
	SlotSize       = 32
	SlotOffKind    = 0
	SlotOffStrOff  = 4
	SlotOffNum0    = 8
	SlotOffNum1    = 16
	SlotOffStrLen  = 24
	SlotOffUnitLen = 28

	InStrCap   = 4096
	OutStrCap  = 4096
	AttrStrCap = 8192
	LogCap     = 1024
)
