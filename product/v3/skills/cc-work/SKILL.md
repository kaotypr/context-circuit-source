---
name: cc-work
description: Plan a task from real code (one part per repository or service, with needs, paths, Outside the code and Checks), then work to the goal in the task's own branches with the fix loop.
---

# Plan and work

## Plan

1. Read the flow note `knowledge/production/git-flow/<repo>.md` and the code
   on each start branch (`repo clone --id R` first when a repository is not on
   this machine).
2. Write `plan.md`'s body: per part, what changes and why; Outside the code
   (configuration, secrets, migrations, feature flags, each with an owner:
   person, operations, or the agent through a configuration repository);
   Checks (end-to-end suite, a script in the task folder, an HTTP call);
   Decisions taken (technical choices, for engineers).
3. Save the structure with `task plan --task T --spec FILE`, a YAML file:

   ```yaml
   parts:
     - id: api
       unit: pickup-platform/api   # repo, or repo/service
       paths: [services/api/**]
     - id: worker
       unit: pickup-platform/worker
       needs: [api]
   outside:
     - id: limit
       what: set REASSIGN_LIMIT=3
       owner: operations
       envs: [staging, production]
   checks:
     - id: e2e
       run: make e2e
   migration: true
   ```

4. Write `knowledge.md` (see AGENTS.md) and run `task knowledge` once there is
   a branch.
5. If the CLI reports an overlap, ask its next block in plain words (suggested:
   go ahead and combine at delivery).
6. Ask during planning only questions whose answer changes what the person
   gets; record answers with `task decide`.

With plan only, present the plan and offer a draft workspace request so
engineers can comment on intent.md and plan.md line by line. Wait for "start".

## Work

1. `task start --task T` (add `--size-ok` only after the person's yes above
   the size limit). It cuts each branch from the freshly fetched start branch
   and prepares working copies under `.worktrees/`. Say the shape it reports
   (parts at the same time, or in order); never ask it.
2. Work in each working copy. Every commit message ends with the trailer
   `Task: <member>/<slug>`. Push each branch after committing unless the
   workspace sets `keep_work: local`. Independent parts in one repository
   merge back into the task branch when both finish.
3. Run the repository's checks and compare with each success criterion.
   Record progress with `task report --state progress`.
4. Fix what falls short. Stop with options, and `task report --state
   stopped`, when: the goal would have to change; the same check still fails
   after three fix rounds (or the workspace's `fix_rounds`); a conflict cannot
   keep both sides; or the next move is an outward action nobody chose. Keep
   every branch, commit and working copy.
5. When done: `task report --state ready --text "SUMMARY"`. Report each
   criterion met, not met or not checked, and the checks that actually ran,
   then ask its next block (where to deliver) with cc-deliver.
