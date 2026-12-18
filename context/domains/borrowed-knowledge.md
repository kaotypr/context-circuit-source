# Borrowed knowledge

How a workspace reads another team's knowledge without keeping a copy of it.

## Read, never owned

An organization often keeps a shared knowledge repository. Copying notes from it
would leave a second version that reads as current while drifting, so a
workspace records the repository and reads it in place.

- The record is shared; the clone is each machine's own.
- The clone's push address is disabled, and no command commits in it.
- An answer quotes it as theirs, apart from this workspace's own notes.
- Keeping it current is a fast-forward only. One with local changes is left
  alone and named.
- Stopping leaves the checkout on disk.

A wrong borrowed note is corrected where it is kept, by whoever owns it. The
fold after a production landing never writes there.

Owner:

- `context-circuit-source@internal/cc/app/borrow.go` — the commands.
- `context-circuit-source@internal/workspace/knowledge.go` — the path guards and
  the remote check.
