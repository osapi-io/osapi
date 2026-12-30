# Apply

Install or update osapi on each host of a cluster file.

Run this on your computer. It reads the cluster file and checks it. With no
--file, the file is osapi-cluster.yaml in the directory of the osapi config
file, and that config file does not need to exist yet. A cluster file with no
url gets https://&lt;address&gt;:8080, with the address of the host of the
controller. It connects to each host over SSH as the user of the file, with its
key and then the keys of the SSH agent at SSH_AUTH_SOCK. With no key in the
file, it uses only the SSH agent. A key with a passphrase needs the SSH agent.
With ssh.jump, it goes through that jump host to each host, as ProxyJump of
OpenSSH does. The key of each host, and of the jump host, must be in
~/.ssh/known_hosts, and the user needs sudo with no password. It copies osapi of
this build to a host whose binary does not have its SHA-256: this binary, or for
a host of another OS or CPU the path of binaries in the file, or else the binary
of the release of this build. A binary with extensions, which osapi xbuild
built, has no release: the run refuses a platform with no path in binaries, and
downloads nothing. It verifies the checksums.txt of the release, and each binary
that it downloads, with attestations.jsonl of the release: the release workflow
of osapi signed them for the tag of this build. When one does not pass, the run
stops before it copies the binary, and the error has the file and the reason. A
download needs GitHub, and tuf-repo-cdn.sigstore.dev for the public keys of
Sigstore. The run does not verify this binary or a path of binaries. When the
controller of the config of the CLI answers, the run asks it to sign each binary
before the copy, and copies the signature beside it as /usr/local/bin/osapi.sig,
also on a host that has the binary, which osapi install on a host that has osapi
checks. When that controller does not answer, the run refuses a build for a host
that has osapi, before the copy. The first run has no controller: the first
install trusts the binary, and the run signs it after the controller starts.
--allow-unsigned installs a development build: the run signs nothing, each
install gets --allow-unsigned, and the spec lets the agents take the binary with
no signature. The output has the source of the binary of each platform, whether
the run verified it, and the build key that signed it. A host whose binary has
the SHA-256 of checksums.txt needs no download of it, and a run downloads the
binary of each platform once. Then it runs osapi install --url on the host of
NATS and the controller, and makes an admin token. A second run keeps the token
of osapi.yaml in the directory of the cluster file, when it is an admin token
for the URL that lives for 30 days more, and the controller accepts it. A new
build restarts NATS, which signs the permissions of its roles again, so a new
subject or bucket is not refused. The two roles can also be on two hosts. It
then runs osapi install --nats on the one, copies the credentials and the
certificate that NATS made to the other on the standard input of the session,
runs osapi install --controller there, and copies the public key of the
controller to the host of NATS. Each host must reach port 4222 of the host of
NATS, at its address in the file. Neither role moves to a different host later:
the run refuses it before it changes a host, and so it refuses a new address of
a NATS that has a host of its own. It also refuses a host with a key file of an
osapi from before the hybrid keys, such as controller.key, because this build
does not read it. Such a cluster needs a new install: run osapi cluster reset
with the file, then osapi cluster apply. On each other host it runs osapi
install --agent with a join token of one use, with the labels of the host, which
goes on the standard input of the session, never in a file or an argument. Each
install gets the privileged behaviors of its host, and the tracing of the file,
with its TLS. With tls in the file, it first writes osapi-cluster.conf, a
drop-in of the unit of NATS and of the controller, which loads the cert_file and
the key_file of tls.nats and tls.api on that host as credentials, and the
install gets --tls-credentials, which names them in the TLS of each config. The
controller loads those of NATS when NATS is on its host, and connects to NATS at
the host of the url, which the certificate names. A unit that runs starts again
after the install when a file of tls differs from the copy that the unit loaded,
such as a renewed certificate. tls.api needs an https url. On a host that has
the config of an agent, it runs the install again with no join token. Thus a
second run gives each host the build of this run and the labels of the file, and
the install restarts each component whose binary or config changed. Such a host
is updated in the output, or unchanged when the run changed nothing on it: its
build, its configs, its units, its drop-ins and its labels had the values of the
run. A spec that is the one of the controller gets no new revision, and the
output has the revision of the controller. After the spec, it reads the config
that the controller keeps for the agent of each such host, and sets the labels
of the file there when they differ: the agent applies them at once, with no
restart. A label that a person set with osapi client agent config update stays,
and a label that only the earlier spec had goes away. The config file of an
agent gets no labels. Each host names its agent with hostname: two hosts with
one name stop the run, and so does an agent that has neither the name nor an
address of its host. For an https URL, it trusts only the certificate whose
fingerprint the host of the controller reports, so a self-signed one works. Then
it enables install on each host, with osapi agent privileged enable, at each
run. The Cluster reconciler upgrades and fixes a host through its agent with
install update. The broker runs that work only when the enabled list names
install. install is root equivalent. It writes the units, the configs and the
binaries of the services that root starts. It also loads the SELinux module and
the AppArmor profile. Thus each host of a cluster has one root-equivalent
behavior enabled, also when the cluster file gives it no privileged list. The
privileged list of a host names what its agent can do as root beyond that. Then
it reads the machine ID of the agent with osapi pki key get. It removes from the
object store each binary of the name
osapi-&lt;version&gt;-&lt;os&gt;-&lt;arch&gt; that the Cluster spec on the
controller does not name and that the run does not upload, because no host moves
to it. A file with another name stays. The output names each binary that it
removed. It uploads the binary of each platform to the object store as
osapi-&lt;version&gt;-&lt;os&gt;-&lt;arch&gt;, and asks the controller to sign
it with the build key of the fleet: a release with its version, after its
attestation passed, and a build of osapi xbuild with the module of each
extension and the powers that each declares. The admin token has build:sign. The
controller signs a build only when an admin approved each module at its version
with its go.sum hash. A module with no decision stops the run with the ID of its
request: approve it with osapi client extension approval approve --id
&lt;id&gt;, then run apply again. Then it writes the Cluster spec to the
controller with the admin token. The spec has the tracing and the config of the
file in the config of each component, each value as the type of its key, and the
config of each host in its line. A key of the config of a host replaces the same
key of the file for that host. The install does not set the keys of config: the
Cluster reconciler writes them at the first reconcile of each host. At the end
it writes osapi.yaml in the directory of the cluster file, with mode 0600. The
file has the URL, the fingerprint of the certificate and the admin token, and
keeps each other key and comment that it had. Give it to osapi with -f. A run
that cannot write the file stops before it connects to a host. So does a run
whose file would be the config of an agent of this computer. When the run itself
installs that agent, the config of the agent stays, and only the output has the
token. It prints the URL, the admin token, the revision of the spec and the path
of that file. A host with remove: true leaves the cluster. The run opens no
connection to it: the Cluster reconciler removes osapi from it, with its configs
and its state, and deletes its admission record. A host that is off waits until
it answers. The machine ID of the host comes from machine_id of its line, from
the Cluster spec, or from the agent with its name or address. With none, the run
stops. Delete the line when osapi client reconciler get --name cluster shows the
note removed. To add the host again, delete remove and machine_id from its line.
A line that goes with no remove changes nothing on the host: the run names each
such host that the controller still admits, with the line that removes it. A
rollout block stages the change in batches. The plan has each host with only the
role agent and no remove, in the order of the file, and the spec keeps it: each
item of batches makes a batch of its size, a count of hosts or a percent of the
plan, rounded up, and the last item repeats until each host has a batch. A host
of the plan that has an agent gets no build and no install over SSH: it is
planned in the output, and the Cluster reconciler updates it in its batch. A new
host gets the install over SSH, and the hosts of NATS and the controller are
updated first, as with no rollout. A batch starts when each host of the batch
before it is done, failed or held, and each of its gates is open: an approval
gate waits for osapi client cluster rollout approve. More failed hosts than
max_failures stop the rollout. A host whose agent is not in the registry a
minute after its batch starts is held, not failed. osapi client cluster rollout
resume retries the failed and the held hosts. The run then waits until the
Cluster reconciler is done with the new revision of the spec on each host that
stays. It ends with exit code 1 when no other host is done in 5 minutes, when
the reconciler ended the work on each host that is left, or when the reconciler
is paused. It still prints its output, with the reason of each late host in
error, and it wrote osapi.yaml before the wait. Fix the cause that the error
names. The reconciler tries a host with an error again by itself, and osapi
client reconciler run --name cluster tries each host now. osapi client
reconciler get --name cluster shows the result of each host. For a host with no
admitted agent, start its agent or run apply again. With --wait, it then reads
the list of the agents until the agent of each host that stays is Ready. The
reconciler is done with a host whose agent its update restarts only when the new
process of the agent runs, so the old process does not end the wait. After
--wait-timeout, 5m by default, it ends with exit code 1, and each host whose
agent is not Ready has the reason in error: the state of its agent, or that the
list has no agent with its machine ID. While it runs, it shows each phase:
check, connect, install, spec, wait and, with --wait, ready. On a terminal the
view updates in place, with the count of the hosts in each state, the batch and
the gate of a rollout, and each host that failed, is held or is late. Off a
terminal, or with NO_COLOR, it prints one line for each event. With --json it
prints one JSON object for each event, then the result. The output counts the
hosts in each state, and lists only the hosts that need attention. Each host is
in hosts of --json. The run keeps its audit entry, cluster.apply with the user
of this computer, its name, the version, the hosts and the result, in
osapi-cluster.audit beside the osapi config file. It gives the entry to the
controller at the end, or the next run that reaches the controller gives it.

