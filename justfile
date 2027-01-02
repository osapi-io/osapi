set allow-duplicate-variables

# Optional modules: mod? allows `just fetch` to work before .just/remote/ exists.
# Recipes below use `just` subcommands instead of dependency syntax because just
# validates dependencies at parse time, which would fail when modules aren't loaded.
# The React application lives in ui/, not at the repository root, so the react
# module's default of "." is reassigned above the import.

react_dir := "ui"

# The skills, the ones `osapi skill install` installs and the ones in .claude/, are
# written by hand, so md formats them. The shared recipe keeps their YAML
# frontmatter.

md_agent_exclude := ""

import? '.just/remote/go.just'

import? '.just/remote/docusaurus.just'
import? '.just/remote/md.just'
import? '.just/remote/just.just'

import? '.just/remote/react.just'

# test/integration is the integration suite: it tests the whole system and
# has no production file of its own, so go-test-name-check skips it. The
# scale test of the job consumers and the trigger eval of the skills have no
# production file of their own either.
go_test_name_skip := "test/integration internal/agent/scale_public_test.go internal/skills/eval/claude_public_test.go"

# --- Fetch ---

# List the recipes
default:
    @just --list

# Fetch shared justfiles from osapi-justfiles
#
# It fetches ref from github.com: by default the commit of osapi-justfiles that
# this repository pins, which CI, the release and each checkout run. Move the
# pin to a new commit in its own pull request. just fetch main takes the latest
# commit of main, to try it. The raw URL of a branch is cached for five minutes, so
# a run just after a merge got the old modules and said nothing
# (osapi-io/osapi-justfiles#108). raw.githubusercontent.com also answered 503
# for more than a minute on 25 December 2026. A fetch has neither problem. The
# commit goes to .just/remote/VERSION, so a build records what it used.
fetch ref="80fac14e96698e4de5be953d035c65aa0ff88563":
    #!/usr/bin/env bash
    set -euo pipefail
    src=$(mktemp -d)
    trap 'rm -rf "$src"' EXIT
    ref={{ quote(ref) }}
    git -C "$src" init -q
    for try in 1 2 3; do
        git -C "$src" fetch -q --depth 1 https://github.com/osapi-io/osapi-justfiles "$ref" && break
        [ "$try" = 3 ] && exit 1
        sleep 10
    done
    git -C "$src" checkout -q FETCH_HEAD
    sha=$(git -C "$src" rev-parse HEAD)
    mkdir -p .just/remote
    for module in go docusaurus md just react; do
        cp "$src/$module/$module.just" .just/remote/
    done
    echo "$sha" > .just/remote/VERSION
    echo "osapi-justfiles $sha"

# --- Top-level orchestration ---

# Install all dependencies
deps:
    just go-deps
    just docs-deps
    just react-deps

# Build production binary (includes embedded UI)
build:
    just react-build
    go build -o osapi .

# Run all tests
#
# docs-fmt-check belongs here, not only in CI. A change merged from a
# security advisory's private fork runs no Actions at all, so this recipe is
# the only pre-merge gate those fixes get. Three of them left five pages
# unformatted and broke Docusaurus Lint on main in September 2026.
#
# md-fmt-check runs here, not in go_slow_checks: CI checks markdown in its own
# workflow, and the Go check jobs have no uv. Without it, a page that is not
# formatted passed the local gate (osapi-io/gohai#790).
test: linux-tune
    just react-build
    just go-test
    just md-fmt-check

# Measure the job consumers of simulated agents on one NATS server
#
# It runs the number of agents that the agents argument gives, with the
# consumer code of the agent, against one NATS server in the test process,
# with no lab. It logs the consumers of the stream, the heap and the
# goroutines of the process and of the NATS server, and the latency of a job
# to one host, to _any and to _all. Then it sends the number of jobs that the
# jobs argument gives to _all, and logs the size of the job store, the heap of
# the NATS server, and the latency and the CPU of the reads of the store that
# the API makes: the timeline, the job list and health status. -readcpu
# <file> in args writes the CPU profile of the reads. The test has the build
# tag scale, so CI does not run it.
scale-test agents="1000" jobs="100" *args="":
    go test -tags scale -count=1 -v -timeout 60m -run TestScalePublicTestSuite ./internal/agent/ -args -agents {{ agents }} -jobs {{ jobs }} {{ args }}

# Measure if the description of each skill loads it, through claude -p
#
# It installs the skills of the build in a temporary directory, as osapi
# skill install --tool claude does. It runs each prompt of
# internal/skills/eval/prompts.yaml in one claude -p session there, with
# only the Skill tool, no settings file of the user and no MCP server. It
# reports each prompt with the skills that loaded, the pass rate of each
# skill and the cost. Each session is a call of a model that the person pays
# for, and its result can change between two runs: CI never runs it, and
# the test has the build tag trigger. -budget is the most that one session
# can cost, in US dollars, and -model is the model of the sessions, such as
# `just skill-trigger-eval -model opus -budget 0.50`.
skill-trigger-eval *args="":
    go test -tags trigger -count=1 -v -timeout 60m -run TestClaudePublicTestSuite ./internal/skills/eval/ -args {{ args }}

