#!/bin/bash
# Checks that an image starts, serves the web UI, saves settings, cleans up after
# usbmuxd and stops when asked to.
# Usage: .github/scripts/test-image.sh <image>
# shellcheck disable=SC2016  # the container expands them
set -uo pipefail

name=atvloadly-test-$$
failed=0
settings=$(mktemp)
echo '{}' > "$settings"
# A file that is mounted on its own can't be replaced, only written.
docker run -d --name "$name" -v "$settings:/data/settings.json" "${1:?usage: test-image.sh <image>}" >/dev/null || exit 1
trap 'docker rm -f "$name" >/dev/null; rm -f "$settings"' EXIT

# in_app <what> <shell command>: runs the command in the container
in_app() {
  if docker exec "$name" sh -ec "$2"; then
    echo "ok    $1"
  else
    echo "FAIL  $1"
    failed=1
  fi
}

in_app "the server answers" '
  for i in $(seq 30); do curl -fs localhost/healthcheck >/dev/null && exit; sleep 1; done; exit 1'
in_app "the web UI and its script load" '
  script=$(curl -fsS localhost/ | grep -oE "assets/[^\"]+\.js" | head -1)
  curl -fsS -o /dev/null "localhost/${script:?no script in the page}"'
in_app "settings are saved to a mounted settings.json" '
  curl -fsS -o /dev/null -H "Content-Type: application/json" \
    -d "{\"network\": {\"http_proxy\": \"proxy.example:3128\"}}" localhost/api/settings/network
  grep -q proxy.example /data/settings.json'
in_app "restarting usbmuxd leaves no dead processes behind" '
  for i in 1 2; do timeout 30 /etc/init.d/usbmuxd restart >/dev/null 2>&1 || true; done
  sleep 1
  ! grep -H "^State:.Z" /proc/[0-9]*/status 2>/dev/null'

docker stop -t 10 "$name" >/dev/null
code=$(docker inspect --format '{{.State.ExitCode}}' "$name")
if [ "$code" = 0 ]; then
  echo "ok    docker stop ends the server"
else
  echo "FAIL  docker stop: exit code $code"
  failed=1
fi

[ "$failed" = 0 ] || docker logs --tail 50 "$name"
exit "$failed"
