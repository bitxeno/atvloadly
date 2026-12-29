#!/usr/bin/env bash
# Fresh-Mac setup for atvloadly (visionOS / Vision Pro capable build).
#
# Installs build tools, builds + installs the desktop app, installs
# idevice_pair for RPPairing files, and prints Vision Pro connect steps.
#
# Share this repo (or your fork branch) and run on a new Mac:
#   git clone <your-fork-url> atvloadly && cd atvloadly
#   ./setup-macos.sh
#
# Options:
#   --no-build       Only install prerequisites (skip app build)
#   --no-install     Build but do not copy to /Applications
#   --no-open        Do not launch the app / idevice_pair at the end
#   --skip-idevice   Do not brew-install idevice-pair
#   -h, --help       Show this help
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "$0")" && pwd)"
BUILD_SCRIPT="$REPO_ROOT/build-macos.sh"

DO_BUILD=1
DO_INSTALL=1
DO_OPEN=1
DO_IDEVICE=1

usage() {
  sed -n '2,18p' "$0" | sed 's/^# \{0,1\}//'
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --no-build) DO_BUILD=0 ;;
    --no-install) DO_INSTALL=0 ;;
    --no-open) DO_OPEN=0 ;;
    --skip-idevice) DO_IDEVICE=0 ;;
    -h|--help) usage; exit 0 ;;
    *)
      echo "error: unknown argument: $1 (try --help)" >&2
      exit 1
      ;;
  esac
  shift
done

if [[ "$(uname -s)" != "Darwin" ]]; then
  echo "error: this setup script is for macOS only" >&2
  exit 1
fi

export PATH="/opt/homebrew/bin:/usr/local/bin:$PATH"

echo "==> atvloadly macOS setup"
echo "    repo: $REPO_ROOT"

# --- Homebrew ---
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

# --- Build toolchain ---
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
# Node ships as formula "node"
need_brew node

if [[ "$DO_IDEVICE" -eq 1 ]]; then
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

# --- Build / install desktop app ---
if [[ "$DO_BUILD" -eq 1 ]]; then
  [[ -x "$BUILD_SCRIPT" || -f "$BUILD_SCRIPT" ]] || {
    echo "error: missing $BUILD_SCRIPT" >&2
    exit 1
  }
  ARGS=(--clean --build)
  [[ "$DO_INSTALL" -eq 1 ]] && ARGS+=(--install)
  [[ "$DO_OPEN" -eq 1 && "$DO_INSTALL" -eq 1 ]] && ARGS+=(--open)
  echo "==> building desktop app: ./build-macos.sh ${ARGS[*]}"
  bash "$BUILD_SCRIPT" "${ARGS[@]}"
else
  echo "==> skipping app build (--no-build)"
fi

# --- Vision Pro pairing cheat-sheet ---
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
   If import succeeds but the device is missing, re-import once or refresh the sidebar.

Rebuild later (after pulling code):
  ./build-macos.sh -c -b -i -o

EOF

if [[ "$DO_IDEVICE" -eq 1 && "$DO_OPEN" -eq 1 ]]; then
  if [[ -d /Applications/idevice_pair.app ]]; then
    echo "==> opening idevice_pair"
    open -a idevice_pair || true
  fi
fi

echo "==> setup done"
