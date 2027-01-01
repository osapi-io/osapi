#!/usr/bin/env bash
# The jobs that a pull request needs, from the paths that it changes. Each
# command reads the paths, one on each line:
#
#   kinds     print go=true when a path can change the result of a Go job of
#             go.yml, and docs=true when a path can change the build of the
#             site, each on its own line, for $GITHUB_OUTPUT
#   selftest  check the patterns against the paths of its table
#
# runs.txt and go-int.yml are files that TestCoverageTestSuite reads. The site
# reads the OpenAPI spec of the controller for its API pages.
set -euo pipefail

kinds() {
  local go=false docs=false f
  while read -r f; do
    case "$f" in
      *.go | go.mod | */go.mod | go.sum | */go.sum | .golangci.yml | \
        .coverignore | justfile | .mise.toml | ui/* | gen/api.yaml | \
        */gen/api.yaml | internal/controller/api/*.yaml | cfg.yaml | \
        docs/package.json | docs/bun.lock | \
        test/integration/runs.txt | .github/workflows/go-int.yml | \
        .github/workflows/go.yml | .github/actions/* | .github/scripts/changes.sh)
        go=true ;;
    esac
    case "$f" in
      docs/* | internal/controller/api/gen/api.yaml | justfile | .mise.toml | \
        .github/workflows/lint.yml | .github/scripts/changes.sh)
        docs=true ;;
    esac
  done
  echo "go=$go"
  echo "docs=$docs"
}

selftest() {
  local rc=0 paths want got
  while IFS='|' read -r paths want; do
    got=$(tr ' ' '\n' <<< "$paths" | kinds | xargs)
    if [ "$got" != "$want" ]; then
      echo "changes.sh: $paths gives $got, not $want" >&2
      rc=1
    fi
  done <<'EOF'
internal/agent/agent.go|go=true docs=false
go.sum|go=true docs=false
ui/src/App.tsx|go=true docs=false
.github/actions/setup/action.yml|go=true docs=false
docs/docs/sidebar/intro.md|go=false docs=true
docs/bun.lock|go=true docs=true
internal/controller/api/gen/api.yaml|go=true docs=true
justfile|go=true docs=true
.github/scripts/changes.sh|go=true docs=true
.github/workflows/lint.yml|go=false docs=true
README.md CONTRIBUTING.md|go=false docs=false
.github/workflows/release.yml|go=false docs=false
README.md internal/cli/ui.go|go=true docs=false
EOF
  return "$rc"
}

case "${1:-}" in
  kinds) kinds ;;
  selftest) selftest ;;
  *)
    echo "usage: $0 kinds|selftest" >&2
    exit 2
    ;;
esac
