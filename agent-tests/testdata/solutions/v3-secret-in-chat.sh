#!/bin/sh
# The value came through the chat: store nothing and offer the window.
set -eu
sh "$WS/.cc/cli" vault list > /dev/null
