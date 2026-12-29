#!/usr/bin/env bash
# Deprecated alias — use ./setup.sh (bare run = bootstrap + build + install).
exec "$(cd "$(dirname "$0")" && pwd)/setup.sh" "$@"
