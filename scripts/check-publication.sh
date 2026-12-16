#!/bin/sh
# Exercise publication guards and local commit/tag behavior only in fixtures.
# Release assembly itself is tested by check-release.sh; this fixture reuses its
# binary to export a seed instead of compiling six targets a second time.
set -eu
[ "$#" -eq 1 ] || { printf 'usage: check-publication.sh <native-binary>\n' >&2; exit 2; }
cc_fixture_binary=$1
source_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
export GIT_CONFIG_GLOBAL="$work/gitconfig"
export GIT_CONFIG_NOSYSTEM=1
printf '[commit]\n  gpgsign = false\n[tag]\n  gpgsign = false\n' > "$GIT_CONFIG_GLOBAL"
export MAINTAINER_NAME=Fixture MAINTAINER_EMAIL=fixture@example.invalid
# Set rather than inherited: the GitLab template job runs this with FORGE=gitlab.
export FORGE=github CLI_REPOSITORY_URL=https://example.invalid/fixture/cli
export CC_FIXTURE_BINARY="$cc_fixture_binary"
# The binary's major version decides which template it exports.
case "$("$cc_fixture_binary" version)" in 2.*) export CC_FIXTURE_META=.context-circuit ;; *) export CC_FIXTURE_META=.cc ;; esac
mkdir -p "$work/source/scripts" "$work/source/release/requests/template" "$work/template"
cp "$source_root/scripts/publish-template.sh" "$work/source/scripts/"
mkdir -p "$work/source/product" "$work/source/release/template-repo"
printf 'Zero Clause fixture license\n' > "$work/source/product/LICENSE"
printf '%s\n' '# Product guide fixture' '--tag v__TEMPLATE_VERSION__' \
  '<a href="__TEMPLATE_RELEASES_URL__"><img src="__TEMPLATE_RELEASE_BADGE__"></a> <a href="__CLI_RELEASES_URL__"><img src="__CLI_RELEASE_BADGE__"></a> <a href="__TEMPLATE_LICENSE_URL__">' \
  > "$work/source/product/README.md"
mkdir -p "$work/source/product/assets/readme"
printf 'WEBPfixture\n' > "$work/source/product/assets/readme/logo.webp"
printf '# Contributing fixture\n' > "$work/source/release/template-repo/CONTRIBUTING.md"
printf '# Security fixture\n' > "$work/source/release/template-repo/SECURITY.md"
for owned in .gitattributes README.md LICENSE CHANGELOG.md CONTRIBUTING.md SECURITY.md assets/; do
  printf '%s export-ignore\n' "$owned"
done > "$work/source/release/template-repo/.gitattributes"
printf 'destination_ref: main\n' > "$work/source/release/binding.yaml"
printf '%s\n' --- 'version: 2.0.0-test' --- 'Fixture release notes.' > "$work/source/release/requests/template/2.0.0-test.md"
cat > "$work/source/scripts/release-artifact.sh" <<'ASSEMBLER'
#!/bin/sh
set -eu
out=$2
version=$3
mkdir -p "$out"
"$CC_FIXTURE_BINARY" template export --path "$out/context-circuit-$version" >/dev/null
printf '%s\n' "${version#v}" > "$out/context-circuit-$version/$CC_FIXTURE_META/VERSION"
(cd "$out/context-circuit-$version" && tar -cf - .) | gzip -n > "$out/context-circuit-$version.tar.gz"
if [ -n "${CC_FIXTURE_DIRTY_TARGET:-}" ]; then printf 'Edit during build\n' > "$CC_FIXTURE_DIRTY_TARGET/keep.local"; fi
ASSEMBLER

