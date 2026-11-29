// Command codelib works with a code library kept in a folder: create a
// function, test it, save revisions, publish, and generate proposals from a
// Python snippet or a prompt.
//
//	codelib [-lib DIR] new NAME [-type record_evaluate|payload_transform]
//	codelib [-lib DIR] test NAME
//	codelib [-lib DIR] save NAME [-m NOTE]
//	codelib [-lib DIR] publish NAME [-rev N]
//	codelib [-lib DIR] list
//	codelib [-lib DIR] show NAME
//	codelib [-lib DIR] generate (--from FILE.py | "PROMPT") [--live | --scripted DIR] [--script] [--accept] [--name NAME]
//	codelib [-lib DIR] tests NAME --regen [--live | --scripted DIR]
//
// People edit the files in library/NAME/draft/ between commands.
//
// generate uses a scripted fake model unless --live is given; --live reads
// LLM_BASE_URL, LLM_API_KEY, and LLM_MODEL (or a .env file named by
// LLM_ENV_FILE).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/generate"
	"github.com/dendrascience/dendra-code-library/lib/kit"
	"github.com/dendrascience/dendra-code-library/lib/library"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "codelib:", err)
		os.Exit(1)
	}
}

const usage = `usage: codelib [-lib DIR] COMMAND
commands: new, test, save, publish, list, show, generate, tests`

func run(ctx context.Context, args []string, out io.Writer) error {
	top := flag.NewFlagSet("codelib", flag.ContinueOnError)
	top.SetOutput(out)
	root := top.String("lib", "library", "library folder")
	if err := top.Parse(args); err != nil {
		return err
	}
	if top.NArg() == 0 {
		return errors.New(usage)
	}
	k, err := kit.Open(ctx)
	if err != nil {
		return err
	}
	defer k.Close()
	c := &cli{lib: &library.Library{Root: *root, Compiler: k.Compiler, Host: k.Host}, kit: k, out: out}
	cmd, rest := top.Arg(0), top.Args()[1:]
	switch cmd {
	case "new":
		return c.new(rest)
	case "test":
		return c.test(ctx, rest)
	case "save":
		return c.save(ctx, rest)
	case "publish":
		return c.publish(ctx, rest)
	case "list":
		return c.list()
	case "show":
		return c.show(rest)
	case "generate":
		return c.generate(ctx, rest)
	case "tests":
		return c.tests(ctx, rest)
	}
	return fmt.Errorf("unknown command %q\n%s", cmd, usage)
}

type cli struct {
	lib *library.Library
	kit *kit.Kit
	out io.Writer
}

func (c *cli) printf(format string, a ...any) { fmt.Fprintf(c.out, format, a...) }

// parse parses flags that may come before or after the positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func one(cmd string, pos []string) (string, error) {
	if len(pos) != 1 {
		return "", fmt.Errorf("%s needs one function name", cmd)
	}
	return pos[0], nil
}

func (c *cli) new(args []string) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	typ := fs.String("type", "record_evaluate", "record_evaluate or payload_transform")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	name, err := one("new", pos)
	if err != nil {
		return err
	}
	p, ok := abi.ParseProfile(*typ)
	if !ok {
		return fmt.Errorf("-type %q is not record_evaluate or payload_transform", *typ)
	}
	if err := c.lib.New(name, p); err != nil {
		return err
	}
	c.printf("created %s; edit %s/%s/draft/ then run: codelib test %s\n", name, c.lib.Root, name, name)
	return nil
}

func (c *cli) test(ctx context.Context, args []string) error {
	name, err := one("test", args)
	if err != nil {
		return err
	}
	rep, err := c.lib.Test(ctx, name)
	if err != nil {
		return err
	}
	c.printf("%s", rep.Text())
	if !rep.Passed() {
		return errors.New("tests did not pass")
	}
	return nil
}

func (c *cli) save(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("save", flag.ContinueOnError)
	note := fs.String("m", "", "a note for this revision")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	name, err := one("save", pos)
	if err != nil {
		return err
	}
	rev, rep, err := c.lib.Save(ctx, name, *note)
	if err != nil {
		c.printf("%s", rep.Text())
		return err
	}
	c.printf("saved %s revision %d (%s)\n", name, rev.Number, rev.Summary)
	return nil
}

func (c *cli) publish(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	n := fs.Int("rev", 0, "revision to publish; 0 means the latest")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	name, err := one("publish", pos)
	if err != nil {
		return err
	}
	rev, rep, err := c.lib.Publish(ctx, name, *n)
	if err != nil {
		c.printf("%s", rep.Text())
		return err
	}
	c.printf("published %s revision %d (%s)\n", name, rev.Number, rep.Summary())
	return nil
}

func (c *cli) list() error {
	fns, err := c.lib.List()
	if err != nil {
		return err
	}
	if len(fns) == 0 {
		c.printf("no functions in %s\n", c.lib.Root)
	}
	for _, f := range fns {
		c.printf("%-24s %-18s latest %d  published %d\n", f.Name, f.Type, f.Latest, f.Published)
	}
	return nil
}

