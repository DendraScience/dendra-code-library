package abi

// Profile says what kind of module a guest is. The guest returns it from
// dendra_profile and the host refuses a module loaded under the wrong one.
// The three catalog profiles are the API's FunctionType numbers.
// test_harness is not a catalog function type; it is the module a test
// script compiles to, so it takes a number outside that range.
// datapoint_evaluate is reserved: the number is assigned, and nothing here
// compiles or runs it. dendra-api-services/lib/go/codeproto checks the
// catalog numbers against the API enum.
type Profile int32

const (
	ProfileRecordEvaluate    Profile = 1   // FUNCTION_TYPE_RECORD_EVALUATE
	ProfileDatapointEvaluate Profile = 2   // FUNCTION_TYPE_DATAPOINT_EVALUATE
	ProfilePayloadTransform  Profile = 3   // FUNCTION_TYPE_PAYLOAD_TRANSFORM
	ProfileTestHarness       Profile = 100 // not a FunctionType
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

// AttrType is the API's AttributeType number, which is also the
// DatastreamAttribute oneof field number. 0 is a missing name. Every arm
// binds, including delta and range. dendra-api-services/lib/go/codeproto
// checks these numbers against the API enum. The guest slot stores this
// number in the field guest-abi.md calls Kind.
type AttrType int32

const (
	AttrBoolean       AttrType = 1 // ATTRIBUTE_TYPE_BOOLEAN
	AttrDouble        AttrType = 2 // ATTRIBUTE_TYPE_DOUBLE
	AttrString        AttrType = 3 // ATTRIBUTE_TYPE_STRING
	AttrDeltaWithUnit AttrType = 4 // ATTRIBUTE_TYPE_DELTA_WITH_UNIT
	AttrRangeWithUnit AttrType = 5 // ATTRIBUTE_TYPE_RANGE_WITH_UNIT
	AttrValueWithUnit AttrType = 6 // ATTRIBUTE_TYPE_VALUE_WITH_UNIT
)

var attrTypeNames = map[AttrType]string{
	AttrBoolean:       "boolean_value",
	AttrDouble:        "double_value",
	AttrString:        "string_value",
	AttrDeltaWithUnit: "delta_with_unit",
	AttrRangeWithUnit: "range_with_unit",
	AttrValueWithUnit: "value_with_unit",
}

func (t AttrType) String() string {
	if n, ok := attrTypeNames[t]; ok {
		return n
	}
	return "unknown attribute type"
}

// HasUnit reports whether this type carries a unit name. The host compares
// that name with the contract when it binds, and does not convert the
// magnitudes.
func (t AttrType) HasUnit() bool {
	return t == AttrValueWithUnit || t == AttrDeltaWithUnit || t == AttrRangeWithUnit
}

// ParseAttrType reads a contract attribute type such as "double_value"
// or "delta_with_unit". Every DatastreamAttribute arm is accepted.
func ParseAttrType(s string) (AttrType, bool) {
	for t, n := range attrTypeNames {
		if n == s {
			return t, true
		}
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

	// MaxMemoryPages is the largest linear memory a guest may declare:
	// 256 pages, which is 16 MiB. The compiler pins it at link time. The
	// host applies the same limit when it creates its runtime, and refuses
	// a module that declares a higher maximum.
	MaxMemoryPages = 256
)
