#!/bin/sh
# CLI-only packages. CLI versions and publication are independent of the template.
# The default output under dist/ is clean-rebuilt each run; an explicit output
# directory must be new and is never cleaned or replaced.
set -eu
fail() { printf 'FAIL: %s\n' "$1" >&2; exit 1; }
[ "$#" -le 2 ] || fail 'usage: build-cli.sh [version-without-v] [new-output-dir]'
source_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
if [ -z "${1:-}" ]; then
  version=$(sh "$source_root/scripts/release-version.sh" cli)
else
  version=$1
fi
# A variant version X.Y.Z-<label>.N builds and installs under its own command
# name, so it never shares a PATH command with the public CLI. The binary inside
# each package keeps the public name. The same rule is in the cc-cli installers.
# Read by a Go test; keep each on one line.
reserved_labels='alpha beta rc dev test pre preview snapshot'
label_pattern='^[a-z]{1,20}$'
name=context-circuit-cli
base=${version%%-*} rest=${version#*-}
if [ "$rest" != "$version" ] && printf '%s\n' "$base" | grep -Eq '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'; then
  label=${rest%%.*} counter=${rest#*.}
  if [ "$label.$counter" = "$rest" ] && printf '%s\n' "$label" | grep -Eq "$label_pattern" &&
    printf '%s\n' "$counter" | grep -Eq '^[1-9][0-9]*$'; then
    case " $reserved_labels " in *" $label "*) ;; *) name=$label-context-circuit-cli ;; esac
  fi
fi
case "$version" in ''|v*|*[!A-Za-z0-9.+-]*|.*|-*) fail "invalid CLI version: $version" ;; esac
if [ "$#" -ge 2 ]; then
  output_dir=$2
  [ ! -e "$output_dir" ] && [ ! -L "$output_dir" ] || fail "output already exists: $output_dir"
else
  # Own subdirectory per build so a CLI rebuild never removes workspace assets.
  output_dir=$source_root/dist/cli-$version
  case "$output_dir" in ''|/|"$source_root"|"$source_root"/) fail "refusing to clean: $output_dir" ;; esac
  rm -rf "$output_dir"
fi
mkdir -p "$output_dir"
output_dir=$(CDPATH= cd -- "$output_dir" && pwd)
staging_dir=$(mktemp -d)
trap 'rm -rf "$staging_dir"' EXIT HUP INT TERM
cd "$source_root"
artifact_name="$name-v$version"
# Include the licenses for dependencies and the Go runtime in each binary asset.
# The CLI's own license ships beside them: Apache-2.0 asks a redistributor
# to pass the License on with the work, and an archive is read wherever it was
# downloaded, where nothing else says what its terms are.
# The notices are read out of the module cache, and `go list -m` reports an
# empty directory for a module the cache holds but has not extracted. A builder
# with a warm cache never sees it; one starting clean reads the empty directory
# as a missing license and blames the dependency for its own environment.
go mod download
# The project's own copyright line travels in the archive's LICENSE, so this
# file lists only third-party code. The installers accept an exact archive file
# list, and an older one refuses an archive holding a file it does not know.
notices="$staging_dir/THIRD_PARTY_NOTICES.txt"
printf 'Context Circuit third-party notices\n\n' > "$notices"
for module in filippo.io/age filippo.io/hpke github.com/goccy/go-yaml github.com/gofrs/flock golang.org/x/crypto golang.org/x/sys golang.org/x/term; do
  module_dir=$(go list -m -f '{{.Dir}}' "$module")
  [ -n "$module_dir" ] || fail "module is not extracted in the cache: $module"
  [ -f "$module_dir/LICENSE" ] || fail "missing license for $module"
  printf '\n%s\n\n' "$module" >> "$notices"
  cat "$module_dir/LICENSE" >> "$notices"
done
printf '\nGo runtime and standard library\n\n' >> "$notices"
go_root=$(go env GOROOT)
go_license="$go_root/LICENSE"
# Homebrew places the license beside libexec; official distributions use GOROOT.
[ -f "$go_license" ] || go_license="$go_root/../LICENSE"
[ -f "$go_license" ] || fail 'Go distribution license was not found'
cat "$go_license" >> "$notices"

for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
  target_os=${target%/*}
  target_arch=${target#*/}
  package_dir="$staging_dir/$target_os-$target_arch"
  mkdir "$package_dir"
  binary=context-circuit-cli
  [ "$target_os" != windows ] || binary=context-circuit-cli.exe
  CGO_ENABLED=0 GOOS=$target_os GOARCH=$target_arch go build -trimpath \
    -ldflags "-s -w -X main.version=${version#v}" -o "$package_dir/$binary" ./cmd/context-circuit
  cp release/cli/README.md "$package_dir/README.md"
  cp LICENSE "$package_dir/LICENSE"
  cp "$notices" "$package_dir/THIRD_PARTY_NOTICES.txt"
  package_name="$artifact_name-$target_os-$target_arch"
  if [ "$target_os" = windows ]; then
    (cd "$package_dir" && zip -q "$output_dir/$package_name.zip" "$binary" README.md LICENSE THIRD_PARTY_NOTICES.txt)
  else
    (cd "$package_dir" && tar -cf - "$binary" README.md LICENSE THIRD_PARTY_NOTICES.txt) | gzip -n > "$output_dir/$package_name.tar.gz"
  fi
  printf 'binary_target: %s\n' "$target"
done
(
  cd "$output_dir"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum ./*.tar.gz ./*.zip
  else
    shasum -a 256 ./*.tar.gz ./*.zip
  fi
) > "$output_dir/SHA256SUMS"
printf 'cli_version: %s\n' "$version"
printf 'cli_assets_dir: %s\n' "$output_dir"
printf 'cli_command: %s\n' "$name"
