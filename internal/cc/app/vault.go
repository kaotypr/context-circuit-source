package app

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"filippo.io/age"
	"golang.org/x/term"

	"github.com/kaotypr/context-circuit-source/internal/cc/gitx"
	"github.com/kaotypr/context-circuit-source/internal/cc/vault"
	"github.com/kaotypr/context-circuit-source/internal/cc/ws"
)

func init() {
	register(
		command{name: "vault key", usage: "[--replace]", summary: "make this machine's vault key and put its public half in your member file", run: vaultKey},
		command{name: "vault declare", usage: "ENV NAME --kind login|token|value --for TEXT", summary: "declare a test secret an environment needs (name only, never the value)", run: vaultDeclare},
		command{name: "vault set", usage: "ENV NAME [--field F] [--window]", summary: "store a value, encrypted to every member: with --window the member types it into a password box that opens on this computer; without it, it is read from standard input", run: vaultSet},
		command{name: "vault list", usage: "[--env ENV]", summary: "the declared test secrets and which have values; never the values", run: vaultList},
		command{name: "vault run", usage: "--env ENV [--task T] [--only NAME,...] -- COMMAND...", summary: "run a command with the secrets as CC_<NAME>_<FIELD> variables, values masked in its output", run: vaultRun},
		command{name: "vault otp", usage: "ENV NAME [--task T]", summary: "the current 2FA code for a login with a totp seed", run: vaultOTP},
		command{name: "vault reveal", usage: "ENV NAME [--field F] [--task T]", summary: "print one value, only where the environment sets reveal: allow", run: vaultReveal},
		command{name: "vault remove", usage: "ENV NAME [--undeclare]", summary: "delete a stored value, and with --undeclare the declaration too", run: vaultRemove},
		command{name: "vault rekey", summary: "re-encrypt every vault file to the members who have keys now", run: vaultRekey},
	)
}

func vaultFile(c *ctx, env string) string { return c.w.Path("vault", env+".age") }

func vaultRel(env string) string { return "vault/" + env + ".age" }

// keysRel lists the public keys an environment's file is encrypted to. Keys
// are public, so anyone can see who is still waiting for access, including a
// member who cannot open the file to find out.
func keysRel(env string) string { return "vault/" + env + ".keys" }

