package hosts

import (
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
)

// antigravityHost runs the Antigravity CLI (agy) headless.
//
// It authenticates only with GEMINI_API_KEY. agy keeps a Google sign-in in
// the OS keyring, which an isolated HOME does not isolate, so the run never
// uses it: --settings selects the Gemini API provider for this process only
// (never written to disk), and --no-server keeps agy from attaching to a
// shared local server that runs with the person's own sign-in.
type antigravityHost struct{}

// antigravitySettings are the per-run settings passed inline. modelProvider
// gemini makes agy read GEMINI_API_KEY; without it the key has no effect.
const antigravitySettings = `{"modelProvider":"gemini"}`

func (antigravityHost) Name() string { return "antigravity" }

func (antigravityHost) Build(in LaunchInput) (Launch, error) {
	argv := []string{
		chosenCommand(in, "agy"),
		"-p", in.Prompt,
		"--model", chosenModel(in),
		"--output-format", "stream-json",
		"--settings", antigravitySettings,
		"--no-server",
		"--dangerously-skip-permissions",
	}
	if in.Effort != "" {
		argv = append(argv, "--effort", in.Effort)
	} else if in.Cfg.Effort != "" {
		argv = append(argv, "--effort", in.Cfg.Effort)
	}
	if in.StartDir != "" && in.StartDir != in.Workspace {
		argv = append(argv, "--add-dir", in.Workspace)
	}
	home := filepath.Join(in.RunRoot, "antigravity-home")
	config := filepath.Join(home, ".config")
	// agy reads ~/.gemini/antigravity-cli/ from HOME; it names no variable
	// to move it. An empty HOME under the run root keeps the person's
	// settings, skills, plugins and MCP servers out of the run.
	env := BaseEnv(in, map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": config,
	})
	return Launch{
		Argv:   argv,
		Dir:    startDir(in),
		Env:    env,
		MkDirs: []string{home, config, filepath.Join(home, ".gemini", "antigravity-cli")},
	}, nil
}

func (antigravityHost) AuthReady(caller map[string]string, cfg HostConfig) (bool, string) {
	return authFromEnv(caller, cfg.AuthEnv)
}

// Parse reads agy's stream-json: one {"event": TYPE, TYPE: {...}} object per
// line, with init first, step_update for each step and result last.
func (antigravityHost) Parse(r io.Reader) (Parsed, error) {
	p := Parsed{UsageSource: "not reported"}
	seen := map[string]bool{}
	sawToolEvent := false
	var text strings.Builder
	err := eachJSONObject(r, func(m map[string]any) {
		kind, _ := m["event"].(string)
		body, _ := m[kind].(map[string]any)
		if body == nil {
			body = map[string]any{}
		}
		id, _ := m["conversation_id"].(string)
		if id == "" {
			id, _ = body["conversation_id"].(string)
		}
		if id != "" && p.SessionID == "" {
			p.SessionID = id
		}
		switch kind {
		case "init":
			if s, ok := body["model"].(string); ok {
				p.Model = s
			}
		case "step_update":
			switch body["step_type"] {
			case "tool":
				sawToolEvent = true
				if line, ok := antigravityToolLine(body, seen); ok {
					p.ToolCalls++
					p.Reads = append(p.Reads, line)
				}
			case "agent_response":
				if s, ok := body["text_delta"].(string); ok {
					text.WriteString(s)
				}
			}
			if info, ok := body["subagent_info"].(map[string]any); ok && info != nil {
				key := fmt.Sprint("subagent:", body["step_index"])
				if !seen[key] {
					seen[key] = true
					p.Subagents++
				}
			}
		case "result":
			applyAntigravityResult(&p, body)
		}
	})
	if p.Terminal && p.FinalReply == "" {
		p.FinalReply = text.String()
	}
	p.ReadsAvailable = sawToolEvent
	if !sawToolEvent {
		p.setNull("reads", "reads list not available")
	}
	return p, err
}

func applyAntigravityResult(p *Parsed, m map[string]any) {
	p.Terminal = true
	status, _ := m["status"].(string)
	p.IsError = status != "SUCCESS" || m["error"] != nil
	if s, ok := m["response"].(string); ok {
		p.FinalReply = s
	}
	if n, ok := fieldInt(m, "num_turns"); ok {
		p.Turns = int(n)
	}
	usage, ok := m["usage"].(map[string]any)
	if !ok {
		return
	}
	in, inOK := fieldInt(usage, "input_tokens")
	out, outOK := fieldInt(usage, "output_tokens")
	think, thinkOK := fieldInt(usage, "thinking_tokens")
	cr, crOK := fieldInt(usage, "cache_read_tokens")
	if inOK || outOK || thinkOK || crOK {
		p.UsageSource = "reported"
	}
	// The Gemini API counts cached prompt tokens inside the prompt count,
	// so input_tokens is taken as the total and cache reads as part of it.
	// That is an assumption until a live run confirms it.
	if inOK {
		p.Tokens.InputTotal = i64p(in)
		if crOK && cr <= in {
			p.Tokens.InputUncached = i64p(in - cr)
		}
	}
	if crOK {
		p.Tokens.CacheRead = i64p(cr)
	}
	if outOK {
		p.Tokens.Output = i64p(out)
	}
	if thinkOK {
		p.Tokens.Reasoning = i64p(think)
	}
}

// antigravityToolLine turns one tool step into a reads line, counted once per
// step: a step is sent ACTIVE and then DONE under the same step_index.
func antigravityToolLine(body map[string]any, seen map[string]bool) (string, bool) {
	key := fmt.Sprint("tool:", body["step_index"])
	if _, ok := body["step_index"]; ok {
		if seen[key] {
			return "", false
		}
		seen[key] = true
	}
	info, _ := body["tool_info"].(map[string]any)
	name, _ := body["tool_name"].(string)
	if name == "" && info != nil {
		name, _ = info["name"].(string)
	}
	params, _ := info["parameters"].(map[string]any)
	return toolLine(name, antigravitySummary(params)), true
}

// antigravitySummary is the command or path of one tool call. agy names its
// parameters in CamelCase (CommandLine); the documented shell key comes
// first, then common path and pattern keys, then the first string value.
func antigravitySummary(params map[string]any) string {
	if params == nil {
		return ""
	}
	for _, key := range []string{"CommandLine", "AbsolutePath", "TargetFile", "FilePath", "Path", "DirectoryPath", "SearchPath", "Query", "Pattern"} {
		if s, ok := params[key].(string); ok && s != "" {
			return s
		}
	}
	if s := firstSummary(params); s != "" {
		return s
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if s, ok := params[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}
