package generate

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/openaicompat"
)

// Scripted is a fake model with canned replies, so the generator runs
// offline and its tests repeat. Replies are listed per step ("plan",
// "tests", "code", "script") and used in order. Every prompt it receives is
// kept, so a test can check what each step was shown.
type Scripted struct {
	Replies map[string][]json.RawMessage `json:"replies"`
	Seen    []SeenCall                   `json:"-"`
	next    map[string]int
}

// SeenCall is one prompt the scripted model received.
type SeenCall struct {
	Step, System, User string
}

// GenerateObject returns the next canned reply for the call's step.
func (m *Scripted) GenerateObject(ctx context.Context, call fantasy.ObjectCall) (*fantasy.ObjectResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.next == nil {
		m.next = map[string]int{}
	}
	step := call.SchemaName
	seen := SeenCall{Step: step}
	for _, msg := range call.Prompt {
		for _, part := range msg.Content {
			if t, ok := part.(fantasy.TextPart); ok {
				if msg.Role == fantasy.MessageRoleSystem {
					seen.System += t.Text
				} else {
					seen.User += t.Text
				}
			}
		}
	}
	m.Seen = append(m.Seen, seen)
	i := m.next[step]
	if i >= len(m.Replies[step]) {
		return nil, fmt.Errorf("scripted model has no reply %d for step %q", i+1, step)
	}
	m.next[step] = i + 1
	raw := m.Replies[step][i]
	var obj any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("scripted reply %d for %q: %w", i+1, step, err)
	}
	usage := fantasy.Usage{InputTokens: int64(len(seen.System)+len(seen.User)) / 4, OutputTokens: int64(len(raw)) / 4}
	usage.TotalTokens = usage.InputTokens + usage.OutputTokens
	return &fantasy.ObjectResponse{Object: obj, RawText: string(raw), Usage: usage, FinishReason: fantasy.FinishReasonStop}, nil
}

var errObjectOnly = errors.New("the scripted model answers structured (object) calls only")

// Generate is not used by the generator.
func (m *Scripted) Generate(context.Context, fantasy.Call) (*fantasy.Response, error) {
	return nil, errObjectOnly
}

// Stream is not used by the generator.
func (m *Scripted) Stream(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
	return nil, errObjectOnly
}

// StreamObject is not used by the generator.
func (m *Scripted) StreamObject(context.Context, fantasy.ObjectCall) (fantasy.ObjectStreamResponse, error) {
	return nil, errObjectOnly
}

// Provider names the fake.
func (m *Scripted) Provider() string { return "scripted" }

// Model names the fake.
func (m *Scripted) Model() string { return "fake" }

// LoadScripted reads a folder of canned replies:
//
//	snippet.py or prompt.txt   the request
//	plan.json, plan-2.json     plan replies, in order
//	tests.json                 the tests reply ({"cases": [...]})
//	code-1.go, code-2.go       code replies, in order
//	script-1.go, …             test-script replies, in order
//
// Go files are wrapped as {"source": "..."}.
func LoadScripted(dir string) (Request, *Scripted, error) {
	var req Request
	if b, err := os.ReadFile(filepath.Join(dir, "snippet.py")); err == nil {
		req.Snippet = string(b)
	} else if b, err := os.ReadFile(filepath.Join(dir, "prompt.txt")); err == nil {
		req.Prompt = strings.TrimSpace(string(b))
	}
	m := &Scripted{Replies: map[string][]json.RawMessage{}}
	add := func(step, path string, wrap bool) (bool, error) {
		b, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if wrap {
			b, _ = json.Marshal(sourceReply{Source: string(b)})
		}
		m.Replies[step] = append(m.Replies[step], b)
		return true, nil
	}
	for _, s := range []struct {
		step, first, pattern string
		wrap                 bool
	}{
		{"plan", "plan.json", "plan-%d.json", false},
		{"tests", "tests.json", "tests-%d.json", false},
		{"code", "code-1.go", "code-%d.go", true},
		{"script", "script-1.go", "script-%d.go", true},
	} {
		if _, err := add(s.step, filepath.Join(dir, s.first), s.wrap); err != nil {
			return req, nil, err
		}
		for i := 2; ; i++ {
			ok, err := add(s.step, filepath.Join(dir, fmt.Sprintf(s.pattern, i)), s.wrap)
			if err != nil {
				return req, nil, err
			}
			if !ok {
				break
			}
		}
	}
	return req, m, nil
}

// Live is an OpenAI-compatible endpoint, such as Jetstream2's.
type Live struct {
	BaseURL    string // LLM_BASE_URL
	APIKey     string // LLM_API_KEY; never printed
	Model      string // LLM_MODEL
	ObjectMode string // LLM_OBJECT_MODE: "tool" (default) or "text"
}

// LiveFromEnv reads the LLM_* variables.
func LiveFromEnv() (Live, error) {
	l := Live{
		BaseURL:    os.Getenv("LLM_BASE_URL"),
		APIKey:     os.Getenv("LLM_API_KEY"),
		Model:      os.Getenv("LLM_MODEL"),
		ObjectMode: os.Getenv("LLM_OBJECT_MODE"),
	}
	var missing []string
	for name, v := range map[string]string{"LLM_BASE_URL": l.BaseURL, "LLM_API_KEY": l.APIKey, "LLM_MODEL": l.Model} {
		if v == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return l, fmt.Errorf("set %s (or point LLM_ENV_FILE at a .env file that does)", strings.Join(missing, ", "))
	}
	return l, nil
}

// LanguageModel connects to the endpoint.
func (l Live) LanguageModel(ctx context.Context) (fantasy.LanguageModel, error) {
	mode := fantasy.ObjectModeTool
	if l.ObjectMode == "text" {
		mode = fantasy.ObjectModeText
	}
	p, err := openaicompat.New(openaicompat.WithBaseURL(l.BaseURL), openaicompat.WithAPIKey(l.APIKey), openaicompat.WithObjectMode(mode))
	if err != nil {
		return nil, err
	}
	return p.LanguageModel(ctx, l.Model)
}

// LoadEnvFile sets variables from a KEY=value file, keeping any already set.
// Values are never printed.
func LoadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, set := os.LookupEnv(key); !set {
			_ = os.Setenv(key, val)
		}
	}
	return sc.Err()
}