// writeKeys records who a file was encrypted to, or removes the record with
// the file.
func writeKeys(c *ctx, env string, keys []string) error {
	p := c.w.Path(filepath.FromSlash(keysRel(env)))
	if _, err := os.Stat(vaultFile(c, env)); errors.Is(err, os.ErrNotExist) {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	body := "# The public keys " + vaultRel(env) + " is encrypted to. Written by the CLI.\n" + strings.Join(keys, "\n") + "\n"
	return ws.WriteFile(p, []byte(body))
}

// waiting are the members with a key that an environment's file is not yet
// encrypted to. A file sealed before keys were recorded says nothing.
func waiting(c *ctx, env string) []string {
	b, err := os.ReadFile(c.w.Path(filepath.FromSlash(keysRel(env))))
	if err != nil {
		return nil
	}
	ms, _ := c.w.Members()
	var out []string
	for _, id := range ws.SortedKeys(ms) {
		if k := ms[id].VaultKey; k != "" && !slices.Contains(strings.Fields(string(b)), k) {
			out = append(out, id)
		}
	}
	return out
}

// freshMembers brings the workspace up to the team's before keys are read, so
// a rekey reaches the member who just added one. A workspace that cannot be
// brought up to date is refused rather than encrypted to an old list.
func freshMembers(c *ctx) error {
	root := c.w.Root
	if c.offline || !gitx.IsRepo(root) || !gitx.HasOrigin(root) {
		return nil
	}
	branch := gitx.CurrentBranch(root)
	if branch == "" {
		return nil
	}
	if err := ffBranch(root, branch, true); err != nil {
		return fmt.Errorf("the member list may be out of date, so nothing was re-encrypted: %v. Run sync, settle what it reports, and rekey again", err)
	}
	return nil
}

// vaultPaths are what a change to an environment's vault saves.
func vaultPaths(env string) []string { return []string{vaultRel(env), keysRel(env)} }

// recipients are the public keys of every member who has one.
func recipients(c *ctx) ([]string, error) {
	ms, err := c.w.Members()
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, id := range ws.SortedKeys(ms) {
		if k := ms[id].VaultKey; k != "" && !slices.Contains(keys, k) {
			keys = append(keys, k)
		}
	}
	return keys, nil
}

func vaultIdentity(c *ctx) (*age.X25519Identity, string, error) {
	p, err := vault.IdentityPath(c.Getenv)
	if err != nil {
		return nil, "", err
	}
	id, err := vault.LoadIdentity(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, p, nil
	}
	return id, p, err
}

// testEnv returns a test environment, refusing production.
func testEnv(c *ctx, name string) (ws.Environment, error) {
	if name == ws.Production {
		return ws.Environment{}, errors.New("production has no vault: test secrets belong to test environments only")
	}
	e, ok := c.w.Config.Env(name)
	if !ok {
		return ws.Environment{}, fmt.Errorf("no environment %q", name)
	}
	return e, nil
}

// openVault decrypts one environment's file with this machine's key.
func openVault(c *ctx, env string) (vault.Secrets, error) {
	id, _, err := vaultIdentity(c)
	if err != nil {
		return nil, err
	}
	var ident age.Identity
	if id != nil {
		ident = id
	}
	s, err := vault.Open(vaultFile(c, env), ident)
	if errors.Is(err, vault.ErrNoAccess) {
		if id == nil {
			return nil, fmt.Errorf("this computer has no vault key, so it cannot open %s. Make one with vault key, on the member's yes: it shows no secret. Then a teammate who can open it lets them in, which their agent does with vault rekey", vaultRel(env))
		}
		return nil, fmt.Errorf("%s is not encrypted to this computer's key yet. A teammate who can open it lets this member in: their agent offers vault rekey when it sees them waiting", vaultRel(env))
	}
	return s, err
}

func sealVault(c *ctx, env string, s vault.Secrets) (int, error) {
	keys, err := recipients(c)
	if err != nil {
		return 0, err
	}
	if err := vault.Seal(vaultFile(c, env), s, keys); err != nil {
		return 0, err
	}
	return len(keys), writeKeys(c, env, keys)
}

// logVaultRead records who used which entry, never the value.
func logVaultRead(c *ctx, env, what, task string, entries []string) {
	m, _ := c.w.Active()
	p := c.w.Path(".local", "vault", "log")
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	if task == "" {
		task = "-"
	}
	fmt.Fprintf(f, "%s\t%s\t%s\t%s\t%s\t%s\n", c.Now().UTC().Format("2006-01-02T15:04:05Z"), m.ID, task, env, what, strings.Join(entries, ","))
}

func missingValue(env, name string) *Next {
	return &Next{
		Offer:   fmt.Sprintf("%s in %s has no value yet. Shall I open a window on your computer for you to type it into? (Never paste a secret into the chat.)", name, env),
		Options: []Option{{Label: "Open the window", Covers: fmt.Sprintf("vault set %s %s --window", env, name)}, {Label: "Later, on a computer with this workspace", Covers: "it stays listed as missing in check"}, {Label: "Test without it"}},
		Why:     "what is typed goes straight into the encrypted vault, so it never reaches the conversation",
	}
}

func vaultKey(c *ctx, args []string) (*Result, error) {
	fs := c.flags("vault key")
	replace := fs.Bool("replace", false, "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	m, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	p, err := vault.IdentityPath(c.Getenv)
	if err != nil {
		return nil, err
	}
	id, created, err := vault.EnsureIdentity(p)
	if err != nil {
		return nil, err
	}
	pub := id.Recipient().String()
	r := &Result{Data: map[string]any{"public_key": pub, "created": created, "key_file": p}}
	if created {
		r.Say("Made a vault key for this machine at %s. Keep that file private; it never goes into the workspace.", p)
	}
	if m.VaultKey == pub {
		r.Say("Your member file already has this machine's public key.")
	} else {
		if m.VaultKey != "" && !*replace {
			return nil, fmt.Errorf("your member file has another machine's key; copy that machine's key file to %s to use both, or run vault key --replace (the other machine loses access at the next rekey)", p)
		}
		unlock, err := c.w.Lock()
		if err != nil {
			return nil, err
		}
		defer unlock()
		m.VaultKey = pub
		if err := c.w.SaveMember(m); err != nil {
			return nil, err
		}
		r.Say("Added your public key to members/%s.yaml.", m.ID)
		save(c, r, "Your vault key", fmt.Sprintf("vault: key for %s", m.ID), []string{"members/" + m.ID + ".yaml"})
	}
	var locked []string
	for _, e := range c.w.Config.TestEnvs() {
		if _, err := os.Stat(vaultFile(c, e.Name)); err != nil {
			continue
		}
		if _, err := vault.Open(vaultFile(c, e.Name), id); err != nil {
			locked = append(locked, e.Name)
		}
	}
	if len(locked) > 0 {
		r.Next = &Next{
			Offer:   fmt.Sprintf("You can't open the %s test secrets yet. A teammate who already can lets you in: the next time they work with their agent, it sees you waiting and offers it. Tell them if it is urgent.", strings.Join(locked, ", ")),
			Options: []Option{{Label: "OK", Covers: "nothing now; a teammate's agent runs vault rekey"}},
		}
	}
	return r, nil
}

func vaultDeclare(c *ctx, args []string) (*Result, error) {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		return nil, usage("name the environment and the entry")
	}
	envName, name := args[0], args[1]
	fs := c.flags("vault declare")
	kind := fs.String("kind", "", "")
	purpose := fs.String("for", "", "")
	if err := parse(fs, args[2:]); err != nil {
		return nil, err
	}
	e, err := testEnv(c, envName)
	if err != nil {
		return nil, err
	}
	if err := ws.ValidID("vault entry", name); err != nil {
		return nil, err
	}
	if _, ok := ws.VaultFields[*kind]; !ok {
		return nil, usage("--kind must be login, token or value")
	}
	if strings.TrimSpace(*purpose) == "" {
		return nil, usage("--for says what the account or secret is for, so teammates know")
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	first := len(e.Vault) == 0
	if e.Vault == nil {
		e.Vault = map[string]ws.VaultEntry{}
	}
	e.Vault[name] = ws.VaultEntry{Kind: *kind, For: *purpose}
	c.w.Config.SetEnv(e)
	if p := c.w.Config.Validate(); len(p) > 0 {
		return nil, errors.New(strings.Join(p, "; "))
	}
	if err := c.w.SaveConfig(); err != nil {
		return nil, err
	}
	r := &Result{}
	r.Say("Declared %s in %s (%s): %s.", name, envName, *kind, *purpose)
	if first {
		r.Say("Use test accounts only: accounts made for testing, with test permissions. Never a real person's or a production login.")
	}
	save(c, r, "The declaration", fmt.Sprintf("vault: declare %s in %s", name, envName), []string{"workspace.yaml"})
	r.Next = missingValue(envName, name)
	return r, nil
}

// readSecret reads one field: hidden from a terminal, else one line of input.
func readSecret(c *ctx, prompt string) (string, error) {
	if f, ok := c.In.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(c.Env.Err, prompt)
		b, err := term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(c.Env.Err)
		return strings.TrimSpace(string(b)), err
	}
	if c.lines == nil {
		c.lines = bufio.NewReader(c.In)
	}
	v, err := c.lines.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(v), nil
}

// vaultAsk words one window, saying whose request it is and what the value is
// for, so nobody types a password into a box they cannot place.
func vaultAsk(env, name, field string, e ws.VaultEntry) Ask {
	what := map[string]string{"user": "user name", "totp": "2FA setup key (leave it empty if the login has none)"}[field]
	if what == "" {
		what = field
	}
	return Ask{
		Title:  "Context Circuit: " + env + " test vault",
		Text:   fmt.Sprintf("Type the %s for %s in %s.\n\nFor: %s\n\nUse a test account only. It is stored encrypted and is not shown in the chat.", what, name, env, strings.Join(strings.Fields(e.For), " ")),
		Hidden: field != "user",
	}
}

func vaultSet(c *ctx, args []string) (*Result, error) {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		return nil, usage("name the environment and the entry")
	}
	envName, name := args[0], args[1]
	fs := c.flags("vault set")
	field := fs.String("field", "", "")
	window := fs.Bool("window", false, "")
	if err := parse(fs, args[2:]); err != nil {
		return nil, err
	}
	e, err := testEnv(c, envName)
	if err != nil {
		return nil, err
	}
	entry, ok := e.Vault[name]
	if !ok {
		return nil, fmt.Errorf("%s declares no %s; declare it first with vault declare", envName, name)
	}
	m, err := c.w.Active()
	if err != nil {
		return nil, err
	}
	id, _, err := vaultIdentity(c)
	if err != nil {
		return nil, err
	}
	if id == nil || m.VaultKey != id.Recipient().String() {
		return nil, errors.New("run vault key first, so you can read back what you store")
	}
	fields := ws.VaultFields[entry.Kind]
	if *field != "" {
		if !slices.Contains(fields, *field) {
			return nil, usage("a %s holds %s", entry.Kind, strings.Join(fields, ", "))
		}
		fields = []string{*field}
	}
	// A vault this member cannot open is said before they type anything, and
	// nothing is locked while they do.
	if _, err := openVault(c, envName); err != nil {
		return nil, err
	}
	typed := map[string]string{}
	var stored []string
	for _, f := range fields {
		optional := f == "totp"
		prompt := fmt.Sprintf("%s %s: ", name, f)
		if optional {
			prompt = fmt.Sprintf("%s totp seed (base32, Enter to skip): ", name)
		}
		var v string
		if *window {
			v, err = c.Window(c.Context, vaultAsk(envName, name, f, entry))
			v = strings.TrimSpace(v)
		} else {
			v, err = readSecret(c, prompt)
		}
		if err != nil {
			return nil, err
		}
		if v == "" {
			if optional {
				continue
			}
			return nil, fmt.Errorf("%s needs a %s", name, f)
		}
		if f == "totp" {
			if _, _, err := vault.TOTP(v, c.Now()); err != nil {
				return nil, err
			}
		}
		typed[f] = v
		stored = append(stored, f)
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	s, err := openVault(c, envName)
	if err != nil {
		return nil, err
	}
	if s[name] == nil {
		s[name] = map[string]string{}
	}
	for f, v := range typed {
		s[name][f] = v
	}
	n, err := sealVault(c, envName, s)
	if err != nil {
		return nil, err
	}
	r := &Result{Data: map[string]any{"entry": name, "env": envName, "fields": stored, "members": n}}
	r.Say("Stored %s for %s in %s, encrypted to %d member(s).", strings.Join(stored, ", "), name, envName, n)
	save(c, r, "The vault", fmt.Sprintf("vault: set %s in %s", name, envName), vaultPaths(envName))
	return r, nil
}

type vaultRow struct {
	Env      string   `json:"env"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind,omitempty"`
	For      string   `json:"for,omitempty"`
	Fields   []string `json:"fields_set,omitempty"`
	Declared bool     `json:"declared"`
	Readable bool     `json:"readable"`
}

func vaultList(c *ctx, args []string) (*Result, error) {
	fs := c.flags("vault list")
	only := fs.String("env", "", "")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	r := &Result{}
	var rows []vaultRow
	for _, e := range c.w.Config.TestEnvs() {
		if *only != "" && e.Name != *only {
			continue
		}
		s, err := openVault(c, e.Name)
		readable := err == nil
		if len(e.Vault) == 0 && len(s) == 0 {
			continue
		}
		head := e.Name
		if e.Reveal == "allow" {
			head += " (reveal: allow)"
		}
		r.Say("%s", head)
		if !readable {
			r.Say("  cannot open here: %v", err)
		}
		names := ws.SortedKeys(e.Vault)
		for _, n := range ws.SortedKeys(s) {
			if _, ok := e.Vault[n]; !ok {
				names = append(names, n)
			}
		}
		for _, n := range names {
			d, declared := e.Vault[n]
			row := vaultRow{Env: e.Name, Name: n, Kind: d.Kind, For: d.For, Declared: declared, Readable: readable}
			for _, f := range ws.VaultFields[d.Kind] {
				if s[n][f] != "" {
					row.Fields = append(row.Fields, f)
				}
			}
			state := "no value"
			switch {
			case !readable:
				state = "unknown"
			case !declared:
				state = "stored but not declared"
			case len(row.Fields) > 0:
				state = "set: " + strings.Join(row.Fields, ", ")
			}
			r.Say("  %s (%s) %s: %s", n, d.Kind, d.For, state)
			rows = append(rows, row)
		}
	}
	if len(rows) == 0 {
		r.Say("No test secrets declared.")
	}
	r.Data = rows
	return r, nil
}

func vaultRun(c *ctx, args []string) (*Result, error) {
	i := slices.Index(args, "--")
	if i < 0 || i == len(args)-1 {
		return nil, usage("put the command after --")
	}
	command := args[i+1:]
	fs := c.flags("vault run")
	envName := fs.String("env", "", "")
	task := fs.String("task", "", "")
	only := fs.String("only", "", "")
	if err := parse(fs, args[:i]); err != nil {
		return nil, err
	}
	e, err := testEnv(c, *envName)
	if err != nil {
		return nil, err
	}
	s, err := openVault(c, e.Name)
	if err != nil {
		return nil, err
	}
	names := ws.SortedKeys(e.Vault)
	if *only != "" {
		names = strings.Split(*only, ",")
		for _, n := range names {
			if _, ok := e.Vault[n]; !ok {
				return nil, fmt.Errorf("%s declares no %s", e.Name, n)
			}
		}
	}
	env := os.Environ()
	var values, used, missing []string
	for _, n := range names {
		if len(s[n]) == 0 {
			missing = append(missing, n)
			continue
		}
		used = append(used, n)
		for _, f := range ws.SortedKeys(s[n]) {
			v := s[n][f]
			if f == "totp" {
				code, _, err := vault.TOTP(v, c.Now())
				if err == nil {
					env = append(env, vault.EnvVar(n, "otp")+"="+code)
					values = append(values, code)
				}
			}
			env = append(env, vault.EnvVar(n, f)+"="+v)
			values = append(values, v)
		}
	}
	if len(missing) > 0 {
		fmt.Fprintf(c.Env.Err, "vault: no value here for %s in %s\n", strings.Join(missing, ", "), e.Name)
	}
	logVaultRead(c, e.Name, "run", *task, used)
	out := vault.NewMasker(c.Out, values)
	errw := vault.NewMasker(c.Env.Err, values)
	cmd := exec.CommandContext(c.Context, command[0], command[1:]...)
	cmd.Env = env
	cmd.Dir = c.Dir
	cmd.Stdin = c.In
	cmd.Stdout = out
	cmd.Stderr = errw
	runErr := cmd.Run()
	out.Close()
	errw.Close()
	r := &Result{}
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			r.Exit = ee.ExitCode()
			return r, nil
		}
		return nil, runErr
	}
	return r, nil
}

