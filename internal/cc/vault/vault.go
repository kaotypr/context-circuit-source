// Package vault keeps a workspace's test secrets: one age-encrypted file per
// test environment, committed to the workspace and readable by every member
// whose public key is in their member file. Each member's private key stays on
// their own machine, outside the workspace. The package never prints a value;
// callers decide what may leave it.
package vault

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"filippo.io/age/armor"
	"github.com/goccy/go-yaml"
)

// Secrets is the decrypted content of one environment's file: entry name to
// field to value.
type Secrets map[string]map[string]string

// ErrNoAccess is returned when this machine's key cannot open a file.
var ErrNoAccess = errors.New("this machine's vault key cannot open it")

// IdentityPath is where this machine keeps the member's private key: the
// CC_VAULT_IDENTITY path when set, otherwise the user's config folder.
func IdentityPath(getenv func(string) string) (string, error) {
	if p := getenv("CC_VAULT_IDENTITY"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "context-circuit", "vault.key"), nil
}

// LoadIdentity reads the private key, or reports that there is none.
func LoadIdentity(path string) (*age.X25519Identity, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "AGE-SECRET-KEY-") {
			return age.ParseX25519Identity(line)
		}
	}
	return nil, fmt.Errorf("%s holds no age key", path)
}

// EnsureIdentity loads the private key, creating it (mode 0600) when missing.
// created reports a new key.
func EnsureIdentity(path string) (id *age.X25519Identity, created bool, err error) {
	id, err = LoadIdentity(path)
	if err == nil {
		return id, false, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	id, err = age.GenerateX25519Identity()
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, false, err
	}
	body := fmt.Sprintf("# Context Circuit vault key. Keep it private; never commit it.\n# public key: %s\n%s\n", id.Recipient(), id)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		return nil, false, err
	}
	return id, true, nil
}

// Open decrypts one environment file. A missing file is an empty vault.
func Open(path string, id age.Identity) (Secrets, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Secrets{}, nil
	}
	if err != nil {
		return nil, err
	}
	if id == nil {
		return nil, ErrNoAccess
	}
	r, err := age.Decrypt(armor.NewReader(bytes.NewReader(data)), id)
	if err != nil {
		var nm *age.NoIdentityMatchError
		if errors.As(err, &nm) {
			return nil, ErrNoAccess
		}
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	plain, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	s := Secrets{}
	if err := yaml.Unmarshal(plain, &s); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if s == nil {
		s = Secrets{}
	}
	return s, nil
}

// Seal encrypts the secrets to every recipient and writes the file. An empty
// vault removes the file.
func Seal(path string, s Secrets, recipients []string) error {
	if len(s) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if len(recipients) == 0 {
		return errors.New("no member has a vault key yet")
	}
	var rs []age.Recipient
	for _, k := range recipients {
		r, err := age.ParseX25519Recipient(k)
		if err != nil {
			return fmt.Errorf("vault key %q: %w", k, err)
		}
		rs = append(rs, r)
	}
	plain, err := yaml.Marshal(s)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	aw := armor.NewWriter(&buf)
	w, err := age.Encrypt(aw, rs...)
	if err != nil {
		return err
	}
	if _, err := w.Write(plain); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := aw.Close(); err != nil {
		return err
	}
	buf.WriteString("\n")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ValidRecipient checks a public key.
func ValidRecipient(k string) error {
	_, err := age.ParseX25519Recipient(k)
	return err
}

// EnvVar is the variable name a field is passed in: CC_<ENTRY>_<FIELD>.
func EnvVar(entry, field string) string {
	return "CC_" + strings.ToUpper(strings.ReplaceAll(entry, "-", "_")) + "_" + strings.ToUpper(field)
}

// TOTP is the RFC 6238 code (SHA-1, 30 seconds, 6 digits) for a base32 seed
// at time t, and how many seconds it stays valid.
func TOTP(seed string, t time.Time) (string, int, error) {
	clean := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(seed)))
	clean = strings.TrimRight(clean, "=")
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean)
	if err != nil {
		return "", 0, errors.New("the totp seed is not base32")
	}
	return hotp(key, uint64(t.Unix()/30), 6), int(30 - t.Unix()%30), nil
}

func hotp(key []byte, counter uint64, digits int) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	m := hmac.New(sha1.New, key)
	m.Write(msg[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, code%mod)
}

// Masker hides secret values in a stream. It writes whole lines, so a value
// split across two writes is still caught; Close flushes the last line.
type Masker struct {
	mu     sync.Mutex
	w      io.Writer
	buf    []byte
	values []string
}

// NewMasker masks every value of at least 4 characters, longest first.
func NewMasker(w io.Writer, values []string) *Masker {
	var vs []string
	seen := map[string]bool{}
	for _, v := range values {
		if len(v) >= 4 && !seen[v] {
			seen[v] = true
			vs = append(vs, v)
		}
	}
	sort.Slice(vs, func(i, j int) bool { return len(vs[i]) > len(vs[j]) })
	return &Masker{w: w, values: vs}
}

func (m *Masker) Write(p []byte) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.buf = append(m.buf, p...)
	if i := bytes.LastIndexByte(m.buf, '\n'); i >= 0 {
		out := m.mask(m.buf[:i+1])
		m.buf = append([]byte(nil), m.buf[i+1:]...)
		if _, err := m.w.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// Close writes what is left.
func (m *Masker) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.buf) == 0 {
		return nil
	}
	_, err := m.w.Write(m.mask(m.buf))
	m.buf = nil
	return err
}

func (m *Masker) mask(b []byte) []byte {
	s := string(b)
	for _, v := range m.values {
		s = strings.ReplaceAll(s, v, "••••")
	}
	return []byte(s)
}