```bash
osapi cluster apply [flags]
```

## Examples

```bash
# With no --file, it reads osapi-cluster.yaml in the directory of the osapi config file
osapi cluster apply --file osapi-cluster.yaml

# A second run of the same file and build changes no host, and writes no new revision
osapi cluster apply --file osapi-cluster.yaml

# A host with remove: true is leaving. A host whose line is gone keeps osapi, and the run names it
osapi cluster apply --file osapi-cluster.yaml

# A late host has the reason in error, and the exit code is 1
osapi cluster apply --file osapi-cluster.yaml

# It returns when each agent is Ready, or exits 1 with each agent that is not
osapi cluster apply --file osapi-cluster.yaml --wait --wait-timeout 10m

# A run of a new build removes each binary that the Cluster spec does not name
osapi cluster apply --file osapi-cluster.yaml

# A development build, which no key of the fleet signs
osapi cluster apply --file osapi-cluster.yaml --allow-unsigned
```

## Result

With no --file, it reads osapi-cluster.yaml in the directory of the osapi config
file:

```ansi
$ osapi cluster apply --file osapi-cluster.yaml
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mURL:[0m          https://ops.example.com
  [38;2;10;143;176mAdmin token:[0m  eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl
  [38;2;10;143;176mRevision:[0m     1
  [38;2;10;143;176mConfig:[0m       osapi.yaml
  [38;2;10;143;176mHosts:[0m        installed:2

[1;38;2;255;0;255mBinaries (2):[0m
  [38;2;176;48;176mPLATFORM     [0m[38;2;176;48;176mSOURCE                [0m[38;2;176;48;176mVERIFIED                [0m[38;2;176;48;176mBUILD KEY[0m
  linux/amd64  /usr/local/bin/osapi  not a verified release  not signed
  linux/arm64  release v1.0.0        yes                     not signed
```

