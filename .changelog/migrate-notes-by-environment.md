---
product: both
kind: changed
authors: "@hallode"
upgrade: A workspace already on 3.0 whose notes describe work that is only in a test environment can move them. Add the environment, then ask the agent to gather those notes for it.
---

Moving a 2.6 workspace to 3.x no longer records every note as live. `migrate` names the branches that read as test environments and asks which are (`--test-env NAME[=BRANCH]`, or `--production-only`), asks for the live branch where a repository's default branch is a test branch (`--production-branch REPO=BRANCH`), and lists the notes whose code a test environment changed, so each goes to `knowledge/production/` or `knowledge/<env>/` (`--note PATH=ENV`, `--context ENV`). `migrate --confirm` refuses until these are decided. A test environment can now have whole notes of its own beside the tasks' difference files: `knowledge gather --env ENV` keeps them, `--drop PATH` removes one when its replacement is gathered, `ask` answers from them and names what is not live, and `check` says when production has caught up. Migration also finds repositories cloned outside the workspace folder.
