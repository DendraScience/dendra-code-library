package protoconv

import (
	"context"
	"fmt"
	"time"

	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"
	metadatav3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/metadata/v3alpha1"
	timev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/timeseries/v3alpha1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/host"
)

// CaseFromTest converts one record_evaluate example. timeType is the
// contract's output type: a timestamp on the wire has no date, time, or
// datetime of its own, so a time-typed output uses that type and anything
// else is read as datetime. A datapoint_evaluate example is refused. An
// unset want is Null(); spv is Invalid().
func CaseFromTest(tc *codev3.FunctionTestCase, timeType abi.FieldType) (cases.Case, error) {
	if tc == nil {
		return cases.Case{}, fmt.Errorf("cases: test case is missing")
	}
	switch ex := tc.Example.(type) {
	case *codev3.FunctionTestCase_DatapointEvaluate_:
		return cases.Case{}, fmt.Errorf("cases: datapoint_evaluate has no host yet")
	case *codev3.FunctionTestCase_RecordEvaluate_:
		re := ex.RecordEvaluate
		if re == nil || re.Input == nil {
			return cases.Case{}, fmt.Errorf("cases: %s: record_evaluate input is missing", tc.Name)
		}
		in, err := valueFromField(re.Input.Value, timeType)
		if err != nil {
			return cases.Case{}, fmt.Errorf("cases: %s: input: %w", tc.Name, err)
		}
		attrs, err := attrsFromProto(re.Input.Attributes)
		if err != nil {
			return cases.Case{}, fmt.Errorf("cases: %s: %w", tc.Name, err)
		}
		want, err := valueFromField(re.Want, timeType)
		if err != nil {
			return cases.Case{}, fmt.Errorf("cases: %s: want: %w", tc.Name, err)
		}
		c := cases.Case{Name: tc.Name, Input: in, Attributes: attrs, Want: want}
		if re.Input.Time != nil {
			c.Time = re.Input.Time.AsTime().UnixMilli()
		}
		if re.Tolerance != nil {
			c.Tolerance = *re.Tolerance
		}
		return c, nil
	default:
		return cases.Case{}, fmt.Errorf("cases: %s: example is not set", tc.Name)
	}
}

// TestCase converts a record_evaluate case. A time value keeps the type it
// already has (date, time, or datetime); the wire carries one timestamp.
// WantError has no proto field, so a case that expects an error is refused
// rather than dropped.
func TestCase(c cases.Case) (*codev3.FunctionTestCase, error) {
	if c.WantError != "" {
		return nil, fmt.Errorf("cases: %s: an expected error is not a field on FunctionTestCase", c.Name)
	}
	in, err := fieldFromValue(c.Input)
	if err != nil {
		return nil, fmt.Errorf("cases: %s: input: %w", c.Name, err)
	}
	attrs, err := attrsToProto(c.Attributes)
	if err != nil {
		return nil, fmt.Errorf("cases: %s: %w", c.Name, err)
	}
	want, err := fieldFromValue(c.Want)
	if err != nil {
		return nil, fmt.Errorf("cases: %s: want: %w", c.Name, err)
	}
	re := &codev3.FunctionTestCase_RecordEvaluate{Input: &codev3.RecordEvaluateInput{Value: in, Attributes: attrs}, Want: want}
	if c.Time != 0 {
		re.Input.Time = timestamppb.New(time.UnixMilli(c.Time).UTC())
	}
	if c.Tolerance != 0 {
		re.Tolerance = &c.Tolerance
	}
	return &codev3.FunctionTestCase{Name: c.Name, Example: &codev3.FunctionTestCase_RecordEvaluate_{RecordEvaluate: re}}, nil
}

// RunTestCases converts record_evaluate examples and runs them on m.
func RunTestCases(ctx context.Context, m *host.Module, tcs []*codev3.FunctionTestCase, timeType abi.FieldType) (cases.Report, error) {
	cs := make([]cases.Case, len(tcs))
	for i, tc := range tcs {
		c, err := CaseFromTest(tc, timeType)
		if err != nil {
			return cases.Report{}, err
		}
		cs[i] = c
	}
	return cases.Run(ctx, m, cs)
}

func valueFromField(fv *timev3.FieldValue, timeType abi.FieldType) (abi.Value, error) {
	if fv == nil || fv.Value == nil {
		return abi.Null(), nil
	}
	switch v := fv.Value.(type) {
	case *timev3.FieldValue_Bv:
		return abi.Boolean(v.Bv), nil
	case *timev3.FieldValue_Iv:
		return abi.Integer(v.Iv), nil
	case *timev3.FieldValue_Dv:
		return abi.Double(v.Dv), nil
	case *timev3.FieldValue_Sv:
		return abi.String(v.Sv), nil
	case *timev3.FieldValue_Tv:
		if v.Tv == nil {
			return abi.Value{}, fmt.Errorf("timestamp is missing")
		}
		typ := abi.FieldTypeDatetime
		if timeType.IsTime() {
			typ = timeType
		}
		return abi.Value{Type: typ, Bits: v.Tv.AsTime().UnixMilli()}, nil
	case *timev3.FieldValue_Spv:
		if v.Spv != timev3.SpecialValue_SPECIAL_VALUE_INVALID {
			return abi.Value{}, fmt.Errorf("special value %s is not invalid", v.Spv)
		}
		return abi.Invalid(), nil
	default:
		return abi.Value{}, fmt.Errorf("unknown field value")
	}
}

