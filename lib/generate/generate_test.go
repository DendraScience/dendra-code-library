package generate

import (
	"strings"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/units"
)

func TestPythonParams(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"def f(v):\n  return v", "v"},
		{"import math\n\ndef discharge(stage, Cr, zero_flow, exponent):\n", "stage,Cr,zero_flow,exponent"},
		{"def well(p, a: float, cal=None, *args, **kw):", "p,a,cal"},
		{"def despike(series: pd.Series) -> pd.Series:", "series"},
		{"x = 1", ""},
	} {
		got, _ := pythonParams(c.src)
		if strings.Join(got, ",") != c.want {
			t.Errorf("%q: got %v, want %s", c.src, got, c.want)
		}
	}
}

func TestAttributesMatchSnippet(t *testing.T) {
	snippet := "def discharge(stage, Cr, zero_flow, exponent):"
	ok := []planAttr{{Name: "exponent"}, {Name: "Cr"}, {Name: "zero_flow"}}
	if p := attributesMatchSnippet(snippet, ok); p != "" {
		t.Errorf("same names in another order: %s", p)
	}
	if p := attributesMatchSnippet(snippet, ok[:2]); !strings.Contains(p, "Cr, zero_flow, exponent") {
		t.Errorf("a missing attribute: %q", p)
	}
	if p := attributesMatchSnippet("def f(v):\n  return v / 0.59 + 903", []planAttr{{Name: "scale"}}); !strings.Contains(p, "no attributes") {
		t.Errorf("an invented attribute: %q", p)
	}
}

func TestFactorInText(t *testing.T) {
	u, err := units.New()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		text, from, to string
		want           bool
	}{
		{"return v * 25.4", "inch", "millimeter", true},
		{"return 25.5 * v", "inch", "millimeter", false},
		{"return (f - 32) * 5 / 9", "degree_Fahrenheit", "degree_Celsius", true},
		{"return v * 3.2808", "meter", "foot", true},
		{"return v / 0.3048", "foot", "meter", false},
		{"return v * 0.3048", "foot", "meter", true},
	} {
		lin, err := u.Linear(c.from, c.to)
		if err != nil {
			t.Fatal(err)
		}
		if got := factorInText(c.text, lin); got != c.want {
			t.Errorf("%q as %s→%s: %v, want %v", c.text, c.from, c.to, got, c.want)
		}
	}
}
