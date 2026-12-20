#!/bin/sh
# Install osapi from its release on GitHub, on Linux or macOS:
#
#   sudo sh install.sh                        # the latest release
#   sudo sh install.sh --version v0.4.0       # the release that you name
#   sudo sh install.sh --join join.txt        # also the agent, which joins a controller
#   sudo sh install.sh --join - < join.txt    # the same, from standard input
#
# To check this file before you run it, see
# https://osapi-io.github.io/osapi/sidebar/operate/secure/verify-a-release
set -eu

repo=https://github.com/osapi-io/osapi
# OSAPI_INSTALL_TEST_URL is for the test of this script only: a local server
# that has the releases, in place of GitHub.
releases=${OSAPI_INSTALL_TEST_URL:-$repo}/releases
bin=/usr/local/bin/osapi

die() {
    echo "install.sh: $*" >&2
    exit 1
}

sha256() {
    if command -v sha256sum > /dev/null; then
        sha256sum "$1"
    else
        shasum -a 256 "$1"
    fi
}

# download gets file $1 of the release into $tmp.
download() {
    curl -fsSL --retry 3 -o "$tmp/$1" "$releases/download/$version/$1" ||
        die "cannot download $1 of $version"
}

# The script is a function, so a download of it that stops early runs nothing.
main() {
    version='' join=''
    while [ $# -gt 0 ]; do
        case $1 in
            --version | --join)
                [ -n "${2:-}" ] || die "$1 needs a value"
                if [ "$1" = --version ]; then version=$2; else join=$2; fi
                shift 2
                ;;
            # The value can be a join string, so the error does not show it.
            *) die "unknown argument ${1%%=*}: use --version <version>, --join <file> or --join -" ;;
        esac
    done

    os=$(uname -s) cpu=$(uname -m)
    case $cpu in
        x86_64 | amd64) arch=amd64 ;;
        aarch64 | arm64) arch=arm64 ;;
        *) die "osapi has no binary for the CPU $cpu, only for amd64 and arm64" ;;
    esac
    case $os in
        Linux) platform=linux_$arch ;;
        Darwin) platform=darwin_all ;;
        *) die "osapi has no binary for $os, only for Linux and macOS" ;;
    esac

    case $join in
        '' | -) ;;
        *://*) die "--join takes a file, or - for standard input: the process list shows a join string" ;;
        *) [ -r "$join" ] || die "cannot read the file of --join: $join" ;;
    esac
    [ -z "$join" ] || [ "$os" = Linux ] || die "--join installs the agent, which does not run on macOS"

    [ "$(id -u)" = 0 ] || die "run this as root, such as with sudo"
    command -v curl > /dev/null || die "curl is not installed"

    if [ -z "$version" ]; then
        # The redirect names the latest release with no API and no token.
        version=$(curl -fsS --retry 3 -o /dev/null -w '%{redirect_url}' "$releases/latest") ||
            die "cannot find the latest release"
        version=${version##*/}
    fi
    case $version in
        *[!0-9A-Za-z.+-]*) die "$version is not a version, such as v0.4.0" ;;
        v[0-9]*.*.*) ;;
        *) die "$version is not a version, such as v0.4.0" ;;
    esac

    # A directory beside the binary: the rename is atomic, and on a host with
    # SELinux the file gets the label of a program.
    mkdir -p "${bin%/*}"
    tmp=$(mktemp -d "${bin%/*}/.osapi.XXXXXX")
    trap 'rm -rf "$tmp"' EXIT
    trap 'exit 1' HUP INT TERM

    file=osapi_${version#v}_$platform
    download checksums.txt
    download "$file"

    want=''
    while read -r sum name; do
        [ "$name" != "$file" ] || want=$sum
    done < "$tmp/checksums.txt"
    [ -n "$want" ] || die "checksums.txt of $version does not have $file"
    got=$(sha256 "$tmp/$file")
    [ "${got%% *}" = "$want" ] || die "the SHA-256 of $file is not the one of checksums.txt"
    check="only the checksum, which does not prove who built the file"

    if gh attestation verify --help > /dev/null 2>&1; then
        # A bundle in a file needs no account of GitHub.
        download attestations.jsonl
        gh attestation verify "$tmp/$file" --repo osapi-io/osapi \
            --bundle "$tmp/attestations.jsonl" \
            --cert-identity "$repo/.github/workflows/release.yml@refs/tags/$version" > /dev/null ||
            die "$file has no attestation of the release workflow for $version"
        check="the GitHub attestation"
    fi

    chmod 0755 "$tmp/$file"
    mv -f "$tmp/$file" "$bin"
    echo "osapi $version is in $bin. Verified with $check."

    case $join in
        '') ;;
        -) "$bin" install --agent --join - ;;
        *) "$bin" install --agent --join - < "$join" ;;
    esac
}

main "$@"
