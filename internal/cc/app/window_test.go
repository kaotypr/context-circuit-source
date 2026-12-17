package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kaotypr/context-circuit-source/internal/cc/vault"
)

// windowed runs a command with a person at the window.
func (w *world) windowed(answer func(Ask) (string, error), args ...string) (string, int) {
	w.t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &Env{Dir: w.ws, In: strings.NewReader(""), Out: &out, Err: &errb, Version: "3.0.0-test", ForgeExec: w.forge.exec, Now: func() time.Time { return w.now }, Getenv: os.Getenv,
		Window: func(_ context.Context, a Ask) (string, error) { return answer(a) }})
	return out.String() + errb.String(), code
}

func TestVaultSetFromAWindow(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CC_VAULT_IDENTITY", filepath.Join(w.dir, "maya.key"))
	w.ok("env", "add", "staging", "--branch", "staging")
	has(t, w.ok("vault", "declare", "staging", "admin", "--kind", "login", "--for", "the courier portal"), "open a window", "vault set staging admin --window")
	w.ok("vault", "key")
	has(t, w.ok("check"), "vault set staging admin --window")

	var asked []Ask
	values := map[string]string{"user name": "ops", "password": "Courier-Pass-77", "2FA": ""}
	type_ := func(a Ask) (string, error) {
		asked = append(asked, a)
		// Others can work while somebody types.
		w.ok("vault", "declare", "staging", "other", "--kind", "token", "--for", "x")
		for k, v := range values {
			if strings.Contains(a.Text, "Type the "+k) {
				return v, nil
			}
		}
		t.Fatalf("unexpected window: %+v", a)
		return "", nil
	}
	out, code := w.windowed(type_, "vault", "set", "staging", "admin", "--window", "--json")
	if code != 0 {
		t.Fatal(out)
	}
	hasNot(t, out, "Courier-Pass-77", "\"ops\"")
	if len(asked) != 3 || asked[0].Hidden || !asked[1].Hidden || !asked[2].Hidden {
		t.Fatalf("windows: %+v", asked)
	}
	has(t, asked[1].Title+asked[1].Text, "staging", "admin", "the courier portal", "not shown in the chat")
	read := func() vault.Secrets {
		t.Helper()
		id, err := vault.LoadIdentity(filepath.Join(w.dir, "maya.key"))
		if err != nil {
			t.Fatal(err)
		}
		s, err := vault.Open(filepath.Join(w.ws, "vault", "staging.age"), id)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := read(); s["admin"]["password"] != "Courier-Pass-77" || s["admin"]["user"] != "ops" {
		t.Fatal("the typed values were not stored")
	}

	// Cancelling, or leaving it empty, changes nothing, even after a first value.
	for _, end := range []func() (string, error){
		func() (string, error) { return "", errWindowCancelled },
		func() (string, error) { return "", errWindowTimeout },
		func() (string, error) { return "", nil },
	} {
		n := 0
		out, code = w.windowed(func(Ask) (string, error) {
			if n++; n == 1 {
				return "someone-else", nil
			}
			return end()
		}, "vault", "set", "staging", "admin", "--window")
		if code == 0 {
			t.Fatalf("stored half a login: %s", out)
		}
		if s := read(); s["admin"]["user"] != "ops" || s["admin"]["password"] != "Courier-Pass-77" {
			t.Fatal("a cancelled window changed the vault")
		}
	}
}

func TestWindowCommands(t *testing.T) {
	a := Ask{Title: "T", Text: `say "hi" & <b>; $(x)`, Hidden: true}
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	none := func(string) (string, error) { return "", exec.ErrNotFound }
	var no *noWindowError

	// What a shared file says is data to the window, never script.
	_, args, _, err := windowCommand("darwin", get, none, a)
	if err != nil || args[1] != macWindow || args[3] != a.Text || args[4] != "yes" {
		t.Fatalf("%q %v", args, err)
	}
	_, args, vars, err := windowCommand("windows", get, none, a)
	if err != nil || args[len(args)-1] != winWindow || !strings.Contains(strings.Join(vars, "\n"), "CC_WINDOW_TEXT="+a.Text) {
		t.Fatalf("%q %v", vars, err)
	}
	if _, _, _, err = windowCommand("linux", get, none, a); !errors.As(err, &no) || !strings.Contains(err.Error(), "no desktop") {
		t.Fatal(err)
	}
	env["DISPLAY"] = ":0"
	if _, _, _, err = windowCommand("linux", get, none, a); !errors.As(err, &no) || !strings.Contains(err.Error(), "zenity or kdialog") {
		t.Fatal(err)
	}
	only := func(want string) func(string) (string, error) {
		return func(n string) (string, error) {
			if n == want {
				return "/usr/bin/" + n, nil
			}
			return "", exec.ErrNotFound
		}
	}
	if bin, args, _, _ := windowCommand("linux", get, only("zenity"), a); bin != "/usr/bin/zenity" || !strings.Contains(strings.Join(args, " "), "--hide-text") {
		t.Fatalf("%s %q", bin, args)
	}
	if bin, args, _, _ := windowCommand("linux", get, only("kdialog"), a); bin != "/usr/bin/kdialog" || args[2] != "--password" || args[3] != a.Text {
		t.Fatalf("%s %q", bin, args)
	}
	// Over SSH the window would open on a computer nobody is looking at.
	env["SSH_CONNECTION"] = "x"
	for _, goos := range []string{"darwin", "windows", "linux"} {
		if _, _, _, err := windowCommand(goos, get, only("zenity"), a); !errors.As(err, &no) || !strings.Contains(err.Error(), "own computer") || strings.Contains(err.Error(), "terminal") {
			t.Fatalf("%s: %v", goos, err)
		}
	}
}

func TestWindowEndings(t *testing.T) {
	exit1 := exec.Command(os.Args[0], "-test.run=^$", "-no-such-flag").Run()
	var e *exec.ExitError
	if !errors.As(exit1, &e) {
		t.Fatal("no exit error to test with")
	}
	for _, c := range []struct {
		goos, out, errs string
		timedOut        bool
		err             error
		want            string
		wantErr         error
	}{
		{goos: "darwin", out: "Vpa ss\n", want: "pa ss"},
		{goos: "darwin", out: "VT\n", want: "T"},
		{goos: "darwin", out: "V\n"},
		{goos: "windows", out: "Vpässword", want: "pässword"},
		{goos: "linux", out: "secret\n", want: "secret"},
		{goos: "darwin", out: "T\n", wantErr: errWindowTimeout},
		{goos: "linux", timedOut: true, err: exit1, wantErr: errWindowTimeout},
		{goos: "darwin", errs: "execution error: User canceled. (-128)", err: exit1, wantErr: errWindowCancelled},
	} {
		got, err := windowAnswer(c.goos, c.out, c.errs, c.timedOut, c.err)
		if got != c.want || !errors.Is(err, c.wantErr) {
			t.Errorf("%+v: %q %v", c, got, err)
		}
	}
	// A window that failed never repeats what it printed.
	for _, goos := range []string{"darwin", "windows", "linux"} {
		_, err := windowAnswer(goos, "hunter2", "cannot open display hunter2", false, exit1)
		var no *noWindowError
		if !errors.As(err, &no) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", goos, err)
		}
	}
}

