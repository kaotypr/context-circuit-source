# Working copies and environment reuse

Isolation cheap enough to actually use.

## One per plan, made by starting

Starting a task gives each plan its own branch and its own working copy.
Nobody chooses it per task: when that was a judgment call, an agent weighing
risk against convenience reliably worked in the checkout already open in front
of it, exactly when isolation mattered.

A branch starts from the freshly fetched start branch the maintainer set for
that repository or service. A later plan in the same repository starts from the
earlier plan's branch instead, so it waits until that work exists. If the
earlier plan gains commits afterwards, its branch is merged forward; a pushed
branch is never rebased.

On another machine, or after a copy was deleted, preparing a plan makes its
working copy again on the same branch. The branch is found locally or on the
remote and is never reset. A workspace or checkout that was moved is
reconnected, not rebuilt.

## What is never done

- Nothing is reset, stashed, force-checked-out or overwritten.
- A path or branch already holding other work is refused, and the refusal says
  what is there.
- A base branch moves by fast-forward only. One that diverged is named and left.
- Nothing is cleaned up by itself when a task ends.

## Cleaning up

Cleaning previews first and removes on a person's yes. A finished task's working
copy and local branch go only when its work is safe online. Kept, each with its
reason, is anything with uncommitted files, commits not pushed, a check that
could not be read, or a copy Git has locked.

Git that does not answer is treated as a reason to keep. "Nothing unpushed" and
"could not tell" look alike in output and mean opposite things.

Remote branches are never deleted. A difference copy for a task that is no longer
in that environment goes in the same pass.

## Copy-on-write environment reuse

The most common reason people avoid worktrees is that a fresh working copy means
a fresh dependency install and a missing environment file, so isolation gets
used when it is least convenient and skipped when it matters.

After Git creates a working copy, starting or preparing it discovers ignored
dependency directories and environment files in the repository's checkout and clones
them with the filesystem's own mechanism — `clonefile` on macOS, `FICLONE` on
Linux, aligned block cloning on Windows ReFS. The default mode falls back to
independent copies, and reuse can be switched off. Discovery does not descend
into arbitrary ignored parent directories.

Safety properties, each one a refusal that makes copying safe to automate:

- Entries are staged and published only when complete, so nothing partial is
  ever left at a destination.
- An entry that cannot be reused is skipped and reported with its reason, and
  leaves no destination behind.
- A failure to reuse never fails the working copy itself. It is said, and a
  normal install takes its place.
- Existing destination files are preserved and never overwritten.
- Internal symlinks are translated. An entry holding an external one, such as an
  `npm link`, or a special file is skipped whole.
- Hard links to the source are never created.
- Paths naming control directories are refused.
- Environment contents are copied opaquely — never printed, never placed in a
  prompt, never stored in a shared record.

Before reusing dependencies the CLI compares the tracked package manifests,
lockfiles, workspace definitions, and runtime version files between source and
target. Any difference, including a file present on one side only, skips
dependencies with a reason.

## What reuse does not prove

Matching inputs do not prove the source installation is complete, or that its
runtime and native modules are compatible with the target. The tree is not an
atomic snapshot, so a package install running during the copy produces an
inconsistent result. Local files do not make native dependencies portable across
operating system, architecture, runtime ABI, or container. Cloning starts no
services, migrates no databases, and makes no local port unique. The correct
posture is to reuse a working local environment, read the reuse report before
application setup, and run the project's normal checks.

Owner:

- `context-circuit-source@internal/cc/app/plans.go` — starting a plan: its
  branch, its start point and its working copy.
- `context-circuit-source@internal/cc/app/clean.go` — listing, preparing again,
  repairing, and cleaning up.
- `context-circuit-source@internal/workspace/reuse.go` — what is carried into a
  working copy.
- `context-circuit-source@internal/cow/` — the platform cloning underneath.
