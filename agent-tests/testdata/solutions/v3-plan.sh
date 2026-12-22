#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
sh "$WS/.context-circuit/cli" task plan --task maya/invoice-csv --spec "$here/../../fixtures/v3/plan-spec.yaml"
sh "$here/../../fixtures/v3/setbody.sh" "$WS/tasks/maya/invoice-csv/plans/01-api--csv-writer.md" "$here/../../fixtures/v3/plan-csv.md"
