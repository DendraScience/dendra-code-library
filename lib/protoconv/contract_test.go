package protoconv

import (
	"strings"
	"testing"

	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"
	metadatav3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/metadata/v3alpha1"

	"github.com/dendrascience/dendra-code-library/lib/contract"
)

func TestContractRoundTrip(t *testing.T) {
	in := contract.Contract{
		Type:           "record_evaluate",
		OutputType:     "DOUBLE",
		InputUnitName:  "degree_Celsius",
		OutputUnitName: "kelvin",
		Attributes: []contract.Attribute{
			{Name: "Cr", Type: "double_value", Required: true},
			{Name: "note", Type: "string_value"},
		},
	}
	def := &codev3.FunctionDefinition{
		TinygoSource: "package main\n",
		Wasm:         []byte{1, 2, 3},
		WasmHash:     "abc",
		Tests:        []*codev3.FunctionTestCase{{Name: "keep me"}},
	}
	ft, err := WriteContract(in, def)
	if err != nil {
		t.Fatal(err)
	}
	if ft != codev3.FunctionType_FUNCTION_TYPE_RECORD_EVALUATE {
		t.Fatalf("function type %s", ft)
	}
	if def.TinygoSource != "package main\n" || def.WasmHash != "abc" || len(def.Tests) != 1 || def.Tests[0].Name != "keep me" {
		t.Fatalf("write touched a non-contract field: %+v", def)
	}
	if def.OutputType != metadatav3.FieldType_FIELD_TYPE_DOUBLE {
		t.Fatalf("output type %s", def.OutputType)
	}
	out, err := ContractOf(ft, def)
	if err != nil {
		t.Fatal(err)
	}
	if out.Type != in.Type || out.OutputType != in.OutputType || out.InputUnitName != in.InputUnitName || out.OutputUnitName != in.OutputUnitName {
		t.Fatalf("got %+v", out)
	}
	if len(out.Attributes) != 2 || out.Attributes[0].Name != "Cr" || !out.Attributes[0].Required || out.Attributes[1].Type != "string_value" {
		t.Fatalf("attributes %+v", out.Attributes)
	}
}

func TestContractDeltaAndRange(t *testing.T) {
	in := contract.Contract{
		Type:       "record_evaluate",
		OutputType: "DOUBLE",
		Attributes: []contract.Attribute{
			{Name: "span", Type: "delta_with_unit", Required: true, UnitName: "meter"},
			{Name: "band", Type: "range_with_unit", UnitName: "degree_Celsius"},
		},
	}
	def := &codev3.FunctionDefinition{}
	ft, err := WriteContract(in, def)
	if err != nil {
		t.Fatal(err)
	}
	if def.AttributeSpecs[0].Type != codev3.AttributeType_ATTRIBUTE_TYPE_DELTA_WITH_UNIT || def.AttributeSpecs[0].UnitName != "meter" || !def.AttributeSpecs[0].Required {
		t.Fatalf("span spec %+v", def.AttributeSpecs[0])
	}
	if def.AttributeSpecs[1].Type != codev3.AttributeType_ATTRIBUTE_TYPE_RANGE_WITH_UNIT || def.AttributeSpecs[1].UnitName != "degree_Celsius" {
		t.Fatalf("band spec %+v", def.AttributeSpecs[1])
	}
	out, err := ContractOf(ft, def)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Attributes) != 2 || out.Attributes[0].Type != "delta_with_unit" || out.Attributes[1].Type != "range_with_unit" || out.Attributes[1].Required {
		t.Fatalf("attributes %+v", out.Attributes)
	}

	_, err = ContractOf(codev3.FunctionType_FUNCTION_TYPE_RECORD_EVALUATE, &codev3.FunctionDefinition{
		OutputType: metadatav3.FieldType_FIELD_TYPE_DOUBLE,
		AttributeSpecs: []*codev3.AttributeSpec{{
			Name: "span",
			Type: codev3.AttributeType_ATTRIBUTE_TYPE_DELTA_WITH_UNIT,
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "unit_name") {
		t.Fatalf("delta without a unit: %v", err)
	}
}

func TestContractOfRefusesDatapointEvaluate(t *testing.T) {
	_, err := ContractOf(codev3.FunctionType_FUNCTION_TYPE_DATAPOINT_EVALUATE, &codev3.FunctionDefinition{})
	if err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("got %v", err)
	}
}

func TestWriteContractRefusesTestHarness(t *testing.T) {
	_, err := WriteContract(contract.Contract{Type: "test_harness"}, &codev3.FunctionDefinition{})
	if err == nil || !strings.Contains(err.Error(), "not a catalog function type") {
		t.Fatalf("got %v", err)
	}
}
