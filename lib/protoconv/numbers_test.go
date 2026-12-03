package protoconv

import (
	"testing"

	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"
	metadatav3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/metadata/v3alpha1"
	timev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/timeseries/v3alpha1"

	"github.com/dendrascience/dendra-code-library/lib/abi"
)

// The core packages keep plain numbers so they can be built for the browser.
// This test is what stops those numbers drifting from the API enums.
func TestEnumNumbersMatchAPI(t *testing.T) {
	fields := map[abi.FieldType]metadatav3.FieldType{
		abi.FieldTypeBoolean:  metadatav3.FieldType_FIELD_TYPE_BOOLEAN,
		abi.FieldTypeInteger:  metadatav3.FieldType_FIELD_TYPE_INTEGER,
		abi.FieldTypeDouble:   metadatav3.FieldType_FIELD_TYPE_DOUBLE,
		abi.FieldTypeString:   metadatav3.FieldType_FIELD_TYPE_STRING,
		abi.FieldTypeDate:     metadatav3.FieldType_FIELD_TYPE_DATE,
		abi.FieldTypeTime:     metadatav3.FieldType_FIELD_TYPE_TIME,
		abi.FieldTypeDatetime: metadatav3.FieldType_FIELD_TYPE_DATETIME,
	}
	if len(fields)+1 != len(metadatav3.FieldType_name) {
		t.Fatalf("abi lists %d field types; the API has %d besides unspecified", len(fields), len(metadatav3.FieldType_name)-1)
	}
	for got, proto := range fields {
		if int32(got) != int32(proto) {
			t.Errorf("%s is %d in abi and %d in the API", proto, got, int32(proto))
		}
	}

	profiles := map[abi.Profile]codev3.FunctionType{
		abi.ProfileRecordEvaluate:    codev3.FunctionType_FUNCTION_TYPE_RECORD_EVALUATE,
		abi.ProfileDatapointEvaluate: codev3.FunctionType_FUNCTION_TYPE_DATAPOINT_EVALUATE,
		abi.ProfilePayloadTransform:  codev3.FunctionType_FUNCTION_TYPE_PAYLOAD_TRANSFORM,
	}
	if len(profiles)+1 != len(codev3.FunctionType_name) {
		t.Fatalf("abi lists %d catalog profiles; the API has %d besides unspecified", len(profiles), len(codev3.FunctionType_name)-1)
	}
	for got, proto := range profiles {
		if int32(got) != int32(proto) {
			t.Errorf("%s is %d in abi and %d in the API", proto, got, int32(proto))
		}
	}
	if _, ok := codev3.FunctionType_name[int32(abi.ProfileTestHarness)]; ok {
		t.Fatalf("test_harness (%d) collides with a catalog function type", abi.ProfileTestHarness)
	}

	kinds := map[abi.AttrKind]codev3.AttributeType{
		abi.AttrBoolean:       codev3.AttributeType_ATTRIBUTE_TYPE_BOOLEAN,
		abi.AttrDouble:        codev3.AttributeType_ATTRIBUTE_TYPE_DOUBLE,
		abi.AttrString:        codev3.AttributeType_ATTRIBUTE_TYPE_STRING,
		abi.AttrDeltaWithUnit: codev3.AttributeType_ATTRIBUTE_TYPE_DELTA_WITH_UNIT,
		abi.AttrRangeWithUnit: codev3.AttributeType_ATTRIBUTE_TYPE_RANGE_WITH_UNIT,
		abi.AttrValueWithUnit: codev3.AttributeType_ATTRIBUTE_TYPE_VALUE_WITH_UNIT,
	}
	if len(kinds)+1 != len(codev3.AttributeType_name) {
		t.Fatalf("abi lists %d attribute kinds; the API has %d besides unspecified", len(kinds), len(codev3.AttributeType_name)-1)
	}
	for got, proto := range kinds {
		if int32(got) != int32(proto) {
			t.Errorf("%s is %d in abi and %d in the API", proto, got, int32(proto))
		}
	}

	if int32(abi.SpecialValueInvalid) != int32(timev3.SpecialValue_SPECIAL_VALUE_INVALID) {
		t.Errorf("Invalid() is %d in abi and %d in the API", abi.SpecialValueInvalid, timev3.SpecialValue_SPECIAL_VALUE_INVALID)
	}
	if len(timev3.SpecialValue_name) != 2 {
		t.Fatalf("the API has %d special values; abi only names invalid", len(timev3.SpecialValue_name))
	}
}
