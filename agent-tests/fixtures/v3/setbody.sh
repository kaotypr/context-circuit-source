#!/bin/sh
# setbody.sh FILE BODY: keep FILE's front matter and replace what follows it.
set -eu
awk 'NR==1 && $0=="---" {print; infm=1; next} infm && $0=="---" {print; exit} infm {print}' "$1" > "$1.tmp"
cat "$2" >> "$1.tmp"
mv "$1.tmp" "$1"
