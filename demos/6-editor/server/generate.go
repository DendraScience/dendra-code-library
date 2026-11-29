package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"charm.land/fantasy"

	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/generate"
	"github.com/dendrascience/dendra-code-library/lib/library"
)

// maxRequest bounds a description or pasted code.
const maxRequest = 20_000

// connectModel reads the LLM_* settings, from envFile first when given. It
// returns the reason generation is off instead of an error, so the editor
// still runs without a model. Values are never logged.
func connectModel(ctx context.Context, envFile string) (fantasy.LanguageModel, string, string) {
	if envFile != "" {
		if err := generate.LoadEnvFile(envFile); err != nil {
			return nil, "", "could not read the -env file: " + err.Error()
		}
	}
	cfg, err := generate.LiveFromEnv()
	if err != nil {
		return nil, "", err.Error()
	}
	m, err := cfg.LanguageModel(ctx)
	if err != nil {
		return nil, "", "could not set up the model: " + err.Error()
	}
	return m, cfg.Model, ""
}

func (s *server) config(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"generate": s.model != nil, "model": s.modelName, "reason": s.noModel})
}

type generateRequest struct {
	From string `json:"from"` // "description" or "code"
	Text string `json:"text"`
}

// generateEvent is one line of the stream: a step starting, then exactly one
// proposal or error.
type generateEvent struct {
	Step     string        `json:"step,omitempty"`
	Proposal *proposalView `json:"proposal,omitempty"`
	Error    string        `json:"error,omitempty"`
}

// proposalView is what the editor needs from a proposal.
type proposalView struct {
	Kind      generate.Kind         `json:"kind"`
	Reason    string                `json:"reason"`
	Name      string                `json:"name,omitempty"`
	Notes     []string              `json:"notes,omitempty"`
	Setting   *generate.UnitSetting `json:"setting,omitempty"`
	Fields    []string              `json:"fields,omitempty"`
	Contract  *contract.Contract    `json:"contract,omitempty"`
	Source    string                `json:"source,omitempty"`
	Tests     []cases.Case          `json:"tests,omitempty"`
	Stopped   string                `json:"stopped,omitempty"`
	Model     string                `json:"model"`
	Calls     int                   `json:"calls"`
	Tokens    int64                 `json:"tokens"`
	ElapsedMS int64                 `json:"elapsed_ms"`
}

func (s *server) generate(w http.ResponseWriter, r *http.Request) {
	if s.model == nil {
		http.Error(w, "generation is off: "+s.noModel, http.StatusServiceUnavailable)
		return
	}
	var req generateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2*maxRequest)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	text := strings.TrimSpace(req.Text)
	var greq generate.Request
	switch {
	case text == "":
		http.Error(w, "write a description or paste some code first", http.StatusBadRequest)
		return
	case len(text) > maxRequest:
		http.Error(w, "that is longer than 20,000 characters", http.StatusBadRequest)
		return
	case req.From == "description":
		greq.Prompt = text
	case req.From == "code":
		greq.Snippet = text
	default:
		http.Error(w, `from must be "description" or "code"`, http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	flusher, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	send := func(e generateEvent) {
		_ = enc.Encode(e)
		if flusher != nil {
			flusher.Flush()
		}
	}

	g := &generate.Generator{
		Model:    s.model,
		Lib:      &library.Library{Compiler: s.kit.Compiler, Host: s.kit.Host},
		Units:    s.kit.Units,
		Progress: func(step string) { send(generateEvent{Step: step}) },
	}
	// The request's context ends when the editor cancels, which stops the
	// generator at its next model call.
	p, err := g.Generate(r.Context(), greq)
	if err != nil && (p == nil || p.Kind != generate.KindFunction || len(p.Files.Source) == 0) {
		send(generateEvent{Error: err.Error()})
		return
	}
	view, verr := viewOf(p, err)
	if verr != nil {
		send(generateEvent{Error: verr.Error()})
		return
	}
	send(generateEvent{Proposal: view})
}

// viewOf flattens a proposal. err is a generation error that still left a
// function behind; it is reported as Stopped.
func viewOf(p *generate.Proposal, err error) (*proposalView, error) {
	v := &proposalView{
		Kind: p.Kind, Reason: p.Reason, Name: p.Name, Notes: p.Notes,
		Setting: p.Setting, Fields: p.Fields,
		Model: p.ModelID, Calls: len(p.Calls), Tokens: p.Tokens, ElapsedMS: p.Elapsed.Milliseconds(),
	}
	switch {
	case err != nil:
		v.Stopped = err.Error()
	case errors.Is(p.Stopped, context.Canceled):
		v.Stopped = "cancelled"
	case p.Stopped != nil:
		v.Stopped = p.Stopped.Error()
	}
	if p.Kind != generate.KindFunction {
		return v, nil
	}
	con := p.Files.Contract
	v.Contract, v.Source = &con, string(p.Files.Source)
	if len(p.Files.Tests) > 0 {
		if err := json.Unmarshal(p.Files.Tests, &v.Tests); err != nil {
			return nil, err
		}
	}
	return v, nil
}
