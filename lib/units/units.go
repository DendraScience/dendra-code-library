// Package units wraps pint-go, the unit registry the query path uses. The
// pipeline converts with it, the host canonicalizes attribute units with
// it, and the generator checks every claimed unit conversion against it.
package units

import (
	"fmt"
	"math"

	pint "github.com/dendrascience/pint-go"
)

// Units is a loaded registry. Safe for concurrent conversion.
type Units struct{ reg *pint.Registry }

// New loads Pint's default definitions.
func New() (*Units, error) {
	reg, err := pint.NewRegistry()
	if err != nil {
		return nil, err
	}
	return &Units{reg: reg}, nil
}

// Canonical returns the stored form of a unit name: "degC" → "degree_Celsius".
func (u *Units) Canonical(name string) (string, error) {
	n, err := u.reg.ParseUnitName(name)
	if err != nil {
		return "", fmt.Errorf("unknown unit %q", name)
	}
	return n.Name, nil
}

// Converter converts magnitudes from one unit to another.
type Converter struct {
	op       *pint.ConverterOp
	identity bool
}

// Convert converts one magnitude.
func (c Converter) Convert(v float64) (float64, error) {
	if c.identity {
		return v, nil
	}
	return c.op.Convert(v)
}

// Identity reports whether the converter leaves values unchanged.
func (c Converter) Identity() bool { return c.identity }

// Converter builds a reusable conversion. Equal or empty names give the identity.
func (u *Units) Converter(from, to string) (Converter, error) {
	if from == to || from == "" || to == "" {
		return Converter{identity: true}, nil
	}
	op, err := u.reg.Converter(from, to)
	if err != nil {
		return Converter{}, fmt.Errorf("cannot convert %s to %s: %w", from, to, err)
	}
	return Converter{op: op}, nil
}

// Linear describes a conversion as to = from × Scale + Offset.
type Linear struct {
	Scale  float64
	Offset float64
}

// Linear measures the conversion from one unit to another.
func (u *Units) Linear(from, to string) (Linear, error) {
	c, err := u.Converter(from, to)
	if err != nil {
		return Linear{}, err
	}
	y0, err := c.Convert(0)
	if err != nil {
		return Linear{}, err
	}
	y1, err := c.Convert(1)
	if err != nil {
		return Linear{}, err
	}
	return Linear{Scale: y1 - y0, Offset: y0}, nil
}

// Matches reports whether a conversion from → to is the claimed scale and
// offset, within a relative tolerance. A factor typed as 3.2808 for metres
// to feet matches at 1e-4.
func (u *Units) Matches(from, to string, scale, offset, relTol float64) (bool, Linear, error) {
	l, err := u.Linear(from, to)
	if err != nil {
		return false, l, err
	}
	scaleOK := math.Abs(l.Scale-scale) <= relTol*math.Max(math.Abs(l.Scale), math.Abs(scale))
	offsetOK := math.Abs(l.Offset-offset) <= relTol*math.Max(1, math.Max(math.Abs(l.Offset), math.Abs(offset)))
	return scaleOK && offsetOK, l, nil
}
