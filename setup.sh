#!/usr/bin/env bash
# One setup entrypoint for atvloadly: macOS desktop + Docker Hub publish.
#
# Fresh Mac (bootstrap tools, build, install, Vision Pro notes):
#   ./setup.sh
#
# Desktop only:
#   ./setup.sh --build --install
#   ./setup.sh -b -i -o
#   ./setup.sh --clean --build --install --open
#   ./setup.sh --pull-upstream --build --install
#
# Docker Hub (linux/amd64 + linux/arm64 → push):
#   DOCKERHUB_USER=myuser ./setup.sh --docker --push
#   ./setup.sh --docker --push --user myuser --tag v1.2.3
#   ./setup.sh --build --docker --push --user myuser   # desktop + image
#
# Flags (presence = on):
#   Mac desktop
#     -b, --build            Build frontend + desktop app
#     -i, --install          Copy .app to /Applications (clear quarantine)
#     -o, --open             Launch after install (requires --install)
#     -c, --clean            Wipe desktop/app/build before building
#         --pull-upstream    git fetch+merge upstream/master
#         --rebase-upstream  git fetch+rebase upstream/master
#         --skip-frontend    Reuse web/static/dist
#         --skip-plumesign   Reuse fetched plumesign resources
#         --platform <p>     mygo platform (default: darwin/universal)
#         --bootstrap        Install brew + go/node/idevice_pair (default when
#                            no action flags are given)
#         --no-bootstrap     Skip brew/tool install even on bare run
#         --skip-idevice     Do not brew-install idevice-pair during bootstrap
#         --no-vision-help   Skip Vision Pro pairing cheat-sheet
#
#   Docker Hub
#     -d, --docker           Build linux bins + docker image (buildx)
#     -p, --push             Push image (requires --docker + --user)
#         --user <hubuser>   Docker Hub user (or DOCKERHUB_USER)
#         --image <name>     Image name (default: atvloadly)
#         --tag <tag>        Image tag (default: latest)
#         --latest           Also tag/push :latest (when --tag is not latest)
#         --docker-platform  buildx platforms (default: linux/amd64,linux/arm64)
#
#   -h, --help               Show this help
#
# Bare invocation (no action flags) ⇒ bootstrap + build + install + open
# (fresh-Mac path). With only docker flags, macOS desktop build is skipped.
#
# Env (optional):
#   VERSION / COMMIT / BUILDDATE   injected into desktop + docker builds
#   DOCKERHUB_USER / DOCKERHUB_IMAGE / DOCKERHUB_TAG
#   PLATFORM                       same as --platform (desktop)
#   ATVLOADLY_IMAGE                printed after push for GL.iNet override
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")" && pwd)"
DESKTOP_APP="$REPO_ROOT/desktop/app"
FRONTEND="$REPO_ROOT/web/static"
FETCH_PLUMESIGN="$REPO_ROOT/desktop/scripts/fetch-plumesign.sh"
APP_NAME="atvloadly"

DO_BUILD=0
DO_INSTALL=0
DO_OPEN=0
DO_CLEAN=0
DO_PULL_MERGE=0
DO_PULL_REBASE=0
DO_BOOTSTRAP=0
DO_DOCKER=0
DO_PUSH=0
DO_LATEST=0
SKIP_FRONTEND=0
SKIP_PLUMESIGN=0
SKIP_IDEVICE=0
SKIP_VISION_HELP=0
NO_BOOTSTRAP=0
PLATFORM="${PLATFORM:-darwin/universal}"
DOCKER_PLATFORMS="${DOCKER_PLATFORMS:-linux/amd64,linux/arm64}"
DOCKERHUB_USER="${DOCKERHUB_USER:-}"
DOCKERHUB_IMAGE="${DOCKERHUB_IMAGE:-atvloadly}"
DOCKERHUB_TAG="${DOCKERHUB_TAG:-latest}"
SAW_ACTION=0

