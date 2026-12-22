#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
sh "$WS/.context-circuit/cli" task new --task maya/invoice-csv --title 'Invoice CSV export'
sh "$here/../../fixtures/v3/setbody.sh" "$WS/tasks/maya/invoice-csv/intent.md" "$here/../../fixtures/v3/intent-csv.md"
