package protoconv

import (
	"fmt"

	codev3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/codelibrary/v3alpha1"
	metadatav3 "buf.build/gen/go/dendrascience/api/protocolbuffers/go/dendra/api/metadata/v3alpha1"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

// ContractOf reads the contract fields off a function type and a definition.
// Source, tests, wasm, origin, and provenance are left unread. The result
// has already passed Check.
func ContractOf(functionType codev3.FunctionType, def *codev3.FunctionDefinition) (contract.Contract, error) {
	if def == nil {
		return contract.Contract{}, fmt.Errorf("contract: definition is missing")
	}
	p := abi.Profile(functionType)
	name, ok := profileName(p)
	if !ok {
		return contract.Contract{}, fmt.Errorf("contract: function type %s is not a catalog type", functionType)
	}
	c := contract.Contract{
		Type:           name,
		InputUnitName:  def.InputUnitName,
		OutputUnitName: def.OutputUnitName,
	}
	if def.OutputType != metadatav3.FieldType_FIELD_TYPE_UNSPECIFIED {
		c.OutputType = abi.FieldType(def.OutputType).String()
	}
	for _, spec := range def.AttributeSpecs {
		if spec == nil {
			return contract.Contract{}, fmt.Errorf("contract: an attribute spec is missing")
		}
		c.Attributes = append(c.Attributes, contract.Attribute{
			Name:     spec.Name,
			Type:     abi.AttrType(spec.Type).String(),
			Required: spec.Required,
			UnitName: spec.UnitName,
		})
	}
	return c, c.Check()
}

// WriteContract sets the contract fields on def and returns the catalog
// function type. Source, tests, wasm, origin, and provenance are not touched.
func WriteContract(c contract.Contract, def *codev3.FunctionDefinition) (codev3.FunctionType, error) {
	if def == nil {
		return 0, fmt.Errorf("contract: definition is missing")
	}
	if err := c.Check(); err != nil {
		return 0, err
	}
	ft, err := functionType(c.Profile())
	if err != nil {
		return 0, err
	}
	def.InputUnitName = c.InputUnitName
	def.OutputUnitName = c.OutputUnitName
	if c.OutputType == "" {
		def.OutputType = metadatav3.FieldType_FIELD_TYPE_UNSPECIFIED
	} else {
		def.OutputType = metadatav3.FieldType(c.Output())
	}
	specs := make([]*codev3.AttributeSpec, len(c.Attributes))
	for i, a := range c.Attributes {
		k, ok := abi.ParseAttrType(a.Type)
		if !ok {
			return 0, fmt.Errorf("contract: attribute %s: type %q is not readable by a function", a.Name, a.Type)
		}
		specs[i] = &codev3.AttributeSpec{
			Name:     a.Name,
			Type:     codev3.AttributeType(k),
			Required: a.Required,
			UnitName: a.UnitName,
		}
	}
	def.AttributeSpecs = specs
	return ft, nil
}

func profileName(p abi.Profile) (string, bool) {
	s := p.String()
	if s == "unknown profile" {
		return "", false
	}
	return s, true
}

func functionType(p abi.Profile) (codev3.FunctionType, error) {
	switch p {
	case abi.ProfileRecordEvaluate, abi.ProfileDatapointEvaluate, abi.ProfilePayloadTransform:
		return codev3.FunctionType(p), nil
	default:
		return 0, fmt.Errorf("contract: %s is not a catalog function type", p)
	}
}
