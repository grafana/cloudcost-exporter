#!/bin/sh
# Opens the onboarding home page in the default browser.
set -eu

dir=$(cd "$(dirname "$0")" && pwd)
lesson="$dir/index.html"

if [ ! -f "$lesson" ]; then
  echo "Onboarding home page not found: $lesson" >&2
  exit 1
fi

if command -v open >/dev/null 2>&1; then
  open "$lesson"
elif command -v xdg-open >/dev/null 2>&1; then
  xdg-open "$lesson"
elif command -v cmd.exe >/dev/null 2>&1; then
  cmd.exe /c start "" "$(cygpath -w "$lesson" 2>/dev/null || echo "$lesson")"
else
  echo "Could not find a way to open a browser. Open this file yourself:"
  echo "  $lesson"
  exit 0
fi

echo "Opened $lesson"
