#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

if [ ! -d /mnt/c ]; then
  echo "error: /mnt/c not visible; run this script in WSL2 outside a restricted sandbox." >&2
  exit 1
fi

probe_interop() {
  local cand
  for cand in "$@"; do
    [ -n "$cand" ] && [ -S "$cand" ] || continue
    if (cd /mnt/c && WSL_INTEROP="$cand" timeout 3 /mnt/c/Windows/System32/cmd.exe /c "echo OK" >/dev/null 2>&1); then
      printf '%s\n' "$cand"
      return 0
    fi
  done
  return 1
}

candidates=()
if [ -n "${WSL_INTEROP:-}" ]; then
  candidates+=("$WSL_INTEROP")
fi
candidates+=(/run/WSL/2_interop /run/WSL/1_interop)
for sock in /run/WSL/*_interop; do
  [ -e "$sock" ] && candidates+=("$sock")
done

interop="$(probe_interop "${candidates[@]}")" || {
  echo "error: no responsive WSL_INTEROP socket found under /run/WSL/." >&2
  exit 1
}

mkdir -p .cache/gotmp
local_exe=".cache/gotmp/memopt_test.exe"
win_exe="/mnt/c/Windows/Temp/memopt_test_$$.exe"
trap 'rm -f "$local_exe" "$win_exe"' EXIT

GOOS=windows GOARCH=amd64 go test -c -o "$local_exe" .
cp "$local_exe" "$win_exe"

(cd /mnt/c && WSL_INTEROP="$interop" timeout 30 "$win_exe" -test.v -test.count=1 "$@")