func (c *cli) show(args []string) error {
	name, err := one("show", args)
	if err != nil {
		return err
	}
	fn, err := c.lib.Function(name)
	if err != nil {
		return err
	}
	revs, err := c.lib.Revisions(name)
	if err != nil {
		return err
	}
	c.printf("%s (%s)\n", fn.Name, fn.Type)
	for _, r := range revs {
		mark := " "
		if r.Number == fn.Published {
			mark = "*"
		}
		c.printf(" %s revision %d  %s  %s  %s %s\n", mark, r.Number, r.Saved.Format("2006-01-02 15:04"), r.Hash[:12], r.Summary, r.Note)
	}
	if len(revs) == 0 {
		c.printf("  no revisions yet\n")
	}
	return nil
}

// model returns the scripted model from dir, or the live model.
func (c *cli) model(ctx context.Context, live bool, scripted string) (*generate.Scripted, generate.Request, *generate.Generator, error) {
	g := &generate.Generator{Lib: c.lib, Units: c.kit.Units}
	if live {
		if path := os.Getenv("LLM_ENV_FILE"); path != "" {
			if err := generate.LoadEnvFile(path); err != nil {
				return nil, generate.Request{}, nil, err
			}
		}
		cfg, err := generate.LiveFromEnv()
		if err != nil {
			return nil, generate.Request{}, nil, err
		}
		m, err := cfg.LanguageModel(ctx)
		if err != nil {
			return nil, generate.Request{}, nil, err
		}
		g.Model = m
		return nil, generate.Request{}, g, nil
	}
	if scripted == "" {
		return nil, generate.Request{}, nil, errors.New("give --scripted DIR (canned replies) or --live")
	}
	req, sm, err := generate.LoadScripted(scripted)
	if err != nil {
		return nil, req, nil, err
	}
	g.Model = sm
	return sm, req, g, nil
}

func (c *cli) generate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	from := fs.String("from", "", "a Python snippet file")
	live := fs.Bool("live", false, "use the LLM_* endpoint")
	scripted := fs.String("scripted", "", "a folder of canned replies (see testdata/scripted)")
	script := fs.Bool("script", false, "also write a tests.go test script")
	accept := fs.Bool("accept", false, "save the proposal as the function's next revision")
	name := fs.String("name", "", "library name for --accept; defaults to the proposal's")
	trace := fs.Bool("trace", false, "print each model call's raw reply")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	_, req, g, err := c.model(ctx, *live, *scripted)
	if err != nil {
		return err
	}
	g.Script = *script
	switch {
	case *from != "":
		b, err := os.ReadFile(*from)
		if err != nil {
			return err
		}
		req = generate.Request{Snippet: string(b)}
	case len(pos) > 0:
		req = generate.Request{Prompt: strings.Join(pos, " ")}
	case req.Snippet == "" && req.Prompt == "":
		return errors.New("give --from FILE.py or a prompt")
	}
	p, err := g.Generate(ctx, req)
	if *trace && p != nil {
		for i, call := range p.Calls {
			c.printf("--- call %d: %s (%d tokens, %d retries, %s)\n%s\n", i+1, call.Step, call.Tokens, call.Retries, call.Elapsed.Round(time.Millisecond), call.Reply)
		}
	}
	if err != nil {
		return err
	}
	c.printf("%s", p.Text())
	if !*accept {
		return nil
	}
	if p.Kind != generate.KindFunction || !p.Compiled() {
		return fmt.Errorf("nothing to accept: the proposal is %s", p.Kind)
	}
	n := *name
	if n == "" {
		n = p.Name
	}
	if _, err := c.lib.Function(n); err != nil {
		if err := c.lib.New(n, p.Files.Contract.Profile()); err != nil {
			return err
		}
	}
	if err := c.lib.WriteDraft(n, p.Files); err != nil {
		return err
	}
	rev, _, err := c.lib.Save(ctx, n, "generated from a "+p.Files.Origin.Kind)
	if err != nil {
		return err
	}
	c.printf("accepted as %s revision %d (%s); edit %s/%s/draft/ to change it\n", n, rev.Number, rev.Summary, c.lib.Root, n)
	return nil
}

func (c *cli) tests(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("tests", flag.ContinueOnError)
	regen := fs.Bool("regen", false, "write a new tests.go from the function's origin")
	live := fs.Bool("live", false, "use the LLM_* endpoint")
	scripted := fs.String("scripted", "", "a folder of canned replies")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	name, err := one("tests", pos)
	if err != nil {
		return err
	}
	if !*regen {
		return errors.New("tests needs --regen")
	}
	_, _, g, err := c.model(ctx, *live, *scripted)
	if err != nil {
		return err
	}
	f, err := c.lib.ReadDraft(name)
	if err != nil {
		return err
	}
	script, calls, err := g.RegenerateScript(ctx, f)
	if err != nil {
		return err
	}
	f.Script = script
	if err := c.lib.WriteDraft(name, f); err != nil {
		return err
	}
	c.printf("wrote %s/%s/draft/tests.go (%d model calls)\n", c.lib.Root, name, len(calls))
	rep, err := c.lib.Test(ctx, name)
	if err != nil {
		return err
	}
	c.printf("%s", rep.Text())
	return nil
}
