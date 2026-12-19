package prelude

import (
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/contract"
)

// The rating curve's guide pastes an attribute accessor and the math
// prefix, and does not paste the signature the author already has.
func TestGuideInsert(t *testing.T) {
	c := contract.Contract{
		Type:           "record_evaluate",
		OutputType:     "DOUBLE",
		InputUnitName:  "meter",
		OutputUnitName: "meter ** 3 / second",
		Attributes: []contract.Attribute{
			{Name: "Cr", Type: "double_value", Required: true},
			{Name: "zero_flow", Type: "double_value", Required: true},
			{Name: "exponent", Type: "double_value", Required: true},
		},
	}
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	sections := map[string]map[string]Entry{}
	for _, s := range Guide(c) {
		entries := map[string]Entry{}
		for _, e := range s.Entries {
			got[e.Name] = e.Insert
			entries[e.Name] = e
		}
		sections[s.Title] = entries
	}
	if _, ok := sections["Values"]; ok {
		t.Error("Values section should be split into Reading the input and Returning a result")
	}
	reading := sections["Reading the input"]
	if reading == nil {
		t.Fatal("missing Reading the input section")
	}
	for _, name := range []string{"v.Double()", "v.Integer()", "v.Boolean()", "v.String()", "v.Time()", "v.Null()", "v.Invalid()", "v.Type()", "ctx.Attributes.ZeroFlow()"} {
		if _, ok := reading[name]; !ok {
			t.Errorf("Reading the input missing %q", name)
		}
	}
	returning := sections["Returning a result"]
	if returning == nil {
		t.Fatal("missing Returning a result section")
	}
	for _, name := range []string{"Double(v float64)", "Integer(v int64)", "Boolean(v bool)", "String(v string)", "Time(unixMilli int64)", "Null()", "Invalid()"} {
		if _, ok := returning[name]; !ok {
			t.Errorf("Returning a result missing %q", name)
		}
	}
	for name, want := range map[string]string{
		"ctx.Attributes.ZeroFlow()": "ctx.Attributes.ZeroFlow()",
		"ctx.Attributes.Cr()":       "ctx.Attributes.Cr()",
		"ctx.TimeUnixMilli":         "ctx.TimeUnixMilli",
		"Null()":                    "Null()",
		"Invalid()":                 "Invalid()",
		"math.*":                    "math.",
		"func evaluate(in Value, ctx Context) Value": "",
		"Double(v float64)":                          "",
		"v.Double()":                                 "",
		"v.Null()":                                   "",
	} {
		if got[name] != want {
			t.Errorf("%s inserts %q, want %q", name, got[name], want)
		}
	}
}
