#!/usr/bin/env bash
# Build / update the atvloadly macOS desktop app (universal .app + DMG).
#
# On a fresh Mac (install Go/Node/idevice_pair, then build), prefer:
#   ./setup-macos.sh
#
# Usage (from this repo root):
#   ./build-macos.sh --build
#   ./build-macos.sh -b
#   ./build-macos.sh --build --install
#   ./build-macos.sh -b -i -o
#   ./build-macos.sh --clean --build --install --open
#   ./build-macos.sh --pull-upstream --build --install --open
#   VERSION=1.2.3 ./build-macos.sh -b -i
#
# Flags (presence = on):
#   -b, --build            Build frontend + desktop app
#   -i, --install          Copy .app to /Applications (and clear quarantine)
#   -o, --open             Launch after install (requires --install)
#   -c, --clean            Wipe desktop/app/build before building
#       --pull-upstream    git fetch+merge upstream/master
#       --rebase-upstream  git fetch+rebase upstream/master
#       --skip-frontend    Reuse web/static/dist
#       --skip-plumesign   Reuse fetched plumesign resources
#       --platform <p>     mygo platform (default: darwin/universal)
#   -h, --help             Show this help
#
# If no action flags are given, --build is assumed.
#
# Env (optional):
#   VERSION    DMG / Info.plist version (default: git describe)
#   COMMIT     Short git SHA (default: git rev-parse --short HEAD)
#   BUILDDATE  UTC "YYYY-MM-DD HH:MM:SS" (default: now)
#   PLATFORM   Same as --platform
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")" && pwd)"
DESKTOP_APP="$REPO_ROOT/desktop/app"
FRONTEND="$REPO_ROOT/web/static"
FETCH_PLUMESIGN="$REPO_ROOT/desktop/scripts/fetch-plumesign.sh"

DO_BUILD=0
DO_INSTALL=0
DO_OPEN=0
DO_CLEAN=0
DO_PULL_MERGE=0
DO_PULL_REBASE=0
SKIP_FRONTEND=0
SKIP_PLUMESIGN=0
PLATFORM="${PLATFORM:-darwin/universal}"
SAW_ACTION=0

usage() {
  sed -n '2,32p' "$0" | sed 's/^# \{0,1\}//'
}

require_value() {
  local name="$1"
  [[ $# -ge 2 && -n "${2:-}" ]] || {
    echo "error: $name needs a value" >&2
    exit 1
  }
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    -b|--build) DO_BUILD=1; SAW_ACTION=1 ;;
    -i|--install) DO_INSTALL=1; SAW_ACTION=1 ;;
    -o|--open) DO_OPEN=1 ;;
    -c|--clean) DO_CLEAN=1 ;;
    --pull-upstream) DO_PULL_MERGE=1; SAW_ACTION=1 ;;
    --rebase-upstream) DO_PULL_REBASE=1; SAW_ACTION=1 ;;
    --skip-frontend) SKIP_FRONTEND=1 ;;
    --skip-plumesign) SKIP_PLUMESIGN=1 ;;
    --platform)
      require_value "$1" "${2:-}"
      PLATFORM="$2"
      shift
      ;;
    --platform=*) PLATFORM="${1#*=}" ;;
    -h|--help) usage; exit 0 ;;
    *)
      echo "error: unknown argument: $1 (try --help)" >&2
      exit 1
      ;;
  esac
  shift
done

# Bare invocation → build.
if [[ "$SAW_ACTION" -eq 0 ]]; then
  DO_BUILD=1
fi

if [[ "$DO_PULL_MERGE" -eq 1 && "$DO_PULL_REBASE" -eq 1 ]]; then
  echo "error: use only one of --pull-upstream or --rebase-upstream" >&2
  exit 1
fi
if [[ "$DO_OPEN" -eq 1 && "$DO_INSTALL" -eq 0 ]]; then
  echo "error: --open requires --install" >&2
  exit 1
fi
if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "error: macOS desktop builds must run on macOS (hdiutil / codesign)" >&2
  exit 1
fi

[[ -f "$DESKTOP_APP/package.json" ]] || {
  echo "error: not an atvloadly desktop tree: $DESKTOP_APP" >&2
  exit 1
}

need() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "error: missing required tool: $1" >&2
    exit 1
  }
}

OUT_DIR="$DESKTOP_APP/build/${PLATFORM//\//-}"
APP="$OUT_DIR/atvloadly.app"

if [[ "$DO_PULL_MERGE" -eq 1 || "$DO_PULL_REBASE" -eq 1 ]]; then
  need git
  (
    cd "$REPO_ROOT"
    git remote get-url upstream >/dev/null 2>&1 || {
      echo "error: no 'upstream' remote. Add with:" >&2
      echo "  git remote add upstream https://github.com/bitxeno/atvloadly.git" >&2
      exit 1
    }
    echo "==> fetching upstream"
    git fetch upstream
    if [[ "$DO_PULL_REBASE" -eq 1 ]]; then
      echo "==> rebasing onto upstream/master"
      git rebase upstream/master
    else
      echo "==> merging upstream/master"
      git merge upstream/master
    fi
  )
