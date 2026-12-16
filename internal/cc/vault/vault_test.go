package vault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestTOTPMatchesRFC6238(t *testing.T) {
	// RFC 6238 appendix B, SHA-1 seed "12345678901234567890", last 6 digits.
	seed := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	for _, tc := range []struct {
		unix int64
		want string
	}{{59, "287082"}, {1111111109, "081804"}, {1234567890, "005924"}, {2000000000, "279037"}} {
		got, left, err := TOTP(seed, time.Unix(tc.unix, 0))
		if err != nil || got != tc.want {
			t.Errorf("TOTP at %d = %q, %v; want %q", tc.unix, got, err, tc.want)
		}
		if left < 1 || left > 30 {
			t.Errorf("valid seconds %d", left)
		}
	}
	if _, _, err := TOTP("not base32!", time.Now()); err == nil {
		t.Error("a bad seed was accepted")
	}
}

func TestMaskerCatchesValuesSplitAcrossWrites(t *testing.T) {
	var out bytes.Buffer
	m := NewMasker(&out, []string{"abcdef1234", "abc", "s3cret-pass"})
	m.Write([]byte("token is abc"))
	m.Write([]byte("def1234\nuser ok\npass s3cr"))
	m.Write([]byte("et-pass"))
	m.Close()
	got := out.String()
	if strings.Contains(got, "abcdef1234") || strings.Contains(got, "s3cret-pass") {
		t.Fatalf("a value leaked: %q", got)
	}
	if got != "token is ••••\nuser ok\npass ••••" {
		t.Fatalf("got %q", got)
	}
}

func TestSealOpensOnlyForRecipients(t *testing.T) {
	dir := t.TempDir()
	a, created, err := EnsureIdentity(filepath.Join(dir, "a.key"))
	if err != nil || !created {
		t.Fatal(err)
	}
	again, created, err := EnsureIdentity(filepath.Join(dir, "a.key"))
	if err != nil || created || again.String() != a.String() {
		t.Fatal("the key was not reused")
	}
	// Windows keeps no Unix permission bits, so only check the mode elsewhere.
	if st, _ := os.Stat(filepath.Join(dir, "a.key")); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", st.Mode().Perm())
	}
	b, _, _ := EnsureIdentity(filepath.Join(dir, "b.key"))
	c, _, _ := EnsureIdentity(filepath.Join(dir, "c.key"))
	file := filepath.Join(dir, "vault", "staging.age")
	want := Secrets{"admin": {"user": "ops", "password": "hunter22"}}
	if err := Seal(file, want, []string{a.Recipient().String(), b.Recipient().String()}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(file)
	if bytes.Contains(raw, []byte("hunter22")) || !bytes.HasPrefix(raw, []byte("-----BEGIN AGE ENCRYPTED FILE-----")) {
		t.Fatalf("file is not armored ciphertext:\n%s", raw)
	}
	for _, got := range []func() (Secrets, error){
		func() (Secrets, error) { return Open(file, a) },
		func() (Secrets, error) { return Open(file, b) },
	} {
		s, err := got()
		if err != nil || s["admin"]["password"] != "hunter22" {
			t.Fatalf("open: %v %v", s, err)
		}
	}
	if _, err := Open(file, c); !errors.Is(err, ErrNoAccess) {
		t.Fatalf("a non-recipient opened it: %v", err)
	}
	if err := Seal(file, Secrets{}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("an empty vault left its file")
	}
	if EnvVar("courier-admin", "password") != "CC_COURIER_ADMIN_PASSWORD" {
		t.Fatal(EnvVar("courier-admin", "password"))
	}
}
