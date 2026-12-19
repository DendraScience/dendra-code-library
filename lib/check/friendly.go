package check

import (
	"fmt"
	"regexp"
	"strings"
)

var mathFor = map[string]string{
	"abs":   "math.Abs(x)",
	"pow":   "math.Pow(base, exponent)",
	"sqrt":  "math.Sqrt(x)",
	"exp":   "math.Exp(x)",
	"floor": "math.Floor(x)",
	"ceil":  "math.Ceil(x)",
	"round": "math.Round(x)",
	"isnan": "math.IsNaN(x)",
	"log10": "math.Log10(x)",
	"ln":    "math.Log(x)",
}

var valueWrapper = map[string]string{
	"float64": "Double",
	"float32": "Double",
	"int":     "Integer",
	"int64":   "Integer",
	"bool":    "Boolean",
	"string":  "String",
	"float":   "Double",
	"rune":    "String",
}

var (
	reCannotIndirect = regexp.MustCompile(`cannot indirect`)
	reIllegalLabel   = regexp.MustCompile(`illegal label declaration`)
	reExpectedBrace  = regexp.MustCompile(`expected '\{'`)
	rePythonColon    = regexp.MustCompile(`^\s*(if|for|else|elif|while)\b.*:\s*$`)
	reUndefNone      = regexp.MustCompile(`undefined: None\b`)
	reUndefBool      = regexp.MustCompile(`undefined: (True|False)\b`)
	reUndefElif      = regexp.MustCompile(`undefined: elif\b`)
	reWordElif       = regexp.MustCompile(`\belif\b`)
	reUndefLogic     = regexp.MustCompile(`undefined: (and|or|not)\b`)
	reUndefIdent     = regexp.MustCompile(`undefined: (\w+)`)
	reLogAsString    = regexp.MustCompile(`as string value in argument to log`)
	reAttrUndefined  = regexp.MustCompile(`\w+ undefined \(type Attributes has no field or method (\w+)(?:, but does have method (\w+))?\)`)
	reValueMember    = regexp.MustCompile(`type Value has no field or method (\w+)`)
	reReturnValue    = regexp.MustCompile(`cannot use .+ \((?:untyped (float|int|bool|string|rune) constant|variable of type (\w+)|value of type (\w+))[^)]*\) as Value value in return statement`)
	reMissingReturn  = regexp.MustCompile(`missing return`)
	reUnusedMath     = regexp.MustCompile(`"math" imported and not used`)
	reDeclaredUnused = regexp.MustCompile(`declared and not used: (\w+)`)
	reValueAsScalar  = regexp.MustCompile(`\(value of type Value\) as (float64|int|int64|bool|string) value`)
	reMismatchValue  = regexp.MustCompile(`mismatched types Value and|mismatched types \w+ and Value`)
	reOpOnValue      = regexp.MustCompile(`operator \S+ not defined on .*\(.*type Value\)`)
	reMismatchTypes  = regexp.MustCompile(`mismatched types (\w+) and (\w+)`)
)

type rewriteRule func(msg, line string, attrs []string) string

