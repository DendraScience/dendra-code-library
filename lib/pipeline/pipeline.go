// Package pipeline turns table records into datapoints, the way the query
// engine does, with an optional user function in the middle. For each
// record and each output field (Avg, Min, Max):
//
//	coalesce: the first mapping whose field has a value wins
//	convert the winner into the function's input unit (pint-go)
//	call the function once (it returns a value or Null)
//	convert the result from the function's output unit to the query unit
//
// With no function, the winner goes straight to the datastream unit and then
// the query unit. A blank unit means the value is already in the unit the
// next step wants. See functions.md#record-pipeline in the design docs.
//
// A config that doesn't fit never fails the fetch. Planning reports each
// problem against the outputs it affects; those outputs are empty and the
// rest are computed as usual.
package pipeline

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/units"
)

// Mapping is one table field that can fill an output, and the unit its
// numbers were recorded in.
type Mapping struct {
	Field string `json:"field"`
	Unit  string `json:"unit,omitempty"`
}

// Output is one output field and its mappings, in coalesce order.
type Output struct {
	Name     string    `json:"name"`
	Mappings []Mapping `json:"mappings"`
}

// Config is the part of a datastream's datapoints config the pipeline needs.
type Config struct {
	Outputs        []Output `json:"outputs"`
	DatastreamUnit string   `json:"datastream_unit,omitempty"`
	QueryUnit      string   `json:"query_unit,omitempty"`
}

// Record is one table record as JSON fixtures write it.
type Record struct {
	Time   int64                `json:"time"`
	Fields map[string]abi.Value `json:"fields"`
}

// Table is records in column order, the shape the hot loop reads. A missing
// field and a field holding null are both Null.
type Table struct {
	Fields []string
	Rows   []Row
}

// Row is one record's values, in Table.Fields order.
type Row struct {
	Time   int64
	Values []abi.Value
}

