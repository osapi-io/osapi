#!/usr/bin/env bash
# The VM of the vm job of go-int.yml: a cloud image under KVM, with osapi from
# this checkout as its services. Each command is one step of the job:
#
#   boot     start the VM, and wait until cloud-init installed its packages
#   install  install NATS, the controller and the agent with osapi install, and
#            write the client config of the suite
#   selinux  print the SELinux denials, and fail when SELinux does not enforce
#   journal  print the journal of osapi
#
# The job sets VM_DIR, the directory of the files of the VM; VM_NAME, the
# hostname and the target of the suite; and for boot VM_IMAGE, VM_SHA256 and
# VM_PACKAGES. The suite reaches the VM with ssh -F $VM_DIR/ssh_config $VM_NAME.
set -euo pipefail

image="$VM_DIR/image/disk.qcow2"

vm() { ssh -F "$VM_DIR/ssh_config" "$VM_NAME" "$@"; }

enforces() {
    local mode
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
  User admin
  IdentityFile $VM_DIR/key
  IdentitiesOnly yes
  BatchMode yes
  ConnectTimeout 5
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  LogLevel ERROR
EOF
    # Fedora and openSUSE have no OS family of their own in osapi, so the agent
    # starts with IGNORE_LINUX, as in the lab. The image of openSUSE has
    # /var/tmp/zypp.tmp with no SELinux label, and each package index that
    # zypper downloads there keeps that, so the agent cannot read it.
    cat > "$VM_DIR/user-data" <<EOF
#cloud-config
fqdn: $VM_NAME
users:
  - name: admin
    sudo: "ALL=(ALL) NOPASSWD:ALL"
    shell: /bin/bash
    ssh_authorized_keys: ["$(cat "$VM_DIR/key.pub")"]
bootcmd:
  - rm -rf /var/tmp/zypp.tmp
packages: [$VM_PACKAGES]
write_files:
  - path: /etc/systemd/system/osapi-agent.service.d/ci.conf
    content: |
      [Service]
      Environment=IGNORE_LINUX=1
runcmd:
  - systemctl enable --now docker chronyd
EOF
    cloud-localds "$VM_DIR/seed.img" "$VM_DIR/user-data"
    qemu-img create -q -f qcow2 -F qcow2 -b "$image" "$VM_DIR/vm.qcow2" 20G
    # The ports of the VM are on the loopback of the runner, so the URL of the
    # controller is the same on the two.
    qemu-system-x86_64 -machine q35,accel=kvm -cpu host -smp 4 -m 4096 \
        -drive "file=$VM_DIR/vm.qcow2,if=virtio" \
        -drive "file=$VM_DIR/seed.img,if=virtio,format=raw,readonly=on" \
        -nic user,model=virtio-net-pci,ipv6=off,hostfwd=tcp:127.0.0.1:2222-:22,hostfwd=tcp:127.0.0.1:8080-:8080 \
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
    CGO_ENABLED=0 go build -o "$bin" .
    names=$("$bin" dsl behavior list --json | jq -r '[.items[].name] | join(",")')
    vm "cat > osapi && sudo install -m 0755 osapi /usr/local/bin/osapi && rm osapi" < "$bin"
    vm sudo /usr/local/bin/osapi install --url "$url" --privileged "$names"

    # The suite checks the certificate of the API with the roots of the
    # system, and Go reads those of SSL_CERT_DIR too.
    mkdir -p "$VM_DIR/certs"
    vm sudo cat /var/lib/osapi/controller/pki/api.crt > "$VM_DIR/certs/api.crt"
    token=$(vm sudo /usr/local/bin/osapi -f /etc/osapi/controller.yaml controller token generate \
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

selinux() {
    # With no --input-logs, ausearch reads its standard input here, not the
    # log. It exits with 1 when it finds nothing. An equal denial shows one
    # time, with its count.
    { vm "sudo ausearch --input-logs -m AVC,USER_AVC,SELINUX_ERR -i" || true; } |
        sed -nE '/^type=(AVC|USER_AVC|SELINUX_ERR) /{s/msg=audit\([^)]*\) ?: ?//;s/ (pid|ino)=[0-9]+//g;p;}' |
        sort | uniq -c | sort -rn
    enforces
}

journal() {
    vm "sudo journalctl --no-pager -u osapi-nats -u osapi-controller -u osapi-agent -u 'osapi-privileged@*'"
}

"$@"
