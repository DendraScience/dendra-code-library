package generate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"charm.land/fantasy"
)

// Recorder wraps a live model and keeps each structured reply by step, so a
// live run can be saved with WriteScripted and replayed offline with
// LoadScripted.
type Recorder struct {
	fantasy.LanguageModel
	Replies map[string][]json.RawMessage
}

// GenerateObject calls the wrapped model and keeps the reply it returns.
func (r *Recorder) GenerateObject(ctx context.Context, call fantasy.ObjectCall) (*fantasy.ObjectResponse, error) {
	resp, err := r.LanguageModel.GenerateObject(ctx, call)
	if err != nil {
		return resp, err
	}
	b, err := json.Marshal(resp.Object)
	if err != nil {
		return resp, fmt.Errorf("record %s reply: %w", call.SchemaName, err)
	}
	if r.Replies == nil {
		r.Replies = map[string][]json.RawMessage{}
	}
	r.Replies[call.SchemaName] = append(r.Replies[call.SchemaName], b)
	return resp, nil
}

// scriptedFiles names each step's reply files in LoadScripted's layout.
var scriptedFiles = []struct {
	step, first, pattern string
	source               bool
}{
	{"plan", "plan.json", "plan-%d.json", false},
	{"tests", "tests.json", "tests-%d.json", false},
	{"code", "code-1.go", "code-%d.go", true},
	{"script", "script-1.go", "script-%d.go", true},
}

// WriteScripted saves recorded replies in the folder layout LoadScripted
// reads, replacing any reply files already there. The request file
// (prompt.txt or snippet.py) and expect.json are left alone.
func WriteScripted(dir string, replies map[string][]json.RawMessage) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		for _, f := range scriptedFiles {
			if e.Name() == f.first || matchesPattern(e.Name(), f.pattern) {
				if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
					return err
				}
			}
		}
	}
	for _, f := range scriptedFiles {
		for i, raw := range replies[f.step] {
			name := f.first
			if i > 0 {
				name = fmt.Sprintf(f.pattern, i+1)
			}
			var b []byte
			if f.source {
				var s sourceReply
				if err := json.Unmarshal(raw, &s); err != nil {
					return fmt.Errorf("%s reply %d: %w", f.step, i+1, err)
				}
				b = []byte(s.Source)
			} else {
				var v any
				if err := json.Unmarshal(raw, &v); err != nil {
					return fmt.Errorf("%s reply %d: %w", f.step, i+1, err)
				}
				b, _ = json.MarshalIndent(v, "", "  ")
				b = append(b, '\n')
			}
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

// matchesPattern reports whether name is pattern with a number of 2 or more,
// such as code-2.go for "code-%d.go".
func matchesPattern(name, pattern string) bool {
	var n int
	_, err := fmt.Sscanf(name, pattern, &n)
	return err == nil && n >= 2 && fmt.Sprintf(pattern, n) == name
}
