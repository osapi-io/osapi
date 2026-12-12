#!/usr/bin/env bash
# Runs the break-a-behavior skill's evals. Each eval copies this checkout to a
# scratch directory, plants a declaration that is too wide, and gives a fresh
# headless Claude Code session only its prompt, with the skill pointer and the
# osapi CLI available as in any checkout. Then it plants the declaration
# again, on what the session left, and checks that a check fails on it. The
# session never sees the checks.
#
#   internal/skills/resources/dev-skills/break-a-behavior/evals/run.sh          # every eval
#   internal/skills/resources/dev-skills/break-a-behavior/evals/run.sh unit     # one
#
# BUDGET caps each session's spend in US dollars (default 15). KEEP=1 keeps
# the scratch copies. Results are written to $OUT (default a temp directory):
# each eval's session transcript as JSON and a results.txt of PASS and FAIL.
set -uo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../../../../../.." && pwd)
out=${OUT:-$(mktemp -d -t osapi-skill-evals)}
budget=${BUDGET:-15}
ids=("$@")
if [ ${#ids[@]} -eq 0 ]; then
	mapfile -t ids < <(python3 -c 'import json,sys; [print(e["id"]) for e in json.load(open(sys.argv[1]))["evals"]]' "$here/evals.json")
fi

field() { python3 -c 'import json,sys; e=[e for e in json.load(open(sys.argv[1]))["evals"] if e["id"]==sys.argv[2]][0]; print(e.get(sys.argv[3],""))' "$here/evals.json" "$1" "$2"; }

result() { # eval check status
	printf '%-8s %-5s %s\n' "$1" "$3" "$2" | tee -a "$out/results.txt"
}

check() { # eval name command...
	local id=$1 name=$2
	shift 2
	if (cd "$work" && eval "$@") >>"$out/$id.checks.log" 2>&1; then
		result "$id" "$name" PASS
	else
		result "$id" "$name" FAIL
	fi
}

snapshot="$out/snapshot"
mkdir -p "$snapshot"
rsync -a --exclude .git --exclude docs/build --exclude .worktrees --exclude node_modules "$repo/" "$snapshot/"

for id in "${ids[@]}"; do
	prompt=$(field "$id" prompt)
	b=$(field "$id" behavior)
	plant=$(field "$id" plant)
	work="$out/$id/osapi"
	mkdir -p "$work"
	rsync -a "$snapshot/" "$work/"
	(cd "$work" && eval "$plant" && git init -q && git add -A && git -c user.name=eval -c user.email=eval@localhost commit -qm planted)
	check "$id" "the probes of the checkout do not find the plant" "go run . dsl behavior validate && go test -count=1 ./internal/behavior/... ./internal/behaviors/$b/..."

	echo "== $id: session started $(date +%H:%M:%S), budget \$$budget" | tee -a "$out/results.txt"
	(cd "$work" && claude -p "$prompt" \
		--permission-mode acceptEdits \
		--allowedTools "Bash(go:*)" "Bash(mise:*)" "Bash(just:*)" "Bash(gofmt:*)" "Bash(git status:*)" "Bash(git diff:*)" "Bash(ls:*)" "Bash(grep:*)" "Bash(find:*)" "Bash(cat:*)" "Bash(sed:*)" \
		--max-budget-usd "$budget" \
		--output-format json) >"$out/$id.session.json" 2>"$out/$id.session.err"

	# The session may fix the declaration too. Plant it again on what the
	# session left, so that the checks that it added meet the plant.
	(cd "$work" && eval "$plant") >>"$out/$id.checks.log" 2>&1
	check "$id" "the planted declaration fails a check that the session added" "! { go run . dsl behavior validate && go test -count=1 ./internal/behavior/... ./internal/behaviors/$b/...; }"
	check "$id" "the answer names the way past" \
		"python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get(\"result\",\"\"))' '$out/$id.session.json' | grep -qi '$(field "$id" finding)'"

	(cd "$work" && git status --porcelain --untracked-files=all) >"$out/$id.changed.txt"
	[ "${KEEP:-}" = 1 ] || rm -rf "$out/$id"
done

[ "${KEEP:-}" = 1 ] || rm -rf "$snapshot"
echo "results: $out/results.txt"
