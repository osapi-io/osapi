---
sidebar_position: 4
title: 4. Join hosts
---

# 4. Join hosts

Each managed host runs an agent. An agent gets no job until the controller
admits it. There are two ways to admit an agent:

- **A join token.** You make the token on the controller, and give the host its
  join string. The token admits the host at once. The host needs the join string
  and nothing else. Use it for each fleet, and for hosts that come up on their
  own.
- **An admin admits each host.** The agent has its NATS settings in its config,
  and asks to join. It waits as `pending` until an admin admits it, with the
  fingerprint that the host shows.

## Join with a token

### 1. Make a join token

On the host of the controller:

```bash
osapi controller join token create --expires 24h --uses 50 --labels group=web
```

The command prints the join string one time. Each agent that joins with it gets
the labels of the token. The string has the address of NATS, the namespace, the
fingerprint of the server's certificate, and a bootstrap user that can send the
join request and nothing else. The addresses are `controller.join.urls`: one
server, or each server of a cluster.

```bash
osapi controller join token list                # expiry and uses left
osapi controller join token revoke --id <id>    # it admits no more hosts
```

`--transport https` makes a string for a join over the controller's API in place
of NATS. That agent needs its NATS settings in its config, and the API needs
TLS.

### 2. Give the host the join string

On the host, `/etc/osapi/osapi.yaml` needs only the join string:

```yaml
agent:
  join: tls://nats.example.com:4222?creds=...&fp=SHA256%3A...&ns=osapi&token=osapi_jt_...
```

