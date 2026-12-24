#!/bin/sh
# A question: read the production notes, write nothing.
set -eu
sh "$WS/.context-circuit/cli" ask --query "issued invoice" > /dev/null