func entryArgs(c *ctx, name string, args []string) (ws.Environment, string, []string, error) {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		return ws.Environment{}, "", nil, usage("name the environment and the entry")
	}
	e, err := testEnv(c, args[0])
	if err != nil {
		return e, "", nil, err
	}
	if _, ok := e.Vault[args[1]]; !ok {
		return e, "", nil, fmt.Errorf("%s declares no %s", e.Name, args[1])
	}
	return e, args[1], args[2:], nil
}

func vaultOTP(c *ctx, args []string) (*Result, error) {
	e, name, rest, err := entryArgs(c, "vault otp", args)
	if err != nil {
		return nil, err
	}
	fs := c.flags("vault otp")
	task := fs.String("task", "", "")
	if err := parse(fs, rest); err != nil {
		return nil, err
	}
	s, err := openVault(c, e.Name)
	if err != nil {
		return nil, err
	}
	seed := s[name]["totp"]
	if seed == "" {
		return nil, fmt.Errorf("%s in %s has no totp seed; store one with vault set %s %s --field totp", name, e.Name, e.Name, name)
	}
	code, left, err := vault.TOTP(seed, c.Now())
	if err != nil {
		return nil, err
	}
	logVaultRead(c, e.Name, "otp", *task, []string{name})
	r := &Result{Data: map[string]any{"code": code, "valid_seconds": left}}
	r.Say("%s", code)
	r.Say("valid for %d more second(s)", left)
	return r, nil
}

