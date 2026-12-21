package hosts

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The stream below follows the shape agy documents for --output-format
// stream-json. It is not a recorded run: no live run has been made yet.
func TestAntigravityParseDocumentedStream(t *testing.T) {
	h, err := ForName("antigravity")
	if err != nil {
		t.Fatal(err)
	}
	p := parseFile(t, h, "antigravity-stream.jsonl")
	if !p.Terminal || p.IsError {
		t.Fatalf("terminal %v error %v", p.Terminal, p.IsError)
	}
	if p.SessionID != "agy-conv-1" || p.Model != "gemini-3.6-flash-medium" || p.FinalReply != "Production allows 2M." || p.Turns != 3 {
		t.Fatalf("%+v", p)
	}
	eqInt(t, "input_total", p.Tokens.InputTotal, 12000)
	eqInt(t, "input_uncached", p.Tokens.InputUncached, 4000)
	eqInt(t, "cache_read", p.Tokens.CacheRead, 8000)
	eqInt(t, "output", p.Tokens.Output, 150)
	eqInt(t, "reasoning", p.Tokens.Reasoning, 400)
	if p.Tokens.CacheWrite != nil {
		t.Fatal("agy reports no cache writes")
	}
	if p.CostUSD != nil || p.UsageSource != "reported" {
		t.Fatalf("cost %v source %s", p.CostUSD, p.UsageSource)
	}
	// A tool step is sent ACTIVE and DONE; it counts once.
	want := []string{"Tool: view_file /run/ws/AGENTS.md", "Tool: run_command sh .context-circuit/cli status"}
	if p.ToolCalls != 2 || !slices.Equal(p.Reads, want) || !p.ReadsAvailable {
		t.Fatalf("tools %d reads %q", p.ToolCalls, p.Reads)
	}
}

func TestAntigravityParseFailureAndStreamedReply(t *testing.T) {
	h, _ := ForName("antigravity")
	const stream = `{"event":"init","conversation_id":"c2","init":{}}
{"event":"step_update","conversation_id":"c2","step_update":{"step_index":0,"state":"ACTIVE","step_type":"agent_response","text_delta":"half "}}
{"event":"step_update","conversation_id":"c2","step_update":{"step_index":0,"state":"DONE","step_type":"agent_response","text_delta":"reply"}}
{"event":"result","conversation_id":"c2","result":{"status":"ERROR","error":{"type":"auth","message":"authentication required"}}}
`
	p := parseText(t, h, stream)
	if !p.Terminal || !p.IsError || p.FinalReply != "half reply" || p.Model != "" {
		t.Fatalf("%+v", p)
	}
	if p.Tokens.InputTotal != nil || p.UsageSource != "not reported" {
		t.Fatalf("tokens %+v source %s", p.Tokens, p.UsageSource)
	}
	if p.ReadsAvailable || p.NullReasons["reads"] != "reads list not available" {
		t.Fatalf("reads %v %q", p.ReadsAvailable, p.NullReasons)
	}
}

func TestAntigravityNoResultIsNotTerminal(t *testing.T) {
	h, _ := ForName("antigravity")
	p := parseText(t, h, `{"event":"init","conversation_id":"c3","init":{}}`+"\n")
	if p.Terminal || p.SessionID != "c3" {
		t.Fatalf("%+v", p)
	}
}

func TestAntigravityBuildIsolatesAndUsesOnlyTheAPIKey(t *testing.T) {
	h, _ := ForName("antigravity")
	root := t.TempDir()
	ws := filepath.Join(root, "ws")
	in := LaunchInput{
		Prompt: "hi", Workspace: ws, StartDir: filepath.Join(ws, ".worktrees", "x"), RunRoot: root, DecoyDir: filepath.Join(root, "decoy"),
		Cfg:    HostConfig{Name: "antigravity", Command: "agy", Model: "gemini-3.6-flash-medium", Effort: "low", AuthEnv: []string{"GEMINI_API_KEY"}},
		Caller: map[string]string{"PATH": "/usr/bin", "HOME": "/Users/someone", "GEMINI_API_KEY": "k", "GOOGLE_API_KEY": "g", "AGY_ADC_AUTH": "true"},
	}
	l, err := h.Build(in)
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(l.Argv, " ")
	for _, want := range []string{"agy -p hi", "--model gemini-3.6-flash-medium", "--output-format stream-json", `--settings {"modelProvider":"gemini"}`, "--no-server", "--dangerously-skip-permissions", "--effort low", "--add-dir " + ws} {
		if !strings.Contains(argv, want) {
			t.Fatalf("argv %q lacks %q", argv, want)
		}
	}
	if l.Dir != in.StartDir {
		t.Fatalf("dir %s", l.Dir)
	}
	env := strings.Join(l.Env, "\n")
	home := filepath.Join(root, "antigravity-home")
	if !strings.Contains(env, "HOME="+home+"\n") || !strings.Contains(env, "GEMINI_API_KEY=k") {
		t.Fatalf("env %s", env)
	}
	for _, leak := range []string{"/Users/someone", "GOOGLE_API_KEY", "AGY_ADC_AUTH"} {
		if strings.Contains(env, leak) {
			t.Fatalf("env carries %s:\n%s", leak, env)
		}
	}
	if ok, why := h.AuthReady(map[string]string{}, in.Cfg); ok || why != "missing GEMINI_API_KEY" {
		t.Fatalf("auth %v %q", ok, why)
	}
	if ok, _ := h.AuthReady(in.Caller, in.Cfg); !ok {
		t.Fatal("auth not ready with GEMINI_API_KEY")
	}
}
