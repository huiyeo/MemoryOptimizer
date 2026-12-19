#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "gofmt required:" >&2
  echo "$unformatted" >&2
  exit 1
fi

if grep -rnE '//\s*nolint\b' --include='*.go' .; then
  echo "forbidden nolint directive found" >&2
  exit 1
fi

mkdir -p .cache/gotmp
go vet ./...
go test -v -race -count=1 ./...

GOOS=windows GOARCH=amd64 go vet ./...
GOOS=windows GOARCH=amd64 go test -c -o .cache/gotmp/memopt_test.exe .
rm -f .cache/gotmp/memopt_test.exe
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o .cache/gotmp/MemoryOptimizer.exe .

for skill in .agents/skills/*/SKILL.md; do
  [ -f "$skill" ] || continue
  frontmatter="$(awk 'NR==1{if($0!="---") exit 1; in_fm=1; next} $0=="---"{exit 0} in_fm{print}' "$skill")" || {
    echo "missing YAML frontmatter delimiter in $skill" >&2
    exit 1
  }
  if ! printf '%s\n' "$frontmatter" | grep -qE '^name:[[:space:]]+\S'; then
    echo "missing frontmatter 'name:' in $skill" >&2
    exit 1
  fi
  if ! printf '%s\n' "$frontmatter" | grep -qE '^description:[[:space:]]+\S'; then
    echo "missing frontmatter 'description:' in $skill" >&2
    exit 1
  fi
done