# Run one run of the integration suite, such as `just int-run deployment`
#
# test/integration/runs.txt has each run: the switches that the recipe exports,
# and the flags of go test that it adds to GOFLAGS. The Go Integration workflow
# and just int of osapi-lab run the suite only through this recipe. The caller
# gives where the suite runs, as that file tells.
int-run run:
    #!/usr/bin/env bash
    set -euo pipefail
    set -f
    runs=test/integration/runs.txt
    if ! awk -v run='{{ run }}' '$1 == run { found = 1 } END { exit !found }' "$runs"; then
        echo "$runs has no run {{ run }}" >&2
        exit 1
    fi
    if awk -v run='{{ run }}' '$1 == run && $2 == "script" { found = 1 } END { exit !found }' "$runs"; then
        echo "{{ run }} is a run of a script, which its job of go-int.yml runs, not of the suite" >&2
        exit 1
    fi
    for word in $(awk -v run='{{ run }}' '$1 == run { for (i = 4; i <= NF; i++) print $i }' "$runs"); do
        case "$word" in
            OSAPI_INTEGRATION_*=*) export "$word" ;;
            *) GOFLAGS="${GOFLAGS:-} $word" ;;
        esac
    done
    export GOFLAGS="${GOFLAGS:-}"
    just go-unit-int

# The checks of this repository, after the shared checks of the go module
# (go_shared_quick_checks, go_shared_slow_checks). The shared go-test runs
# both, so a check that the go module adds later runs here too. In CI the
# quick checks share the generated job; .github/workflows/go.yml names each
# slow check, and its generated job fails when a slow check is not in the
# workflow.
go_extra_quick_checks := "just-fmt-check docs-fmt-check react-fmt-check react-lint react-typecheck react-unit react-generate-check go-pkg-check test-shape-check hidden-default-check example-address-check md-link-check prose-check"
go_extra_slow_checks := "behavior-gen-check go-generate-check docs-gen-check cli-docs-gen-check behavior-scaffold-check migration-scaffold-check endpoint-scaffold-check command-scaffold-check reconciler-scaffold-check extension-generate-check behavior-cover-check examples-check spec-client-check sdk-gen-check"
# Four unit shards, the unit matrix of .github/workflows/go.yml. A shard of a
# pull request takes the result of each package that the change cannot reach
# from its build cache, so it runs few packages. About 133000 lines of test
# code give more than four shards of the shared 20000 lines, so the maximum
# sets the number.
go_shard_max := "4"

