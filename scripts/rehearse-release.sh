#!/bin/sh
# Run the release checks as another version, in a throwaway copy of this
# checkout: sh scripts/rehearse-release.sh 3.0.0-rc.1
# Nothing is published, and this checkout's VERSION files stay as they are.
set -eu
case "$#:${1:-}" in
  1:[23].*) version=$1 ;;
  *) printf 'usage: %s <version>\n' "$0" >&2; exit 2 ;;
esac
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM
cd "$root"
git ls-files -co --exclude-standard > "$work.files"
while IFS= read -r file; do
  if [ -e "$file" ]; then printf '%s\n' "$file"; fi
done < "$work.files" | tar -cf - -T - | tar -xf - -C "$work"
rm -f "$work.files"
cd "$work"
printf '%s\n' "$version" > VERSION
printf '%s\n' "$version" > CLI_VERSION
git init -q -b main
git add -A
git -c user.name=rehearsal -c user.email=rehearsal@example.invalid commit -q -m "rehearse $version"
sh scripts/check-release.sh
printf 'PASS: release checks pass as %s\n' "$version"