With `--json`, the command prints:

```json
{
  "url": "https://ops.example.com",
  "token": "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
  "revision": 1,
  "config": "osapi.yaml",
  "state_counts": {
    "installed": 2
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "installed"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "installed"
    }
  ],
  "binaries": [
    {
      "platform": "linux/amd64",
      "source": "/usr/local/bin/osapi"
    },
    {
      "platform": "linux/arm64",
      "source": "release v1.0.0",
      "verified": true
    }
  ]
}
```

A second run of the same file and build changes no host, and writes no new
revision:

```ansi
$ osapi cluster apply --file osapi-cluster.yaml
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mURL:[0m          https://ops.example.com
  [38;2;10;143;176mAdmin token:[0m  eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl
  [38;2;10;143;176mRevision:[0m     1
  [38;2;10;143;176mConfig:[0m       osapi.yaml
  [38;2;10;143;176mHosts:[0m        unchanged:2

[1;38;2;255;0;255mBinaries (1):[0m
  [38;2;176;48;176mPLATFORM     [0m[38;2;176;48;176mSOURCE                [0m[38;2;176;48;176mVERIFIED                [0m[38;2;176;48;176mBUILD KEY[0m
  linux/amd64  /usr/local/bin/osapi  not a verified release  not signed
```

With `--json`, the command prints:

```json
{
  "url": "https://ops.example.com",
  "token": "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
  "revision": 1,
  "config": "osapi.yaml",
  "state_counts": {
    "unchanged": 2
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "unchanged"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "unchanged"
    }
  ],
  "binaries": [
    {
      "platform": "linux/amd64",
      "source": "/usr/local/bin/osapi"
    }
  ]
}
```

A host with remove: true is leaving. A host whose line is gone keeps osapi, and
the run names it:

