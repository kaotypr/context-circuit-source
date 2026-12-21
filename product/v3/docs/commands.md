Context Circuit 3 — the CLI the agent runs for you

Usage: context-circuit [--workspace PATH] [--json] [--offline] COMMAND [OPTIONS]

The person never types these: the agent runs them and turns each next block
into one question with a suggested answer. Read commands accept --json.

agent settings               the model and effort each role uses on each host, and which are yours alone
agent configure --host claude-code|codex|cursor --role ROLE --model MODEL --effort EFFORT [--local] set a role's model and effort for the team, or with --local only for this machine (inherit means the host's own)
agent setup [--host HOST]    write the role definitions and extension skills this machine's hosts read; never over a file someone edited
agent dispatch --host HOST --role explorer|planner|worker|reviewer|x-EXTENSION-ROLE [--task TASK [--plan PLAN]] [--text ASSIGNMENT] [--path DIR] [--shared] [--review-requested] [--override NAME --round N] write the whole brief for one subagent: its working copy, the plan and intent, what it may change, and what it returns

borrow add --id ID --url URL [--branch B] [--index FILE] read another team's knowledge repository here: record it for everyone and clone it on this machine, read-only
borrow clone --id ID         clone a borrowed repository this machine does not have yet
borrow list                  borrowed repositories, and whether this machine has each
borrow remove --id ID        stop borrowing; the checkout stays on disk

worktree list [--task TASK]  every working copy on this machine: its task and plan, uncommitted files, and commits not online yet
worktree prepare --task TASK --plan PLAN [--copy-mode auto|off] make a started plan's working copy again, or on another machine; its branch is never reset
worktree repair              reconnect working copies after the workspace or a repository was moved

clean [--task TASK] [--confirm] preview, then remove finished tasks' working copies and local branches whose work is safe online, and stale difference copies