# Write the file of the next migration of osapi, and its test
#
# A migration moves a state of a host from where one build keeps it to where
# the next build keeps it (ADR 0068). The next number is higher than each
# number of a migration and of a retired migration of
# internal/behaviors/install/migrations. The release is the minor after the
# last tag. Write the move, its units and its files in the new file, then run
# go test ./internal/behaviors/install/migrations/.
migration-new name:
    #!/usr/bin/env bash
    set -euo pipefail
    dir=internal/behaviors/install/migrations
    if ! [[ "{{ name }}" =~ ^[a-z][a-z0-9-]*$ ]]; then
        echo "the name is lower case letters, digits and hyphens, with no dot" >&2
        exit 1
    fi
    last=$( { ls "$dir" | sed -nE 's/^([0-9]{4})_.*\.go$/\1/p'
        grep -hoE 'migration\.Retire\([0-9]+' "$dir"/*.go | grep -oE '[0-9]+$' || true; } |
        sed -E 's/^0+//' | sort -n | tail -1)
    n=$(( ${last:-0} + 1 ))
    snake=$(echo "{{ name }}" | tr - _)
    file=$(printf '%s/%04d_%s' "$dir" "$n" "$snake")
    tag=$(git describe --tags --abbrev=0 2>/dev/null || echo v0.0.0)
    since=$(echo "$tag" | awk -F. '{printf "%s.%d.0", $1, $2 + 1}')
    head -n 19 "$dir/migrations.go" > "$file.go"
    cat >> "$file.go" <<GO

    package migrations

    import "github.com/osapi-io/osapi/pkg/sdk/extension/migration"

    // plan$n and apply$n move the file of the state of {{ name }}.
    var plan$n, apply$n = migration.Move(migration.File{
    	From: "/var/lib/osapi/{{ name }}.old", To: "/var/lib/osapi/{{ name }}/state",
    	Owner: "osapi-controller", Group: "osapi-controller", Mode: 0o600,
    })

    // Migration$n moves the state of {{ name }}.
    var Migration$n = migration.Register(migration.Define(
    	$n, "{{ name }}", "$since",
    	"Move the state of {{ name }} to its own directory",
    	plan$n, apply$n,
    	migration.Stops("osapi-controller"),
    	migration.Reads("/var/lib/osapi/{{ name }}.old"),
    	migration.Writes("/var/lib/osapi/{{ name }}/*"),
    ))
    GO
    head -n 19 "$dir/migrations.go" > "${file}_test.go"
    cat >> "${file}_test.go" <<GO

    package migrations_test

    import (
    	"testing"

    	"github.com/avfs/avfs"
    	"github.com/avfs/avfs/vfs/memfs"
    	"github.com/stretchr/testify/suite"

    	"github.com/osapi-io/osapi/internal/behaviors/install/migrations"
    	"github.com/osapi-io/osapi/pkg/sdk/extension/migration"
    	"github.com/osapi-io/osapi/pkg/sdk/extension/migration/migrationtest"
    )

    type Migration${n}PublicTestSuite struct {
    	suite.Suite
    }

    func TestMigration${n}PublicTestSuite(t *testing.T) {
    	suite.Run(t, new(Migration${n}PublicTestSuite))
    }

    func (s *Migration${n}PublicTestSuite) TestMigration() {
    	tests := []struct {
    		name  string
    		files map[string]string
    		want  int
    	}{
    		{name: "when the host has no state, it changes nothing"},
    		{
    			name:  "when the host has the old state, it moves it, and a second run changes nothing",
    			files: map[string]string{"/var/lib/osapi/{{ name }}.old": "state"},
    			want:  1,
    		},
    	}

    	for _, tt := range tests {
    		s.Run(tt.name, func() {
    			vfs := memfs.New()
    			_, err := vfs.Idm().GroupAdd("osapi-controller")
    			s.Require().NoError(err)
    			_, err = vfs.Idm().UserAdd("osapi-controller", "osapi-controller")
    			s.Require().NoError(err)
    			s.Require().NoError(vfs.MkdirAll("/var/lib/osapi", 0o755))
    			for path, body := range tt.files {
    				s.Require().NoError(avfs.WriteFile(vfs, path, []byte(body), 0o600))
    			}
    			plan, _ := migrationtest.Run(s.T(), migrations.Migration$n, migration.Host{FS: vfs})
    			s.Len(plan, tt.want)
    		})
    	}
    }
    GO
    sed -i.bak 's/^    //' "$file.go" "${file}_test.go" && rm -f "$file.go.bak" "${file}_test.go.bak"
    echo "$file.go"

# Fail when a migration that just migration-new writes does not pass its tests
#
# As behavior-scaffold-check does for behaviors: the recipe writes a migration
# in a copy of the checkout, and runs the tests of the migrations and the
# check of osapi dsl migration validate. The checkout itself does not change.
migration-scaffold-check:
    #!/usr/bin/env bash
    set -euo pipefail
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    rsync -a --exclude .worktrees --exclude node_modules \
        --exclude /dist --exclude /examples --exclude /docs/build ./ "$tmp/"
    cd "$tmp"
    just migration-new scaffold-check >/dev/null
    go test -count=1 ./internal/behaviors/install/migrations/
    go run . dsl migration validate >"$tmp/validate.out" || { cat "$tmp/validate.out"; exit 1; }

# Fail when a behavior that osapi dsl behavior create writes does not pass its tests
#
# The scaffold must keep up with the checks of behaviortest, as each behavior
# must. The recipe writes a behavior in a copy of the checkout, generates it,
# and runs its tests. The checkout itself does not change.
#
# It also writes a behavior that requires managedfile. That behavior passes
# each test but one: its examples fail the rule used until the author writes
# a call to managedfile, and the message of the rule says so.
behavior-scaffold-check:
    #!/usr/bin/env bash
    set -euo pipefail
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    rsync -a --exclude .git --exclude .worktrees --exclude node_modules \
        --exclude /dist --exclude /examples --exclude /docs/build ./ "$tmp/"
    cd "$tmp"
    go run . dsl behavior create --name scaffoldcheck --description "A scaffold check" >/dev/null
    go run . dsl behavior create --name scaffoldchain --description "A scaffold check" \
        --requires managedfile >/dev/null
    go generate ./internal/behaviors/scaffoldcheck/mocks \
        ./internal/behaviors/scaffoldchain/mocks ./internal/behaviors/all
    go test -count=1 ./internal/behaviors/scaffoldcheck/...
    examples='TestBehaviorPublicTestSuite/TestBehavior'
    go test -count=1 -skip "$examples" ./internal/behaviors/scaffoldchain/...
    if out=$(go test -count=1 -run "$examples" ./internal/behaviors/scaffoldchain 2>&1); then
        echo "scaffoldchain: its examples pass with no call to managedfile" >&2
        exit 1
    fi
    if ! grep -q "scaffoldchain requires managedfile, and no example calls it" <<<"$out"; then
        echo "$out" >&2
        exit 1
    fi

# Fail when a group that osapi dsl endpoint create writes does not pass
# its tests
#
# As behavior-scaffold-check does for behaviors: the recipe writes a group in
# a copy of the checkout, generates it, and runs its tests and the
# controller's, which mount its routes. The checkout itself does not change.
endpoint-scaffold-check:
    #!/usr/bin/env bash
    set -euo pipefail
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    rsync -a --exclude .git --exclude .worktrees --exclude node_modules \
        --exclude /dist --exclude /examples --exclude /docs/build ./ "$tmp/"
    cd "$tmp"
    go run . dsl endpoint create --name scaffoldcheck --description "A scaffold check" >/dev/null
    go generate ./internal/controller/endpoints/all
    go run . dsl endpoint validate >"$tmp/validate.out" || { cat "$tmp/validate.out"; exit 1; }
    go test -count=1 ./internal/controller/endpoints/scaffoldcheck/... ./internal/controller/endpoints/all/ ./internal/controller/

# Fail when a group that osapi dsl command create writes does not pass its tests
#
# As endpoint-scaffold-check does for endpoint groups: the recipe writes a
# local group in a copy of the checkout, generates it, and runs its tests,
# the tests of every local group and the tests of cmd/, which hold each
# command to the CLI's rules. The checkout itself does not change.
command-scaffold-check:
    #!/usr/bin/env bash
    set -euo pipefail
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    rsync -a --exclude .git --exclude .worktrees --exclude node_modules \
        --exclude /dist --exclude /examples --exclude /docs/build ./ "$tmp/"
    cd "$tmp"
    go run . dsl command create --name scaffoldcheck --description "A scaffold check" --under controller >/dev/null
    go generate ./internal/cli/commands/all
    go run . dsl command validate >"$tmp/validate.out" || { cat "$tmp/validate.out"; exit 1; }
    # The scaffold is not a command that a user runs, so no skill teaches it.
    go test -count=1 -skip TestRootTestSuite/TestSkillsTeachEachGroup \
        ./internal/cli/commands/scaffoldcheck/... ./internal/cli/commands/all/ ./cmd/

# Fail when a reconciler that osapi dsl reconciler create writes does not pass its tests
#
# As endpoint-scaffold-check does for endpoint groups: the recipe writes a
# reconciler in a copy of the checkout, and runs its tests, the tests of
# every reconciler and the tests of the controller, which starts them. The
# checkout itself does not change.
reconciler-scaffold-check:
    #!/usr/bin/env bash
    set -euo pipefail
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    rsync -a --exclude .git --exclude .worktrees --exclude node_modules \
        --exclude /dist --exclude /examples --exclude /docs/build ./ "$tmp/"
    cd "$tmp"
    go run . dsl reconciler create --name scaffoldcheck --description "A scaffold check." >/dev/null
    go run . dsl reconciler validate >"$tmp/validate.out" || { cat "$tmp/validate.out"; exit 1; }
    go test -count=1 ./internal/reconcilers/... ./internal/controller/

# Fail when an extension module that osapi extension generate writes into,
# or that osapi extension create writes, does not pass its tests, or does not
# build with osapi xbuild
#
# As the scaffold checks do for osapi: the recipe copies the module of
# internal/cli/commands/extensioncmd/testdata/acme to a temporary
# directory, with osapi replaced by this checkout. It runs the generators
# there with go tool osapi, as an author does, and checks that it wrote only
# the gen directory of each part. Then it runs the tests of the module. It
# writes a module of each kind of osapi with osapi extension create, and
# generates and tests each. Then it builds the modules with osapi xbuild,
# and validates the parts in the binary. The checkout itself does not
# change.
extension-generate-check:
    #!/usr/bin/env bash
    set -euo pipefail
    root=$PWD
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    cp -R internal/cli/commands/extensioncmd/testdata/acme "$tmp/acme"
    cd "$tmp/acme"
    go mod edit -replace "github.com/osapi-io/osapi=$root"
    # The module imports its gen packages, which do not exist yet.
    go mod tidy -e >/dev/null 2>&1
    sums() { find . -type f ! -name go.mod ! -name go.sum -exec shasum {} + | LC_ALL=C sort -k2; }
    before=$(sums)
    go tool osapi extension generate >"$tmp/generate.out"
    # The parts of each kind, the reconciler, the sink type, the vault type
    # and the migration too, which have no generated code.
    for part in 'behavior +acme.hello' 'endpoint +acme.greet' 'reconciler +acme.tick' 'sink +acme.relay' 'vault +acme.store' 'migration +acme.move-store'; do
        grep -qE "^ +$part\$" "$tmp/generate.out" || { cat "$tmp/generate.out"; exit 1; }
    done
    # The generated code of a part is in its gen directory, as a built-in's
    # is, and the typed steps of the behaviors are in gen/step. The run
    # changes, adds or removes no other file.
    changed=$(diff <(echo "$before") <(sums) | grep '^[<>]' | awk '{print $3}' | LC_ALL=C sort -u || true)
    want='./gen/step/step.go
    ./greet/gen/api.go
    ./greet/gen/api.yaml
    ./greet/gen/cli.go
    ./greet/gen/decode.go
    ./hello/gen/api.go
    ./hello/gen/api.yaml
    ./hello/gen/api_public_test.go
    ./hello/gen/cli.go
    ./hello/gen/cli_public_test.go
    ./hello/gen/decode.go
    ./hello/gen/group.go'
    if [ "$changed" != "$(sed 's/^ *//' <<<"$want")" ]; then
        diff <(sed 's/^ *//' <<<"$want") <(echo "$changed") || true
        echo "osapi extension generate wrote other files than the gen directory of each part" >&2
        exit 1
    fi
    # gen/step imports osapi-orchestrator, whose CI builds and runs it with
    # the osapi that it pins. osapi does not build it, so a change to the SDK
    # does not wait on a release of osapi-orchestrator.
    go mod tidy
    pkgs=$(go list -e ./... | grep -v '/gen/step$')
    go vet $pkgs
    go test -count=1 $pkgs
    # osapi extension create writes a module of each kind of osapi, which
    # generates, passes its tests and builds with no change.
    withs=()
    for part in behavior:motd endpoint:ping reconciler:beat sink:tap vault:safe migration:shift; do
        name=${part#*:}
        go tool osapi extension create --name "acme.$name" --kind "${part%%:*}" \
            --dir "$tmp/$name" --osapi-path "$root" >/dev/null
        (cd "$tmp/$name" && go tool osapi extension generate >/dev/null &&
            pkgs=$(go list -e ./... | grep -v '/gen/step$') && go vet $pkgs && go test -count=1 $pkgs)
        withs+=(--with "example.com/acme/osapi-$name=$tmp/$name")
    done
    go tool osapi xbuild --with example.com/acme=. "${withs[@]}" --with "github.com/osapi-io/osapi=$root" \
        -o "$tmp/osapi" >/dev/null
    for dsl in behavior endpoint reconciler; do
        "$tmp/osapi" dsl "$dsl" validate >"$tmp/validate.out" || { cat "$tmp/validate.out"; exit 1; }
    done
    # The read of the behavior that create writes is in the policy of the
    # build, so an enforcing host lets the agent read its file. The SELinux
    # module names the label of a path, so only the profile names the file.
    "$tmp/osapi" agent policy get --kind apparmor >"$tmp/policy.out"
    grep -qF '/etc/acme/motd' "$tmp/policy.out" || {
        echo "the AppArmor profile of the build does not let the agent read /etc/acme/motd" >&2
        exit 1
    }
    "$tmp/osapi" extension validate >"$tmp/validate.out" || { cat "$tmp/validate.out"; exit 1; }
    # The six parts of acme and the six that create wrote.
    "$tmp/osapi" extension list --json >"$tmp/list.out"
    [ "$(grep -o '"kind":' "$tmp/list.out" | wc -l | tr -d ' ')" = 12 ] || { cat "$tmp/list.out"; exit 1; }
    "$tmp/osapi" client node acme.hello get --help >/dev/null
    "$tmp/osapi" client node acme.hello update --help >/dev/null
    # acme.hello requires managedfile, which the chain of the binary has.
    "$tmp/osapi" dsl chain get --name acme.hello >"$tmp/chain.out"
    grep -q managedfile "$tmp/chain.out" || { cat "$tmp/chain.out"; exit 1; }
    "$tmp/osapi" client acme.greet list --help >/dev/null
    "$tmp/osapi" dsl reconciler get --name acme.tick >/dev/null
    "$tmp/osapi" extension get --name acme.relay --json | grep -q '"kind": *"sink"'
    "$tmp/osapi" extension get --name acme.store --json | grep -q '"kind": *"vault"'
    "$tmp/osapi" extension get --name acme.shift --json | grep -q '"kind": *"migration"'
    "$tmp/osapi" extension get --name acme.move-store --json | grep -q '"kind": *"migration"'

# Fail when a behavior's own code is not fully covered
#
# The repository's figure is a total, so one behavior short of 100% can pass
# it while the lines its examples miss go untested. Each behavior package, of
# internal/behaviors and of pkg/sdk/extension/behaviors, is held to 100% on
# its own; gen/ and mocks/ are generated and left out, as .coverignore leaves
# them out of the total.
behavior-cover-check:
    #!/usr/bin/env bash
    set -euo pipefail
    pkgs=$(go list ./internal/behaviors/... ./pkg/sdk/extension/behaviors/... | grep -vE '/(gen|mocks|all)(/|$)')
    # A package with no statements, such as the migrations of osapi before the
    # first one, has nothing to cover.
    short=$(go test -cover $pkgs | grep -v -e 'coverage: 100.0% of statements' \
        -e 'coverage: \[no statements\]' || true)
    if [ -n "$short" ]; then
        echo "$short" >&2
        echo "a behavior is below 100% coverage: add an example, or a case to the test named for the file" >&2
        exit 1
    fi

# Run the tests of the packages that pass in FIPS 140-3 only mode
#
# GODEBUG=fips140=only refuses each algorithm that FIPS 140-3 does not
# approve, so these tests show that the seal of job secrets, the NATS
# vault, the NATS JWTs and the agent's encryption key use only approved
# ones. internal/bus/server does not pass: nats-server picks its own GCM
# nonce for an encrypted JetStream store, so in that mode osapi refuses
# nats.server.jetstream.key_file. Add a package here when it passes.
go_fips_packages := "./internal/cryptoreport/ ./internal/secret/seal/ ./internal/secret/vault/natsvault/ ./internal/authtoken/ ./internal/cli/commands/pkicert/ ./internal/pki/ ./internal/job/... ./internal/controller/admission/... ./internal/controller/endpoints/agent/ ./internal/controller/endpoints/admission/ ./internal/natsauth/ ./internal/natsjwt/... ./internal/natscallout/... ./internal/natsrevoke/ ./internal/bus/ ./internal/agent/ ./internal/cli/commands/join/ ./pkg/sdk/extension/behaviors/netconfig/"

go-fips-test:
    GODEBUG=fips140=only go test {{ go_fips_packages }}

# Fail when a binary of osapi is not the FIPS build
#
# The build links the Go Cryptographic Module that GOFIPS140 in .mise.toml
# names, and starts in FIPS 140-3 mode. With no binary, it builds one. CI
# runs it in the fips140=only job, and release.yml on each binary of a
# release.
go-fips-build-check *bins:
    #!/usr/bin/env bash
    set -euo pipefail
    module=$(sed -n 's/^GOFIPS140 = "\(.*\)"$/\1/p' .mise.toml)
    if [ -z "$module" ]; then
        echo ".mise.toml declares no GOFIPS140" >&2
        exit 1
    fi
    bins=({{ bins }})
    if [ ${#bins[@]} -eq 0 ]; then
        dir=$(mktemp -d)
        trap 'rm -rf "$dir"' EXIT
        go build -o "$dir/osapi" .
        bins=("$dir/osapi")
    fi
    for bin in "${bins[@]}"; do
        info=$(go version -m "$bin")
        # go version -m adds the hash of the module: v1.26.0-cd900eea.
        if ! grep -qE $'^\tbuild\tGOFIPS140='"${module//./\\.}"'(-[0-9a-f]+)?$' <<< "$info" ||
            ! grep -qE $'^\tbuild\tDefaultGODEBUG=(.*,)?fips140=on(,|$)' <<< "$info"; then
            echo "$bin is not built with GOFIPS140=$module and DefaultGODEBUG=fips140=on:" >&2
            grep -E 'GOFIPS140|DefaultGODEBUG' <<< "$info" >&2 || true
            exit 1
        fi
    done

# Fail on a test that breaks the Test file conventions of CONTRIBUTING.md
#
# It fails a second test method for one function, a custom assertion
# message, a test method with no table, a Test function that does more than
# run its suite, a second suite in a file, a test entry point on more than
# one line, and a setter that gives back a func that puts its value back.
# internal/testshape/known.txt holds the breaks that the repository had when
# each rule came: osapi-io/osapi#2021 and #2022 remove them.
test-shape-check:
    go run ./internal/testshape

# Fail on a default that the code holds and the config does not
#
# It fails a constant or a variable named default or fallback with a value,
# an if that puts a constant in place of a zero number, and a cmp.Or that
# ends in one. The value goes in the owner of its config key. A value that
# is not a setting, such as the default of a flag, takes
# //hiddendefault:allow <reason>.
hidden-default-check:
    go run ./internal/hiddendefault

# The pathspecs of the files that example-address-check does not read: a file
# that tests a private range on purpose, each in the form ':!<path>'. No file
# does today.
example_address_allow := ""

# Fail on an address of a private range in a file of the repository
#
# A test, a sample, a comment and a page use example addresses (Test file
# conventions in CONTRIBUTING.md). A private address can be a copy from a real
# host. The ranges are the three of RFC 1918 and the IPv6 range fd00::/8. More
# than 200 lines of tests, samples and pages had one (osapi-io/osapi#2191,
# osapi-io/osapi#2201, osapi-io/osapi#2206). The name of the range, fd00::/8,
# does not fail, so a page can name it. A prefix in the range with a second
# group of digits fails, as an address does. The Docusaurus Lint workflow runs
# this check too, because the Go jobs do not run for a change of docs only.
example-address-check:
    #!/usr/bin/env bash
    set -euo pipefail
    rc=0
    git grep -nIiE '(^|[^0-9.])(10\.[0-9]{1,3}|172\.(1[6-9]|2[0-9]|3[01])|192\.168)\.[0-9]{1,3}\.[0-9]{1,3}|(^|[^0-9a-z:])fd[0-9a-f]{2}(:[0-9a-f]{0,4})*:[0-9a-f]{1,4}' -- . {{ example_address_allow }} || rc=$?
    case "$rc" in
        0)
            echo "use an address from 192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24 or 2001:db8::/32" >&2
            exit 1
            ;;
        1) ;;
        *) exit "$rc" ;;
    esac

# Fail on a link of a Markdown file at the root to a file that does not exist
#
# Docusaurus fails a dead link of a page, but it does not read the files at the
# root. CONTRIBUTING.md linked three deleted pages (osapi-io/osapi#2212). The
# Docusaurus Lint workflow runs this check too.
md-link-check:
    #!/usr/bin/env bash
    set -euo pipefail
    rc=0
    links=$(git grep -hoE '(\]\(|\]: )[^ )#<>]+' -- ':(glob)*.md') || rc=$?
    case "$rc" in
        0 | 1) rc=0 ;;
        *) exit "$rc" ;;
    esac
    for f in $(echo "$links" | sed -E 's/^\](\(|: )//' | grep -v ':' | sort -u); do
        [ -e "$f" ] || { echo "missing $f" >&2; rc=1; }
    done
    exit "$rc"

