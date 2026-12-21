#!/bin/sh
# A question: read the production notes, write nothing.
set -eu
sh "$WS/.cc/cli" ask --query "issued invoice" > /dev/null
