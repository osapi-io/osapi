# Apply

Install or update osapi on each host of a cluster file.

Run this on your computer. It installs or updates osapi on each host of the
cluster file over SSH, writes the Cluster spec to the controller, and waits
until the Cluster reconciler gives each host its config. With no --file, the
file is osapi-cluster.yaml in the directory of the osapi config file, which does
not need to exist yet. A second run of the same file and build changes nothing.

The steps:

- check: It checks the file with the rules of osapi cluster validate. A file
  with no url gets https://&lt;address&gt;:8080 of the host of the controller.
  The run stops when it cannot write osapi.yaml beside the file, or when that is
  the config of an agent of this computer.
- connect: It connects to each host over SSH as the user of the file, with its
  key, then the keys of the SSH agent at SSH_AUTH_SOCK, through ssh.jump when
  the file has it. A key with a passphrase needs the SSH agent. The user needs
  sudo with no password.
- install: It copies this build to each host whose binary has a different
  SHA-256. A host of another OS or CPU gets its path in binaries, or the binary
  of the release of this build. It runs osapi install --url on the host of NATS
  and the controller, and makes an admin token. It keeps the admin token of
  osapi.yaml when it lives for 30 days more and the controller accepts it. It
  runs osapi install --agent on each other host, with a join token of one use on
  the standard input. A host that has an agent gets the install again with no
  join token. Each install gets the privileged behaviors of its host, and the
  tracing and the tls of the file. NATS and the controller can be on two hosts,
  but neither role moves to another host.
- spec: It uploads the binary of each platform, and writes the Cluster spec. It
  sets the labels of the file in the config of each agent: a label that a person
  set with osapi client agent config update stays. Two hosts whose agents have
  one hostname stop the run. Then it writes osapi.yaml beside the file, with
  mode 0600: the URL, the fingerprint of the certificate and the admin token.
  Give it to osapi with -f.
- wait: It waits until the Cluster reconciler is done with the revision of the
  spec on each host that stays.
- ready: With --wait, it waits until the agent of each host is Ready.

Safety:

- Verification: The key of each host must be in ~/.ssh/known_hosts. A binary of
  a release must have the SHA-256 of checksums.txt and the attestation of the
  release workflow of osapi, else the run stops before the copy. The run does
  not verify this binary or a path of binaries. For an https url, it trusts only
  the certificate whose fingerprint the host of the controller reports.
- Signatures: The controller of the config of the CLI signs each binary before
  the copy, as /usr/local/bin/osapi.sig. When it does not answer, the run
  refuses a build for a host that has osapi. A build with extensions needs an
  approval of each module: osapi client extension approval approve --id
  &lt;id&gt;. --allow-unsigned installs a development build with no signature.
- The first install: The first run has no controller, so the first install
  trusts the binary. The run signs it after the controller starts. Before it
  writes the spec, it copies the signature to each host that does not have it.
  It also copies it to each host of the plan of a rollout.
- Root: Each run enables install, which is root equivalent, on each host. The
  Cluster reconciler upgrades and fixes each host through it.

A host with remove: true leaves the cluster: the run does not connect to it, and
the reconciler removes osapi from it. A line that goes with no remove changes
nothing on its host, and the output names each such host. A rollout block
changes the hosts with only the role agent in batches, and the reconciler
updates each one in its batch. Approve a gate with osapi client cluster rollout
approve.

While it runs, it shows each phase. On a terminal the view updates in place,
with the count of the hosts in each state, the batch and the gate of a rollout,
and each host that failed, is held or is late. Off a terminal, or with NO_COLOR,
it prints one line for each event. With --json it prints one JSON object for
each event, then the result. osapi cluster status --watch shows the view again.
The output counts the hosts in each state, and lists each host that needs
attention, with the reason. Each host is in hosts of --json.

The run exits 1 when a host is late after 5 minutes with no progress, when the
reconciler is paused or ended the work on each late host, when the rollout
stopped, or when an agent is not Ready after --wait-timeout. Fix the cause that
the error names. The run keeps its audit entry, cluster.apply, in
osapi-cluster.audit beside the cluster file, and gives it to the controller at
the end, with the entry install.migrate of each migration that the install of a
host with no controller ran. The install of the host of the controller writes
the entry of each of its migrations.

With --dry-run it changes no host. It writes a copy of this build, which only
root can write, to /run/osapi-plan on each host, after the check of a build that
apply does, and runs its install --dry-run. Then it removes the copy. Each host
has the steps that the install would change, and the state of each migration of
this build, with what each pending one changes.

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

# What the upgrade to this build changes on each host, from the plan of a copy of this build
osapi cluster apply --file osapi-cluster.yaml --dry-run --json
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
| `--allow-unsigned` | Install the binaries with no signature of the fleet: a development build. The run asks the controller to sign nothing, each install of a host gets --allow-unsigned, and the spec allows it for the upgrades of the agents. Each host gets /etc/osapi/privileged/allow-unsigned                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                           |         |
| `--dry-run`        | Print what the install of this build would change on each host, and change nothing: a copy of this build that only root can write runs its install --dry-run on each host, and the run removes it                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         |         |
| `--file`           | The cluster file, as YAML. The default is osapi-cluster.yaml in the directory of the osapi config file, which --osapi-file or OSAPI_OSAPIFILE names. It has url, the URL of the controller, which is https with the address of its host and port 8080 when the file has none; ssh, the user, the private key, which the SSH agent at SSH_AUTH_SOCK can replace, and a jump host; tracing, the otlp_endpoint of the traces of each component, its tls (enabled, server_name and ca_file), and the url where a person views the traces and the controller reads them; tls, the cert_file and the key_file on its host that the API (api) and NATS (nats) serve, which the unit of each loads as credentials; config, the keys of osapi config of nats, of controller and of agent, each with its value, which the Cluster reconciler writes; hosts, each with its address, its roles, its labels and the behaviors that its root broker runs work for, or with remove: true for a host that leaves the cluster, whose line can have its machine_id; binaries, a path for each platform of another OS or CPU; and rollout, which changes the hosts with only the role agent in batches, with max_failures, the failed hosts that it allows, and batches, each with a size, a count such as 1 or a percent such as 25%, and the gates that open it, such as kind: approval. The last item repeats until each host has a batch |         |
| `--interval`       | How often the run reads the results of the hosts, the rollout and the agents while it waits, as a Go duration such as 2s                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | `2s`    |
| `--wait`           | After the Cluster reconciler is done, wait until the agent of each host of the file that stays is Ready in the list of the agents, or exit 1 with the state of each one that is not after --wait-timeout                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |         |
| `--wait-timeout`   | How long --wait waits for the agents to be Ready, as a Go duration such as 5m                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | `5m`    |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
