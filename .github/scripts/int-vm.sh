#!/usr/bin/env bash
# The VM of the vm job of go-int.yml: a cloud image under KVM, with osapi from
# this checkout as its services. Each command is one step of the job:
#
#   boot     start the VM, and wait until cloud-init installed its packages
#   install  install NATS, the controller and the agent with osapi install, and
#            write the client config of the suite
#   security print the denials of SELinux or AppArmor, and fail when one names
#            osapi or when the host does not enforce
#   journal  print the journal of osapi
#   selftest check which denials ours finds, on a sample of each kind
#
# On Fedora and openSUSE, NATS, the controller and the agent run on the VM. On
# Ubuntu and Debian only the agent does, and the runner is the hub, as in the
# lab: those have netplan, and a netplan change can cut an agent off only from
# a NATS on a different host.
#
# The job sets VM_DIR, the directory of the files of the VM; VM_NAME, the
# hostname and the target of the suite; and for boot VM_IMAGE, VM_SHA256 and
# VM_PACKAGES. The suite reaches the VM with ssh -F $VM_DIR/ssh_config $VM_NAME.
set -euo pipefail

image="$VM_DIR/image/disk.qcow2"

# hub is the address of the runner that the agent of Ubuntu and Debian joins.
# The suite puts 198.51.100.0/24 and 203.0.113.0/24 on interfaces of the VM,
# so hub is in 192.0.2.0/24, which it does not.
hub=192.0.2.20

vm() { ssh -F "$VM_DIR/ssh_config" "$VM_NAME" "$@"; }

debian() { [ "$VM_NAME" = ubuntu ] || [ "$VM_NAME" = debian ]; }

# server runs a command on the host of NATS and the controller.
server() { if debian; then "$@"; else vm "$@"; fi; }

enforces() {
    local mode
    if debian; then
        vm sudo aa-enabled
        return
    fi
    mode=$(vm sudo getenforce)
    echo "getenforce: $mode"
    [ "$mode" = Enforcing ]
}

boot() {
    mkdir -p "$VM_DIR/image"
    # The cache of the job has the image after the first run that passes.
    [ -f "$image" ] || curl -fsSL --retry 3 -o "$image" "$VM_IMAGE" || {
        echo "$VM_IMAGE does not download: set the current build and its sha256 in go-int.yml" >&2
        exit 1
    }
    echo "$VM_SHA256  $image" | sha256sum --check

    ssh-keygen -q -t ed25519 -N '' -f "$VM_DIR/key"
    cat > "$VM_DIR/ssh_config" <<EOF
Host $VM_NAME
  HostName 127.0.0.1
  Port 2222
  User ci
  IdentityFile $VM_DIR/key
  IdentitiesOnly yes
  BatchMode yes
  ConnectTimeout 5
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  LogLevel ERROR
EOF
    cat > "$VM_DIR/user-data" <<EOF
#cloud-config
fqdn: $VM_NAME
users:
  - name: ci
    sudo: "ALL=(ALL) NOPASSWD:ALL"
    shell: /bin/bash
    ssh_authorized_keys: ["$(cat "$VM_DIR/key.pub")"]
packages: [$VM_PACKAGES]
EOF
    # The ports of the VM are on the loopback of the runner, so the URL of a
    # controller on the VM is the same on the two.
    local forward=hostfwd=tcp:127.0.0.1:2222-:22
    if debian; then
        # The timers of apt hold the lock of dpkg some time after the boot, and
        # a package write of the suite then fails.
        cat >> "$VM_DIR/user-data" <<EOF
package_update: true
bootcmd:
  - systemctl mask apt-daily.timer apt-daily-upgrade.timer
EOF
    else
        forward+=,hostfwd=tcp:127.0.0.1:8080-:8080
        # The image of openSUSE has /var/tmp/zypp.tmp with no SELinux label,
        # and each package index that zypper downloads there keeps that, so
        # the agent cannot read it.
        cat >> "$VM_DIR/user-data" <<EOF
bootcmd:
  - rm -rf /var/tmp/zypp.tmp
runcmd:
  - systemctl enable --now docker chronyd
EOF
    fi
    cloud-localds "$VM_DIR/seed.img" "$VM_DIR/user-data"
    qemu-img create -q -f qcow2 -F qcow2 -b "$image" "$VM_DIR/vm.qcow2" 20G
    qemu-system-x86_64 -machine q35,accel=kvm -cpu host -smp 4 -m 4096 \
        -drive "file=$VM_DIR/vm.qcow2,if=virtio" \
        -drive "file=$VM_DIR/seed.img,if=virtio,format=raw,readonly=on" \
        -nic user,model=virtio-net-pci,ipv6=off,$forward \
        -display none -serial "file:$VM_DIR/console.log" -daemonize

    local deadline=$((SECONDS + 300))
    until vm true 2> /dev/null; do
        if [ "$SECONDS" -gt "$deadline" ]; then
            tail -100 "$VM_DIR/console.log"
            echo "the VM has no SSH after 5 minutes" >&2
            exit 1
        fi
        sleep 3
    done
    vm cloud-init status --wait --long || {
        vm sudo tail -100 /var/log/cloud-init-output.log
        exit 1
    }
    vm "uname -r; systemctl --version | head -1"
    enforces
}