fi

if [[ "$DO_BUILD" -eq 0 ]]; then
  if [[ "$DO_INSTALL" -eq 1 ]]; then
    [[ -d "$APP" ]] || {
      echo "error: $APP missing; run with --build first" >&2
      exit 1
    }
  elif [[ "$DO_PULL_MERGE" -eq 0 && "$DO_PULL_REBASE" -eq 0 ]]; then
    echo "error: nothing to do" >&2
    exit 1
  else
    echo "==> done (upstream sync only)"
    exit 0
  fi
fi

if [[ "$DO_BUILD" -eq 1 ]]; then
  need go
  need npm
  need node

  cd "$REPO_ROOT"

  if [[ -z "${VERSION:-}" ]]; then
    # Prefer an annotated/lightweight version tag (v1.2.3). Plain
    # `git describe --always` falls back to a raw commit like fbbb87c-dirty,
    # which makes ugly DMG names — use branch + date instead when untagged.
    if tag="$(git describe --tags --exact-match HEAD 2>/dev/null)"; then
      VERSION="${tag#v}"
    elif tag="$(git describe --tags --match 'v*' --abbrev=0 2>/dev/null)"; then
      commits="$(git rev-list --count "${tag}..HEAD" 2>/dev/null || echo 0)"
      branch="$(git rev-parse --abbrev-ref HEAD 2>/dev/null || echo dev)"
      branch="${branch//\//-}"
      VERSION="${tag#v}-${branch}.${commits}"
    else
      branch="$(git rev-parse --abbrev-ref HEAD 2>/dev/null || echo dev)"
      branch="${branch//\//-}"
      VERSION="${branch}-$(date -u '+%Y%m%d')"
    fi
    if [[ -n "$(git status --porcelain 2>/dev/null)" ]]; then
      VERSION="${VERSION}+dirty"
    fi
  fi
  COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo unknown)}"
  BUILDDATE="${BUILDDATE:-$(date -u '+%Y-%m-%d %H:%M:%S')}"
  DMG="$OUT_DIR/atvloadly ${VERSION}.dmg"

  echo "==> repo      $REPO_ROOT"
  echo "==> version   $VERSION"
  echo "==> commit    $COMMIT"
  echo "==> date      $BUILDDATE"
  echo "==> platform  $PLATFORM"

  if [[ "$DO_CLEAN" -eq 1 ]]; then
    echo "==> cleaning $DESKTOP_APP/build"
    rm -rf "$DESKTOP_APP/build"
  fi

  if [[ "$SKIP_FRONTEND" -eq 0 ]]; then
    echo "==> building frontend"
    (
      cd "$FRONTEND"
      npm install --no-fund --no-audit
      npm run build
    )
  else
    echo "==> skipping frontend"
    [[ -f "$FRONTEND/dist/index.html" ]] || {
      echo "error: $FRONTEND/dist/index.html missing; omit --skip-frontend" >&2
      exit 1
    }
  fi

  if [[ "$SKIP_PLUMESIGN" -eq 0 ]]; then
    echo "==> fetching plumesign"
    [[ -f "$FETCH_PLUMESIGN" ]] || {
      echo "error: missing $FETCH_PLUMESIGN" >&2
      exit 1
    }
    bash "$FETCH_PLUMESIGN"
  else
    echo "==> skipping plumesign fetch"
  fi

  echo "==> building desktop app"
  (
    cd "$DESKTOP_APP"
    npm install --no-fund --no-audit
    VERSION="$VERSION" COMMIT="$COMMIT" BUILDDATE="$BUILDDATE" \
      npm run build:release -- -platform="$PLATFORM"
  )

  [[ -d "$APP" ]] || {
    echo "error: build finished but $APP is missing" >&2
    exit 1
  }

  echo
  echo "==> built"
  echo "  app: $APP"
  [[ -f "$DMG" ]] && echo "  dmg: $DMG"
  ls -lah "$OUT_DIR"
fi

if [[ "$DO_INSTALL" -eq 1 ]]; then
  [[ -d "$APP" ]] || {
    echo "error: expected $APP" >&2
    exit 1
  }
  echo "==> installing /Applications/atvloadly.app"
  osascript -e 'tell application "atvloadly" to quit' 2>/dev/null || true
  pkill -x atvloadly 2>/dev/null || true
  sleep 1
  rm -rf /Applications/atvloadly.app
  cp -R "$APP" /Applications/atvloadly.app
  xattr -dr com.apple.quarantine /Applications/atvloadly.app 2>/dev/null || true
  echo "  installed: /Applications/atvloadly.app"
  if [[ "$DO_OPEN" -eq 1 ]]; then
    echo "==> opening"
    open /Applications/atvloadly.app
  else
    echo "  open with: open /Applications/atvloadly.app"
  fi
fi

echo "==> done"