```ansi
$ osapi cluster apply --file osapi-cluster.yaml
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mURL:[0m          https://ops.example.com
  [38;2;10;143;176mAdmin token:[0m  eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl
  [38;2;10;143;176mRevision:[0m     2
  [38;2;10;143;176mConfig:[0m       osapi.yaml
  [38;2;10;143;176mHosts:[0m        leaving:1, updated:1

[1;38;2;255;0;255mBinaries (1):[0m
  [38;2;176;48;176mPLATFORM     [0m[38;2;176;48;176mSOURCE                [0m[38;2;176;48;176mVERIFIED                [0m[38;2;176;48;176mBUILD KEY[0m
  linux/amd64  /usr/local/bin/osapi  not a verified release  not signed

[1;38;2;255;209;0mDropped hosts, which keep osapi (1):[0m
  [1m192.0.2.12[0m
    [38;2;138;138;138mMachine ID: 6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46[0m
    [38;2;138;138;138mLine that removes it: - {address: 192.0.2.12, machine_id:[0m
    [38;2;138;138;138m6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46, roles: [agent], remove: true}[0m
```

With `--json`, the command prints:

```json
{
  "url": "https://ops.example.com",
  "token": "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
  "revision": 2,
  "config": "osapi.yaml",
  "state_counts": {
    "leaving": 1,
    "updated": 1
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "updated"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "leaving"
    }
  ],
  "binaries": [
    {
      "platform": "linux/amd64",
      "source": "/usr/local/bin/osapi"
    }
  ],
  "dropped": [
    {
      "address": "192.0.2.12",
      "machine_id": "6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46",
      "line": "- {address: 192.0.2.12, machine_id: 6e0bd0b1c7a04d0e9b7f3c2a5d8e1f46, roles: [agent], remove: true}"
    }
  ]
}
```

A late host has the reason in error, and the exit code is 1:

```ansi
$ osapi cluster apply --file osapi-cluster.yaml
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mURL:[0m          https://ops.example.com
  [38;2;10;143;176mAdmin token:[0m  eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl
  [38;2;10;143;176mRevision:[0m     3
  [38;2;10;143;176mConfig:[0m       osapi.yaml
  [38;2;10;143;176mHosts:[0m        updated:2

[1;38;2;255;0;255mHosts that need attention (1):[0m
  [38;2;176;48;176mADDRESS     [0m[38;2;176;48;176mROLES  [0m[38;2;176;48;176mSTATE    [0m[38;2;176;48;176mERROR[0m
  192.0.2.11  agent  updated  the registry has no admitted agent for it

[1;38;2;255;209;0mBinaries (1):[0m
  [38;2;176;143;0mPLATFORM     [0m[38;2;176;143;0mSOURCE                [0m[38;2;176;143;0mVERIFIED                [0m[38;2;176;143;0mBUILD KEY[0m
  linux/amd64  /usr/local/bin/osapi  not a verified release  not signed
```

With `--json`, the command prints:

```json
{
  "url": "https://ops.example.com",
  "token": "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
  "revision": 3,
  "config": "osapi.yaml",
  "state_counts": {
    "updated": 2
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "updated"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "updated",
      "error": "the registry has no admitted agent for it"
    }
  ],
  "attention": [
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "updated",
      "error": "the registry has no admitted agent for it"
    }
  ],
  "binaries": [
    {
      "platform": "linux/amd64",
      "source": "/usr/local/bin/osapi"
    }
  ]
}
```

It returns when each agent is Ready, or exits 1 with each agent that is not:

```ansi
$ osapi cluster apply --file osapi-cluster.yaml --wait --wait-timeout 10m
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mURL:[0m          https://ops.example.com
  [38;2;10;143;176mAdmin token:[0m  eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl
  [38;2;10;143;176mRevision:[0m     4
  [38;2;10;143;176mConfig:[0m       osapi.yaml
  [38;2;10;143;176mHosts:[0m        unchanged:1, updated:1

[1;38;2;255;0;255mHosts that need attention (1):[0m
  [38;2;176;48;176mADDRESS     [0m[38;2;176;48;176mROLES  [0m[38;2;176;48;176mSTATE    [0m[38;2;176;48;176mERROR[0m
  192.0.2.11  agent  updated  its agent is Cordoned, not Ready

[1;38;2;255;209;0mBinaries (1):[0m
  [38;2;176;143;0mPLATFORM     [0m[38;2;176;143;0mSOURCE                [0m[38;2;176;143;0mVERIFIED                [0m[38;2;176;143;0mBUILD KEY[0m
  linux/amd64  /usr/local/bin/osapi  not a verified release  not signed
```