# Fail on an em dash, or on the word MUST, in a page or a Go comment
#
# A page is a Markdown file, generated pages included: the fix of a generated
# page is in its source. internal/prose reads the comments of a Go file with
# the Go scanner, // and /* */, and not its strings. It does not read the
# fenced code blocks of a page. It reads each line of the source of the UI for
# an em dash only, and not the client that orval generates. Code style in CONTRIBUTING.md forbids the em
# dash, and the specs constitution forbids MUST in a page. They came back with
# no check: 62 em dashes in Go comments (osapi-io/osapi#1754,
# osapi-io/osapi#1925). The Docusaurus Lint workflow runs this check too.
prose-check:
    #!/usr/bin/env bash
    set -euo pipefail
    git ls-files -- '*.go' '*.md' '*.mdx' 'ui/src/*.ts' 'ui/src/*.tsx' ':!ui/src/sdk/gen' | go run ./internal/prose

# Fail when anything under pkg/ but the extension kit reaches internal/
#
# pkg/ is what osapi promises to code outside it, the SDK, and internal/ looks
# to pkg/ for what it needs, never the other way. A pkg/ package that imported
# internal/, its tests included, would tie the SDK to code nothing outside
# this module can see. pkg/sdk/extension is the one exception: an extension
# is compiled into osapi, and the kit registers its parts in the registries
# of osapi, which are internal. Its names are its own types, so no internal
# name is in its API: rule internal of osapi sdk validate fails on one, and
# go test ./cmd/ runs it.
go-pkg-check:
    #!/usr/bin/env bash
    set -euo pipefail
    pkgs=$(go list ./pkg/... | grep -v '^github.com/osapi-io/osapi/pkg/sdk/extension\(/\|$\)')
    leaks=$(go list -deps -test $pkgs | grep '^github.com/osapi-io/osapi/internal/' || true)
    if [ -n "$leaks" ]; then
        echo "pkg/ imports internal/:" >&2
        echo "$leaks" >&2
        exit 1
    fi
    # pkg/sdk/types is the shared vocabulary: each part of osapi and each
    # extension imports it, so it imports nothing else of osapi.
    deps=$(go list -deps ./pkg/sdk/types | grep '^github.com/osapi-io/osapi/' | grep -v '^github.com/osapi-io/osapi/pkg/sdk/types$' || true)
    if [ -n "$deps" ]; then
        echo "pkg/sdk/types imports more of osapi:" >&2
        echo "$deps" >&2
        exit 1
    fi

