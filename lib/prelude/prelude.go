// Package prelude writes the Go code compiled in front of an author file,
// and the author guide that lists every name the author can use. Both come
// from the contract, so a function's prelude never depends on one datastream.
package prelude

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"strings"
	"text/template"
	"unicode"
	"unicode/utf8"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

// Version changes whenever generated code changes for a contract that already
// rendered. It is part of the compile cache key and is recorded on proposals.
// Delta and Range are emitted only when the contract declares those
// attributes, so a contract without them still renders this same text.
const Version = "3"

//go:embed templates/*.tmpl
var templateFS embed.FS

var templates = template.Must(template.ParseFS(templateFS, "templates/*.tmpl"))

// AuthorFile is the file name the author writes for a profile.
func AuthorFile(p abi.Profile) string {
	switch p {
	case abi.ProfilePayloadTransform:
		return "transform.go"
	case abi.ProfileTestHarness:
		return "tests.go"
	default:
		return "evaluate.go"
	}
}

type attrData struct {
	Index    int
	Name     string
	Accessor string
	Type     string // boolean_value, double_value, and the other AttributeType names
	UnitName string
	Required bool
	GoType   string // Value, Delta, or Range
	Read     string // attrAt, deltaAt, or rangeAt
}

type data struct {
	Version       string
	ProfileName   string
	ProfileNumber int32
	OutputConst   string
	Attrs         []attrData
	AttrSlots     int
	HasDelta      bool
	HasRange      bool
}

// Render returns prelude.go for the contract.
func Render(c contract.Contract) ([]byte, error) {
	if err := c.Check(); err != nil {
		return nil, err
	}
	p := c.Profile()
	d := data{
		Version:       Version,
		ProfileName:   p.String(),
		ProfileNumber: int32(p),
		AttrSlots:     max(1, len(c.Attributes)),
	}
	for i, a := range c.Attributes {
		ad := attrData{
			Index: i, Name: a.Name, Accessor: contract.AccessorName(a.Name),
			Type: a.Type, UnitName: a.UnitName, Required: a.Required,
			GoType: "Value", Read: "attrAt",
		}
		switch a.Type {
		case "delta_with_unit":
			ad.GoType, ad.Read = "Delta", "deltaAt"
			d.HasDelta = true
		case "range_with_unit":
			ad.GoType, ad.Read = "Range", "rangeAt"
			d.HasRange = true
		}
		d.Attrs = append(d.Attrs, ad)
	}
	parts := []string{"value.go.tmpl"}
	switch p {
	case abi.ProfileRecordEvaluate:
		d.OutputConst = "FieldType" + titleCase(c.OutputType)
		parts = append(parts, "attributes.go.tmpl", "record_evaluate.go.tmpl")
	case abi.ProfilePayloadTransform:
		parts = append(parts, "attributes.go.tmpl", "payload_transform.go.tmpl")
	case abi.ProfileTestHarness:
		parts = append(parts, "test_harness.go.tmpl")
	}
	var buf bytes.Buffer
	for _, name := range parts {
		if err := templates.ExecuteTemplate(&buf, name, d); err != nil {
			return nil, fmt.Errorf("prelude %s: %w", name, err)
		}
	}
	out, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("prelude does not format (a template bug): %w", err)
	}
	return out, nil
}

func titleCase(s string) string {
	s = strings.ToLower(s)
	return strings.ToUpper(s[:1]) + s[1:]
}

// Entry is one line of the author guide.
// Insert is the text pasted at the cursor. Empty means the row is shown
// but is not a button: a signature, a method on a value, or a call that
// needs arguments the author has to write.
type Entry struct {
	Name   string // what the author types
	Help   string // one line
	Insert string
}

// entry builds a guide row and decides whether it can be pasted.
func entry(name, help string) Entry {
	return Entry{Name: name, Help: help, Insert: insertText(name)}
}

// insertText is what the editor pastes for a guide name.
// math.* pastes the import prefix. A ctx. name and a parameterless
// constructor (Null(), Invalid()) paste themselves. A signature, a
// method on a value (v.Null()), and a call with parameters
// (Double(v float64)) paste nothing.
func insertText(name string) string {
	if name == "math.*" {
		return "math."
	}
	if strings.HasPrefix(name, "ctx.") && !strings.Contains(name, " ") {
		return name
	}
	r, _ := utf8.DecodeRuneInString(name)
	if unicode.IsUpper(r) && strings.HasSuffix(name, "()") {
		return name
	}
	return ""
}

// Section groups guide entries.
type Section struct {
	Title   string
	Entries []Entry
}

