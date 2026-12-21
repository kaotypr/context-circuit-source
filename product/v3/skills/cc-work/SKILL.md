---
name: cc-work
description: Plan a task from real code (each plan covers one repository, lists its steps, and has its own branch and request, in order), then work to the goal in the plans' own branches with the fix loop.
---

# Plan and work

## Plan

1. Read the flow note `knowledge/production/git-flow/<repo>.md` and the code
   on each start branch (`repo clone --id R` first when a repository is not on
   this machine). For a large read, a planner subagent can do it (cc-extend,
   Roles). Read the sources the intent or the person names, a cited system
   design included, and no others: a design says what was intended, the code
   says what is there.
2. Split the work into plans. One plan is one repository (or service), one
   branch and one request. A repository that must change again after another
   one gets a second plan (add a field, use it elsewhere, remove the old one).
   Name each plan for what it does, in two to four words
   (`remove-old-field`), never for its repository.
3. Save them with `task plan --task T --spec FILE`. Write FILE as
   `.local/plan-spec.yaml` in the workspace root, which Git ignores, never
   outside the workspace; it is a working file, and the plans the CLI writes
   are the record. A YAML file:

   ```yaml
   plans:
     - plan: add-limit
       repo: pickup-platform/api     # repo, or repo/service
       paths: [services/api/**]
       outside:                      # work outside the code
         - id: limit
           what: set REASSIGN_LIMIT=3
           owner: operations         # person, operations or agent
           envs: [staging, production]
       checks:
         - id: unit
           run: make test
       migration: true               # only for a data migration
     - plan: use-limit
       repo: pickup-platform/worker
       after: [add-limit]
       driver: rina                  # only when someone else does this one;
                                     # it shows in their own task list
   checks:                           # the whole result, across every plan
     - id: e2e
       run: make e2e
   ```

   `after` is the only order. The CLI writes
   `plans/NN-<repo>--<plan>.md`; NN follows `after`, and plans that can run
   together share a number. Never rename or number a file yourself. To change
   the plans, run it again with all of them; `--remove PLAN` takes one away.
   Then write each file's body: Steps (numbered, in the order you do them),
   Why, Risks, as detailed as an
   engineer needs to review that repository alone.
4. Write `knowledge.md` (see AGENTS.md) and run `task knowledge` once there is
   a branch.
5. If the CLI reports an overlap, ask its next block in plain words (suggested:
   go ahead and combine at delivery).
6. Ask during planning only questions whose answer changes what the person
   gets; record answers with `task decide`.

With plan only, present the plans in order (`task order`) and offer a draft
workspace request so engineers can comment line by line on the intent and on
the plan for their repository. Wait for "start".

Where the workspace sets `plan_approval: required`, each plan also needs its
own yes: `task approve --task T --plan PLAN --text "THEIR WORDS"`. A plan
waiting for it does not hold up the others, and editing it asks again.

## Work

1. `task start --task T` (add `--size-ok` only after the person's yes above
   the size limit). After a plan-only approval, record the person's yes to
   start with `task approve --proceed execute` first; start refuses until then,
   and refuses a plan still at its skeleton. It cuts each plan's branch from the freshly fetched start
   branch and prepares working copies under `.worktrees/`. A second plan in
   the same repository starts from the earlier plan's branch, so it waits: run
   `task start` again once that work is done. Say the order it reports; never
   ask it. On another machine, or if a working copy was deleted, `worktree
   prepare --task T --plan P` makes it again on the same branch.
2. Work in each working copy, following its plan, yourself or with one worker
   subagent per plan (cc-extend, Roles). Every commit message ends
   with two trailer lines, `Task: <member>/<slug>` and `Plan: <plan>`, and
   carries no co-author or other attribution line. Push
   each branch after committing, except when `workspace.yaml` sets
   `keep_work: local`: then never run `git push`, because the team keeps
   unfinished work off the remote until delivery pushes it.
   If an earlier plan in the same repository gains commits later, merge its
   branch into the later plan's branch.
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