func fieldFromValue(v abi.Value) (*timev3.FieldValue, error) {
	switch {
	case v.IsNull():
		return nil, nil
	case v.IsInvalid():
		return &timev3.FieldValue{Value: &timev3.FieldValue_Spv{Spv: timev3.SpecialValue_SPECIAL_VALUE_INVALID}}, nil
	case v.IsSpecial():
		return nil, fmt.Errorf("special value %s is not invalid", v.Special)
	}
	switch v.Type {
	case abi.FieldTypeBoolean:
		return &timev3.FieldValue{Value: &timev3.FieldValue_Bv{Bv: v.Bits != 0}}, nil
	case abi.FieldTypeInteger:
		return &timev3.FieldValue{Value: &timev3.FieldValue_Iv{Iv: v.Bits}}, nil
	case abi.FieldTypeDouble:
		return &timev3.FieldValue{Value: &timev3.FieldValue_Dv{Dv: v.Num}}, nil
	case abi.FieldTypeString:
		return &timev3.FieldValue{Value: &timev3.FieldValue_Sv{Sv: v.Str}}, nil
	case abi.FieldTypeDate, abi.FieldTypeTime, abi.FieldTypeDatetime:
		return &timev3.FieldValue{Value: &timev3.FieldValue_Tv{Tv: timestamppb.New(time.UnixMilli(v.Bits).UTC())}}, nil
	default:
		return nil, fmt.Errorf("value type %s", v.Type)
	}
}

func attrsFromProto(in map[string]*metadatav3.DatastreamAttribute) (map[string]cases.AttrValue, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make(map[string]cases.AttrValue, len(in))
	for name, a := range in {
		v, err := attrFromProto(a)
		if err != nil {
			return nil, fmt.Errorf("attribute %s: %w", name, err)
		}
		out[name] = v
	}
	return out, nil
}

func attrFromProto(a *metadatav3.DatastreamAttribute) (cases.AttrValue, error) {
	if a == nil || a.Value == nil {
		return cases.AttrValue{}, fmt.Errorf("value is missing")
	}
	switch v := a.Value.(type) {
	case *metadatav3.DatastreamAttribute_BooleanValue:
		b := v.BooleanValue
		return cases.AttrValue{Boolean: &b}, nil
	case *metadatav3.DatastreamAttribute_DoubleValue:
		n := v.DoubleValue
		return cases.AttrValue{Double: &n}, nil
	case *metadatav3.DatastreamAttribute_StringValue:
		s := v.StringValue
		return cases.AttrValue{String: &s}, nil
	case *metadatav3.DatastreamAttribute_ValueWithUnit_:
		if v.ValueWithUnit == nil {
			return cases.AttrValue{}, fmt.Errorf("value_with_unit is missing")
		}
		n := v.ValueWithUnit.DoubleValue
		return cases.AttrValue{Value: &n, Unit: v.ValueWithUnit.UnitName}, nil
	case *metadatav3.DatastreamAttribute_DeltaWithUnit_, *metadatav3.DatastreamAttribute_RangeWithUnit_:
		return cases.AttrValue{}, fmt.Errorf("delta_with_unit and range_with_unit are not readable by a function yet")
	default:
		return cases.AttrValue{}, fmt.Errorf("unknown attribute")
	}
}

func attrsToProto(in map[string]cases.AttrValue) (map[string]*metadatav3.DatastreamAttribute, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make(map[string]*metadatav3.DatastreamAttribute, len(in))
	for name, a := range in {
		p, err := attrToProto(a)
		if err != nil {
			return nil, fmt.Errorf("attribute %s: %w", name, err)
		}
		out[name] = p
	}
	return out, nil
}

func attrToProto(a cases.AttrValue) (*metadatav3.DatastreamAttribute, error) {
	switch {
	case a.Boolean != nil:
		return &metadatav3.DatastreamAttribute{Value: &metadatav3.DatastreamAttribute_BooleanValue{BooleanValue: *a.Boolean}}, nil
	case a.Double != nil:
		return &metadatav3.DatastreamAttribute{Value: &metadatav3.DatastreamAttribute_DoubleValue{DoubleValue: *a.Double}}, nil
	case a.String != nil:
		return &metadatav3.DatastreamAttribute{Value: &metadatav3.DatastreamAttribute_StringValue{StringValue: *a.String}}, nil
	case a.Value != nil && a.Unit != "":
		return &metadatav3.DatastreamAttribute{Value: &metadatav3.DatastreamAttribute_ValueWithUnit_{
			ValueWithUnit: &metadatav3.DatastreamAttribute_ValueWithUnit{DoubleValue: *a.Value, UnitName: a.Unit},
		}}, nil
	default:
		return nil, fmt.Errorf("must be boolean, double, string, or value_with_unit")
	}
}
