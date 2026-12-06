// Package contract reads and checks a function contract: what a function
// declares about itself. The prelude, the compile step, the host, and the
// test runners all start from it. Turning these fields into a
// FunctionDefinition, and back, is dendra-api-services/lib/go/codeproto.
package contract

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/dendrascience/dendra-code-library/lib/abi"
)

// Contract is contract.json.
//
//	{
//	  "type": "record_evaluate",
//	  "output_type": "DOUBLE",
//	  "input_unit_name": "meter",
//	  "attributes": [{"name": "Cr", "type": "double_value", "required": true}]
//	}
type Contract struct {
	// Type is the profile: record_evaluate, payload_transform, or test_harness.
	Type string `json:"type"`
	// OutputType is the FieldType the function returns. record_evaluate only.
	OutputType string `json:"output_type,omitempty"`
	// InputUnitName is the unit the function expects its input in. The host
	// converts the mapping's unit into it first. record_evaluate only.
	InputUnitName string `json:"input_unit_name,omitempty"`
	// OutputUnitName is the unit the function returns. The host converts it
	// to the datastream unit. Blank means it is already in the datastream
	// unit. record_evaluate with a numeric output only.
	OutputUnitName string `json:"output_unit_name,omitempty"`
	// Attributes are the datastream attributes the function reads, in order.
	Attributes []Attribute `json:"attributes,omitempty"`
}

// Attribute is one declared datastream attribute.
type Attribute struct {
	Name string `json:"name"`
	// Type is the DatastreamAttribute arm, the API's AttributeType:
	// boolean_value, double_value, string_value, value_with_unit,
	// delta_with_unit, or range_with_unit.
	Type     string `json:"type"`
	Required bool   `json:"required,omitempty"`
	// UnitName is required for value_with_unit, delta_with_unit, and
	// range_with_unit. The host compares it when it binds and refuses a
	// different unit. It does not convert the magnitudes.
	UnitName string `json:"unit_name,omitempty"`
}

// MaxAttributes bounds the attribute table compiled into a guest.
const MaxAttributes = 32

var attrName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// Read loads and checks a contract file.
func Read(path string) (Contract, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Contract{}, err
	}
	return Parse(b)
}

// Parse decodes and checks a contract.
func Parse(b []byte) (Contract, error) {
	var c Contract
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return Contract{}, fmt.Errorf("contract: %w", err)
	}
	return c, c.Check()
}

// Check reports the first problem with the contract, in words an author can act on.
func (c Contract) Check() error {
	p, ok := abi.ParseProfile(c.Type)
	if !ok {
		return fmt.Errorf("contract: type %q is not record_evaluate, datapoint_evaluate, payload_transform, or test_harness", c.Type)
	}
	if p == abi.ProfileDatapointEvaluate {
		return fmt.Errorf("contract: datapoint_evaluate is reserved; this library does not compile it yet")
	}
	switch p {
	case abi.ProfileRecordEvaluate:
		t, err := abi.ParseFieldType(c.OutputType)
		if err != nil {
			return fmt.Errorf("contract: output_type: %w", err)
		}
		if c.OutputUnitName != "" && t != abi.FieldTypeDouble && t != abi.FieldTypeInteger {
			return fmt.Errorf("contract: output_unit_name is only for a DOUBLE or INTEGER output; a %s has no unit", t)
		}
	default:
		if c.OutputType != "" || c.InputUnitName != "" || c.OutputUnitName != "" {
			return fmt.Errorf("contract: output_type, input_unit_name, and output_unit_name are for record_evaluate only")
		}
	}
	if p == abi.ProfileTestHarness && len(c.Attributes) > 0 {
		return fmt.Errorf("contract: a test_harness sets attributes per case, not in its contract")
	}
	if len(c.Attributes) > MaxAttributes {
		return fmt.Errorf("contract: %d attributes; at most %d", len(c.Attributes), MaxAttributes)
	}
	seen := map[string]string{}
	for _, a := range c.Attributes {
		if !attrName.MatchString(a.Name) {
			return fmt.Errorf("contract: attribute name %q must start with a letter and use only letters, digits, and _", a.Name)
		}
		k, ok := abi.ParseAttrType(a.Type)
		if !ok {
			return fmt.Errorf("contract: attribute %s: type %q is not a datastream attribute (boolean_value, double_value, string_value, value_with_unit, delta_with_unit, or range_with_unit)", a.Name, a.Type)
		}
		if k.HasUnit() != (a.UnitName != "") {
			return fmt.Errorf("contract: attribute %s: unit_name is required for value_with_unit, delta_with_unit, and range_with_unit, and only allowed there", a.Name)
		}
		m := AccessorName(a.Name)
		if prev, ok := seen[m]; ok {
			return fmt.Errorf("contract: attributes %s and %s both become ctx.Attributes.%s()", prev, a.Name, m)
		}
		seen[m] = a.Name
	}
	return nil
}

// Profile returns the parsed profile. Call Check first.
func (c Contract) Profile() abi.Profile {
	p, _ := abi.ParseProfile(c.Type)
	return p
}

// Output returns the parsed output type. Call Check first.
func (c Contract) Output() abi.FieldType {
	t, _ := abi.ParseFieldType(c.OutputType)
	return t
}

// AttrIndex finds a declared attribute by name.
func (c Contract) AttrIndex(name string) (int, bool) {
	for i, a := range c.Attributes {
		if a.Name == name {
			return i, true
		}
	}
	return 0, false
}

// AccessorName is the Go method an author calls for an attribute:
// "Cr" → Cr, "zero_flow" → ZeroFlow, "height" → Height.
func AccessorName(name string) string {
	var b strings.Builder
	up := true
	for _, r := range name {
		if r == '_' {
			up = true
			continue
		}
		if up {
			r = unicode.ToUpper(r)
			up = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// JSON writes the contract in the indented form saved next to a function.
func (c Contract) JSON() []byte {
	b, _ := json.MarshalIndent(c, "", "  ")
	return append(b, '\n')
}