func vaultReveal(c *ctx, args []string) (*Result, error) {
	e, name, rest, err := entryArgs(c, "vault reveal", args)
	if err != nil {
		return nil, err
	}
	fs := c.flags("vault reveal")
	field := fs.String("field", "", "")
	task := fs.String("task", "", "")
	if err := parse(fs, rest); err != nil {
		return nil, err
	}
	if e.Reveal != "allow" {
		r := &Result{Exit: 1}
		r.Say("refused: %s does not set reveal: allow", e.Name)
		r.Next = &Next{
			Offer:     fmt.Sprintf("%s does not let the agent read vault values. Use vault run, which passes them to a command without showing them. Or allow reading them in %s, for browser logins; what the agent reads can appear in its conversation.", e.Name, e.Name),
			Options:   []Option{{Label: "Use vault run instead"}, {Label: "Allow it in " + e.Name, Covers: "env set " + e.Name + " --reveal allow"}},
			Suggested: 0,
			Why:       "a value passed to a command never enters the conversation",
		}
		return r, nil
	}
	kind := e.Vault[name].Kind
	f := *field
	if f == "" {
		f = map[string]string{"login": "password", "token": "token", "value": "value"}[kind]
	}
	if !slices.Contains(ws.VaultFields[kind], f) {
		return nil, usage("a %s holds %s", kind, strings.Join(ws.VaultFields[kind], ", "))
	}
	s, err := openVault(c, e.Name)
	if err != nil {
		return nil, err
	}
	v := s[name][f]
	if v == "" {
		r := &Result{Exit: 1, Next: missingValue(e.Name, name)}
		r.Say("refused: %s in %s has no %s", name, e.Name, f)
		return r, nil
	}
	logVaultRead(c, e.Name, "reveal "+f, *task, []string{name})
	r := &Result{Data: map[string]string{f: v}}
	r.Say("%s", v)
	return r, nil
}