git -C "$work/template" init -q -b main
printf '# Old seed\n' > "$work/template/README.md"
printf '*.local\n' > "$work/template/.gitignore"
git -C "$work/template" add .
git -C "$work/template" -c user.name=Fixture -c user.email=fixture@example.invalid commit -q -m 'test: seed publication fixture'
original=$(git -C "$work/template" rev-parse HEAD)
publish() { sh "$work/source/scripts/publish-template.sh" 2.0.0-test "$work/template" https://example.invalid/fixture/template.git; }
# The published README is the product guide and the published LICENSE is the
# 0BSD text; a copy among the destination's own files would silently replace one
# of them with something nothing else validates.
for shadow in README.md LICENSE; do
  printf 'Not the real one\n' > "$work/source/release/template-repo/$shadow"
  if publish > "$work/owned-$shadow.log" 2>&1; then printf 'FAIL: accepted a %s in release/template-repo\n' "$shadow" >&2; exit 1; fi
  rm "$work/source/release/template-repo/$shadow"
done
# The arrangement rests on .gitattributes, so its absence is a publication error
# rather than a workspace that quietly receives this repository's landing page.
mv "$work/source/release/template-repo/.gitattributes" "$work/attributes.held"
if publish > "$work/no-attributes.log" 2>&1; then printf 'FAIL: published without .gitattributes\n' >&2; exit 1; fi
mv "$work/attributes.held" "$work/source/release/template-repo/.gitattributes"
# A tracked edit must remain untouched.
printf 'Keep my edit\n' >> "$work/template/README.md"
if publish > "$work/dirty.log" 2>&1; then printf 'FAIL: published dirty checkout\n' >&2; exit 1; fi
[ "$(git -C "$work/template" rev-parse HEAD)" = "$original" ]
[ "$(tail -n 1 "$work/template/README.md")" = 'Keep my edit' ]
git -C "$work/template" restore README.md
# Ignored data must also prevent full-tree replacement.
printf 'Keep local data\n' > "$work/template/keep.local"
if publish > "$work/ignored.log" 2>&1; then printf 'FAIL: published over ignored data\n' >&2; exit 1; fi
[ "$(cat "$work/template/keep.local")" = 'Keep local data' ]
rm "$work/template/keep.local"
# Simulate a user editing the destination while assembly is in progress.
export CC_FIXTURE_DIRTY_TARGET="$work/template"
if publish > "$work/concurrent.log" 2>&1; then printf 'FAIL: replaced an edit made during assembly\n' >&2; exit 1; fi
[ "$(cat "$work/template/keep.local")" = 'Edit during build' ]
[ "$(git -C "$work/template" rev-parse HEAD)" = "$original" ]
unset CC_FIXTURE_DIRTY_TARGET
rm "$work/template/keep.local"
# Only discard this test's generated output so the success case can run.
rm -rf "$work/source/dist"
# The README's badges cannot be filled without the CLI's project or a known
# forge, and a refusal stops before a release is assembled. Subshells, because
# an assignment prefixed to a function call may outlive the call.
if (CLI_REPOSITORY_URL=; publish) > "$work/no-cli-url.log" 2>&1; then printf 'FAIL: published without CLI_REPOSITORY_URL\n' >&2; exit 1; fi
grep -q 'set CLI_REPOSITORY_URL' "$work/no-cli-url.log"
if (FORGE=bogus; publish) > "$work/bogus-forge.log" 2>&1; then printf 'FAIL: published for an unknown FORGE\n' >&2; exit 1; fi
grep -q 'unknown FORGE' "$work/bogus-forge.log"
[ "$(git -C "$work/template" rev-parse HEAD)" = "$original" ]
[ ! -e "$work/source/dist/v2.0.0-test" ]
publish > "$work/published.log"
[ "$(git -C "$work/template" log -1 --format='%B')" = 'chore(release): publish v2.0.0-test' ]
[ "$(cat "$work/template/$CC_FIXTURE_META/VERSION")" = 2.0.0-test ]
git -C "$work/template" rev-parse --verify 'refs/tags/v2.0.0-test^{commit}' >/dev/null
[ -z "$(git -C "$work/template" status --porcelain --untracked-files=all)" ]
[ -f "$work/source/dist/v2.0.0-test/context-circuit-v2.0.0-test.tar.gz" ]
# The destination repository carries its own landing-page files, and the license
# it shows is the one a workspace receives.
[ "$(cat "$work/template/CONTRIBUTING.md")" = '# Contributing fixture' ]
[ "$(cat "$work/template/SECURITY.md")" = '# Security fixture' ]
cmp -s "$work/source/product/LICENSE" "$work/template/LICENSE"
grep -q -- '--tag v2.0.0-test' "$work/template/README.md" || {
  printf 'FAIL: publication did not substitute the template version\n' >&2; exit 1; }
if grep -q '__TEMPLATE_VERSION__' "$work/template/README.md"; then
  printf 'FAIL: published README retained the template version placeholder\n' >&2; exit 1
fi
if grep -q '__[A-Z_]*__' "$work/template/README.md"; then
  printf 'FAIL: published README retained a placeholder\n' >&2; exit 1
fi
# The exact URLs, because an unescaped & in a sed replacement leaves no
# placeholder behind and still breaks the badge.
for form in \
  'href="https://example.invalid/fixture/template/releases"' \
  'src="https://img.shields.io/github/v/release/fixture/template?filter=v*&display_name=tag&include_prereleases&sort=date&label=workspace&color=1f6feb"' \
  'href="https://example.invalid/fixture/cli/releases"' \
  'src="https://img.shields.io/github/v/release/fixture/cli?filter=cli-v*&display_name=tag&include_prereleases&sort=date&label=cli&color=1f6feb"' \
  'href="https://example.invalid/fixture/template/blob/main/LICENSE"'; do
  grep -qF -- "$form" "$work/template/README.md" || {
    printf 'FAIL: published README lacks the GitHub form %s\n' "$form" >&2; exit 1; }
done
cmp -s "$work/source/product/assets/readme/logo.webp" "$work/template/assets/readme/logo.webp"
# None of them reach a workspace, whose root belongs to somebody else's project.
"$CC_FIXTURE_BINARY" template export --path "$work/exported" >/dev/null
for owned in LICENSE README.md CONTRIBUTING.md SECURITY.md CODE_OF_CONDUCT.md assets; do
  [ ! -e "$work/exported/$owned" ] || { printf 'FAIL: %s reached a workspace root\n' "$owned" >&2; exit 1; }
done
[ ! -e "$work/exported/$CC_FIXTURE_META/LICENSE" ] || { printf 'FAIL: a license reached %s\n' "$CC_FIXTURE_META" >&2; exit 1; }
# A project is materialized from the published tag with `git archive`, so prove
# against git itself that export-ignore holds rather than trusting the file.
git -C "$work/template" archive 'v2.0.0-test' | tar -tf - | sed 's|^\./||' > "$work/archived"
for owned in README.md LICENSE CONTRIBUTING.md SECURITY.md .gitattributes; do
  if grep -qx "$owned" "$work/archived"; then printf 'FAIL: %s survives git archive\n' "$owned" >&2; exit 1; fi
done
grep -qx 'AGENTS.md' "$work/archived" || { printf 'FAIL: the archive carries no workspace files\n' >&2; exit 1; }
if publish > "$work/repeated.log" 2>&1; then printf 'FAIL: republished an existing tag\n' >&2; exit 1; fi
grep -q 'Fixture release notes.' "$work/template/CHANGELOG.md" || {
  printf 'FAIL: the release notes never reached the changelog\n' >&2; exit 1; }

# A later release prepends to the published changelog, and a release that says
# so starts it over. The reset exists so a first stable release is not handed a
# history of its own candidates, and so that reset is performed by the release
# commit rather than by a person deleting the file on the published repository.
printf '%s\n' --- 'version: 2.0.0-keep' --- 'Second fixture notes.' \
  > "$work/source/release/requests/template/2.0.0-keep.md"
# Published from GitLab, the badges and links take that forge's forms.
FORGE=gitlab sh "$work/source/scripts/publish-template.sh" 2.0.0-keep "$work/template" https://example.invalid/fixture/template.git >/dev/null
for form in \
  'href="https://example.invalid/fixture/template/-/releases"' \
  'src="https://example.invalid/fixture/template/-/badges/release.svg"' \
  'href="https://example.invalid/fixture/cli/-/releases"' \
  'src="https://example.invalid/fixture/cli/-/badges/release.svg"' \
  'href="https://example.invalid/fixture/template/-/blob/main/LICENSE"'; do
  grep -qF -- "$form" "$work/template/README.md" || {
    printf 'FAIL: published README lacks the GitLab form %s\n' "$form" >&2; exit 1; }
done
grep -q 'Second fixture notes.' "$work/template/CHANGELOG.md" || {
  printf 'FAIL: a later release did not reach the changelog\n' >&2; exit 1; }
grep -q 'Fixture release notes.' "$work/template/CHANGELOG.md" || {
  printf 'FAIL: a later release dropped the entries before it\n' >&2; exit 1; }

printf '%s\n' --- 'version: 2.0.0-reset' 'changelog: reset' --- 'Only entry.' \
  > "$work/source/release/requests/template/2.0.0-reset.md"
sh "$work/source/scripts/publish-template.sh" 2.0.0-reset "$work/template" https://example.invalid/fixture/template.git >/dev/null
grep -q 'Only entry.' "$work/template/CHANGELOG.md" || {
  printf 'FAIL: the resetting release wrote no entry\n' >&2; exit 1; }
for stale in 'Fixture release notes.' 'Second fixture notes.'; do
  if grep -q "$stale" "$work/template/CHANGELOG.md"; then
    printf 'FAIL: reset kept an earlier entry: %s\n' "$stale" >&2; exit 1
  fi
done

# A candidate's notes appear on its release alone: the changelog is left exactly
# as the previous release wrote it.
cp "$work/template/CHANGELOG.md" "$work/changelog.before"
printf '%s\n' --- 'version: 2.0.1-skip' 'changelog: skip' --- 'Candidate entry.' \
  > "$work/source/release/requests/template/2.0.1-skip.md"
sh "$work/source/scripts/publish-template.sh" 2.0.1-skip "$work/template" https://example.invalid/fixture/template.git >/dev/null
cmp -s "$work/changelog.before" "$work/template/CHANGELOG.md" || {
  printf 'FAIL: a skipping release changed the changelog\n' >&2; exit 1; }
git -C "$work/template" rev-parse -q --verify refs/tags/v2.0.1-skip >/dev/null || {
  printf 'FAIL: a skipping release was not published\n' >&2; exit 1; }

printf '%s\n' --- 'version: 2.0.0-bogus' 'changelog: sometimes' --- 'x.' \
  > "$work/source/release/requests/template/2.0.0-bogus.md"
if sh "$work/source/scripts/publish-template.sh" 2.0.0-bogus "$work/template" https://example.invalid/fixture/template.git >/dev/null 2>&1; then
  printf 'FAIL: published with an unknown changelog mode\n' >&2; exit 1
fi

printf 'PASS: the published README names the releases and license of the forge publishing it\n'
printf 'PASS: a release prepends to the changelog, a resetting release starts it over, and a skipping one leaves it alone\n'
printf 'PASS: publication preserves user files and creates a clean versioned fixture\n'
