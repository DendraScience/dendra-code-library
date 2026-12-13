//go:build js && wasm

// Command wasm runs the checker in a web worker. It sets globalThis.dendra
// with four functions. check and members return JSON; hover returns text;
// setPrelude returns JSON:
//
//	setPrelude(authorFile, prelude, profile) → {} or {"error": "..."}
//	check(source)                   → [diagnostic, ...]
//	members(source, byteOffset)     → [member, ...]
//	hover(source, byteOffset)       → "text"
//
// The page gets the prelude and the author guide from the server. This
// module does not render either, so it checks the same source the compiler
// will compile.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/dendrascience/dendra-code-library/lib/check"
)

var checker *check.Checker

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func main() {
	api := map[string]any{
		"setPrelude": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) < 3 {
				return jsonOf(map[string]string{"error": "setPrelude needs the author file name, the prelude, and the profile"})
			}
			name, pre, profile := args[0].String(), args[1].String(), args[2].String()
			if name == "" || pre == "" || profile == "" {
				return jsonOf(map[string]string{"error": "setPrelude needs the author file name, the prelude, and the profile"})
			}
			checker = check.New(name, []byte(pre))
			checker.Profile = profile
			return jsonOf(map[string]any{})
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