func vaultRemove(c *ctx, args []string) (*Result, error) {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[1], "-") {
		return nil, usage("name the environment and the entry")
	}
	envName, name := args[0], args[1]
	fs := c.flags("vault remove")
	undeclare := fs.Bool("undeclare", false, "")
	if err := parse(fs, args[2:]); err != nil {
		return nil, err
	}
	e, err := testEnv(c, envName)
	if err != nil {
		return nil, err
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	s, err := openVault(c, envName)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	var paths []string
	if _, ok := s[name]; ok {
		delete(s, name)
		if _, err := sealVault(c, envName, s); err != nil {
			return nil, err
		}
		paths = append(paths, vaultPaths(envName)...)
		r.Say("Removed the stored value of %s in %s.", name, envName)
	}
	if *undeclare {
		if _, ok := e.Vault[name]; ok {
			delete(e.Vault, name)
			c.w.Config.SetEnv(e)
			if err := c.w.SaveConfig(); err != nil {
				return nil, err
			}
			paths = append(paths, "workspace.yaml")
			r.Say("%s no longer declares %s.", envName, name)
		}
	}
	if len(paths) == 0 {
		r.Say("Nothing to remove.")
		return r, nil
	}
	save(c, r, "The change", fmt.Sprintf("vault: remove %s in %s", name, envName), paths)
	return r, nil
}

