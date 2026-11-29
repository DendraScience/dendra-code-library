//go:build js && wasm

// Command wasm runs the checker in a web worker. It sets globalThis.dendra
// with four functions; each takes and returns JSON strings:
//
//	setContract(contract)        → {"guide": [...]} or {"error": "..."}
//	check(source)                → [diagnostic, ...]
//	members(source, byteOffset)  → [member, ...]
//	hover(source, byteOffset)    → "text"
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/dendrascience/dendra-code-library/demos/6-editor/typecheck"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

var checker *typecheck.Checker

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func main() {
	api := map[string]any{
		"setContract": js.FuncOf(func(_ js.Value, args []js.Value) any {
			var c contract.Contract
			if err := json.Unmarshal([]byte(args[0].String()), &c); err != nil {
				return jsonOf(map[string]string{"error": err.Error()})
			}
			k, err := typecheck.New(c)
			if err != nil {
				return jsonOf(map[string]string{"error": err.Error()})
			}
			checker = k
			return jsonOf(map[string]any{"guide": k.Guide()})
		}),
		"check": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if checker == nil {
				return "[]"
			}
			return jsonOf(checker.Check([]byte(args[0].String())))
		}),
		"members": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if checker == nil {
				return "[]"
			}
			return jsonOf(checker.Members([]byte(args[0].String()), args[1].Int()))
		}),
		"hover": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if checker == nil {
				return ""
			}
			return checker.Hover([]byte(args[0].String()), args[1].Int())
		}),
	}
	js.Global().Set("dendra", js.ValueOf(api))
	select {}
}