install() {
    local url=https://127.0.0.1:8080 bin="$VM_DIR/osapi" names token
    if debian; then url=https://$hub:8080; fi
    CGO_ENABLED=0 go build -o "$bin" .
    names=$("$bin" dsl behavior list --json | jq -r '[.items[].name] | join(",")')
    vm "cat > osapi && sudo install -m 0755 osapi /usr/local/bin/osapi && rm osapi" < "$bin"
    if debian; then
        sudo ip address add "$hub/32" dev lo
        sudo install -m 0755 "$bin" /usr/local/bin/osapi
        sudo /usr/local/bin/osapi install --url "$url"
        sudo /usr/local/bin/osapi -f /etc/osapi/controller.yaml controller join token create --json |
            jq -er .join |
            vm sudo /usr/local/bin/osapi install --agent --join - --privileged "$names"
    else
        vm sudo /usr/local/bin/osapi install --url "$url" --privileged "$names"
    fi

    # The suite checks the certificate of the API with the roots of the
    # system, and Go reads those of SSL_CERT_DIR too.
    mkdir -p "$VM_DIR/certs"
    server sudo cat /var/lib/osapi/controller/pki/api.crt > "$VM_DIR/certs/api.crt"
    token=$(server sudo /usr/local/bin/osapi -f /etc/osapi/controller.yaml controller token generate \
        --roles admin --subject integration@test --json | jq -er .token)
    echo "::add-mask::$token"
    (
        umask 077
        cat > "$VM_DIR/osapi.yaml" <<EOF
controller:
  client:
    url: $url
    security:
      bearer_token: $token
EOF
    )
}

# ours prints each denial of its input that names a type of the SELinux module
# of osapi, such as osapi_agent_t or the domain of a call or a step,
# osapi_call_*_t or osapi_step_*_t, or an AppArmor profile of osapi,
# osapi-agent or the profile of a call or a step, osapi-call-* or
# osapi-step-*. Such a denial is an access that a declaration of osapi does not
# have. A denial of a different program is not, and neither is the denial of
# a file named osapi-int-deny, which TestConfinedCalls makes on purpose.
ours() {
    grep -v 'osapi-int-deny' |
        grep -E ':osapi_[a-z0-9_]+_t:|="osapi-(agent|(call|step)-[a-z0-9._-]+)(//[^"]*)?"'
}

security() {
    # With no --input-logs, ausearch reads its standard input here, not the
    # log. It exits with 1 when it finds nothing. An equal denial shows one
    # time, with its count.
    local log="sudo ausearch --input-logs -m AVC,USER_AVC,SELINUX_ERR -i" denials
    if debian; then log="sudo journalctl _TRANSPORT=kernel -o cat --no-pager"; fi
    denials=$({ vm "$log" || true; } |
        sed -nE '/^type=(AVC|USER_AVC|SELINUX_ERR) |apparmor="DENIED"/{s/(msg=)?audit\([^)]*\) ?: ?//;s/ (pid|ino)=[0-9]+//g;p;}')
    if [ -n "$denials" ]; then sort <<<"$denials" | uniq -c | sort -rn; fi
    enforces
    if ours <<<"$denials" >/dev/null; then
        echo "::error::the policy of osapi denies an access of osapi above: add it to the declaration that needs it"
        return 1
    fi
}

journal() {
    if debian; then sudo journalctl --no-pager -u osapi-nats -u osapi-controller; fi
    vm "sudo journalctl --no-pager -u osapi-nats -u osapi-controller -u osapi-agent -u 'osapi-privileged@*'"
}

