package app

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kaotypr/context-circuit-source/internal/cc/vault"
)

func (w *world) runIn(input string, args ...string) (string, string, int) {
	w.t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &Env{Dir: w.ws, In: strings.NewReader(input), Out: &out, Err: &errb, Version: "3.0.0-test", ForgeExec: w.forge.exec, Now: func() time.Time { return w.now }, Getenv: os.Getenv})
	return out.String(), errb.String(), code
}

func TestVaultSharesTestSecretsWithoutShowingThem(t *testing.T) {
	w := newWorld(t)
	keyFile := filepath.Join(w.dir, "maya.key")
	t.Setenv("CC_VAULT_IDENTITY", keyFile)
	const password = "Courier-Pass-77"
	const seed = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

	// Production never gets a vault.
	if out := w.fail("vault", "declare", "production", "admin", "--kind", "login", "--for", "x"); !strings.Contains(out, "production has no vault") {
		t.Fatal(out)
	}
	w.ok("env", "add", "staging", "--branch", "staging")
	if out := w.fail("env", "set", "production", "--reveal", "allow"); !strings.Contains(out, "production cannot set reveal") {
		t.Fatal(out)
	}
	w.ok("vault", "declare", "staging", "courier-admin", "--kind", "login", "--for", "admin on the courier portal")
	if out := w.fail("vault", "declare", "staging", "x", "--kind", "password", "--for", "x"); !strings.Contains(out, "--kind") {
		t.Fatal(out)
	}

	// Storing needs this machine's key in the member file first.
	if _, errs, code := w.runIn("ops\n"+password+"\n\n", "vault", "set", "staging", "courier-admin"); code == 0 || !strings.Contains(errs, "vault key") {
		t.Fatalf("set without a key: %d %s", code, errs)
	}
	w.ok("vault", "key")
	if m, _ := os.ReadFile(filepath.Join(w.ws, "members", "maya.yaml")); !strings.Contains(string(m), "vault_key: age1") {
		t.Fatalf("member file has no key:\n%s", m)
	}
	out, errs, code := w.runIn("ops\n"+password+"\n"+seed+"\n", "vault", "set", "staging", "courier-admin")
	if code != 0 {
		t.Fatalf("set: %s%s", out, errs)
	}
	if strings.Contains(out+errs, password) {
		t.Fatal("set echoed the value")
	}

	// The value is in no file in plain text.
	for _, rel := range []string{"workspace.yaml", "vault/staging.age", "members/maya.yaml"} {
		data, _ := os.ReadFile(filepath.Join(w.ws, rel))
		if strings.Contains(string(data), password) {
			t.Fatalf("%s holds the password", rel)
		}
	}

	var rows []vaultRow
	w.jsonOf(&rows, "vault", "list")
	if len(rows) != 1 || strings.Join(rows[0].Fields, ",") != "user,password,totp" {
		t.Fatalf("list: %+v", rows)
	}
	if strings.Contains(w.ok("vault", "list", "--json"), password) {
		t.Fatal("list showed a value")
	}

	// vault run passes the values to the command and masks them in its output.
	out, errs, code = w.runIn("", "vault", "run", "--env", "staging", "--task", "maya/login", "--", "sh", "-c", `echo "u=$CC_COURIER_ADMIN_USER p=$CC_COURIER_ADMIN_PASSWORD"; echo "$CC_COURIER_ADMIN_PASSWORD" >&2; test -n "$CC_COURIER_ADMIN_OTP"`)
	if code != 0 || out != "u=ops p=••••\n" || strings.Contains(errs, password) {
		t.Fatalf("run: %d %q %q", code, out, errs)
	}
	if _, _, code := w.runIn("", "vault", "run", "--env", "staging", "--", "sh", "-c", "exit 3"); code != 3 {
		t.Fatalf("exit code %d", code)
	}

	// The 2FA code follows RFC 6238.
	want, _, _ := vault.TOTP(seed, w.now)
	if got := w.ok("vault", "otp", "staging", "courier-admin"); !strings.HasPrefix(got, want+"\n") {
		t.Fatalf("otp %q, want %s", got, want)
	}

	// reveal needs the environment's standing consent.
	if out, _, code := w.runIn("", "vault", "reveal", "staging", "courier-admin"); code == 0 || strings.Contains(out, password) || !strings.Contains(out, "env set staging --reveal allow") {
		t.Fatalf("reveal without consent: %d %s", code, out)
	}
	w.ok("env", "set", "staging", "--reveal", "allow")
	if got := w.ok("vault", "reveal", "staging", "courier-admin"); got != password+"\n" {
		t.Fatalf("reveal %q", got)
	}
	log, _ := os.ReadFile(filepath.Join(w.ws, ".local", "vault", "log"))
	if strings.Contains(string(log), password) || !strings.Contains(string(log), "maya/login\tstaging\trun\tcourier-admin") || !strings.Contains(string(log), "reveal password") {
		t.Fatalf("log:\n%s", log)
	}

	// A teammate's key gets access after a rekey.
	lee, _, err := vault.EnsureIdentity(filepath.Join(w.dir, "lee.key"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vault.Open(filepath.Join(w.ws, "vault", "staging.age"), lee); err == nil {
		t.Fatal("lee read it before the rekey")
	}
	w.write("members/lee.yaml", "name: Lee\nvault_key: "+lee.Recipient().String()+"\n")
	// Whoever can open the secrets is told, without anyone asking, that Lee
	// waits, and the public record says so to everyone else.
	has(t, w.ok("check"), "lee cannot open the test secrets yet", "vault rekey")
	has(t, w.ok("status"), "Waiting for the test secrets: lee in staging", "vault rekey")
	w.ok("vault", "rekey")
	keys, _ := os.ReadFile(filepath.Join(w.ws, "vault", "staging.keys"))
	has(t, string(keys), lee.Recipient().String())
	hasNot(t, w.ok("check"), "cannot open the test secrets yet")
	hasNot(t, w.ok("status"), "Waiting for the test secrets")
	s, err := vault.Open(filepath.Join(w.ws, "vault", "staging.age"), lee)
	if err != nil || s["courier-admin"]["password"] != password {
		t.Fatalf("lee after rekey: %v %v", s, err)
	}

	// check finds a value pasted into a tracked file.
	w.write("knowledge/production/notes.md", "login with "+password+"\n")
	git(t, w.ws, "add", "-A")
	var findings []Finding
	w.jsonOf(&findings, "check")
	found := false
	for _, f := range findings {
		if f.Subject == "knowledge/production/notes.md" && f.Kind == "refuse" {
			found = true
		}
		if strings.Contains(f.Text+f.Settle, password) {
			t.Fatal("a finding shows the value")
		}
	}
	if !found {
		b, _ := json.Marshal(findings)
		t.Fatalf("pasted value not found: %s", b)
	}

	// remove deletes the value, and --undeclare the declaration.
	w.ok("vault", "remove", "staging", "courier-admin", "--undeclare")
	if _, err := os.Stat(filepath.Join(w.ws, "vault", "staging.age")); !os.IsNotExist(err) {
		t.Fatal("the empty vault file stayed")
	}
	if y, _ := os.ReadFile(filepath.Join(w.ws, "workspace.yaml")); strings.Contains(string(y), "courier-admin") {
		t.Fatal("still declared")
	}
}

func TestVaultRefusesAMachineWithoutAccess(t *testing.T) {
	w := newWorld(t)
	t.Setenv("CC_VAULT_IDENTITY", filepath.Join(w.dir, "maya.key"))
	w.ok("env", "add", "staging", "--branch", "staging")
	w.ok("vault", "declare", "staging", "api", "--kind", "token", "--for", "staging API")
	w.ok("vault", "key")
	if _, errs, code := w.runIn("tok-123456\n", "vault", "set", "staging", "api"); code != 0 {
		t.Fatal(errs)
	}
	// Another machine of the same member, with a different key.
	t.Setenv("CC_VAULT_IDENTITY", filepath.Join(w.dir, "other.key"))
	out := w.fail("vault", "run", "--env", "staging", "--", "true")
	if !strings.Contains(out, "no vault key") {
		t.Fatal(out)
	}
	if out := w.fail("vault", "key"); !strings.Contains(out, "--replace") {
		t.Fatal(out)
	}
	out = w.ok("vault", "key", "--replace")
	if !strings.Contains(out, "vault rekey") {
		t.Fatalf("no rekey offer:\n%s", out)
	}
}
