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
	for _, s := range Guide(c) {
		for _, e := range s.Entries {
			got[e.Name] = e.Insert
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
		"v.Null()":                                   "",
	} {
		if got[name] != want {
			t.Errorf("%s inserts %q, want %q", name, got[name], want)
		}
	}
}