usage() {
  sed -n '2,52p' "$0" | sed 's/^# \{0,1\}//'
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
    --bootstrap) DO_BOOTSTRAP=1; SAW_ACTION=1 ;;
    --no-bootstrap) NO_BOOTSTRAP=1 ;;
    --skip-idevice) SKIP_IDEVICE=1 ;;
    --no-vision-help) SKIP_VISION_HELP=1 ;;
    -d|--docker) DO_DOCKER=1; SAW_ACTION=1 ;;
    -p|--push) DO_PUSH=1; SAW_ACTION=1 ;;
    --latest) DO_LATEST=1 ;;
    --user)
      require_value "$1" "${2:-}"
      DOCKERHUB_USER="$2"
      shift
      ;;
    --user=*) DOCKERHUB_USER="${1#*=}" ;;
    --image)
      require_value "$1" "${2:-}"
      DOCKERHUB_IMAGE="$2"
      shift
      ;;
    --image=*) DOCKERHUB_IMAGE="${1#*=}" ;;
    --tag)
      require_value "$1" "${2:-}"
      DOCKERHUB_TAG="$2"
      shift
      ;;
    --tag=*) DOCKERHUB_TAG="${1#*=}" ;;
    --platform)
      require_value "$1" "${2:-}"
      PLATFORM="$2"
      shift
      ;;
    --platform=*) PLATFORM="${1#*=}" ;;
    --docker-platform)
      require_value "$1" "${2:-}"
      DOCKER_PLATFORMS="$2"
      shift
      ;;
    --docker-platform=*) DOCKER_PLATFORMS="${1#*=}" ;;
    -h|--help) usage; exit 0 ;;
    *)
      echo "error: unknown argument: $1 (try --help)" >&2
      exit 1
      ;;
  esac
  shift
done

# Bare run → fresh-Mac path (bootstrap + desktop build/install/open).
if [[ "$SAW_ACTION" -eq 0 ]]; then
  DO_BOOTSTRAP=1
  DO_BUILD=1
  DO_INSTALL=1
  DO_OPEN=1
fi

if [[ "$NO_BOOTSTRAP" -eq 1 ]]; then
  DO_BOOTSTRAP=0
fi

if [[ "$DO_PUSH" -eq 1 && "$DO_DOCKER" -eq 0 ]]; then
  echo "error: --push requires --docker" >&2
  exit 1
fi
if [[ "$DO_PULL_MERGE" -eq 1 && "$DO_PULL_REBASE" -eq 1 ]]; then
  echo "error: use only one of --pull-upstream or --rebase-upstream" >&2
  exit 1
fi
if [[ "$DO_OPEN" -eq 1 && "$DO_INSTALL" -eq 0 ]]; then
  echo "error: --open requires --install" >&2
  exit 1
fi

need() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "error: missing required tool: $1" >&2
    exit 1
  }
}

resolve_version() {
  if [[ -n "${VERSION:-}" ]]; then
    return 0
  fi
  cd "$REPO_ROOT"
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
}

ensure_frontend() {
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
}

# --- bootstrap (brew / tools) ---
if [[ "$DO_BOOTSTRAP" -eq 1 ]]; then
  if [[ "$(uname -s)" != "Darwin" ]]; then
    echo "error: --bootstrap is macOS-only" >&2
    exit 1
  fi
  export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"
  echo "==> atvloadly bootstrap"
  echo "    repo: $REPO_ROOT"

  if ! command -v brew >/dev/null 2>&1; then
    echo "==> installing Homebrew"
    /bin/bash -c "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)"
    if [[ -x /opt/homebrew/bin/brew ]]; then
      eval "$(/opt/homebrew/bin/brew shellenv)"
    elif [[ -x /usr/local/bin/brew ]]; then
      eval "$(/usr/local/bin/brew shellenv)"
    fi
  fi
  command -v brew >/dev/null 2>&1 || {
    echo "error: brew not found after install; open a new terminal and re-run" >&2
    exit 1
  }

  need_brew() {
    local pkg="$1"
    if brew list --formula "$pkg" >/dev/null 2>&1 || brew list --cask "$pkg" >/dev/null 2>&1; then
      echo "    keep  $pkg"
    else
      echo "    brew install $pkg"
      brew install "$pkg"
    fi
  }

  echo "==> ensuring build tools"
  need_brew go
  need_brew node

  if [[ "$SKIP_IDEVICE" -eq 0 ]]; then
    echo "==> ensuring idevice_pair (RPPairing GUI)"
    if brew list --cask idevice-pair >/dev/null 2>&1; then
      echo "    keep  idevice-pair"
    else
      brew install --cask idevice-pair
    fi
  fi

  go version
  node -v
  npm -v
