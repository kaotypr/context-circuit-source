---
product: both
kind: fixed
upgrade: A workspace migrated before this fix runs `extension sync`, then `agent setup`, on each machine.
---

Extensions written for 2.6, such as the official verifier and token-usage, now work in a 3.0 workspace as they did in 2.6. Each extension point, and each subagent brief that carries an extension's instructions, says which ID an instruction means by "the plan's ID", so token-usage's entries land in the file its summary totals instead of every summary saying "no entries recorded". A fresh 3.0 workspace ignores `.context-circuit/local/` again, so token-usage's entries stay on the machine instead of showing up as changes to share. The 2.6 dispatch line, `agent dispatch --plan PLAN --path WORKTREE` without `--task`, finds its task, `--path` may name the plan's own working copy, and a 2.6 `--task` that holds the assignment's words, such as the findings a repair loop passes to a worker, is read as `--text`. `migrate` copies the extensions already fetched on that machine, and `migrate` and `join` say which ones a machine still has to fetch with `extension sync`.
