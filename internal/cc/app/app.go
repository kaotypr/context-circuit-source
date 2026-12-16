// Package app is the v3 command line: commands grouped by conversation
// moment. It writes records deterministically, reads Git and the forge, and
// ends every stage with a next block: the offer, its options, the suggested
// one and why. It never calls a model, never commits or pushes in a code
// repository, never opens, merges or closes a request, and never deploys.
package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kaotypr/context-circuit-source/internal/cc/forge"
	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
	"github.com/kaotypr/context-circuit-source/internal/workspace"
)

// Option is one choice in a next block.
type Option struct {
	Label  string `json:"label"`
	Covers string `json:"covers,omitempty"`
}

// Next is the decision a stage ends with.
type Next struct {
	Offer     string   `json:"offer"`
	Options   []Option `json:"options,omitempty"`
	Suggested int      `json:"suggested"`
	Why       string   `json:"why,omitempty"`
	// NoSuggestion marks the one question with no suggested answer: "does it
	// work?". Only an answer that states a result counts.
	NoSuggestion bool `json:"no_suggestion,omitempty"`
}

// Result is what a command returns.
type Result struct {
	Lines []string `json:"-"`
	Data  any      `json:"data,omitempty"`
	Next  *Next    `json:"next,omitempty"`
	// Exit is the exit code when a command passes on another program's.
	Exit int `json:"-"`
}

func (r *Result) Say(format string, a ...any) { r.Lines = append(r.Lines, fmt.Sprintf(format, a...)) }

// Env is everything a command needs from the outside world.
type Env struct {
	Dir     string
	In      io.Reader
	Out     io.Writer
	Err     io.Writer
	Version string
	// ForgeExec runs gh or glab; tests replace it.
	ForgeExec forge.Exec
	// Window asks for one value in a window on this computer; tests replace it.
	Window func(context.Context, Ask) (string, error)
	Now    func() time.Time
	// Getenv reads the environment; tests replace it.
	Getenv func(string) string
}

type ctx struct {
	*Env
	context.Context
	fs        *flag.FlagSet
	json      bool
	workspace string
	offline   bool
	w         *ws.Workspace
	fc        *forge.Client
	lines     *bufio.Reader
	// writing are the tasks this command may write; see keepClaims.
	writing []ws.TaskName
	// hooks is what extensions did at the points this command fired, and
	// after the after points still to fire; see fireAfter.
	hooks []workspace.HookResult
	after []func(*Result)
}

type command struct {
	name    string
	usage   string
	summary string
	run     func(c *ctx, args []string) (*Result, error)
	// noWorkspace commands run outside a workspace.
	noWorkspace bool
}

var commands []command

func register(cmds ...command) { commands = append(commands, cmds...) }

// Run is the entry point.
func Run(goctx context.Context, args []string, e *Env) int {
	if e.Now == nil {
		e.Now = time.Now
	}
	if e.Getenv == nil {
		e.Getenv = os.Getenv
	}
	if e.ForgeExec == nil {
		e.ForgeExec = forge.DefaultExec
	}
	if e.Dir == "" {
		e.Dir, _ = os.Getwd()
	}
	if e.Window == nil {
		e.Window = func(ctx context.Context, a Ask) (string, error) { return openWindow(ctx, e.Getenv, a) }
	}
	if e.In == nil {
		e.In = os.Stdin
	}
	gitx.Forget()
	c := &ctx{Env: e, Context: goctx}
	args = c.globals(args)
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Fprint(e.Out, Help())
		return 0
	}
	cmd, rest := find(args)
	if cmd == nil {
		fmt.Fprintf(e.Err, "unknown command %q; run help for the list\n", strings.Join(args[:min(2, len(args))], " "))
		return 2
	}
	rest = c.globals(rest)
	if !cmd.noWorkspace {
		if err := c.open(); err != nil {
			fmt.Fprintln(e.Err, "refused:", err)
			return 1
		}
		defer c.close()
		c.notePin(cmd.name)
	}
	res, err := cmd.run(c, rest)
	if err != nil {
		var u usageErr
		if errors.As(err, &u) {
			fmt.Fprintf(e.Err, "%s\nusage: %s %s\n", err, cmd.name, cmd.usage)
			return 2
		}
		fmt.Fprintln(e.Err, "refused:", err)
		return 1
	}
	c.keepClaims()
	for _, f := range c.after {
		f(res)
	}
	for _, h := range c.hooks {
		sayHooks(res.Say, h)
		if h.Stopped {
			res.Exit = 1
		}
	}
	c.print(res)
	if res != nil && res.Exit != 0 {
		return res.Exit
	}
	return 0
}

type usageErr struct{ msg string }

func (u usageErr) Error() string { return u.msg }

func usage(format string, a ...any) error { return usageErr{fmt.Sprintf(format, a...)} }

func (c *ctx) globals(args []string) []string {
	var rest []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			// Everything after -- belongs to another program.
			return append(rest, args[i:]...)
		case a == "--json":
			c.json = true
		case a == "--offline":
			c.offline = true
		case a == "--workspace" && i+1 < len(args):
			c.workspace = args[i+1]
			i++
		case strings.HasPrefix(a, "--workspace="):
			c.workspace = strings.TrimPrefix(a, "--workspace=")
		default:
			rest = append(rest, a)
		}
	}
	return rest
}

