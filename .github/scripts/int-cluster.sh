#!/usr/bin/env bash
# The two hosts of the cluster job of go-int.yml: containers with systemd and
# sshd on a network of their own. osapi cluster apply, on the runner, puts NATS
# on the one and the controller on the other. Each command is one step of the
# job:
#
#   build    build osapi of this checkout two times, with two versions
#   up       start the two hosts, and write the files of the person: an SSH key,
#            ~/.ssh/known_hosts and the cluster files
#   check    apply, use and reset the cluster, with a check of each step
#   journal  print the journal of osapi of each host
#   down     remove the hosts
#
# The job sets CLUSTER_DIR, the directory of the files of the run.
set -euo pipefail

# The addresses are those of TEST-NET-1, which no network uses.
net=192.0.2.0/24
hosts=(nats-1 controller-1)
declare -A address=([nats-1]=192.0.2.10 [controller-1]=192.0.2.11)
units="osapi-nats osapi-controller osapi-agent"

fail() {
    echo "FAIL: $*" >&2
    exit 1
}

# on runs the words on a host as root.
on() { docker exec -i "$@"; }

# osapi runs the first build, as the person does, with the config of the CLI
# that apply wrote.
osapi() { "$CLUSTER_DIR/osapi-v1.0.0" -f "$CLUSTER_DIR/osapi.yaml" "$@"; }

build() {
    local v
    mkdir -p "$CLUSTER_DIR"
    for v in v1.0.0 v1.0.1; do
        CGO_ENABLED=0 go build -ldflags "-X github.com/osapi-io/osapi/cmd.version=$v" \
            -o "$CLUSTER_DIR/osapi-$v" .
    done
}

# file prints a cluster file with the version $1 of osapi, NATS on the host $2
# and the controller on the host $3.
file() {
    local arch
    arch=$(docker version --format '{{.Server.Arch}}')
    cat <<YAML
ssh: { user: admin, key: $CLUSTER_DIR/key }
binaries: { linux/$arch: $CLUSTER_DIR/osapi-$1 }
hosts:
  - { address: ${address[$2]}, roles: [nats, agent] }
  - { address: ${address[$3]}, roles: [controller, agent] }
YAML
}

up() {
    local h masks=()
    ssh-keygen -q -t ed25519 -N '' -f "$CLUSTER_DIR/key"
    docker build -q -t osapi-int-host - <<'DOCKERFILE'
FROM ubuntu:24.04
RUN apt-get update -q && \
    DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends \
        dbus iproute2 iputils-ping openssh-server procps sudo systemd systemd-sysv && \
    useradd -m -s /bin/bash admin && \
    echo 'admin ALL=(ALL) NOPASSWD:ALL' > /etc/sudoers.d/admin && \
    : > /etc/machine-id && rm -f /var/lib/dbus/machine-id /etc/ssh/ssh_host_*
CMD ["/sbin/init"]
DOCKERFILE
    # The hosts share the kernel of the runner, and an AppArmor profile is of the
    # kernel: each host has no AppArmor. The integration job has it.
    if [ -e /sys/module/apparmor/parameters/enabled ]; then
        echo N > "$CLUSTER_DIR/apparmor"
        masks=(-v "$CLUSTER_DIR/apparmor:/sys/module/apparmor/parameters/enabled:ro")
    fi
    docker network create --subnet "$net" osapi-int > /dev/null
    for h in "${hosts[@]}"; do
        docker run -d --name "$h" --hostname "$h" --network osapi-int --ip "${address[$h]}" \
            --privileged --cgroupns private --tmpfs /run --tmpfs /tmp -e container=docker \
            "${masks[@]}" osapi-int-host > /dev/null
    done
    mkdir -p ~/.ssh
    for h in "${hosts[@]}"; do
        # degraded is a host that runs, with a unit that a container does not need.
        timeout 60 docker exec "$h" systemctl is-system-running --wait || true
        on "$h" sh -c 'ssh-keygen -A > /dev/null && systemctl restart ssh &&
            install -d -m 0700 -o admin -g admin /home/admin/.ssh &&
            install -m 0600 -o admin -g admin /dev/stdin /home/admin/.ssh/authorized_keys' \
            < "$CLUSTER_DIR/key.pub"
        # The key comes from the host itself, not from the network.
        echo "${address[$h]} $(on "$h" cat /etc/ssh/ssh_host_ed25519_key.pub)" >> ~/.ssh/known_hosts
    done
    file v1.0.0 nats-1 controller-1 > "$CLUSTER_DIR/cluster.yaml"
    file v1.0.1 nats-1 controller-1 > "$CLUSTER_DIR/next.yaml"
    file v1.0.0 controller-1 nats-1 > "$CLUSTER_DIR/swapped.yaml"
    # With no config of the CLI beside it, apply reads the keys on the hosts.
    mkdir -p "$CLUSTER_DIR/alone"
    cp "$CLUSTER_DIR/swapped.yaml" "$CLUSTER_DIR/alone/"
}

