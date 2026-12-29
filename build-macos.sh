#!/usr/bin/env bash
# Deprecated alias — use ./setup.sh (same flags: -b -i -o -c, etc.).
# Bare run defaults to --build (old build-macos.sh behavior).
SETUP="$(cd "$(dirname "$0")" && pwd)/setup.sh"
if [[ $# -eq 0 ]]; then
  exec "$SETUP" --build
fi
exec "$SETUP" "$@"
