// Command server is demo 6's stand-in for the code-library server. It serves
// the editor and these endpoints:
//
//	GET  /api/library   the gallery functions: name, contract, source, tests
//	POST /api/prelude   render the prelude and the author guide for a contract
//	POST /api/build     compile with TinyGo, then run the examples
//	GET  /api/config    whether generation is available, and the model
//	POST /api/generate  a description or pasted code to a proposal (demo 4's
//	                    generator), streamed as one JSON object per line
//
// Run it from the repo root after building the web app:
//
//	go run ./demos/6-editor/server
//
// Generation needs LLM_BASE_URL, LLM_API_KEY, and LLM_MODEL, from the
// environment or from the .env file named by -env (or LLM_ENV_FILE). Without
// them the editor works and the Start from buttons say why they are off.
package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"charm.land/fantasy"

	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/compile"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/prelude"
)

func main() {
	addr := flag.String("addr", "localhost:8086", "listen address")
	web := flag.String("web", "demos/6-editor/web/dist", "built web app")
	gallery := flag.String("gallery", "demos/2-authoring/gallery", "library functions")
	envFile := flag.String("env", os.Getenv("LLM_ENV_FILE"), "a .env file with the LLM_* variables, for generation")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	k, err := kit.Open(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer k.Close()

	s := &server{kit: k, gallery: *gallery}
	s.model, s.modelName, s.noModel = connectModel(ctx, *envFile)
	if s.noModel != "" {
		log.Printf("generation off: %s", s.noModel)
	} else {
		log.Printf("generation on: %s", s.modelName)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/library", s.library)
	mux.HandleFunc("POST /api/prelude", s.prelude)
	mux.HandleFunc("POST /api/build", s.build)
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("POST /api/generate", s.generate)
	mux.Handle("/", http.FileServer(http.Dir(*web)))

	srv := &http.Server{Addr: *addr, Handler: mux}
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	log.Printf("editor on http://%s", *addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

type server struct {
	kit       *kit.Kit
	gallery   string
	model     fantasy.LanguageModel // nil when generation is off
	modelName string
	noModel   string // why generation is off
}

type libraryFunction struct {
	Name     string            `json:"name"`
	Summary  string            `json:"summary"`
	Contract contract.Contract `json:"contract"`
	Source   string            `json:"source"`
	Tests    []cases.Case      `json:"tests"`
}

func (s *server) library(w http.ResponseWriter, _ *http.Request) {
	dirs, _ := filepath.Glob(filepath.Join(s.gallery, "*", "contract.json"))
	sort.Strings(dirs)
	var out []libraryFunction
	for _, path := range dirs {
		dir := filepath.Dir(path)
		f := libraryFunction{Name: filepath.Base(dir)}
		b, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(b, &f.Contract) != nil {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, "evaluate.go"))
		if err != nil {
			continue
		}
		f.Source = string(src)
		f.Summary = summary(f.Source)
		f.Tests, _ = cases.Read(filepath.Join(dir, "tests.json"))
		out = append(out, f)
	}
	writeJSON(w, out)
}

// preludeResponse is what the browser checker needs for one contract.
// The checker never renders a prelude, so the guide and the source here
// are the same ones a compile would use.
type preludeResponse struct {
	AuthorFile string            `json:"author_file,omitempty"`
	Prelude    string            `json:"prelude,omitempty"`
	Profile    string            `json:"profile,omitempty"`
	Guide      []prelude.Section `json:"guide,omitempty"`
	Error      string            `json:"error,omitempty"`
}

func (s *server) prelude(w http.ResponseWriter, r *http.Request) {
	var c contract.Contract
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&c); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	pre, err := prelude.Render(c)
	if err != nil {
		writeJSON(w, preludeResponse{Error: err.Error()})
		return
	}
	writeJSON(w, preludeResponse{
		AuthorFile: prelude.AuthorFile(c.Profile()),
		Prelude:    string(pre),
		Profile:    c.Profile().String(),
		Guide:      prelude.Guide(c),
	})
}

// summary is the first sentence of the comment above evaluate.
func summary(src string) string {
	var lines []string
	for _, l := range strings.Split(src, "\n") {
		if t, ok := strings.CutPrefix(strings.TrimSpace(l), "//"); ok {
			lines = append(lines, strings.TrimSpace(t))
			continue
		}
		if strings.HasPrefix(l, "func evaluate") {
			break
		}
		lines = nil
	}
	text := strings.Join(lines, " ")
	if i := strings.Index(text, ". "); i > 0 {
		text = text[:i+1]
	}
	return text
}

type buildRequest struct {
	Contract contract.Contract `json:"contract"`
	Source   string            `json:"source"`
	Tests    []cases.Case      `json:"tests"`
}

type buildResponse struct {
	OK          bool                 `json:"ok"`
	Diagnostics []compile.Diagnostic `json:"diagnostics,omitempty"`
	Error       string               `json:"error,omitempty"`
	WASM        string               `json:"wasm,omitempty"` // base64
	Hash        string               `json:"hash,omitempty"`
	Cached      bool                 `json:"cached"`
	CompileMS   int64                `json:"compile_ms"`
	Report      *cases.Report        `json:"report,omitempty"`
}

func (s *server) build(w http.ResponseWriter, r *http.Request) {
	var req buildRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var resp buildResponse
	start := time.Now()
	res, err := s.kit.Compiler.Compile(r.Context(), req.Contract, []byte(req.Source))
	resp.CompileMS = time.Since(start).Milliseconds()
	if err != nil {
		resp.Error = err.Error()
		writeJSON(w, resp)
		return
	}
	resp.Cached, resp.Diagnostics = res.Cached, res.Diagnostics
	if !res.OK() {
		writeJSON(w, resp)
		return
	}
	resp.OK, resp.Hash, resp.WASM = true, res.Hash, base64.StdEncoding.EncodeToString(res.WASM)
	if len(req.Tests) > 0 {
		m, err := s.kit.Host.Load(r.Context(), res.WASM, req.Contract)
		if err != nil {
			resp.Error = err.Error()
			writeJSON(w, resp)
			return
		}
		defer m.Close(r.Context())
		rep, err := cases.Run(r.Context(), m, req.Tests)
		if err != nil {
			resp.Error = err.Error()
		} else {
			resp.Report = &rep
		}
	}
	writeJSON(w, resp)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