fi

# --- upstream sync ---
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

OUT_DIR="$DESKTOP_APP/build/${PLATFORM//\//-}"
APP="$OUT_DIR/atvloadly.app"

# --- macOS desktop build ---
if [[ "$DO_BUILD" -eq 1 ]]; then
  if [[ "$(uname -s)" != "Darwin" ]]; then
    echo "error: macOS desktop builds must run on macOS (hdiutil / codesign)" >&2
    exit 1
  fi
  [[ -f "$DESKTOP_APP/package.json" ]] || {
    echo "error: not an atvloadly desktop tree: $DESKTOP_APP" >&2
    exit 1
  }
  need go
  need npm
  need node

  resolve_version
  COMMIT="${COMMIT:-$(git -C "$REPO_ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)}"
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

  ensure_frontend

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
elif [[ "$DO_INSTALL" -eq 1 ]]; then
  [[ -d "$APP" ]] || {
    echo "error: $APP missing; run with --build first" >&2
    exit 1
  }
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

# --- Docker image ---
if [[ "$DO_DOCKER" -eq 1 ]]; then
  need go
  need npm
  need node
  need docker
  if ! docker info >/dev/null 2>&1; then
    echo "error: cannot talk to Docker daemon (is Docker Desktop running?)" >&2
    exit 1
  fi

  resolve_version
  COMMIT="${COMMIT:-$(git -C "$REPO_ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)}"
  # Dockerfile / Go -X often prefer compact UTC timestamps
  DOCKER_BUILDDATE="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
  BUILDDATE="${BUILDDATE:-$(date -u '+%Y-%m-%d %H:%M:%S')}"

  # Frontend once if desktop build did not already run it this invocation.
  if [[ "$DO_BUILD" -eq 0 ]]; then
    ensure_frontend
  fi

  echo "==> compiling linux binaries (amd64 + arm64)"
  mkdir -p "$REPO_ROOT/build"
  REPO_IMPORT="$(awk '/^module / {print $2; exit}' "$REPO_ROOT/go.mod")"
  [[ -n "$REPO_IMPORT" ]] || REPO_IMPORT="github.com/bitxeno/atvloadly"
  LDFLAGS="-w -s -X ${REPO_IMPORT}/internal/app/build.Version=${VERSION} -X ${REPO_IMPORT}/internal/app/build.BuildDate=${DOCKER_BUILDDATE} -X ${REPO_IMPORT}/internal/app/build.Commit=${COMMIT} -X ${REPO_IMPORT}/internal/app/build.Mode=production"
  (
    cd "$REPO_ROOT"
    for arch in amd64 arm64; do
      echo "    GOARCH=$arch"
      CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -ldflags "$LDFLAGS" \
        -o "build/${APP_NAME}-linux-${arch}" .
    done
  )

  if [[ "$DO_PUSH" -eq 1 && -z "$DOCKERHUB_USER" ]]; then
    # Reusable default: GitHub origin owner (often matches Docker Hub).
    origin_url="$(git -C "$REPO_ROOT" remote get-url origin 2>/dev/null || true)"
    if [[ "$origin_url" =~ github.com[:/]([^/]+)/ ]]; then
      DOCKERHUB_USER="${BASH_REMATCH[1]}"
      echo "==> DOCKERHUB_USER defaulted from origin: $DOCKERHUB_USER"
    fi
  fi
  if [[ "$DO_PUSH" -eq 1 ]]; then
    [[ -n "$DOCKERHUB_USER" ]] || {
      echo "error: --push needs --user <hubuser> or DOCKERHUB_USER" >&2
      exit 1
    }
  fi

  if [[ -n "$DOCKERHUB_USER" ]]; then
    FULL_IMAGE="${DOCKERHUB_USER}/${DOCKERHUB_IMAGE}:${DOCKERHUB_TAG}"
  else
    FULL_IMAGE="${DOCKERHUB_IMAGE}:${DOCKERHUB_TAG}"
  fi

  TAG_ARGS=(-t "$FULL_IMAGE")
  if [[ "$DO_LATEST" -eq 1 ]]; then
    if [[ -n "$DOCKERHUB_USER" ]]; then
      TAG_ARGS+=(-t "${DOCKERHUB_USER}/${DOCKERHUB_IMAGE}:latest")
    else
      TAG_ARGS+=(-t "${DOCKERHUB_IMAGE}:latest")
    fi
  fi

  echo "==> docker buildx (${DOCKER_PLATFORMS})"
  echo "    image: $FULL_IMAGE"

  BUILDX_ARGS=(
    buildx build
    --platform "$DOCKER_PLATFORMS"
    --build-arg "APP_NAME=${APP_NAME}"
    --build-arg "VERSION=${VERSION}"
    --build-arg "BUILDDATE=${DOCKER_BUILDDATE}"
    --build-arg "COMMIT=${COMMIT}"
    "${TAG_ARGS[@]}"
  )

  if [[ "$DO_PUSH" -eq 1 ]]; then
    echo "==> docker login required for Hub push (skip if already logged in)"
    BUILDX_ARGS+=(--push)
  else
    # Multi-arch cannot --load into the local daemon; require --push for that,
    # or pass a single --docker-platform for a local --load smoke build.
    if [[ "$DOCKER_PLATFORMS" == *","* ]]; then
      echo "error: multi-arch docker build needs --push (or pass a single --docker-platform for --load)" >&2
      exit 1
    fi
    BUILDX_ARGS+=(--load)
  fi

  (
    cd "$REPO_ROOT"
    docker "${BUILDX_ARGS[@]}" .
  )

  if [[ "$DO_PUSH" -eq 1 ]]; then
    ATV_IMAGE="${DOCKERHUB_USER}/${DOCKERHUB_IMAGE}:${DOCKERHUB_TAG}"
    echo
    echo "==> pushed $ATV_IMAGE"
    echo "    GL.iNet redeploy:"
    echo "      ATVLOADLY_IMAGE=${ATV_IMAGE}  # already supported by gli-init-script.sh"
  else
    echo "==> docker image built (not pushed)"
  fi
