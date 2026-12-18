# Maintainer

Owns this checkout and decides what reaches a workspace.

## [Source layout and what ships](../maintenance/source-layout.md)

1. **As a maintainer, I want one explicit mapping from source file to shipped
   path,** so that what a workspace receives is readable in a single file rather
   than inferred from a build.
2. **As a maintainer, I want maintainer material to be structurally unable to
   ship,** so that design history and evidence cannot leak into a release by
   being in the wrong directory.

## [Validation and release checks](../maintenance/validation-and-release.md)

1. **As a maintainer, I want a new command to fail the build until its
   documentation exists,** so that the shipped reference cannot drift from the
   implemented surface.
2. **As a maintainer, I want the release check to build and exercise a real
   binary,** so that a candidate is proven by running rather than by compiling.
3. **As a maintainer, I want host behavior reported as measured on a named
   host, model, and date, and as not exercised when it was not,** so that a
   claim about a coding host is never stronger than the evidence behind it.
4. **As a maintainer, I want a new shipped document to fail the build until I
   have said who reads it,** so that one written for a person cannot quietly
   start spending an agent's always-loaded context, and one written for the
   agent cannot ship unreachable.

## [Two products and their version lines](../product/two-products-and-versioning.md)

1. **As a maintainer, I want a workspace to take a new version as one reviewed
   commit that keeps its edits,** so that upgrading is a decision a team makes
   rather than something that happens to it.
2. **As a maintainer, I want the embedded seed checked against the manifest,**
   so that the blank workspace inside the binary cannot quietly diverge from the
   one in the tree.

Owner:

- `context-circuit-source@scripts/release-manifest-v3.txt` — the mapping this actor
  reads to know what ships.
- `context-circuit-source@scripts/` — the build, the checks, and the explicitly
  invoked publication.
- `context-circuit-source@internal/cc/app/template_test.go` — the budget and the
  coupling between a command and its reference.