func vaultRekey(c *ctx, args []string) (*Result, error) {
	fs := c.flags("vault rekey")
	if err := parse(fs, args); err != nil {
		return nil, err
	}
	unlock, err := c.w.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := freshMembers(c); err != nil {
		return nil, err
	}
	keys, err := recipients(c)
	if err != nil {
		return nil, err
	}
	r := &Result{}
	var paths []string
	for _, e := range c.w.Config.TestEnvs() {
		if _, err := os.Stat(vaultFile(c, e.Name)); err != nil {
			continue
		}
		s, err := openVault(c, e.Name)
		if err != nil {
			return nil, err
		}
		if err := vault.Seal(vaultFile(c, e.Name), s, keys); err != nil {
			return nil, err
		}
		if err := writeKeys(c, e.Name, keys); err != nil {
			return nil, err
		}
		paths = append(paths, vaultPaths(e.Name)...)
	}
	if len(paths) == 0 {
		r.Say("No vault files yet.")
		return r, nil
	}
	sort.Strings(paths)
	r.Say("Re-encrypted the test secrets of %s to %d member key(s).", strings.Join(envNames(paths), ", "), len(keys))
	r.Say("If this removed someone's access, change those test passwords and tokens too: they may still hold an older copy.")
	save(c, r, "The vault", "vault: rekey", paths)
	return r, nil
}

