package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/generate"
	"github.com/dendrascience/dendra-code-library/lib/kit"
)

const scripted = "../../4-library/testdata/scripted/"

// stream posts to /api/generate with demo 4's canned replies for dir and
// returns the events.
func stream(t *testing.T, dir string) []generateEvent {
	t.Helper()
	req, m, err := generate.LoadScripted(scripted + dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Replies["script"] = nil // the editor doesn't ask for a test script
	s := &server{kit: kit.New(t), model: m, modelName: "fake"}
	body := generateRequest{From: "description", Text: req.Prompt}
	if req.Snippet != "" {
		body = generateRequest{From: "code", Text: req.Snippet}
	}
	b, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	s.generate(rec, httptest.NewRequest(http.MethodPost, "/api/generate", bytes.NewReader(b)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var out []generateEvent
	sc := bufio.NewScanner(rec.Body)
	for sc.Scan() {
		var e generateEvent
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("line %q: %v", sc.Text(), err)
		}
		out = append(out, e)
	}
	return out
}

func TestGenerateFunction(t *testing.T) {
	events := stream(t, "snippet-rating-curve")
	var steps []string
	for _, e := range events[:len(events)-1] {
		steps = append(steps, e.Step)
	}
	if len(steps) < 3 || steps[0] != "plan" || steps[1] != "tests" || steps[2] != "code" {
		t.Errorf("steps = %v, want plan, tests, code first", steps)
	}
	p := events[len(events)-1].Proposal
	if p == nil {
		t.Fatalf("last event = %+v, want a proposal", events[len(events)-1])
	}
	if p.Kind != generate.KindFunction || p.Source == "" || p.Contract == nil || len(p.Tests) == 0 {
		t.Errorf("proposal = %+v, want a function with source, contract, and tests", p)
	}
	if len(p.Contract.Attributes) == 0 {
		t.Error("rating curve contract has no attributes")
	}
}

func TestGenerateNoCode(t *testing.T) {
	for dir, want := range map[string]generate.Kind{
		"snippet-unit":     generate.KindUnitSetting,
		"snippet-coalesce": generate.KindCoalesce,
		"snippet-pandas":   generate.KindRefuse,
	} {
		t.Run(dir, func(t *testing.T) {
			events := stream(t, dir)
			p := events[len(events)-1].Proposal
			if p == nil || p.Kind != want {
				t.Fatalf("last event = %+v, want a %s proposal", events[len(events)-1], want)
			}
			if p.Source != "" || p.Contract != nil {
				t.Errorf("a %s proposal carries code", want)
			}
		})
	}
}

func TestGenerateOff(t *testing.T) {
	s := &server{noModel: "set LLM_MODEL"}
	rec := httptest.NewRecorder()
	s.generate(rec, httptest.NewRequest(http.MethodPost, "/api/generate", bytes.NewReader([]byte(`{"from":"description","text":"x"}`))))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}