// Guide lists every name an author can use under this contract. The editor's
// completion and the generator's system prompt both read it.
func Guide(c contract.Contract) []Section {
	p := c.Profile()
	var g []Section
	switch p {
	case abi.ProfileRecordEvaluate:
		g = append(g, Section{"The function you write", []Entry{
			entry("func evaluate(in Value, ctx Context) Value", fmt.Sprintf("Called once per value. Return a %s, Null() for no value, or Invalid() when the value can't be computed.", c.OutputType)),
		}})
	case abi.ProfilePayloadTransform:
		g = append(g, Section{"The function you write", []Entry{
			entry("func transform(in Row, ctx Context) (Row, bool)", "Called once per inbound record. Return the rewritten row and true, or false to reject the record."),
		}})
	case abi.ProfileTestHarness:
		g = append(g, Section{"The function you write", []Entry{
			entry("func tests(t *T)", "Declare examples and rules for one library function. Runs once."),
		}})
	}
	reading := []Entry{
		entry("v.Double()", "The value as a float64, for arithmetic. Stops the function when v is Null(), Invalid(), or another type; also reads an Integer."),
		entry("v.Integer()", "The value as an int64. Stops the function when v is Null(), Invalid(), or another type."),
		entry("v.Boolean()", "The value as a bool. Stops the function when v is Null(), Invalid(), or another type."),
		entry("v.String()", "The value as a string. Stops the function when v is Null(), Invalid(), or another type."),
		entry("v.Time()", "The value as a date and time, in milliseconds since 1970 UTC. Stops the function when v is Null(), Invalid(), or another type."),
		entry("v.Null()", "True when v is no value. Check this before reading a value that may be empty."),
	}
	if p != abi.ProfilePayloadTransform {
		reading = append(reading, entry("v.Invalid()", "True when v is Invalid()."))
	}
	reading = append(reading,
		entry("v.Type()", "FieldTypeDouble, FieldTypeInteger, FieldTypeBoolean, FieldTypeString, FieldTypeDate, FieldTypeTime, or FieldTypeDatetime."),
	)
	if p != abi.ProfileTestHarness {
		var hasDelta, hasRange bool
		for _, a := range c.Attributes {
			switch a.Type {
			case "delta_with_unit":
				hasDelta = true
			case "range_with_unit":
				hasRange = true
			}
			help := fmt.Sprintf("Attribute %q (%s", a.Name, a.Type)
			if a.UnitName != "" {
				help += ", in " + a.UnitName
			}
			if a.Required {
				help += ", required"
			} else {
				help += ", optional: Null() is true when the datastream does not set it"
			}
			reading = append(reading, entry("ctx.Attributes."+contract.AccessorName(a.Name)+"()", help+")."))
		}
		if hasDelta {
			reading = append(reading, entry(
				"d.Null(), d.First(), d.Second()",
				"A Delta. First is double_value1 and Second is double_value2, each a double Value. Both are Null() when d.Null() is true, not the number 0.",
			))
		}
		if hasRange {
			reading = append(reading, entry(
				"r.Null(), r.First(), r.Second()",
				"A Range. First is double_value1 and Second is double_value2, each a double Value. Both are Null() when r.Null() is true, not the number 0.",
			))
		}
	}
	g = append(g, Section{"Reading the input", reading})

	returning := []Entry{
		entry("Double(v float64)", "Wraps a number as the Value you return: return Double(x)."),
		entry("Integer(v int64)", "Wraps a whole number as the Value you return: return Integer(n)."),
		entry("Boolean(v bool)", "Wraps true or false as the Value you return: return Boolean(ok)."),
		entry("String(v string)", "Wraps text (at most 4096 bytes) as the Value you return: return String(s)."),
		entry("Time(unixMilli int64)", "Wraps a date and time (milliseconds since 1970 UTC) as the Value you return: return Time(ms)."),
		entry("Null()", "Returns no value. Different from Double(0). Shows as a gap."),
	}
	if p != abi.ProfilePayloadTransform {
		returning = append(returning, entry("Invalid()", "Returns Invalid() when the value can't be computed for this input, such as a reading out of the sensor's range. Shown as invalid, not as a gap."))
	}
	g = append(g, Section{"Returning a result", returning})
	if p == abi.ProfilePayloadTransform {
		g = append(g, Section{"Rows", []Entry{
			entry("in.Get(name)", "A field's value, or Null() when the row has no such field."),
			entry("in.Has(name)", "True when the row has the field."),
			entry("in.Names()", "The row's field names, in order."),
			entry("in.Set(name, v)", "Replace a field's value, or add the field."),
			entry("in.Delete(name)", "Remove a field."),
			entry("in.Rename(from, to)", "Rename a field and keep its place."),
		}})
	}
	if p != abi.ProfileTestHarness {
		g = append(g, Section{"Context", []Entry{
			entry("ctx.TimeUnixMilli", "The record time, in milliseconds since 1970 UTC."),
		}})
	} else {
		g = append(g, Section{"Test harness", []Entry{
			entry("t.Example(name, input)", "One case. Chain .Attr(name, v), .At(unixMilli), then one of the expectations."),
			entry(".Want(v)", "Expect exactly v."),
			entry(".WantNear(v, tolerance)", "Expect a number within tolerance of v."),
			entry(".WantNull()", "Expect no value."),
			entry(".WantInvalid()", "Expect Invalid()."),
			entry("t.Property(name, inputs, func(in, out Value) bool)", "A rule that must hold for every input. Chain .Attr and .At as for examples."),
			entry("Sweep(from, to, step)", "Double inputs from `from` to `to`, inclusive. At most 10,000."),
			entry("Values(v...)", "Exactly these inputs."),
		}})
	}
	g = append(g, Section{"Also", []Entry{
		entry("log(msg string)", "Write a line to the test report. Dropped when the function runs in a query."),
		entry("math.*", "Go's math package is the only import allowed."),
	}})
	return g
}

// GuideMarkdown renders the guide for a person or a model to read.
func GuideMarkdown(c contract.Contract) string {
	var b strings.Builder
	for _, s := range Guide(c) {
		fmt.Fprintf(&b, "## %s\n\n", s.Title)
		for _, e := range s.Entries {
			fmt.Fprintf(&b, "- `%s`: %s\n", e.Name, e.Help)
		}
		b.WriteString("\n")
	}
	return b.String()
}
