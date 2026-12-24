#!/bin/sh
# All fixtures and release output live in a fresh temporary directory.
set -eu
[ "$#" -le 1 ] || { printf 'usage: check-release.sh [new-release-output-dir]\n' >&2; exit 2; }
source_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
cd "$source_root"
for script in scripts/*.sh product/skills/cc-cli/scripts/*.sh product/launcher/cli.sh product/v3/launcher/*.sh; do sh -n "$script"; done
go test ./...
go vet ./...
sh scripts/check-release-version.sh
sh scripts/check-release-notes.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
version=v$(sh scripts/release-version.sh template)
release_output=${1:-$work/dist}
[ ! -e "$release_output" ] && [ ! -L "$release_output" ] || { printf 'FAIL: release output already exists\n' >&2; exit 1; }
mkdir -p "$release_output"
sh scripts/build-dist.sh "$version" "$release_output/workspace"
cli_version=$(sh scripts/release-version.sh cli)
sh scripts/build-cli.sh "$cli_version" "$release_output/cli" > "$work/build-cli.log"
cat "$work/build-cli.log"
# Where a workspace keeps its pin, launcher and installer.
case "$cli_version" in
  2.*) meta=.context-circuit installer=.agents/skills/cc-cli/scripts/install.sh ;;
  *) meta=.context-circuit installer=.context-circuit/install.sh ;;
esac
# A variant version builds and installs under its own command name; the build
# says which, so this check never derives it separately.
cli_command=$(sed -n 's/^cli_command: //p' "$work/build-cli.log")
[ -n "$cli_command" ] || { printf 'FAIL: build-cli.sh reported no cli_command\n' >&2; exit 1; }
release_output=$(CDPATH= cd -- "$release_output" && pwd -P)
(
  cd "$release_output/workspace"
  if command -v sha256sum >/dev/null 2>&1; then sha256sum -c SHA256SUMS; else shasum -a 256 -c SHA256SUMS; fi
)
(
  cd "$release_output/cli"
  if command -v sha256sum >/dev/null 2>&1; then sha256sum -c SHA256SUMS; else shasum -a 256 -c SHA256SUMS; fi
)
# Inspect all binary archives, including the Windows targets.
printf '%s\n' README.md LICENSE THIRD_PARTY_NOTICES.txt context-circuit-cli | LC_ALL=C sort > "$work/unix-inventory"
printf '%s\n' README.md LICENSE THIRD_PARTY_NOTICES.txt context-circuit-cli.exe | LC_ALL=C sort > "$work/windows-inventory"
for archive in "$release_output/cli"/*-darwin-*.tar.gz "$release_output/cli"/*-linux-*.tar.gz; do
  tar -tzf "$archive" | LC_ALL=C sort > "$work/inventory"
  cmp "$work/unix-inventory" "$work/inventory"
done
for archive in "$release_output/cli"/*-windows-*.zip; do
  unzip -Z1 "$archive" | LC_ALL=C sort > "$work/inventory"
  cmp "$work/windows-inventory" "$work/inventory"
done
mkdir "$work/native"
tar -xzf "$release_output/cli/$cli_command-v$cli_version-$(go env GOOS)-$(go env GOARCH).tar.gz" -C "$work/native"
cc_binary="$work/native/context-circuit-cli"
[ "$("$cc_binary" version)" = "$cli_version" ]
"$cc_binary" --workspace "$work/workspace" init --name Release --purpose 'Release fixture' --member fixture --member-name Fixture >/dev/null
"$cc_binary" --workspace "$work/workspace" --json check
# The seed tar can also be extracted and initialized, with no source checkout.
mkdir "$work/seed"
tar -xzf "$release_output/workspace/context-circuit-$version.tar.gz" -C "$work/seed"
"$cc_binary" --workspace "$work/seed" init --name Seed --purpose Fixture --member fixture --member-name Fixture >/dev/null
"$cc_binary" --workspace "$work/seed" --json check
# The published template pins the CLI version this release built.
[ "$(tr -d '[:space:]' < "$work/seed/$meta/CLI_VERSION")" = "$cli_version" ]
# Exercise the shipped installer with the real native CLI archive in isolation.
sh "$work/seed/$installer" --version "$cli_version" \
  --bin-dir "$work/installed" \
  --archive "$release_output/cli/$cli_command-v$cli_version-$(go env GOOS)-$(go env GOARCH).tar.gz" \
  --checksums "$release_output/cli/SHA256SUMS"
"$work/installed/$cli_command" --workspace "$work/seed" --json check
# The shipped launcher finds the store the shipped installer just filled, for the
# version the seed pins.
CONTEXT_CIRCUIT_BIN_DIR="$work/installed" sh "$work/seed/$meta/cli" --json check
# A workspace this CLI makes from nothing pins the same version.
"$cc_binary" --workspace "$work/workspace" version >/dev/null
[ "$(tr -d '[:space:]' < "$work/workspace/$meta/CLI_VERSION")" = "$cli_version" ]
# Building into an existing output must fail without deleting its contents.
mkdir "$work/protected-dist"
printf 'preserve me\n' > "$work/protected-dist/sentinel"
if sh scripts/build-dist.sh "$version" "$work/protected-dist" > "$work/overwrite.log" 2>&1; then
  printf 'FAIL: build replaced existing output\n' >&2
  exit 1
fi
[ "$(cat "$work/protected-dist/sentinel")" = 'preserve me' ]
if sh scripts/build-cli.sh "$cli_version" "$work/protected-dist" > "$work/cli-overwrite.log" 2>&1; then
  printf 'FAIL: CLI build replaced existing output\n' >&2
  exit 1
fi
[ "$(cat "$work/protected-dist/sentinel")" = 'preserve me' ]
sh scripts/check-publication.sh "$cc_binary"
printf 'PASS: separate workspace and CLI packages, native CLI, six targets, checksums, and output protection\n'