# starts prints the start of each unit of osapi on each host: a restart changes
# it.
starts() {
    local h
    for h in "${hosts[@]}"; do
        # shellcheck disable=SC2086 # each unit is one word
        on "$h" systemctl show -p Id -p InvocationID -p ActiveState $units
    done
}

# ready waits until the two agents are Ready with the version $1.
ready() {
    local deadline=$((SECONDS + 90)) got
    until got=$(osapi client agent list --json) && jq -e --arg v "$1" '
        [.items[] | select(.state == "Ready" and .version == $v)] | length == 2
    ' <<< "$got" > /dev/null; do
        if [ "$SECONDS" -gt "$deadline" ]; then
            fail "the two agents are not Ready with osapi $1: $got"
        fi
        sleep 2
    done
}

# refused fails when apply takes the cluster file $1, or refuses it for another
# reason than a role that moves.
refused() {
    local out
    if out=$("$CLUSTER_DIR/osapi-v1.0.0" cluster apply --file "$1" 2>&1); then
        fail "apply took $1, which swaps the two roles"
    fi
    grep -q 'do not move to a different host' <<< "$out" || fail "apply refused $1 with: $out"
}

check() {
    local h got before spec audit seeds seed
    echo "== apply NATS on nats-1 and the controller on controller-1"
    "$CLUSTER_DIR/osapi-v1.0.0" cluster apply --file "$CLUSTER_DIR/cluster.yaml" > /dev/null
    ready v1.0.0
    on nats-1 test ! -e /etc/osapi/controller.yaml || fail "nats-1 has a controller"
    on controller-1 test ! -e /etc/osapi/nats.yaml || fail "controller-1 has NATS"

    echo "== a job on each host"
    for h in "${hosts[@]}"; do
        got=$(osapi client node hostname get --target "$h" --json)
        jq -e --arg h "$h" '.results[0] | .status == "ok" and .name == $h' <<< "$got" > /dev/null ||
            fail "the job on $h gave: $got"
    done

    echo "== no credential of NATS in the audit log"
    audit=$(osapi client audit export --json)
    seeds=$(on nats-1 sh -c 'cd /var/lib/osapi/nats/pki/nats-auth &&
        grep -hoE "S[A-Z][A-Z2-7]{56}" ./*.nk ./*.creds') || fail "the keys of NATS do not read"
    for seed in $seeds; do
        case "$audit" in *"$seed"*) fail "the audit log has a key of NATS" ;; esac
    done

    echo "== the controller has the entry of the apply, which the run kept beside its file"
    jq -se '[.. | objects | select(.action? == "cluster.apply")] | length > 0' <<< "$audit" > /dev/null ||
        fail "the audit log has no cluster.apply"
    test ! -e "$CLUSTER_DIR/osapi-cluster.audit" || fail "the controller did not take the kept entry"
    test ! -e /etc/osapi/osapi-cluster.audit || fail "the run kept its entry in /etc/osapi"

    echo "== a second apply changes nothing"
    before=$(starts) spec=$(osapi client cluster get --json | jq -S .spec)
    "$CLUSTER_DIR/osapi-v1.0.0" cluster apply --file "$CLUSTER_DIR/cluster.yaml" > /dev/null
    ready v1.0.0
    diff <(echo "$before") <(starts) || fail "the second apply restarted a unit"
    diff <(echo "$spec") <(osapi client cluster get --json | jq -S .spec) ||
        fail "the second apply changed the spec"

    echo "== a file that swaps the two roles is refused"
    refused "$CLUSTER_DIR/swapped.yaml"
    refused "$CLUSTER_DIR/alone/swapped.yaml"
    diff <(echo "$before") <(starts) || fail "a refused apply restarted a unit"

    echo "== a new build"
    "$CLUSTER_DIR/osapi-v1.0.1" cluster apply --file "$CLUSTER_DIR/next.yaml" > /dev/null
    ready v1.0.1

    echo "== reset"
    "$CLUSTER_DIR/osapi-v1.0.1" cluster reset --file "$CLUSTER_DIR/next.yaml" > /dev/null
    for h in "${hosts[@]}"; do
        # The purge leaves the empty directory /etc/osapi, and the binary.
        got=$(on "$h" sh -c 'find /etc/osapi /var/lib/osapi /etc/systemd/system/osapi* \
            ! -path /etc/osapi 2> /dev/null; pgrep -a osapi; true')
        [ -z "$got" ] || fail "after the reset, $h has: $got"
    done
}

journal() {
    local h
    for h in "${hosts[@]}"; do
        echo "== $h"
        on "$h" journalctl --no-pager -u 'osapi-*'
    done
}

down() {
    docker rm -f "${hosts[@]}"
    docker network rm osapi-int
}

"$@"
