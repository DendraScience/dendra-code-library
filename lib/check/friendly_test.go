package check

import (
	"regexp"
	"testing"
)

func TestRewrite(t *testing.T) {
	attrs := []string{"Cr", "ZeroFlow", "Exponent"}
	cases := []struct {
		name  string
		msg   string
		line  string
		attrs []string
		want  string
	}{
		{
			name:  "python power",
			msg:   "invalid operation: cannot indirect a.Exponent().Double() (value of type float64)",
			line:  "\treturn Double(x ** a.Exponent().Double())",
			attrs: attrs,
			want:  `no \*\* operator`,
		},
		{
			name:  "python colon label",
			msg:   "illegal label declaration",
			line:  "\tif stage < 1:",
			attrs: attrs,
			want:  `colon after if`,
		},
		{
			name:  "python colon expected brace",
			msg:   "expected '{', found ':'",
			line:  "\tif stage < 1:",
			attrs: attrs,
			want:  `colon after if`,
		},
		{
			name:  "None",
			msg:   "undefined: None",
			line:  "\t\treturn None",
			attrs: attrs,
			want:  `Null\(\)`,
		},
		{
			name:  "True",
			msg:   "undefined: True",
			attrs: attrs,
			want:  `true and false in lowercase`,
		},
		{
			name:  "elif",
			msg:   "undefined: elif",
			line:  "\telif x > 0 {",
			attrs: attrs,
			want:  `else if`,
		},
		{
			name:  "boolean logic",
			msg:   "undefined: and",
			attrs: attrs,
			want:  `&& for and, \|\| for or, and ! for not`,
		},
		{
			name:  "abs",
			msg:   "undefined: abs",
			attrs: attrs,
			want:  `math\.Abs`,
		},
		{
			name:  "log as logarithm",
			msg:   "cannot use x (variable of type float64) as string value in argument to log",
			attrs: attrs,
			want:  `math\.Log`,
		},
		{
			name:  "misspelled attribute",
			msg:   "a.CR undefined (type Attributes has no field or method CR, but does have method Cr)",
			attrs: attrs,
			want:  `Did you mean Cr\?`,
		},
		{
			name:  "unknown attribute with list",
			msg:   "a.Offset undefined (type Attributes has no field or method Offset)",
			attrs: attrs,
			want:  `attributes are Cr, ZeroFlow, Exponent`,
		},
		{
			name:  "unknown attribute empty",
			msg:   "a.Offset undefined (type Attributes has no field or method Offset)",
			attrs: nil,
			want:  `has no attributes yet`,
		},
		{
			name:  "unknown Value method",
			msg:   "in.Foo undefined (type Value has no field or method Foo)",
			attrs: attrs,
			want:  `A Value has no Foo`,
		},
		{
			name:  "bare float constant",
			msg:   "cannot use 0.0 (untyped float constant 0) as Value value in return statement",
			attrs: attrs,
			want:  `return Double\(…\)`,
		},
		{
			name:  "bare float64 variable",
			msg:   "cannot use q (variable of type float64) as Value value in return statement",
			attrs: attrs,
			want:  `return Double\(…\)`,
		},
		{
			name:  "float64 expression return",
			msg:   "cannot use in.Double() + 10 (value of type float64) as Value value in return statement",
			attrs: attrs,
			want:  `^Return a Value, not a bare float64\. Wrap it: return Double\(…\)\. Return Null\(\) for "no value"\.$`,
		},
		{
			name:  "bare bool",
			msg:   "cannot use ok (variable of type bool) as Value value in return statement",
			attrs: attrs,
			want:  `return Boolean\(…\)`,
		},
		{
			name:  "missing return",
			msg:   "missing return at end of function",
			attrs: attrs,
			want:  `Every path through evaluate must return`,
		},
		{
			name:  "unused math",
			msg:   `"math" imported and not used`,
			attrs: attrs,
			want:  `math is imported but not used`,
		},
		{
			name:  "declared and not used",
			msg:   "declared and not used: x",
			attrs: attrs,
			want:  `x is set but never used`,
		},
		{
			name:  "arithmetic on Value",
			msg:   "invalid operation: in * 2 (mismatched types Value and untyped int)",
			attrs: attrs,
			want:  `Read the number first`,
		},
		{
			name:  "mismatched scalar types",
			msg:   "invalid operation: x + n (mismatched types float64 and int)",
			attrs: attrs,
			want:  `mixes a float64 and a int`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Rewrite([]Diagnostic{{Line: 1, Message: tc.msg}}, []byte(tc.line), tc.attrs)
			if len(got) != 1 {
				t.Fatalf("got %d diagnostics, want 1", len(got))
			}
			if !regexp.MustCompile(tc.want).MatchString(got[0].Message) {
				t.Errorf("message = %q, want match %q", got[0].Message, tc.want)
			}
			if got[0].Original != tc.msg {
				t.Errorf("original = %q, want %q", got[0].Original, tc.msg)
			}
		})
	}

	t.Run("unmatched message unchanged with empty original", func(t *testing.T) {
		got := Rewrite([]Diagnostic{{Line: 1, Message: "something new"}}, nil, attrs)
		if len(got) != 1 {
			t.Fatalf("got %d diagnostics, want 1", len(got))
		}
		if got[0].Message != "something new" || got[0].Original != "" {
			t.Fatalf("got %+v, want unchanged message and empty original", got[0])
		}
	})
}