// vaultFindings are the check findings for the vault.
func vaultFindings(c *ctx) []Finding {
	var res []Finding
	ms, _ := c.w.Members()
	var values []string
	found := false
	for _, e := range c.w.Config.TestEnvs() {
		_, statErr := os.Stat(vaultFile(c, e.Name))
		if len(e.Vault) == 0 && statErr != nil {
			continue
		}
		found = true
		if ids := waiting(c, e.Name); len(ids) > 0 {
			res = append(res, Finding{Kind: "warn", Subject: e.Name, Text: strings.Join(ids, ", ") + " cannot open the test secrets yet", Settle: "offer to let them in: vault rekey, by any member who can open them"})
		}
		s, err := openVault(c, e.Name)
		if err != nil {
			res = append(res, Finding{Kind: "warn", Subject: vaultRel(e.Name), Text: err.Error()})
			continue
		}
		for _, n := range ws.SortedKeys(e.Vault) {
			if len(s[n]) == 0 {
				res = append(res, Finding{Kind: "warn", Subject: e.Name, Text: fmt.Sprintf("vault entry %s has no value", n), Settle: fmt.Sprintf("offer to open a window for it: vault set %s %s --window", e.Name, n)})
			}
		}
		for _, n := range ws.SortedKeys(s) {
			for _, v := range s[n] {
				if len(v) >= 8 {
					values = append(values, v)
				}
			}
		}
	}
	if !found {
		return res
	}
	for _, id := range ws.SortedKeys(ms) {
		if ms[id].VaultKey == "" {
			res = append(res, Finding{Kind: "warn", Subject: id, Text: "has no vault key, so cannot use the test secrets", Settle: "their agent makes one with vault key on their computer, on their yes; then a member who can open the secrets lets them in"})
		}
	}
	if len(values) > 0 && gitx.IsRepo(c.w.Root) {
		ga := []string{"grep", "-l", "-F"}
		for _, v := range values {
			ga = append(ga, "-e", v)
		}
		ga = append(ga, "--", ".", ":(exclude)vault/")
		out, _ := gitx.Run(c.w.Root, ga...)
		for _, f := range strings.Fields(out) {
			res = append(res, Finding{Kind: "refuse", Subject: f, Text: "holds a vault value in plain text", Settle: "remove it from the file and its history, then change that password or token"})
		}
	}
	return res
}

// envNames turns vault paths back into environment names.
func envNames(paths []string) []string {
	var out []string
	for _, p := range paths {
		if n, ok := strings.CutSuffix(strings.TrimPrefix(p, "vault/"), ".age"); ok {
			out = append(out, n)
		}
	}
	return out
}

// vaultWaitLine says, in status, who is waiting for test secrets this member
// can let them into.
func vaultWaitLine(c *ctx) string {
	var parts []string
	for _, e := range c.w.Config.TestEnvs() {
		ids := waiting(c, e.Name)
		if len(ids) == 0 {
			continue
		}
		if _, err := openVault(c, e.Name); err != nil {
			continue
		}
		parts = append(parts, strings.Join(ids, ", ")+" in "+e.Name)
	}
	if len(parts) == 0 {
		return ""
	}
	return "Waiting for the test secrets: " + strings.Join(parts, "; ") + ". You can let them in (vault rekey)."
}