task deliver --task TASK --env ENV record the person's choice of environment and list the requests that can open now, one per plan in order; run again as plans arrive
task replay --task TASK --plan PLAN --env ENV after an earlier plan in the same repository landed as a squash: put this plan's commits on top of it, on its --to-ENV branch
task confirm --task TASK --env ENV --text WHAT-THEY-SAW [--accept-evidence] [--criterion C ...] record "it works" for these exact commits, from what the person saw or their acceptance of the agent's test; a bare ok is refused
task evidence --task TASK --env ENV --text WHAT-THE-AGENT-RAN-AND-SAW record the agent's own test in a test environment, for these exact commits, for the person to accept
task land --task TASK --env ENV copy knowledge.md to knowledge/<env>/ once where shows the task merged there
task fold --task TASK --note PATH ... after the agent folded knowledge.md into the production notes: delete every copy, stamp the notes and completed_at, once
task cancel --task TASK      cancel a task not live in production: the requests to close and reverts to open
task undo --task TASK --slug NEW-SLUG undo a live task with a new task whose plan reverts its merge commits
task close --task TASK       close a task that is live in production
task drop --task TASK        drop a task that never reached production; its difference files go
task archive --task TASK     move a closed task to tasks/_archive/
task share --task TASK       stop keeping a local task on this machine: commit and share its records
task new --task MEMBER/SLUG --title TITLE [--builds-on TASK] [--bound-to ENV] [--direct] [--local] create the task folder and its intent skeleton (on the person's yes to writing it up)
task show --task TASK        the task's intent, questions, plan and stage, with the review offer
task list [--all] [--archived] your open tasks, newest first, each with its stage and what it waits on, then the plans you drive in teammates' tasks
task approve --task TASK --text WORDS --proceed plan|execute [--accept-all | --accept N ...] [--share] | --task TASK --plan PLAN --text WORDS stamp approval of the intent, or of one plan, in the person's words; refused while a question has no answer
task decide --task TASK --text WORDS [--outside ID --done|--waive] [--env ENV] record a decision, or settle work outside the code
task plan --task TASK --spec FILE [--remove PLAN ...] save one plan file per repository change, plans/NN-<repo>--<plan>.md, numbered from their after lines; warns of overlaps
task order --task TASK       the plans in order, with who drives each and its approval
task start --task TASK [--plan PLAN] [--size-ok] cut each plan's branch, from the fresh start branch or the earlier plan it builds on, and prepare its working copy; run again for plans that waited
task report --task TASK --state progress|ready|stopped --text WORDS record progress, ready to deliver, or stopped with a problem
task where --task TASK [--env ENV] where the task is in every environment, read from Git and the forge
task drive --task TASK [--plan PLAN] [--to MEMBER] take over driving a task or one plan (or hand it to someone)
task overlaps --task TASK    other open tasks touching the same repositories and paths
task claim --task TASK [--session ID] [--take-over] [--release] mark the task busy in this conversation
task knowledge --task TASK   stamp knowledge.md as checked against the task branch tips now

env list                     the environments, each with its branches, deploy job, gate and try address
env add NAME --branch BRANCH [--deploy JOB] [--try URL] [--accounts REF] [--merge agent|person] declare a test environment
env set NAME [--branch B] [--branch-for REPO=B] [--release PATTERN] [--deploy JOB] [--deploy-for REPO=JOB] [--after ENV|--no-after] [--merge agent|person] [--try URL] [--accounts REF] [--reveal allow|never] [--exclude REPO] change an environment
env remove NAME              remove a test environment
env check                    refuse a broken environment file, and test that gh or glab can read each repository

extension list               each extension in extensions.yaml: on or off for you, its stages, roles and skills, and whether its scripts are allowed here
extension add --id ID (--path FOLDER | --url URL --ref TAG [--subpath FOLDER]) [--repo REPO ...] use an extension: a folder in this workspace, or a Git repository pinned to the commit its ref names
extension update --id ID --ref TAG move a Git extension to another ref and record its commit
extension remove --id ID     stop using an extension
extension enable --id ID [--member ID] switch an extension on for you (or a member)
extension disable --id ID [--member ID] switch an extension off for you (or a member)
extension sync [--prune]     fetch the recorded commits this machine lacks; reports a ref that moved, never follows it
extension allow --id ID      on the person's yes: let this exact version's scripts run for you on this machine
extension override --id ID (--allow NAME [--rounds N] | --revoke NAME) on the person's yes: let an extension change one of the overridable defaults
extension hooks --stage STAGE --when before|after [--task TASK [--plan PLAN]] [--repo REPO] [--confirm ID] what extensions add at a point: instructions to follow, and its allowed scripts run

ask [--query TEXT] [--env ENV] select the production notes, the environment's changes backed by Git, and borrowed knowledge for a question (writes no prose)

check                        report every finding, each with what settles it

sync                         share your task records, fast-forward the workspace, base branches and borrowed knowledge (never merges or resets)

migrate [--confirm] [--author MEMBER] preview, then make one commit on its own branch moving a 2.6 workspace to schema 4; on an early 3.0 workspace, split each plan.md into plan files

version                      print the CLI version

init --name NAME --purpose TEXT --member ID --member-name NAME [--role ROLE ...] make this folder a schema 4 workspace with production only and its first member

join MEMBER                  be this member on this machine; saves your own gh or glab login in your member file

member add --id ID --name NAME [--language L] [--tone T] [--role R ...] [--team T ...] [--plan-review plan|execute] write a member file
member set --id ID [--name N] [--language L] [--tone T] [--role R ...] [--team T ...] [--plan-review plan|execute] change a member file; --team "" clears the teams
member share --yes|--no      record the active member's answer to sharing their work with the team as they go
member list                  every member, their teams and who may release to production

team set --id TEAM --about TEXT describe a team in workspace.yaml (teams are context for the agent, never a gate)
team list                    every team, what it is about and who is on it

release set ENTRY ... (member IDs or role:NAME) who may ask for a production delivery

repo propose --path PATH     read a repository's branches, tags and pipelines and propose services, branches and the start branch (writes nothing)
repo connect --id ID --path PATH [--url URL] --production-branch B [--start B] [--service NAME=PATH ...] [--service-branch NAME:ENV=B ...] [--service-release NAME:ENV=PATTERN ...] [--service-deploy NAME:ENV=JOB ...] [--service-start NAME=B ...] save a repository as the maintainer confirmed it
repo clone --id ID [--path PATH] clone a connected repository on this machine (only when a task needs it)
repo list                    repositories, their services and this machine's checkouts

status                       your tasks first, then the plans you drive in teammates' tasks, then the team's: who, stage, where, what it touches

template export --path NEW_DIRECTORY write the blank workspace files this CLI holds, for a release

upgrade [--to VERSION] [--confirm] [--author MEMBER] preview, then make one commit on its own branch moving the workspace to this CLI's version (or --to): a 2.6 workspace is migrated, a 3.x one gets the new template files and pin

vault key [--replace]        make this machine's vault key and put its public half in your member file
vault declare ENV NAME --kind login|token|value --for TEXT declare a test secret an environment needs (name only, never the value)
vault set ENV NAME [--field F] [--window] store a value, encrypted to every member: with --window the member types it into a password box that opens on this computer; without it, it is read from standard input
vault list [--env ENV]       the declared test secrets and which have values; never the values
vault run --env ENV [--task T] [--only NAME,...] -- COMMAND... run a command with the secrets as CC_<NAME>_<FIELD> variables, values masked in its output
vault otp ENV NAME [--task T] the current 2FA code for a login with a totp seed
vault reveal ENV NAME [--field F] [--task T] print one value, only where the environment sets reveal: allow
vault remove ENV NAME [--undeclare] delete a stored value, and with --undeclare the declaration too
vault rekey                  re-encrypt every vault file to the members who have keys now

The CLI never calls a model, never commits or pushes in a code repository,
never opens, merges or closes a request, and never deploys. The only push it
makes is saving workspace records under the member's consent.
