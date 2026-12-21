// Package gitx is the thin layer over the git command line that the v3 CLI
// reads Git through. Every answer about where a change is comes from here, so
// it never writes to a code repository: the only writes are fetches and, in
// the workspace repository, the record save.
package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Run executes git in dir and returns trimmed standard output.
func Run(dir string, args ...string) (string, error) {
	if len(args) == 0 || !readOnly[args[0]] {
		// Anything else may move a ref: forget what was read before and
		// while it ran.
		Forget()
		defer Forget()
		return run(dir, args...)
	}
	key := dir + "\x00" + strings.Join(args, "\x00")
	memo.Lock()
	a, ok := memo.answers[key]
	memo.Unlock()
	if ok {
		return a.out, a.err
	}
	out, err := run(dir, args...)
	memo.Lock()
	memo.answers[key] = answer{out, err}
	memo.Unlock()
	return out, err
}

// readOnly are the commands whose answer stands until a ref moves. One
// question about a task asks Git the same things many times over, and starting
// Git is slow on Windows.
var readOnly = map[string]bool{"rev-parse": true, "merge-base": true, "rev-list": true, "log": true, "merge-tree": true}

type answer struct {
	out string
	err error
}

var memo = struct {
	sync.Mutex
	answers map[string]answer
}{answers: map[string]answer{}}

// Forget drops remembered answers. Each CLI command starts with it.
func Forget() {
	memo.Lock()
	memo.answers = map[string]answer{}
	memo.Unlock()
}

func run(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return strings.TrimSpace(out.String()), fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// OK reports whether the git command succeeds.
func OK(dir string, args ...string) bool {
	_, err := Run(dir, args...)
	return err == nil
}

// IsRepo reports whether dir is a Git working tree or bare repository.
func IsRepo(dir string) bool {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return false
	}
	return OK(dir, "rev-parse", "--git-dir")
}

// Resolve returns the commit a revision names, or "" when it names none.
func Resolve(dir, rev string) string {
	out, err := Run(dir, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		return ""
	}
	return out
}

// BranchRef returns the ref that best stands for a shared branch: the
// remote-tracking branch when there is one, since that is what the team sees,
// otherwise the local branch. It returns "" when neither exists.
func BranchRef(dir, branch string) string {
	for _, ref := range []string{"refs/remotes/origin/" + branch, "refs/heads/" + branch} {
		if Resolve(dir, ref) != "" {
			return ref
		}
	}
	return ""
}

// IsAncestor reports whether commit a is reachable from b.
func IsAncestor(dir, a, b string) bool {
	return OK(dir, "merge-base", "--is-ancestor", a, b)
}

// Lines splits output into trimmed non-empty lines.
func Lines(out string) []string {
	var res []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			res = append(res, l)
		}
	}
	return res
}

// RevList runs git rev-list with the given arguments.
func RevList(dir string, args ...string) []string {
	out, err := Run(dir, append([]string{"rev-list"}, args...)...)
	if err != nil {
		return nil
	}
	return Lines(out)
}

// TrailerCommits lists commits reachable from ref (and not from any of
// exclude) whose message carries the trailer line "Task: <task>".
func TrailerCommits(dir, ref, task string, exclude ...string) []string {
	args := []string{"--grep", "^Task: " + regexpQuote(task) + "$", ref}
	for _, e := range exclude {
		if e != "" {
			args = append(args, "^"+e)
		}
	}
	return RevList(dir, args...)
}

// PlanCommits is TrailerCommits for one plan: commits that also carry
// "Plan: <plan>", and, when untagged is set, those that name no plan.
func PlanCommits(dir, ref, task, plan string, untagged bool) []string {
	out, err := Run(dir, "log", "--format=%H%x1f%B%x1e", "--grep", "^Task: "+regexpQuote(task)+"$", ref)
	if err != nil {
		return nil
	}
	var res []string
	for _, rec := range strings.Split(out, "\x1e") {
		parts := strings.SplitN(strings.TrimSpace(rec), "\x1f", 2)
		if len(parts) != 2 {
			continue
		}
		named, mine := false, false
		for _, l := range Lines(parts[1]) {
			if v, ok := strings.CutPrefix(l, "Plan: "); ok {
				named = true
				mine = mine || strings.TrimSpace(v) == plan
			}
		}
		if mine || (!named && untagged) {
			res = append(res, parts[0])
		}
	}
	return res
}