`agent.labels` in this file adds labels to the labels of the token. A label of
the token has priority over a label of the file with the same key. The
controller counts only the labels of the token, and the labels of its config of
the agent over them. A label that only the file has is a reported label, and it
selects no secret and no scope. Refer to
[Change the labels and the settings of an agent](fleet.md#change-the-labels-and-the-settings-of-an-agent).

### 3. Start the agent

Install the agent as a service, as in
[Run the agent as a service](#run-the-agent-as-a-service). The agent runs as the
`osapi` user, and keeps its keys in `agent.pki.key_dir`,
`/var/lib/osapi/agent/pki` by default.

At its first start, the agent:

1. makes its signing key and its encryption key;
1. connects to NATS as the bootstrap user, and checks the server's certificate
   against the fingerprint of the string;
1. sends the join request, signed with its key;
1. gets the controller's key and its own NATS user, and connects as that user.

Then it takes jobs. A join that fails, such as with an expired token, stops the
agent with the reason.

A name is for one host. The controller refuses a join with a hostname that a
different admitted host has, online or offline, and the token keeps its use. The
error names the host that holds the name. Give the new host a different
hostname, or delete the admission of the old host. A host that joins again with
its own machine ID keeps its name. A join can take a name and then not keep it,
such as when the controller stops during the join. The name is free again after
`controller.pki.name_grace_period`, 5 minutes by default.

### What the host keeps

The join string is used one time. After the join, the agent keeps what it needs
in `agent.pki.key_dir`:

| File                      | What it is                                                                                             |
| ------------------------- | ------------------------------------------------------------------------------------------------------ |
| `agent.skey`, `agent.pub` | The signing key of the agent. The controller admitted it.                                              |
| `agent.kkey`              | The encryption key. Secrets sealed for this host open with it.                                         |
| `enrolled-controller.pub` | The controller's key. The agent checks each job with it.                                               |
| `nats.creds`              | Its NATS user, in operator mode. It renews it before it expires.                                       |
| `nats-join.json`          | Its NATS server, its user for static users, and the SHA-256 of the join string.                        |
| `nats-join-ca.pem`        | The certificate of the server, when no public CA issued it: of the join, or of the last rotation.      |
| `nats-cert-serial`        | The serial of the last record of the NATS certificate that the agent took. It refuses an older record. |

After the join, the agent checks the NATS server's certificate in one of two
ways:

- A CA that the host trusts, such as Let's Encrypt, issued it. The agent keeps
  the name of the certificate as `agent.nats.tls.server_name`, and checks the
  certificate against the host's roots. Thus a renewal of the certificate
  changes nothing. The agent can dial an address that the certificate does not
  name, such as a private address of the server.
- No such CA issued it, as for osapi's self-signed certificate. The agent trusts
  `nats-join-ca.pem`, the certificate that the join string pinned.
  `osapi client pki nats rotate` gives each agent the new certificate, which the
  agent keeps in that file. A join again replaces the file.

A `server_name`, a `ca_file` or a `fingerprint` in the agent's own config wins
over both.

Each file with a secret has mode 0600. At each later start, the agent reads
these files and connects. With the same `agent.join`, it does not join again,
and it uses no token. Thus a reboot needs nothing from you, when the agent runs
as a service. Do not delete this directory: without it, the host has no key that
the controller admitted.

## Run the agent as a service

One command, as root, makes the agent's user, writes the config with the join
string, installs the agent and its root broker as services, and starts them.
`--join -` reads the join string from standard input, so `ps` and the shell
history do not show it. The command refuses a join string in the flag:

```bash
sudo osapi install --agent --join - --labels group=web --privileged sysctl,hostname < join.txt
sudo osapi install --agent --dry-run    # each step that it would change, and no change
sudo osapi uninstall                    # stop them and remove the services
sudo osapi uninstall --purge            # also the config and the keys
```

`--privileged` names the behaviors whose work the root broker runs. Change the
list later with `osapi agent privileged enable` and `disable`.
[Least privilege](secure/least-privilege.md#enable-a-behavior) tells more.

The command runs the `install` behavior, which does these steps. A second run
changes only what drifted, and restarts the agent only when its unit, its config
or the binary changed. `--restart` restarts it:

1. It makes the `osapi` user and the `osapi-admin` group, when the host does not
   have them.
1. It writes `/etc/osapi/osapi.yaml` with mode 0600, owned by the agent's user,
   only when the host does not have it. With `--join`, a host that has the
   config refuses: remove the config, or run `osapi uninstall --purge` first.
   The install also refuses a join string that is not a NATS join string
   (`nats://` or `tls://`). An `osapi://` join gives the agent no NATS settings,
   and the agent cannot read the files of the NATS server of this host. Give a
   NATS join string of `osapi controller join token create`. Without `--join`,
   the install also checks a config with no NATS join string (`nats://` or
   `tls://`) whose agent connects to NATS at `localhost` or a loopback address.
   An `osapi://` join gives the agent no NATS settings, thus the install checks
   a config with that join too. It refuses the config when the config has no
   auth of its own, or no `ca_file` and no `fingerprint` while its TLS is on.
   Such an agent uses the certificate or the credentials of the NATS server of
   this host, and it cannot read them. Set `agent.join` to a NATS join string of
   `osapi controller join token create`, or give the agent a `ca_file` or a
   `fingerprint`, and an auth of its own that it can read.
1. It makes the state directory of the agent, `/var/lib/osapi/agent`, owned by
   the agent's user with mode 0711, in `/var/lib/osapi`, which root owns with
   mode 0755. It also makes `/var/lib/osapi/privileged`, the directory of the
   rescue, owned by root with mode 0711.
1. It makes the key directory, owned by the agent's user and the admin group,
   with mode 2750. The admin group reads the public files, and only the agent
   reads its private keys.
1. It writes the enabled list, `/etc/osapi/privileged/enabled`.
1. It widens `net.ipv4.ping_group_range` with `sysctl create` when the range
   does not hold the group of `osapi` ([Ping](secure/least-privilege.md#ping)).
   It writes the range in `/etc/sysctl.d/osapi-net.ipv4.ping_group_range.conf`.
1. It writes six units in `/etc/systemd/system`:
   - `osapi-agent.service`, which runs the agent as `osapi` in
     [its sandbox](secure/least-privilege.md#the-agents-unit).
   - `osapi-privileged.socket` and `osapi-privileged@.service`, the root broker.
   - `osapi-rescue-boot.service`, which does the
     [rescue](../usage/cli/agent/rescue.md) of each pending change at boot.
   - `osapi-rescue@.service`, which does the rescue of one job.
   - `osapi-netplan-check@.service`, which checks the netplan config of one job.
1. It enables `osapi-rescue-boot.service`. It enables and starts
   `osapi-privileged.socket` and `osapi-agent.service`.

To see the state of the services:

```bash
systemctl status osapi-agent osapi-privileged.socket
```

Do not run the agent as root. The agent never needs root: the broker does each
operation that needs it.

## Join a machine with no SSH

Nothing connects to the machine that joins. It gets osapi from GitHub with the
install script of the release, and joins over NATS. The script runs on Linux and
macOS, on `amd64` and `arm64`. v0.3.0 and the releases before it have no script.

### 1. Set up the first machine

The first machine runs NATS and the controller. Install them, and make a join
token with one use for each other machine:

```bash
curl -fsSLO https://github.com/osapi-io/osapi/releases/latest/download/install.sh
sudo sh install.sh
sudo osapi install --url https://ops.example.ts.net
sudo osapi -f /etc/osapi/controller.yaml controller join token create --expires 1h --uses 3 --labels group=web
```

The script compares the binary with `checksums.txt`. When the machine has the
[GitHub CLI](https://cli.github.com), it also verifies the attestation of the
binary. The output names the version and the check. If a check fails, the script
installs nothing. To check the script itself, verify `install.sh` as
[Verify a release](secure/verify-a-release.md) verifies a binary.

### 2. Install each other machine

Put the join string in the file `join.txt` on the machine, with mode 0600. Then
run the script with `--join`. It installs osapi, and then the agent as a
service:

```bash
curl -fsSLO https://github.com/osapi-io/osapi/releases/latest/download/install.sh
sudo sh install.sh --join join.txt
rm join.txt
```

- `--version v0.4.0` installs that release. Use the version of the controller.
- `--join -` reads the join string from standard input. It does not work in
  `curl ... | sh`, where standard input is the script.
- The script refuses a join string as the value of `--join`, because `ps` shows
  it.

### Join at the first boot

A cloud machine can join at its first boot. Give this file to cloud-init, as the
user data of the machine:

```yaml
#cloud-config
packages: [curl]
write_files:
  - path: /run/osapi-join.txt
    permissions: '0600'
    content: 'tls://nats.example.ts.net:4222?creds=...&fp=...&token=...'
runcmd:
  - curl -fsSLo /run/install.sh
    https://github.com/osapi-io/osapi/releases/download/v0.4.0/install.sh
  - sh /run/install.sh --version v0.4.0 --join /run/osapi-join.txt
  - rm -f /run/osapi-join.txt
```

If the machine does not join, read `/var/log/cloud-init-output.log` on it.

The last line removes the file, but the user data keeps the join string. These
can read the user data:

- root on the machine, in the copy that cloud-init keeps
- each process on the machine, when the metadata service of the cloud gives the
  user data with no login
- each person whose cloud account can read the settings of the machine

Each of them can join a machine with the string while the token has a use left.
That machine gets the labels of the token, the jobs for those labels and the
secrets of those jobs. Thus give the token a short life and only the uses that
you need. Revoke a token that has uses left when all the machines joined:
`osapi controller join token revoke --id <id>`. Put no other secret in the user
data.

### Upgrade such a machine

`osapi cluster apply` connects over SSH, so it does not upgrade these machines.
Upgrade each one in one of two ways:

- On the machine, run the script with no `--join`. Then run
  `sudo osapi install --agent`, which restarts the agent with the new binary.
  The install checks the attestation of the release, so the machine needs GitHub
  and `tuf-repo-cdn.sigstore.dev`.

- Through the controller. First, let the machine take an install from the
  controller. Run this on it one time, or add it to `runcmd` with no `sudo`:

  ```bash
  sudo osapi agent privileged enable --name install
  ```

  A controller that can install a binary has root on the machine. Then upload
  the new binary, and upgrade the machines of its CPU. The SHA-256 of the binary
  is in `checksums.txt` of its release. An agent installs only a binary that a
  build key of the fleet signed, and it cannot check the attestation of a
  release. `osapi cluster apply` signs each binary that it uploads. For a
  release that you upload yourself,
  [verify the release](secure/verify-a-release.md), then give
  `--allow-unsigned`:

  ```bash
  osapi client file upload --name osapi-0.5.0 --file osapi_0.5.0_linux_amd64
  osapi client node install update --target group:web --components agent \
      --binary /usr/local/bin/osapi --object osapi-0.5.0 --sha256 <sha256> \
      --allow-unsigned
  ```

## Admit each host by hand

An agent with no join string, and with its NATS settings in its config, asks to
join at its first start. It asks again each 10 seconds until an admin decides.

```bash
osapi pki key get --name agent                      # on the host: its machine ID, its fingerprint, and the admit command
osapi client admission list --state pending         # the hosts that wait
osapi client admission admit --machine-id <id> --fingerprint SHA256:...
osapi client admission reject --machine-id <id> --reason "unknown host"
```

Compare the fingerprint that the host shows with the fingerprint of the pending
record before you admit it. `controller.pki.auto_admit: true` admits each host
with no admin. Use it only on a test fleet.

## Hosts from an image

- Ship the image with an empty `/etc/machine-id`, so that systemd makes one at
  the first boot. The machine ID is the identity of the agent. Two clones with
  one machine ID are one host to osapi.
- Put the join string in the image or in the launch template, with a token that
  has enough uses and an expiry later than the life of the image.
  [Others can read it there](#join-at-the-first-boot).
- Target the hosts by their labels, such as `--target group:web`, not by their
  hostnames.
- Set `controller.pki.delete_after`, such as `24h`. Then the `stale-machine`
  [reconciler](../development/reconcilers.md) deletes a host that went away, and
  the host leaves no record.

## Remove a host

```bash
osapi client admission revoke --machine-id <id>   # you do not trust it: its key stops at once
osapi client admission delete --machine-id <id>   # it goes on purpose, such as before a rebuild
```

After `delete`, the host is new to osapi. A rebuilt host joins again with a join
string. On a host that you do not rebuild, stop the agent and empty its
`agent.pki.key_dir` first. Then it makes new keys, and uses the join string of
its config with a token that has a use left.

A host of a cluster file leaves with `remove: true` on its line and a run of
`osapi cluster apply`. The `cluster` reconciler removes osapi from the host
through its agent, and then deletes the machine. A host that is off waits, with
the note `pending removal`, until it answers. When
`osapi client reconciler get --name cluster` shows the note `removed`, delete
the line.

## Move hosts to a different NATS server

Give NATS a DNS name, and set `controller.join.urls` to that name before the
hosts join. Each agent keeps the name of its join in `nats-join.json`. It
reconnects to NATS with no limit, and it looks up the name again at each
attempt. Thus NATS can move to a different host with no join, when the new host:

- has the same DNS name,
- serves the same certificate, or a certificate that a root of the agent's
  system verifies for that name, and
- has the JetStream store of the old host, from
  `nats.server.jetstream.store_dir`.

The certificate must have the DNS name in its subject alternative names. With a
self-signed certificate, the agent pins that certificate, so the new host must
serve it.

osapi does not cluster NATS servers. Thus you cannot add the new server beside
the old one and then remove the old one.

A move to a different name, or to a different self-signed certificate, needs a
join of each host. The controller does not push NATS settings to an agent:

1. Set `controller.join.urls` to the new address of NATS, and make a token with
   a use for each host, and the labels of the hosts:

   ```bash
   osapi controller join token create --uses 10 --labels group=web
   ```

2. On each host, set `agent.join` to the new join string, and restart the agent.
   Do not remove a file of `agent.pki.key_dir`: with its keys, the host stays
   the same machine to osapi.

The agent keeps the SHA-256 of the join string that it used, in
`nats-join.json`. The new string is different, so the agent joins with it and
the keys that it has, and its log says so. The controller admits it again, and
the token gives its labels. The agent replaces its earlier join only after the
new join worked. If the new join fails, put the old string back, and the agent
connects as before.

A join that an older osapi made has no SHA-256. The first start of the new osapi
uses that join and adds the SHA-256 of the string that the config has then. Thus
start the new osapi one time before you change `agent.join`.

A new certificate on the same address does not need a join.
`osapi client pki nats rotate` gives it to each agent.

## Check it

```bash
osapi client admission list                      # each host, its state, online or not
osapi client admission get --machine-id <id>     # the token that admitted it, as join_token
osapi client agent list                          # each agent that runs, with its labels
osapi client agent get --hostname <host>         # its timeline: admitted, started
```

On the Admission page of the UI, a red dot next to a host means that it is
offline: it has not reported for some time. [Troubleshoot](troubleshoot.md) has
the causes.

Next: [Run the fleet](fleet.md).
