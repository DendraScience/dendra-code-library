package protoconv

import (
	"strings"
	"testing"
	"time"

	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"
	metadatav3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/metadata/v3alpha1"
	timev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/timeseries/v3alpha1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
)

func TestCaseRoundTrip(t *testing.T) {
	cr := 2.5
	in := cases.Case{
		Name:  "rating at 3 m",
		Input: abi.Double(3),
		Attributes: map[string]cases.AttrValue{
			"Cr": {Value: &cr, Unit: "meter"},
		},
		Time:      time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC).UnixMilli(),
		Want:      abi.Double(4),
		Tolerance: 1e-9,
	}
	tc, err := TestCase(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := CaseFromTest(tc, abi.FieldTypeDouble)
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != in.Name || out.Time != in.Time || out.Tolerance != in.Tolerance {
		t.Fatalf("got %+v", out)
	}
	if !out.Input.Equal(in.Input, 0) || !out.Want.Equal(in.Want, 0) {
		t.Fatalf("values %+v want %+v", out, in)
	}
	got, err := out.Attributes["Cr"].Attribute()
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != abi.AttrValueWithUnit || got.Num != cr || got.Unit != "meter" {
		t.Fatalf("attribute %+v", got)
	}
}

func TestTimestampUsesContractTimeType(t *testing.T) {
	when := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	tc := &codev3.FunctionTestCase{
		Name: "a date",
		Example: &codev3.FunctionTestCase_RecordEvaluate_{
			RecordEvaluate: &codev3.FunctionTestCase_RecordEvaluate{
				Input: &codev3.RecordEvaluateInput{Value: &timev3.FieldValue{Value: &timev3.FieldValue_Tv{Tv: timestamppb.New(when)}}},
				Want:  &timev3.FieldValue{Value: &timev3.FieldValue_Tv{Tv: timestamppb.New(when)}},
			},
		},
	}
	c, err := CaseFromTest(tc, abi.FieldTypeDate)
	if err != nil {
		t.Fatal(err)
	}
	if c.Input.Type != abi.FieldTypeDate || c.Want.Type != abi.FieldTypeDate || c.Input.Bits != when.UnixMilli() {
		t.Fatalf("got %s", c.Input.Text())
	}
	c, err = CaseFromTest(tc, abi.FieldTypeDouble)
	if err != nil {
		t.Fatal(err)
	}
	if c.Input.Type != abi.FieldTypeDatetime {
		t.Fatalf("non-time output read the timestamp as %s", c.Input.Type)
	}
}

func TestUnsetWantIsNull(t *testing.T) {
	tc := &codev3.FunctionTestCase{
		Name: "gap",
		Example: &codev3.FunctionTestCase_RecordEvaluate_{
			RecordEvaluate: &codev3.FunctionTestCase_RecordEvaluate{
				Input: &codev3.RecordEvaluateInput{Value: &timev3.FieldValue{Value: &timev3.FieldValue_Dv{Dv: 0}}},
			},
		},
	}
	c, err := CaseFromTest(tc, abi.FieldTypeDouble)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Input.Equal(abi.Double(0), 0) || !c.Want.IsNull() {
		t.Fatalf("got input %s want %s", c.Input.Text(), c.Want.Text())
	}
}

func TestInvalidRoundTrip(t *testing.T) {
	tc, err := TestCase(cases.Case{Name: "bad", Input: abi.Double(1), Want: abi.Invalid()})
	if err != nil {
		t.Fatal(err)
	}
	re := tc.GetRecordEvaluate()
	if re.Want.GetSpv() != timev3.SpecialValue_SPECIAL_VALUE_INVALID {
		t.Fatalf("spv %s", re.Want.GetSpv())
	}
	c, err := CaseFromTest(tc, abi.FieldTypeDouble)
	if err != nil || !c.Want.IsInvalid() {
		t.Fatalf("got %+v %v", c.Want, err)
	}
}

func TestDatapointEvaluateRefused(t *testing.T) {
	_, err := CaseFromTest(&codev3.FunctionTestCase{
		Name: "later",
		Example: &codev3.FunctionTestCase_DatapointEvaluate_{
			DatapointEvaluate: &codev3.FunctionTestCase_DatapointEvaluate{},
		},
	}, abi.FieldTypeDouble)
	if err == nil || !strings.Contains(err.Error(), "no host yet") {
		t.Fatalf("got %v", err)
	}
}

func TestDeltaAttributeRefused(t *testing.T) {
	_, err := CaseFromTest(&codev3.FunctionTestCase{
		Name: "span",
		Example: &codev3.FunctionTestCase_RecordEvaluate_{
			RecordEvaluate: &codev3.FunctionTestCase_RecordEvaluate{
				Input: &codev3.RecordEvaluateInput{
					Value: &timev3.FieldValue{Value: &timev3.FieldValue_Dv{Dv: 1}},
					Attributes: map[string]*metadatav3.DatastreamAttribute{
						"Span": {Value: &metadatav3.DatastreamAttribute_DeltaWithUnit_{
							DeltaWithUnit: &metadatav3.DatastreamAttribute_DeltaWithUnit{DoubleValue1: 1, DoubleValue2: 2},
						}},
					},
				},
			},
		},
	}, abi.FieldTypeDouble)
	if err == nil || !strings.Contains(err.Error(), "not readable") {
		t.Fatalf("got %v", err)
	}
}

func TestWantErrorHasNoProto(t *testing.T) {
	_, err := TestCase(cases.Case{Name: "trap", WantError: "missing"})
	if err == nil || !strings.Contains(err.Error(), "expected error") {
		t.Fatalf("got %v", err)
	}
}
