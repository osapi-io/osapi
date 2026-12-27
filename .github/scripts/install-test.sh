#!/usr/bin/env bash
# The test of install.sh, for the install-script job of go-int.yml:
#
#   run    build osapi from this checkout, serve it as a release, and run
#          check in a container of each OS
#   check  run install.sh in this container, which run started, as root
#
# The file server has three releases:
#
#   v0.0.1  a program that records what install.sh gives it, in place of osapi:
#           a container has no systemd, so osapi install stops there
#   v0.0.2  a binary that checksums.txt does not agree with
#   v0.0.3  the build of this checkout, which is the latest release
set -euo pipefail

images=(debian:13 ubuntu:24.04 fedora:44 opensuse/leap:16.0 almalinux:10)
port=8099

run() {
    local arch file version image
    dir=$(mktemp -d)
    trap 'kill $(jobs -p) 2> /dev/null; rm -rf "$dir"' EXIT
    arch=$(go env GOARCH)

    for version in 0.0.1 0.0.2 0.0.3; do
        mkdir -p "$dir/releases/download/v$version"
        echo '{}' > "$dir/releases/download/v$version/attestations.jsonl"
        file=$dir/releases/download/v$version/osapi_${version}_linux_$arch
        case $version in
            0.0.1) cat > "$file" <<'EOF' ;;
#!/bin/sh
echo "$@" > /tmp/args
cat > /tmp/stdin
cat /proc/[0-9]*/cmdline | tr '\0' ' ' > /tmp/processes
EOF
            0.0.2) echo damaged > "$file" ;;
            0.0.3) CGO_ENABLED=0 GOOS=linux go build -o "$file" \
                -ldflags "-X github.com/osapi-io/osapi/cmd.version=v$version" . ;;
        esac
        (cd "${file%/*}" && sha256sum osapi_* > checksums.txt)
        [ "$version" != 0.0.2 ] || echo changed >> "$file"
    done

    python3 - "$dir" "$port" 2> "$dir/server.log" <<'EOF' &
import functools, http.server, sys


class Releases(http.server.SimpleHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/releases/latest":
            return super().do_GET()
        self.send_response(302)
        self.send_header("Location", "/releases/tag/v0.0.3")
        self.end_headers()


handler = functools.partial(Releases, directory=sys.argv[1])
http.server.ThreadingHTTPServer(("", int(sys.argv[2])), handler).serve_forever()
EOF
    curl -fs --retry 10 --retry-connrefused -o /dev/null "http://127.0.0.1:$port/releases/latest"

    for image in "${images[@]}"; do
        echo "== $image"
        docker run --rm --add-host host.docker.internal:host-gateway \
            -e "OSAPI_INSTALL_TEST_URL=http://host.docker.internal:$port" \
            -v "$PWD:/src:ro" "$image" bash /src/.github/scripts/install-test.sh check
    done
}

# passes runs a command, whose output must have the text.
passes() {
    local want=$1 out
    shift
    out=$("$@" 2>&1) || fail "$* failed: $out"
    [[ $out == *"$want"* ]] || fail "$*: want \"$want\", got: $out"
}

# refuses runs a command, which must fail. Its output must have the text, and
# not the token.
refuses() {
    local want=$1 out
    shift
    ! out=$("$@" 2>&1) || fail "$* passed: $out"
    [[ $out == *"$want"* ]] || fail "$*: want \"$want\", got: $out"
    [[ $out != *example-token* ]] || fail "$* shows the join string: $out"
}

fail() {
    echo "FAIL: $*" >&2
    exit 1
}

check() {
    local install=/src/install.sh join='tls://192.0.2.1:4222?token=example-token' source stdin
    command -v curl > /dev/null ||
        { apt-get -qq update && apt-get -qq install -y --no-install-recommends curl; } > /dev/null 2>&1

    mkdir /stubs /gh
    cat > /stubs/uname <<'EOF'
#!/bin/sh
if [ "$1" = -s ]; then echo "${TEST_OS:-Linux}"; else echo "${TEST_CPU:-x86_64}"; fi
EOF
    cat > /gh/gh <<'EOF'
#!/bin/sh
echo "$@" > /tmp/gh
[ "$3" = --help ] || exit "$TEST_GH"
EOF
    chmod +x /stubs/uname /gh/gh
    echo "$join" > /tmp/join.txt

    refuses "for the CPU s390x" env "PATH=/stubs:$PATH" TEST_CPU=s390x sh "$install"
    refuses "for FreeBSD" env "PATH=/stubs:$PATH" TEST_OS=FreeBSD sh "$install"
    refuses "does not run on macOS" env "PATH=/stubs:$PATH" TEST_OS=Darwin sh "$install" --join /tmp/join.txt
    refuses "the process list shows a join string" sh "$install" --join "$join"
    refuses "unknown argument --join:" sh "$install" "--join=$join"
    refuses "cannot read the file of --join" sh "$install" --join /tmp/none
    refuses "0.0.3 is not a version" sh "$install" --version 0.0.3
    refuses "cannot download checksums.txt of v9.9.9" sh "$install" --version v9.9.9
    [ ! -e /usr/local/bin/osapi ] || fail "a run that failed installed osapi"

    passes "osapi v0.0.3 is in /usr/local/bin/osapi. Verified with only the checksum" sh "$install"
    passes '"version":"v0.0.3"' osapi version --json

    # A check that fails keeps the binary that the host has.
    refuses "the SHA-256 of osapi_0.0.2_linux_" sh "$install" --version v0.0.2
    refuses "has no attestation of the release workflow for v0.0.1" \
        env "PATH=/gh:$PATH" TEST_GH=1 sh "$install" --version v0.0.1
    passes '"version":"v0.0.3"' osapi version --json
    passes "Verified with the GitHub attestation" env "PATH=/gh:$PATH" TEST_GH=0 sh "$install"
    grep -q -- '/release.yml@refs/tags/v0.0.3$' /tmp/gh || fail "gh got: $(cat /tmp/gh)"

    for source in /tmp/join.txt -; do
        rm -f /tmp/args /tmp/stdin /tmp/processes
        stdin=/dev/null
        [ "$source" != - ] || stdin=/tmp/join.txt
        passes "osapi v0.0.1 is in" sh "$install" --version v0.0.1 --join "$source" < "$stdin"
        [ "$(cat /tmp/args)" = "install --agent --join -" ] || fail "osapi got: $(cat /tmp/args)"
        [ "$(cat /tmp/stdin)" = "$join" ] || fail "osapi did not get the join string of $source"
        grep -q "$install" /tmp/processes || fail "the process list does not have install.sh"
        ! grep -q example-token /tmp/processes || fail "the process list has the join string"
    done

    [ -z "$(compgen -G '/usr/local/bin/.osapi.*')" ] || fail "a run left its directory"
    echo "ok"
}

"$@"
