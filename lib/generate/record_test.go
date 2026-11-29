package generate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A recorded run written with WriteScripted replays through LoadScripted:
// the replies come back in order, stale reply files from an older recording
// are gone, and the request file is kept.
func TestWriteScriptedRoundTrip(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"prompt.txt":  "clamp at 100\n",
		"expect.json": "{}\n",
		"code-1.go":   "old",
		"code-3.go":   "stale",
		"plan-2.json": "{}",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := func(s string) json.RawMessage { b, _ := json.Marshal(sourceReply{Source: s}); return b }
	replies := map[string][]json.RawMessage{
		"plan":   {json.RawMessage(`{"kind":"function","name":"rh-max"}`)},
		"tests":  {json.RawMessage(`{"cases":[]}`)},
		"code":   {src("package main // 1\n"), src("package main // 2\n")},
		"script": {src("package main // script\n")},
	}
	if err := WriteScripted(dir, replies); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"code-3.go", "plan-2.json"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s from the older recording is still there", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "expect.json")); err != nil {
		t.Errorf("expect.json was removed: %v", err)
	}
	req, m, err := LoadScripted(dir)
	if err != nil {
		t.Fatal(err)
	}
	if req.Prompt != "clamp at 100" {
		t.Errorf("prompt %q", req.Prompt)
	}
	for step, want := range replies {
		got := m.Replies[step]
		if len(got) != len(want) {
			t.Fatalf("%s: %d replies, want %d", step, len(got), len(want))
		}
		for i := range want {
			var a, b any
			_ = json.Unmarshal(got[i], &a)
			_ = json.Unmarshal(want[i], &b)
			ga, _ := json.Marshal(a)
			gb, _ := json.Marshal(b)
			if string(ga) != string(gb) {
				t.Errorf("%s reply %d: got %s, want %s", step, i+1, ga, gb)
			}
		}
	}
}