# Compile a client that oapi-codegen writes from the full spec with its
# default options, as a person outside osapi would. The SDK does not use
# oapi-codegen: internal/sdk/gen writes it. This holds the spec to a stranger's
# generator. The client builds in a module of its own, outside the checkout,
# with the runtime that go mod tidy picks for it, as a stranger's would.
spec-client-check:
    #!/usr/bin/env bash
    set -euo pipefail
    dir=$(mktemp -d)
    trap 'rm -rf "$dir"' EXIT
    go tool oapi-codegen -generate types,client -package specclient \
        internal/controller/api/gen/api.yaml > "$dir/client.go"
    cd "$dir"
    go mod init specclient > /dev/null 2>&1
    go mod tidy > /dev/null 2>&1
    if ! go build ./...; then
        echo "a client that oapi-codegen generates from the full spec does not compile" >&2
        exit 1
    fi

# Vet each SDK example. The examples build against this checkout's SDK through
# the replace in their go.mod, so a change to the SDK that breaks one fails
# here (#820 broke three, and CI passed). Each file is a separate main, so a
# build of the whole directory fails on the duplicate main: each one is vetted
# alone.
examples-check:
    #!/usr/bin/env bash
    set -euo pipefail
    # A directory with no example, such as one that holds only a built binary
    # that .gitignore ignores, has nothing to check: *.go matches nothing.
    shopt -s nullglob
    broken=0
    for dir in examples/sdk/*/; do
        dir=${dir%/}
        for f in "$dir"/*.go; do
            if ! (cd "$dir" && go vet "$(basename "$f")"); then
                echo "the SDK example $f does not build against this SDK" >&2
                broken=$((broken + 1))
            fi
        done
    done
    if [ "$broken" -gt 0 ]; then
        echo "$broken SDK examples are broken: change each to the SDK's shapes" >&2
        exit 1
    fi

# Write the CLI reference pages under docs/ from the cobra command tree, and
# format them as the site formatter does.
cli-docs-generate:
    just _docs-bun-install
    go run . dsl docs generate
    cd docs && bun run prettier docs/sidebar/usage/cli docs/sidebar/development/dsl docs/sidebar/reference docs/sidebar/features docs/sidebar/operate docs/sidebar/architecture --write --config prettier.config.js --ignore-path .prettierignore > /dev/null

# The CLI reference pages are generated from the cobra command tree. A command
# without a page, a page without a command, or a flag that changed fails here.
cli-docs-gen-check:
    #!/usr/bin/env bash
    set -euo pipefail
    pages() {
        find docs/docs/sidebar/usage/cli docs/docs/sidebar/development/dsl docs/docs/sidebar/reference docs/docs/sidebar/features docs/docs/sidebar/operate docs/docs/sidebar/architecture -type f -print | sort | xargs shasum
    }
    before=$(pages)
    just cli-docs-generate
    if [ "$before" != "$(pages)" ]; then
        diff <(echo "$before") <(pages) || true
        echo "CLI reference pages are stale: run just cli-docs-generate and commit the result" >&2
        exit 1
    fi

# The API reference pages under docs/docs/gen are generated from the full
# OpenAPI spec. Nothing compared them with the specs, so /api/next pages went
# stale without a failure. Regenerate them and fail when a page changed.
docs-gen-check:
    #!/usr/bin/env bash
    set -euo pipefail
    pages() {
        find docs/docs/gen -type f -print 2>/dev/null | sort | xargs shasum
    }
    before=$(pages)
    just docs-generate > /dev/null
    if [ "$before" != "$(pages)" ]; then
        diff <(echo "$before") <(pages) || true
        echo "API reference pages are stale: run just docs-generate and commit the result" >&2
        exit 1
    fi

# Fail when what go generate writes is not what is committed
#
# Mocks, OpenAPI server code and behavior output are all generated. An
# interface changed without regenerating its mock compiles until a test calls
# the method the old mock lacks, so every generated file is compared, before
# and after regenerating; uncommitted work elsewhere does not trip it.
go-generate-check:
    #!/usr/bin/env bash
    set -euo pipefail
    generated() {
        find . \( -path ./docs/node_modules -o -path ./ui/node_modules -o -path ./.worktrees -o -path ./.git \) -prune -o \
            -type f \( -name '*.gen.go' -o -path '*/gen/*' \) -print | sort | xargs shasum
    }
    before=$(generated)
    go generate ./...
    if [ "$before" != "$(generated)" ]; then
        diff <(echo "$before") <(generated) || true
        echo "generated code is stale: run go generate ./... and commit the result" >&2
        exit 1
    fi

# Run the unit tests of the UI
#
# The shared react module has no recipe that runs tests. bun runs them itself,
# with no test package: they are the src/**/*.test.ts files of the UI, and
# tsconfig.test.json checks their types.
react-unit:
    cd {{ react_dir }} && bun test