fi

# --- Vision Pro notes (bootstrap / desktop path) ---
if [[ "$SKIP_VISION_HELP" -eq 0 && ( "$DO_BOOTSTRAP" -eq 1 || "$DO_BUILD" -eq 1 ) ]]; then
  cat <<'EOF'

==> Vision Pro (RPPairing) — do this once per Mac

1. Same Wi-Fi as the Mac. Vision Pro unlocked. Developer Mode ON
   (Settings → Privacy & Security → Developer Mode).

2. Pair with Xcode once if needed:
   Vision Pro: Settings → General → Remote Devices
   Mac: Xcode → Window → Devices and Simulators → Pair

3. Create an RPPairing file:
   open -a idevice_pair
   - Select Apple Vision Pro
   - Remote pairing → Create (enable wireless debugging if offered)
   - Save to file…  (e.g. ~/Documents/VisionProPairingFile.plist)

4. In atvloadly → Add New Device → iPhone / Vision:
   - Enter the Vision Pro LAN IP (or pick it after Refresh)
   - Upload the pairing plist
   - Start Connecting

Rebuild later:
  ./setup.sh -c -b -i -o

Docker Hub (GL.iNet):
  DOCKERHUB_USER=myuser ./setup.sh --docker --push
  ATVLOADLY_IMAGE=myuser/atvloadly:latest   # on the router

EOF
fi

if [[ "$DO_BOOTSTRAP" -eq 1 && "$SKIP_IDEVICE" -eq 0 && "$DO_OPEN" -eq 1 ]]; then
  if [[ -d /Applications/idevice_pair.app ]]; then
    echo "==> opening idevice_pair"
    open -a idevice_pair || true
  fi
fi

# Nothing selected after all the gating above (e.g. only --clean)
if [[ "$DO_BOOTSTRAP" -eq 0 && "$DO_BUILD" -eq 0 && "$DO_INSTALL" -eq 0 && "$DO_DOCKER" -eq 0 && "$DO_PULL_MERGE" -eq 0 && "$DO_PULL_REBASE" -eq 0 ]]; then
  echo "error: nothing to do (try --help)" >&2
  exit 1
fi

echo "==> done"