func find(args []string) (*command, []string) {
	if len(args) >= 2 {
		for i := range commands {
			if commands[i].name == args[0]+" "+args[1] {
				return &commands[i], args[2:]
			}
		}
	}
	for i := range commands {
		if commands[i].name == args[0] {
			return &commands[i], args[1:]
		}
	}
	return nil, nil
}

func (c *ctx) root() (string, error) {
	if c.workspace != "" {
		return filepath.Abs(c.workspace)
	}
	return ws.Find(c.Dir)
}

func (c *ctx) open() error {
	root, err := c.root()
	if err != nil {
		return err
	}
	w, err := ws.Open(root)
	if err != nil {
		var old *ws.OldSchemaError
		if errors.As(err, &old) {
			return fmt.Errorf("%w (run: migrate)", err)
		}
		return err
	}
	w.Now = c.Now
	c.w = w
	c.fc = &forge.Client{Exec: c.ForgeExec, Cache: forge.OpenCache(w.Path(".local", "cache", "forge.json")), Offline: c.offline, Now: c.Now}
	return nil
}

func (c *ctx) close() {
	if c.fc != nil && c.fc.Cache != nil {
		_ = c.fc.Cache.Save()
	}
}

func (c *ctx) print(res *Result) {
	if res == nil {
		return
	}
	if c.json {
		enc := json.NewEncoder(c.Out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(struct {
			Data  any                    `json:"data,omitempty"`
			Next  *Next                  `json:"next,omitempty"`
			Hooks []workspace.HookResult `json:"hooks,omitempty"`
		}{res.Data, res.Next, c.hooks})
		return
	}
	for _, l := range res.Lines {
		fmt.Fprintln(c.Out, l)
	}
	if n := res.Next; n != nil {
		fmt.Fprintln(c.Out)
		fmt.Fprintln(c.Out, "next:", n.Offer)
		for i, o := range n.Options {
			mark := " "
			if i == n.Suggested && !n.NoSuggestion {
				mark = "*"
			}
			line := fmt.Sprintf("  %s %d. %s", mark, i+1, o.Label)
			if o.Covers != "" {
				line += " (covers: " + o.Covers + ")"
			}
			fmt.Fprintln(c.Out, line)
		}
		if n.NoSuggestion {
			fmt.Fprintln(c.Out, "  no suggested answer: only an answer that states what the person saw counts")
		} else if len(n.Options) > 0 {
			fmt.Fprintf(c.Out, "  suggested: %d", n.Suggested+1)
			if n.Why != "" {
				fmt.Fprintf(c.Out, " (%s)", n.Why)
			}
			fmt.Fprintln(c.Out)
		}
	}
}

// flags makes a flag set that reports errors as usage errors.
func (c *ctx) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return usage("%v", err)
	}
	if fs.NArg() > 0 {
		return usage("unexpected argument %q", fs.Arg(0))
	}
	return nil
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

// Help lists every command by group.
func Help() string {
	groups := map[string][]command{}
	var order []string
	for _, cmd := range commands {
		g := strings.Fields(cmd.name)[0]
		if _, ok := groups[g]; !ok {
			order = append(order, g)
		}
		groups[g] = append(groups[g], cmd)
	}
	var b strings.Builder
	b.WriteString(`Context Circuit 3 — the CLI the agent runs for you

Usage: context-circuit [--workspace PATH] [--json] [--offline] COMMAND [OPTIONS]

The person never types these: the agent runs them and turns each next block
into one question with a suggested answer. Read commands accept --json.
`)
	for _, g := range order {
		b.WriteString("\n")
		for _, cmd := range groups[g] {
			line := cmd.name
			if cmd.usage != "" {
				line += " " + cmd.usage
			}
			fmt.Fprintf(&b, "%-28s %s\n", line, cmd.summary)
		}
	}
	b.WriteString(`
The CLI never calls a model, never commits or pushes in a code repository,
never opens, merges or closes a request, and never deploys. The only push it
makes is saving workspace records under the member's consent.
`)
	return b.String()
}

func sortedEnvNames(c *ctx) []string {
	var res []string
	for _, e := range c.w.Config.Envs() {
		res = append(res, e.Name)
	}
	return res
}

func keys[V any](m map[string]V) []string {
	res := make([]string, 0, len(m))
	for k := range m {
		res = append(res, k)
	}
	sort.Strings(res)
	return res
}

// For26 reports whether these arguments are a command for a workspace still on
// Context Circuit 2.6. Moving it, and what needs no workspace, is v3's.
func For26(args []string) bool {
	c := &ctx{Env: &Env{}}
	args = c.globals(args)
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		return false
	}
	if cmd, _ := find(args); cmd != nil && cmd.noWorkspace {
		return false
	}
	c.Dir, _ = os.Getwd()
	root, err := c.root()
	if err != nil {
		return false
	}
	_, err = ws.Open(root)
	var old *ws.OldSchemaError
	return errors.As(err, &old)
}

// ParseConfigBytes validates a workspace.yaml, for template checks.
func ParseConfigBytes(b []byte) (any, error) { return ws.ParseConfig(b) }