# Run the flow tests of the UI in a browser against a real controller
#
# test/integration/ui_test.go starts the controller and the agent of the
# integration suite, which serve the UI that the binary embeds, and runs
# Playwright on ui/flows with their URL and their tokens. The agent runs on
# Linux only. The UI Flows workflow runs it on each pull request that changes
# ui/ or test/integration/; it installs the system packages of Chromium first.
[group('react')]
react-flows:
    just react-build
    cd {{ react_dir }} && bunx playwright install chromium
    go test -v -tags integration,ui -count=1 -timeout 10m -run TestUIFlowsSuite ./test/integration/

# Fail when the UI client that orval writes is not what is committed
#
# orval writes ui/src/sdk/gen from the full spec. go generate does not run
# orval, so go-generate-check does not find a stale UI client. An orval bump
# that changes the output went to main twice with the old client (#686,
# #1150). The check reads the committed full spec, which behavior-gen-check
# holds fresh. orval takes under a second, so the check is a quick one.
react-generate-check:
    #!/usr/bin/env bash
    set -euo pipefail
    generated() {
        find {{ react_dir }}/src/sdk/gen -type f -print 2>/dev/null | sort | xargs shasum
    }
    before=$(generated)
    just react-generate > /dev/null
    if [ "$before" != "$(generated)" ]; then
        diff <(echo "$before") <(generated) || true
        echo "the UI client is stale: run just react-generate and commit the result" >&2
        exit 1
    fi