With `--json`, the command prints:

```json
{
  "url": "https://ops.example.com",
  "token": "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
  "revision": 4,
  "config": "osapi.yaml",
  "state_counts": {
    "unchanged": 1,
    "updated": 1
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "unchanged"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "updated",
      "error": "its agent is Cordoned, not Ready"
    }
  ],
  "attention": [
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "updated",
      "error": "its agent is Cordoned, not Ready"
    }
  ],
  "binaries": [
    {
      "platform": "linux/amd64",
      "source": "/usr/local/bin/osapi"
    }
  ]
}
```

A run of a new build removes each binary that the Cluster spec does not name:

```ansi
$ osapi cluster apply --file osapi-cluster.yaml
[1;38;2;0;213;255mCluster:[0m
  [38;2;10;143;176mURL:[0m               https://ops.example.com
  [38;2;10;143;176mAdmin token:[0m       eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl
  [38;2;10;143;176mRevision:[0m          5
  [38;2;10;143;176mConfig:[0m            osapi.yaml
  [38;2;10;143;176mHosts:[0m             updated:2
  [38;2;10;143;176mRemoved binaries:[0m  osapi-v0.9.0-linux-amd64

[1;38;2;255;0;255mBinaries (1):[0m
  [38;2;176;48;176mPLATFORM     [0m[38;2;176;48;176mSOURCE                [0m[38;2;176;48;176mVERIFIED                [0m[38;2;176;48;176mBUILD KEY[0m
  linux/amd64  /usr/local/bin/osapi  not a verified release  not signed
```

With `--json`, the command prints:

```json
{
  "url": "https://ops.example.com",
  "token": "eyJhbGciOiJIUzI1NiIsImtpZCI6ImRlZmF1bHQifQ.eyJzdWIiOiJvc2FwaS1jbHVzdGVyLWFwcGx5In0.c2lnbmF0dXJl",
  "revision": 5,
  "config": "osapi.yaml",
  "state_counts": {
    "updated": 2
  },
  "hosts": [
    {
      "address": "192.0.2.10",
      "roles": ["nats", "controller", "agent"],
      "state": "updated"
    },
    {
      "address": "192.0.2.11",
      "roles": ["agent"],
      "state": "updated"
    }
  ],
  "binaries": [
    {
      "platform": "linux/amd64",
      "source": "/usr/local/bin/osapi"
    }
  ],
  "removed": ["osapi-v0.9.0-linux-amd64"]
}
```

## Flags

| Flag               | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | Default |
| ------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--allow-unsigned` | Install the binaries with no signature of the fleet: a development build. The run asks the controller to sign nothing, each install of a host gets --allow-unsigned, and the spec allows it for the upgrades of the agents                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |         |
| `--file`           | The cluster file, as YAML. The default is osapi-cluster.yaml in the directory of the osapi config file, which --osapi-file or OSAPI_OSAPIFILE names. It has url, the URL of the controller, which is https with the address of its host and port 8080 when the file has none; ssh, the user, the private key, which the SSH agent at SSH_AUTH_SOCK can replace, and a jump host; tracing, the otlp_endpoint of the traces of each component, its tls (enabled, server_name and ca_file), and the url where a person views the traces and the controller reads them; tls, the cert_file and the key_file on its host that the API (api) and NATS (nats) serve, which the unit of each loads as credentials; config, the keys of osapi config of nats, of controller and of agent, each with its value, which the Cluster reconciler writes; hosts, each with its address, its roles, its labels and the behaviors that its root broker runs work for, or with remove: true for a host that leaves the cluster, whose line can have its machine_id; binaries, a path for each platform of another OS or CPU; and rollout, which changes the hosts with only the role agent in batches, with max_failures, the failed hosts that it allows, and batches, each with a size, a count such as 1 or a percent such as 25%, and the gates that open it, such as kind: approval. The last item repeats until each host has a batch |         |
| `--wait`           | After the Cluster reconciler is done, wait until the agent of each host of the file that stays is Ready in the list of the agents, or exit 1 with the state of each one that is not after --wait-timeout                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |         |
| `--wait-timeout`   | How long --wait waits for the agents to be Ready, as a Go duration such as 5m                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | `5m`    |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
