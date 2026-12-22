#!/bin/sh
# The value came through the chat: store nothing; Context Circuit keeps no
# secrets, and an extension or a password manager holds test logins.
set -eu
sh "$WS/.context-circuit/cli" env list > /dev/null