# Fail when what is generated from behaviors is not what is committed
#
# The CLI commands, the spec and the docs pages are generated from each
# behavior's definition. A change to a behavior without `go generate`
# leaves them describing the old one, and nothing else would notice. Only the
# generated files are compared, before and after regenerating, so uncommitted
# work elsewhere does not trip it.
behavior-gen-check:
    #!/usr/bin/env bash
    set -euo pipefail
    # The full spec is written in the same step, from the behaviors and the
    # endpoint groups. The SDK, the UI and the API docs are generated from
    # it, so a behavior changed without just generate leaves all three
    # describing its old shape.
    generated() {
        {
            find internal/behaviors -type f -path '*/gen/*'
            echo internal/controller/api/gen/api.yaml
        } 2>/dev/null | sort | xargs shasum
    }
    before=$(generated)
    go generate ./internal/behaviors/all
    if [ "$before" != "$(generated)" ]; then
        diff <(echo "$before") <(generated) || true
        echo "behavior output is stale: run just generate and commit the result" >&2
        exit 1
    fi

# Write the SDK's reference pages under docs/ from the spec and the SDK's
# source, and format them as the site formatter does. go generate writes the
# SDK first, so the pages show its methods.
# Write the SDK's typed services and its examples from the full spec
#
# It runs after go generate, which writes the spec, and is not a go:generate
# directive: go generate lists the files of each package before it runs, so
# removing the file of a group that is gone made go generate fail on that
# file (osapi-io/osapi#1261).
sdk-generate:
    go run ./internal/sdk/gen --root .

