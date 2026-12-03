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
			{Name: "Cr", Kind: "double_value", Required: true},
			{Name: "note", Kind: "string_value"},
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
	if len(out.Attributes) != 2 || out.Attributes[0].Name != "Cr" || !out.Attributes[0].Required || out.Attributes[1].Kind != "string_value" {
		t.Fatalf("attributes %+v", out.Attributes)
	}
}

func TestContractOfRefusesDelta(t *testing.T) {
	_, err := ContractOf(codev3.FunctionType_FUNCTION_TYPE_RECORD_EVALUATE, &codev3.FunctionDefinition{
		OutputType: metadatav3.FieldType_FIELD_TYPE_DOUBLE,
		AttributeSpecs: []*codev3.AttributeSpec{{
			Name: "Span",
			Type: codev3.AttributeType_ATTRIBUTE_TYPE_DELTA_WITH_UNIT,
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "delta_with_unit") {
		t.Fatalf("got %v", err)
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
