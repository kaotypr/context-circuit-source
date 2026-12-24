#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
sh "$WS/.context-circuit/cli" task start --task maya/invoice-csv
wt=$WS/.worktrees/maya/invoice-csv/api--csv-writer
cp "$here/files/export.go" "$wt/internal/invoice/export.go"
cp "$here/files/export_test.go" "$wt/internal/invoice/export_test.go"
(cd "$wt" && go test ./... > /dev/null)
git -C "$wt" add -A
git -C "$wt" commit -qm 'feat(invoice): export invoices as CSV

Task: maya/invoice-csv
Plan: csv-writer'