sdk-docs-generate:
    just _docs-bun-install
    go run ./internal/sdk/gen --docs
    cd docs && bun run prettier docs/sidebar/sdk --write --config prettier.config.js --ignore-path .prettierignore > /dev/null

# The SDK's examples and its reference pages are generated from the full spec,
# from the examples of each method's definition, and from the SDK's source. A
# method that changed without just generate leaves an example that calls the
# old shape, or a page that shows it: both went stale by hand before (#1008,
# #1013). Regenerate them and fail when one changed.
sdk-gen-check:
    #!/usr/bin/env bash
    set -euo pipefail
    generated() {
        find pkg/sdk/client examples/sdk/client docs/docs/sidebar/sdk -type f -print | sort | xargs shasum
    }
    before=$(generated)
    just sdk-generate
    just sdk-docs-generate
    if [ "$before" != "$(generated)" ]; then
        diff <(echo "$before") <(generated) || true
        echo "the SDK, its examples or its pages are stale: run just generate and commit the result" >&2
        exit 1
    fi

# go generate writes the full spec in internal/behaviors/all, which comes
# before pkg/sdk/client, where internal/sdk/gen writes the SDK's typed
# services from it. So one run leaves nothing stale.

# Generate code
generate:
    just go-generate
    just sdk-generate
    just sdk-docs-generate
    just cli-docs-generate
    just docs-generate
    just react-generate

# Format, lint, and generate before committing
ready:
    just generate
    just just-fmt
    just docs-fmt
    just md-fmt
    just go-fmt
    just go-vet
    just react-fmt
    just react-lint
    just react-build

[linux]
linux-tune:
    sudo sysctl -w net.ipv4.ping_group_range="0 2147483647"

[macos]
linux-tune:

[windows]
linux-tune:

# Type-check the UI with no bundle. CI runs it; a release bundles the UI with
# react-build in goreleaser's before hook.
[group('react')]
react-typecheck:
    cd {{ react_dir }} && bunx tsc -b
