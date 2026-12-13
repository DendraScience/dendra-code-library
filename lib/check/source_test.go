package check

import (
	"strings"
	"testing"
)

func TestSourceRefusals(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"go", "package main\nfunc evaluate() {\n\tgo func() {}()\n}\n", msgGo},
		{"select", "package main\nfunc evaluate() {\n\tselect {}\n}\n", msgSelect},
		{"channel", "package main\nfunc evaluate() {\n\tch := make(chan int)\n\t_ = ch\n}\n", msgChannel},
		{"init", "package main\nfunc init() {}\nfunc evaluate() {}\n", msgInit},
		{"unsafe", "package main\nimport \"unsafe\"\nfunc evaluate() {}\n", `import "unsafe" is not allowed`},
		{"cgo", "package main\nimport \"C\"\nfunc evaluate() {}\n", "cgo is not available"},
		{"os", "package main\nimport \"os\"\nfunc evaluate() {}\n", `import "os" is not allowed`},
		{"strings", "package main\nimport \"strings\"\nfunc evaluate() {}\n", `import "strings" is not allowed`},
		{"directive", "package main\n//export evaluate\nfunc evaluate() {}\n", "compiler directives"},
		{"build constraint", "// +build linux\n\npackage main\nfunc evaluate() {}\n", "compiler directives"},
	}
	for _, c := range cases {
		d := CheckSource("", "evaluate.go", []byte(c.src))
		if !hasMessage(d, c.want) {
			t.Errorf("%s: got %+v", c.name, d)
		}
	}
}

func TestSourceAllowsMath(t *testing.T) {
	src := "package main\nimport \"math\"\nfunc evaluate() { _ = math.Abs(1) }\n"
	if d := CheckSource("", "evaluate.go", []byte(src)); len(d) != 0 {
		t.Fatalf("%+v", d)
	}
}

func hasMessage(d []Diagnostic, want string) bool {
	for _, x := range d {
		if strings.Contains(x.Message, want) {
			return true
		}
	}
	return false
}