# selftest gives ours a denial of each kind, after the sed of security: y when
# ours must find it, and n when it must not.
selftest() {
    local want line got fail=0
    while read -r want line; do
        got=n
        if ours <<<"$line" >/dev/null; then got=y; fi
        if [ "$got" != "$want" ]; then
            echo "ours: want $want, got $got: $line" >&2
            fail=1
        fi
    done <<'EOF'
y type=AVC avc:  denied  { getattr } for  comm=df path=/proc/mtrr dev="proc" scontext=system_u:system_r:osapi_agent_t:s0 tcontext=system_u:object_r:mtrr_device_t:s0 tclass=file permissive=0
y type=AVC avc:  denied  { sigchld } for  comm=sshd scontext=system_u:system_r:sshd_t:s0 tcontext=system_u:system_r:osapi_agent_t:s0 tclass=process permissive=0
y type=USER_AVC uid=dbus auid=unset ses=unset subj=system_u:system_r:system_dbusd_t:s0 msg='avc:  denied  { send_msg } for  scontext=system_u:system_r:osapi_agent_t:s0 tcontext=system_u:system_r:systemd_logind_t:s0 tclass=dbus permissive=0 exe=/usr/bin/dbus-broker'
y type=SELINUX_ERR op=security_compute_sid invalid_context=system_u:system_r:osapi_agent_t:s0 scontext=system_u:system_r:init_t:s0 tcontext=system_u:object_r:bin_t:s0 tclass=process
y audit: type=1400 apparmor="DENIED" operation="open" class="file" profile="osapi-agent" name="/etc/shadow" comm="osapi" requested_mask="r" denied_mask="r" fsuid=0 ouid=0
y audit: type=1400 apparmor="DENIED" operation="signal" class="signal" profile="osapi-agent//&unconfined" comm="osapi" requested_mask="send" denied_mask="send" signal=kill peer="unconfined"
y audit: type=1400 apparmor="DENIED" operation="signal" class="signal" profile="docker-default" comm="sh" requested_mask="send" denied_mask="send" signal=term peer="osapi-agent"
y type=AVC avc:  denied  { write } for  comm=systemctl name=private dev="tmpfs" scontext=system_u:system_r:osapi_call_ntp_systemctl_t:s0 tcontext=system_u:object_r:init_var_run_t:s0 tclass=sock_file permissive=0
y audit: type=1400 apparmor="DENIED" operation="mknod" class="file" profile="osapi-call-netconfig-netplan" name="/run/netplan/a.yaml" comm="netplan" requested_mask="c" denied_mask="c" fsuid=0 ouid=0
y audit: type=1400 apparmor="DENIED" operation="open" class="file" profile="osapi-step-file-write" name="/var/lib/osapi/agent/pki/agent.key" comm="osapi" requested_mask="wc" denied_mask="wc" fsuid=0 ouid=0
n audit: type=1400 apparmor="DENIED" operation="mknod" class="file" profile="osapi-step-command-run" name="/var/lib/osapi/agent/pki/osapi-int-deny" comm="sh" requested_mask="c" denied_mask="c" fsuid=0 ouid=0
n audit: type=1400 apparmor="DENIED" operation="open" class="file" profile="osapi-stepx" name="/etc/shadow" comm="x" requested_mask="r" denied_mask="r" fsuid=0 ouid=0
n type=AVC avc:  denied  { rmdir } for  comm=(sd-rmrf) name=zypp.tmp dev="vda3" scontext=system_u:system_r:init_t:s0 tcontext=system_u:object_r:rpm_var_cache_t:s0 tclass=dir permissive=0
n type=AVC avc:  denied  { read } for  comm=cat name=osapi_agent.yaml scontext=unconfined_u:unconfined_r:unconfined_t:s0 tcontext=system_u:object_r:etc_t:s0 tclass=file permissive=0
n type=AVC avc:  denied  { read } for  comm=cat scontext=system_u:system_r:osapi_agent_tool_tx:s0 tcontext=system_u:object_r:etc_t:s0 tclass=file permissive=0
n audit: type=1400 apparmor="DENIED" operation="open" class="file" profile="rsyslogd" name="/var/log/osapi-agent" comm="rsyslogd" requested_mask="r" denied_mask="r" fsuid=0 ouid=0
n audit: type=1400 apparmor="DENIED" operation="open" class="file" profile="osapi-agentd" name="/etc/shadow" comm="x" requested_mask="r" denied_mask="r" fsuid=0 ouid=0
n audit: type=1400 apparmor="DENIED" operation="open" class="file" profile="osapi-callx" name="/etc/shadow" comm="x" requested_mask="r" denied_mask="r" fsuid=0 ouid=0
EOF
    return "$fail"
}

"$@"
