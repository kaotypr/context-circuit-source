# Two products and their version lines

One checkout assembles two separately released products.

| Product | Version file | Tags | Contents |
| --- | --- | --- | --- |
| Workspace template | `context-circuit-source@VERSION` | `v*` on the published template repository | shared instruction, docs, skills, blank seed |
| CLI | `context-circuit-source@CLI_VERSION` | `cli-v*` here, where it is built and released | Go binaries for six platform targets |

The tag and the assets under it are named differently on purpose. A tag is read
in a release list that already says which product it belongs to, so `cli-v2.0.0`
sits beside the template's `v2.0.0` and the two are told apart at a glance. An
asset is read wherever somebody downloaded it, where nothing says what it is, so
it keeps the CLI's own name — `context-circuit-cli-v2.0.0-darwin-arm64`.

Neither name reaches the installed binary, which is always `context-circuit-cli`
in the version store. The command on PATH has that name too for a stable or
unknown version, while a variant installs it as `<label>-context-circuit-cli`,
so a variant never repoints the public command.

They change for different reasons and at different rates. A wording fix in the
shared instruction should not force anyone to reinstall a binary, and a
filesystem-cloning fix should not force a workspace to adopt new instructions.
Coupling them would make every release the larger of the two.

From 3.0 a workspace takes both in one commit: the CLI holds the template it was
built with, and [upgrade](../domains/upgrade-and-migration.md) writes those files
and the pin together. The two version files remain, and a release that changes
one side only can still publish one side only. Changing either
version file does not publish; publication is explicitly invoked.

## Per-workspace pinning

A workspace records the CLI version it expects, and that record is shared — it
travels with the workspace through Git. Versions install side by side in a
version store, one directory per version and platform, and the shared command on
PATH is a link into one of them. Installing a version for one workspace repoints
that shared command and must not change which version another workspace runs.

Resolution therefore goes through the workspace's launcher, a shell script and
a PowerShell twin the template ships beside the pin. It reads the pin and runs
exactly that version from the version store; it never installs and never reads
PATH, and when the pinned version is missing it refuses and names the install
step.

A CLI started any other way, such as the PATH command running whichever version
was installed last, reads the pin first:

- When the pinned version is installed in the same store, it hands off to it,
  with one note on the error stream.
- Otherwise it warns on the error stream and continues, leaving structured
  output untouched.
- When it runs instead of the pin, it refuses, before anything is written, a
  change that would migrate the workspace schema or that crosses release lines.
  Nothing overrides that refusal: `CC_CLI_VERSION=local` keeps the running CLI
  and skips only the hand-off.

A 3.x CLI does the same in a workspace still on 2.6, by running the 2.6 commands
there.

Warning and carrying on is how a newer CLI once moved a workspace to a schema
its members' pinned CLIs refused, which is why those two changes are refused
rather than warned about.

A version's release line is stable for `X.Y.Z`, one variant line per label for
`X.Y.Z-<label>.N`, and unknown for anything else. An unknown version, a developer
build or a candidate, crosses no line, so only the schema rule holds it back.

The template's entry instruction takes precedence whenever it and CLI output
disagree. A CLI is behind the template when the running version is older than
the pin, or when its output has a shape the template no longer expects — before
2.4.0, approval answered `planning_required`. An agent that sees either tells the
person to install or upgrade the pinned version rather than acting on the older
text; no minimum version is written into the instruction, because it would go
stale.

Each product is tagged, built and released from the repository that owns it. The
CLI's `cli-v*` tag, its build and its release all live in this checkout, where
its source is, so a released binary is traceable to the commit that produced it
by the tag itself. The template's `v*` releases live on the published template
repository, whose tree is what they ship.

Both publish from one merge into their release line's branch, `release/X.Y`, and the CLI publishes first; `main` is where work lands and never publishes. The dependency runs
one way: the template names a CLI version and reads its release list, while the
CLI names nothing in the template. Publishing the template first leaves a window
where it points at a release that does not exist yet.

Each product publishes only when its own version file names something not yet
released, so a bump to one leaves the other's job resolving to a release that
already exists and doing nothing. That is what makes the two lines independent
in practice rather than only in principle. Each carries its own release request,
under `release/requests/cli/` or `release/requests/template/`, and that
request's body is the notes that release is published with — so a reader
upgrading one product is not handed the other's changes.

A request is drafted from the change files under `.changelog/`, each naming the
product it belongs to, so the split is made when a change is written rather
than when a release is cut.

That was not always so. While this checkout was private, installing could not
depend on reading it, so the CLI's assets were published on the template
repository instead. It cost a tag that meant two things in two places, a token
with write access to another repository, and Apache-2.0 assets served under a
0BSD label. Opening this checkout removed the reason, and the release followed
the code.

Publication targets GitHub, and the same pipeline definition publishes to a
GitLab project pair when that forge runs it (`.gitlab-ci.yml`). Neither half
mirrors the other: each runs when its own remote is pushed and asks its own
release list what is already out. A template published from GitLab records
`cli_registry` in its `workspace.yaml`, naming the project and instance its CLI
is published from, so its workspaces install the CLI from there, and its README's
release badges point at that forge. A template that records none installs from
the GitHub release, and so does one that was only copied into other hosting.

A downstream variant labels its versions `X.Y.Z-<label>.N` through
`scripts/release-version.sh`, which every release script asks for the version it
builds, checks and publishes; a public checkout gets its version file unchanged.
The template a variant CLI holds takes the same label and counter, so a workspace
it creates, migrates or upgrades records the template version the variant
published.
A variant installs its command as `<label>-context-circuit-cli`. Versions with
different labels are different release lines, and an update's "latest" is
chosen within the workspace's own line, so an update never moves a workspace
onto another line.

## Installation properties

Installation targets the **execution environment**, not the user's desktop: a
container or remote Linux host installs Linux packages. The registry a workspace
records is where its pinned version comes from, so that version resolves the same
way from every environment, and the credential an install may need is one for
that registry: for GitHub a token or none, and for GitLab always one, because its
releases have no public download path.

Installation itself:

- needs no administrator access;
- verifies a checksum and the CLI's own reported version before switching the
  shared command;
- leaves the current command untouched on any failure;
- supports an offline install from a trusted release;
- rolls back by reinstalling the older version, which is still in the store;
- never initializes, migrates, or rewrites a workspace.

## The embedded seed

The CLI embeds a blank workspace used by initialization and by export. It is a
convenience, not a second source of truth: an exact source-to-output manifest is
the authority, the embedding reads only what that manifest names, and the
release check verifies the embedded inventory against it so the seed cannot
drift from the shipped template by accident.

A 3.x workspace is never rewritten without a person's yes. Version 3.0 and the
releases after it are built from their own manifest, and the 2.6 one stays for
as long as that line gets patches from this checkout. A release candidate pins
itself, since the stable version it precedes cannot be installed yet.

Owner:

- `context-circuit-source@internal/cli/pin.go` — the switch to the pinned CLI
  and the guard that refuses a migrating or cross-line change.
- `context-circuit-source@internal/cli/release_line.go` — the release-line rule
  and the command name each line installs as.
- `context-circuit-source@product/v3/launcher/` — the workspace launcher that runs
  exactly the pinned version.
- `context-circuit-source@scripts/release-version.sh` — each product's effective
  version, plain or labeled.
- `context-circuit-source@assets_v3.go` — the template a CLI holds and the version
  it pins.
- `context-circuit-source@scripts/release-manifest-v3.txt` — the exact
  source-to-output mapping the embedded seed is built from.
- `context-circuit-source@VERSION`, `context-circuit-source@CLI_VERSION` — the
  two independent version lines.