// Plain-language rewrites of Go's messages for mistakes common when coming
// from Python or R. Unmatched diagnostics pass through unchanged.
var rewriteRules = []rewriteRule{
	func(msg, line string, _ []string) string {
		if reCannotIndirect.MatchString(msg) && strings.Contains(line, "**") {
			return "Go has no ** operator. Use math.Pow(base, exponent)."
		}
		return ""
	},
	func(msg, line string, _ []string) string {
		if reIllegalLabel.MatchString(msg) || (reExpectedBrace.MatchString(msg) && rePythonColon.MatchString(line)) {
			return "Go doesn't put a colon after if or for. Put the body in braces: if x > 1 { … }"
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if reUndefNone.MatchString(msg) {
			return `Go writes "no value" as Null().`
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if reUndefBool.MatchString(msg) {
			return "Go writes true and false in lowercase."
		}
		return ""
	},
	func(msg, line string, _ []string) string {
		if reUndefElif.MatchString(msg) || reWordElif.MatchString(line) {
			return "Go writes elif as else if."
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if reUndefLogic.MatchString(msg) {
			return "Go uses && for and, || for or, and ! for not."
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if m := reUndefIdent.FindStringSubmatch(msg); m != nil {
			if fix, ok := mathFor[m[1]]; ok {
				return fmt.Sprintf("Go keeps %s in the math package: %s.", m[1], fix)
			}
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if reLogAsString.MatchString(msg) {
			return "log writes a message to the test report. For a logarithm, use math.Log(x)."
		}
		return ""
	},
	func(msg, _ string, attrs []string) string {
		m := reAttrUndefined.FindStringSubmatch(msg)
		if m == nil {
			return ""
		}
		if m[2] != "" {
			return fmt.Sprintf("There's no attribute called %s. Did you mean %s?", m[1], m[2])
		}
		list := "This function has no attributes yet."
		if len(attrs) > 0 {
			list = fmt.Sprintf("This function's attributes are %s.", strings.Join(attrs, ", "))
		}
		return fmt.Sprintf("There's no attribute called %s. %s Add one under Attributes on the left to use it.", m[1], list)
	},
	func(msg, _ string, _ []string) string {
		if m := reValueMember.FindStringSubmatch(msg); m != nil {
			return fmt.Sprintf("A Value has no %s. Read it with .Double(), .Integer(), .String(), .Boolean(), or .Time(), and check .Null() first when it may be empty.", m[1])
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		m := reReturnValue.FindStringSubmatch(msg)
		if m == nil {
			return ""
		}
		typ := m[1]
		if typ == "" {
			typ = m[2]
		}
		if typ == "" {
			typ = m[3]
		}
		w, ok := valueWrapper[typ]
		if !ok {
			w = "Double"
		}
		return fmt.Sprintf(`Return a Value, not a bare %s. Wrap it: return %s(…). Return Null() for "no value".`, typ, w)
	},
	func(msg, _ string, _ []string) string {
		if reMissingReturn.MatchString(msg) {
			return `Every path through evaluate must return. Add return Null() at the end for "no value".`
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if reUnusedMath.MatchString(msg) {
			return "math is imported but not used. Delete the import line, or use it."
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if m := reDeclaredUnused.FindStringSubmatch(msg); m != nil {
			return fmt.Sprintf("%s is set but never used. Use it, or delete the line.", m[1])
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if reValueAsScalar.MatchString(msg) || reMismatchValue.MatchString(msg) || reOpOnValue.MatchString(msg) {
			return "That's a Value, not a number. Read the number first with .Double() (check .Null() first when it may be empty)."
		}
		return ""
	},
	func(msg, _ string, _ []string) string {
		if m := reMismatchTypes.FindStringSubmatch(msg); m != nil {
			return fmt.Sprintf("This mixes a %s and a %s. Convert one side, for example float64(n) turns a whole number into a decimal.", m[1], m[2])
		}
		return ""
	},
}

// Rewrite returns a copy of diags with recognized Go messages rewritten in
// plain language. When a rule matches, Original holds Go's wording and
// Message holds the rewrite. Unmatched diagnostics are returned unchanged
// with Original empty. attrs lists the contract's attribute accessor names.
func Rewrite(diags []Diagnostic, source []byte, attrs []string) []Diagnostic {
	if len(diags) == 0 {
		return diags
	}
	lines := strings.Split(string(source), "\n")
	out := make([]Diagnostic, len(diags))
	for i, d := range diags {
		if d.Original != "" {
			out[i] = d
			continue
		}
		var line string
		if d.Line > 0 && d.Line <= len(lines) {
			line = lines[d.Line-1]
		}
		for _, rule := range rewriteRules {
			if msg := rule(d.Message, line, attrs); msg != "" {
				d.Original = d.Message
				d.Message = msg
				break
			}
		}
		out[i] = d
	}
	return out
}