// TableOf converts fixture records into a Table.
func TableOf(records []Record) Table {
	seen := map[string]bool{}
	var t Table
	for _, r := range records {
		for k := range r.Fields {
			if !seen[k] {
				seen[k] = true
				t.Fields = append(t.Fields, k)
			}
		}
	}
	sort.Strings(t.Fields)
	for _, r := range records {
		row := Row{Time: r.Time, Values: make([]abi.Value, len(t.Fields))}
		for i, f := range t.Fields {
			row.Values[i] = r.Fields[f]
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// Function is the optional user function, the units it declares, and the
// datastream attributes to bind to it.
type Function struct {
	Call       *host.Function
	InputUnit  string
	OutputUnit string
	Attributes map[string]host.Attribute
}

// Plan is a Config checked against a table and a function, with every unit
// converter built once.
type Plan struct {
	outputs  []outPlan
	fn       *host.Function
	toQuery  units.Converter // the function's output unit, or the datastream unit, → the query unit
	problems []Problem
}

type outPlan struct {
	name   string
	maps   []mapPlan
	broken bool // a planning problem; every value is empty
}

type mapPlan struct {
	col  int
	conv units.Converter // winner → function input unit, or → datastream unit without a function
}

// Problem is something about the config that doesn't fit, found once when
// planning. The outputs it names are empty for the whole fetch. An empty
// Output means every output.
type Problem struct {
	Output  string `json:"output,omitempty"`
	Message string `json:"message"`
}

// NewPlan checks the config and builds converters. fn may be nil. It never
// fails: what doesn't fit is in Problems, and those outputs are empty.
func NewPlan(cfg Config, fields []string, fn *Function, u *units.Units) *Plan {
	p := &Plan{}
	for _, o := range cfg.Outputs {
		p.outputs = append(p.outputs, outPlan{name: o.Name})
	}
	var err error
	if p.toQuery, err = u.Converter(cfg.DatastreamUnit, cfg.QueryUnit); err != nil {
		p.breakAll("query unit: " + err.Error())
	}
	if fn != nil {
		p.fn = fn.Call
		if err := fn.Call.Bind(fn.Attributes); err != nil {
			p.breakAll("function: " + err.Error())
		}
		if fn.OutputUnit != "" {
			if _, err := u.Converter(fn.OutputUnit, cfg.DatastreamUnit); err != nil {
				p.breakAll(fmt.Sprintf("the function returns %s, which can't be shown in the datastream's unit: %v", fn.OutputUnit, err))
			} else if cfg.DatastreamUnit != "" {
				target := cfg.QueryUnit
				if target == "" {
					target = cfg.DatastreamUnit
				}
				p.toQuery, _ = u.Converter(fn.OutputUnit, target) // both legs convert, so this does
			}
		}
	}
	for oi, o := range cfg.Outputs {
		op := &p.outputs[oi]
		units0 := ""
		for i, m := range o.Mappings {
			col := slices.Index(fields, m.Field)
			if col < 0 {
				col = -1 // a field this table never has: always missing
			}
			mp := mapPlan{col: col}
			err = nil
			switch {
			case fn == nil:
				mp.conv, err = u.Converter(m.Unit, cfg.DatastreamUnit)
			case fn.InputUnit != "":
				mp.conv, err = u.Converter(m.Unit, fn.InputUnit) // blank: already in the function's input unit
			default:
				mp.conv, _ = u.Converter("", "")
				if i > 0 && m.Unit != units0 {
					err = fmt.Errorf("mappings are in %q and %q; give the function an input unit so the host can convert", units0, m.Unit)
				}
				units0 = m.Unit
			}
			if err != nil {
				p.breakOutput(op, fmt.Sprintf("mapping %s: %v", m.Field, err))
				break
			}
			op.maps = append(op.maps, mp)
		}
	}
	return p
}

func (p *Plan) breakAll(msg string) {
	p.problems = append(p.problems, Problem{Message: msg})
	for i := range p.outputs {
		p.outputs[i].broken = true
	}
}

func (p *Plan) breakOutput(op *outPlan, msg string) {
	p.problems = append(p.problems, Problem{Output: op.name, Message: msg})
	op.broken = true
}

// Problems lists what didn't fit, in the order it was found.
func (p *Plan) Problems() []Problem { return p.problems }

// Outputs lists the output names in order.
func (p *Plan) Outputs() []string {
	names := make([]string, len(p.outputs))
	for i, o := range p.outputs {
		names[i] = o.name
	}
	return names
}

// FunctionErrorsPerPage is how many function errors (traps, NaN) one output
// may have on one page before the function is skipped for that output for
// the rest of the page. A trap costs about 48 µs because the instance is
// replaced, so a function that fails on every value would otherwise stall
// the page. One stray bad value doesn't blank the rest of the page.
const FunctionErrorsPerPage = 10

// Page collects the field errors of one page of datapoints, the way the
// query engine's PageSites collects its sites. Start one per page with
// NewPage. Every value emptied by an error is counted in Errors, so an
// empty value with no error is a real gap.
type Page struct {
	Errors  []FieldError
	fnErrs  []int
	skipped []bool
}

// FieldError is one kind of failure on one output over a page: the values
// are empty, From and To are the first and last record times, and Count is
// how many values it emptied.
type FieldError struct {
	Output  string `json:"output"`
	Message string `json:"message"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Count   int    `json:"count"`
}

// NewPage starts a page.
func (p *Plan) NewPage() *Page {
	return &Page{fnErrs: make([]int, len(p.outputs)), skipped: make([]bool, len(p.outputs))}
}

func (pg *Page) add(output, msg string, t int64) {
	for i := range pg.Errors {
		e := &pg.Errors[i]
		if e.Output == output && e.Message == msg {
			e.From, e.To, e.Count = min(e.From, t), max(e.To, t), e.Count+1
			return
		}
	}
	pg.Errors = append(pg.Errors, FieldError{Output: output, Message: msg, From: t, To: t, Count: 1})
}

var errSkipped = fmt.Errorf("not computed: the function failed %d times on this page, so it was skipped for the rest of the page", FunctionErrorsPerPage)

// Datapoint fills dst (one value per output) from a row and records any
// field errors on the page. dst is reused by the caller to avoid allocation.
func (p *Plan) Datapoint(row Row, dst []abi.Value, page *Page) {
	for i, o := range p.outputs {
		v, fnFailed, err := p.field(row, o, page.skipped[i])
		if err != nil {
			page.add(o.name, err.Error(), row.Time)
			v = abi.Null()
		}
		if fnFailed {
			page.fnErrs[i]++
			page.skipped[i] = page.fnErrs[i] >= FunctionErrorsPerPage
		}
		dst[i] = v
	}
}

// field computes one output. fnFailed reports an error from the function
// itself, which counts toward FunctionErrorsPerPage.
func (p *Plan) field(row Row, o outPlan, skip bool) (v abi.Value, fnFailed bool, err error) {
	if o.broken {
		return abi.Null(), false, nil
	}
	var win abi.Value
	var mp mapPlan
	found := false
	for _, m := range o.maps {
		if m.col >= 0 && !row.Values[m.col].IsNull() {
			win, mp, found = row.Values[m.col], m, true
			break
		}
	}
	if !found {
		return abi.Null(), false, nil
	}
	if v, err = convert(win, mp.conv); err != nil {
		return abi.Null(), false, err
	}
	if p.fn != nil {
		if skip {
			return abi.Null(), false, errSkipped
		}
		if v, err = p.fn.Evaluate(v, row.Time); err != nil {
			return abi.Null(), true, err
		}
	}
	v, err = convert(v, p.toQuery)
	return v, false, err
}

// convert applies a unit conversion to a numeric value. An INTEGER widens
// to DOUBLE when a conversion actually happens. Null() and special values
// pass through unchanged.
func convert(v abi.Value, c units.Converter) (abi.Value, error) {
	if c.Identity() || v.IsNull() || v.IsSpecial() {
		return v, nil
	}
	f, ok := v.Float()
	if !ok {
		return v, errors.New("a unit conversion applies only to numbers; this value is " + v.Type.String())
	}
	out, err := c.Convert(f)
	if err != nil {
		return abi.Null(), err
	}
	return abi.Double(out), nil
}