// The scripts are read by the system they run on, without opening anything.
func TestWindowScriptsParse(t *testing.T) {
	switch runtime.GOOS {
	case "darwin":
		if out, err := exec.Command("/usr/bin/osacompile", "-o", filepath.Join(t.TempDir(), "w.scpt"), "-e", macWindow).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	case "windows":
		cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "[void][ScriptBlock]::Create($env:CC_SCRIPT)")
		cmd.Env = append(os.Environ(), "CC_SCRIPT="+winWindow)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	default:
		t.Skip("this system runs no script for it")
	}
}

// A member never runs a command: what the CLI says about the vault is for the
// agent to act on, and never sends a person to a terminal.
func TestVaultTalksToTheAgent(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CC_VAULT_IDENTITY", filepath.Join(w.dir, "maya.key"))
	w.ok("env", "add", "staging", "--branch", "staging")
	w.ok("vault", "declare", "staging", "admin", "--kind", "token", "--for", "the staging API")
	out := w.ok("join", "maya") + w.ok("check")
	has(t, out, "offer to make one (vault key", "vault set staging admin --window")
	w.ok("vault", "key")
	hasNot(t, w.ok("join", "maya"), "vault key")
	if out, code := w.windowed(func(Ask) (string, error) { return "tok-1234567", nil }, "vault", "set", "staging", "admin", "--window"); code != 0 {
		t.Fatal(out)
	}
	t.Setenv("CC_VAULT_IDENTITY", filepath.Join(w.dir, "other.key"))
	out = w.fail("vault", "run", "--env", "staging", "--", "true") + w.ok("vault", "key", "--replace")
	has(t, out, "lets them in", "lets you in")
	for _, s := range []string{"own terminal", "ask a teammate who can open it to run", "Ask a teammate who can to run"} {
		hasNot(t, out, s)
	}
}

func TestVaultSavesItsKeysWithIt(t *testing.T) {
	if got := strings.Join(vaultPaths("staging"), " "); got != "vault/staging.age vault/staging.keys" {
		t.Fatal(got)
	}
}