// Replayed reports whether every commit in list was cherry-picked onto ref
// with its origin recorded (git cherry-pick -x).
func Replayed(dir string, list []string, ref string) bool {
	if len(list) == 0 {
		return false
	}
	for _, sha := range list {
		if out, err := Run(dir, "rev-list", "-n1", "--grep", "cherry picked from commit "+sha, ref); err != nil || out == "" {
			return false
		}
	}
	return true
}

func regexpQuote(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\.+*?()|[]{}^$`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// TrialMergeChangesNothing reports whether merging tip into ref would leave
// ref's tree unchanged: the last test for "already there" after a squash or a
// cherry-pick that dropped the trailer. It needs git 2.38 or newer
// (merge-tree --write-tree) and reports false when the merge conflicts.
func TrialMergeChangesNothing(dir, ref, tip string) (bool, error) {
	out, err := Run(dir, "merge-tree", "--write-tree", ref, tip)
	if err != nil {
		// A conflict exits 1 with the tree on the first line; that is a
		// definite "it would change something".
		if strings.Contains(err.Error(), "CONFLICT") || out != "" {
			return false, nil
		}
		return false, err
	}
	tree := strings.SplitN(out, "\n", 2)[0]
	refTree := Resolve(dir, ref)
	if refTree == "" {
		return false, errors.New("unknown ref " + ref)
	}
	want, err := Run(dir, "rev-parse", ref+"^{tree}")
	if err != nil {
		return false, err
	}
	return tree == want, nil
}

// MergePoint returns the commit on ref that first brought tip in: the oldest
// merge commit on the ancestry path from tip to ref, or tip itself when it
// arrived by fast-forward.
func MergePoint(dir, tip, ref string) string {
	merges := RevList(dir, "--ancestry-path", "--merges", "--reverse", tip+".."+ref)
	for _, m := range merges {
		// The merge that brought tip in has tip reachable from a parent other
		// than the first.
		parents := strings.Fields(mustRun(dir, "rev-list", "--parents", "-n1", m))
		if len(parents) < 3 {
			continue
		}
		for _, p := range parents[2:] {
			if IsAncestor(dir, tip, p) {
				return m
			}
		}
	}
	return tip
}

func mustRun(dir string, args ...string) string {
	out, _ := Run(dir, args...)
	return out
}

// RevertedBy finds a commit on ref after sha whose message says it reverts
// sha, or one of the GitLab merge requests that brought it, and which is not
// itself reverted. It returns "" when sha still stands, and an error when Git
// could not say.
func RevertedBy(dir, sha, ref string, requests ...int) (string, error) {
	return revertedBy(dir, sha, []string{sha}, requests, ref, 0)
}

// GitLab's revert button on a merge request names the request, not a commit:
// "This reverts merge request !12". Its merge commits name theirs.
var (
	revertsRequest = regexp.MustCompile(`This reverts merge request !(\d+)`)
	mergesRequest  = regexp.MustCompile(`(?m)^See merge request \S*!(\d+)\s*$`)
)

func revertedBy(dir, after string, shas []string, requests []int, ref string, depth int) (string, error) {
	if depth > 6 {
		return "", nil
	}
	wanted := map[string]bool{}
	for _, n := range requests {
		wanted[strconv.Itoa(n)] = true
	}
	for _, sha := range shas {
		msg, err := Run(dir, "log", "-n1", "--format=%B", sha)
		if err != nil {
			return "", err
		}
		if m := mergesRequest.FindStringSubmatch(msg); m != nil {
			wanted[m[1]] = true
		}
	}
	args := []string{"log", "--format=%H%x1f%B%x1e"}
	for _, sha := range shas {
		args = append(args, "--grep", "This reverts commit "+sha)
	}
	if len(wanted) > 0 {
		args = append(args, "--grep", "This reverts merge request !")
	}
	out, err := Run(dir, append(args, after+".."+ref)...)
	if err != nil {
		return "", err
	}
	reverts := func(msg string) bool {
		for _, sha := range shas {
			if strings.Contains(msg, "This reverts commit "+sha) {
				return true
			}
		}
		m := revertsRequest.FindStringSubmatch(msg)
		return m != nil && wanted[m[1]]
	}
	// git log lists newest first; the oldest standing revert is the answer,
	// but any standing revert means reverted.
	for _, rec := range strings.Split(out, "\x1e") {
		parts := strings.SplitN(strings.TrimSpace(rec), "\x1f", 2)
		if len(parts) != 2 || !reverts(parts[1]) {
			continue
		}
		// A revert can arrive through a merge of a revert branch; either way
		// it is on ref because log walked ref. That merge can be reverted too.
		again := []string{parts[0]}
		if m := MergePoint(dir, parts[0], ref); m != parts[0] {
			again = append(again, m)
		}
		by, err := revertedBy(dir, parts[0], again, nil, ref, depth+1)
		if err != nil {
			return "", err
		}
		if by != "" {
			continue
		}
		return parts[0], nil
	}
	return "", nil
}

// TagsContaining lists tags matching a glob pattern that contain sha.
func TagsContaining(dir, sha, pattern string) []string {
	out, err := Run(dir, "tag", "--contains", sha, "--sort=version:refname")
	if err != nil {
		return nil
	}
	var res []string
	for _, t := range Lines(out) {
		if ok, _ := path.Match(pattern, t); ok {
			res = append(res, t)
		}
	}
	return res
}

// Fetch fetches origin with tags, pruning deleted branches.
func Fetch(dir string) error {
	_, err := Run(dir, "fetch", "--quiet", "--prune", "--tags", "origin")
	return err
}

// HasRemote reports whether the repository has a remote named origin.
func HasOrigin(dir string) bool {
	out, _ := Run(dir, "remote")
	for _, r := range Lines(out) {
		if r == "origin" {
			return true
		}
	}
	return false
}

// RemoteURL returns origin's URL or "".
func RemoteURL(dir string) string {
	out, _ := Run(dir, "remote", "get-url", "origin")
	return out
}

// Branches lists remote branch names (without origin/) and local ones.
func Branches(dir string) []string {
	seen := map[string]bool{}
	var res []string
	for _, spec := range []string{"refs/remotes/origin", "refs/heads"} {
		out, _ := Run(dir, "for-each-ref", "--format=%(refname)", spec)
		for _, r := range Lines(out) {
			name := strings.TrimPrefix(strings.TrimPrefix(r, "refs/remotes/origin/"), "refs/heads/")
			if name == "HEAD" || seen[name] {
				continue
			}
			seen[name] = true
			res = append(res, name)
		}
	}
	return res
}

// Tags lists every tag.
func Tags(dir string) []string {
	out, _ := Run(dir, "tag", "--list")
	return Lines(out)
}

// Clean reports whether the working tree has no uncommitted change.
func Clean(dir string) bool {
	out, err := Run(dir, "status", "--porcelain")
	return err == nil && out == ""
}

// CleanTracked reports a checkout with no uncommitted change to a tracked
// file. Untracked files are left out: a fast-forward never touches them, and
// Git refuses one that would overwrite them.
func CleanTracked(dir string) bool {
	out, err := Run(dir, "status", "--porcelain", "--untracked-files=no")
	return err == nil && out == ""
}

// CurrentBranch returns the checked-out branch name or "".
func CurrentBranch(dir string) string {
	out, _ := Run(dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	return out
}

// BranchTip returns the newest tip of a branch: the local branch when it is
// ahead of origin's (work not pushed yet), otherwise origin's. "" when the
// branch exists nowhere.
func BranchTip(dir, branch string) string {
	local := Resolve(dir, "refs/heads/"+branch)
	remote := Resolve(dir, "refs/remotes/origin/"+branch)
	switch {
	case local == "":
		return remote
	case remote == "":
		return local
	case IsAncestor(dir, local, remote):
		return remote
	}
	return local
}

// WorktreeOf returns the working copy a branch is checked out in, or "".
func WorktreeOf(dir, branch string) string {
	out, _ := Run(dir, "worktree", "list", "--porcelain")
	at := ""
	for _, l := range Lines(out) {
		if p, ok := strings.CutPrefix(l, "worktree "); ok {
			at = p
		}
		if l == "branch refs/heads/"+branch {
			if _, err := os.Stat(at); err != nil {
				return ""
			}
			return at
		}
	}
	return ""
}
