# List

List active agents.

This command reads the agent heartbeat registry directly. It makes no job. Each
agent writes a heartbeat every 10 seconds, with a 30-second TTL. When an agent
stops its heartbeat, it goes from the list.

```bash
osapi client agent list [flags]
```

## Examples

```bash
osapi client agent list
osapi client agent list --target group:web
```

## Result

The command prints:

```ansi
$ osapi client agent list
[1;38;2;0;213;255mAgents (2):[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mMACHINE ID                        [0m[38;2;10;143;176mSTATE     [0m[38;2;10;143;176mCONDITIONS  [0m[38;2;10;143;176mLABELS     [0m[38;2;10;143;176mLABEL OWNERS  [0m[38;2;10;143;176mAGE     [0m[38;2;10;143;176mLOAD            [0m[38;2;10;143;176mOS                    [0m[38;2;10;143;176mVERSION  [0m[38;2;10;143;176mBUILD                       [0m[38;2;10;143;176mEXTENSIONS  [0m[38;2;10;143;176mFIPS  [0m[38;2;10;143;176mPENDING  [0m[38;2;10;143;176mNATS[0m
  [1mweb-01[0m    [38;2;138;138;138md530664edc1c431eb5ef1e9dfd6617a5[0m  [38;2;103;234;147mReady[0m     [38;2;138;138;138m-[0m           group:web  group:file    [38;2;138;138;138m2d 3h[0m   0.32 0.28 0.25  Ubuntu 24.04 debian   v1.4.0   built by this fleet, key 2  3 differs   off   1        nats-1 192.0.2.11:4222
  [1mdb-01[0m     [38;2;138;138;138m[0m                                  [38;5;222mDraining[0m  [38;2;138;138;138m-[0m                                    [38;2;138;138;138m1h 30m[0m  1.12 0.94 0.88  Rocky Linux 9.4 rhel  v1.4.0   release v1.4.0              3                 0

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "items": [
    {
      "hostname": "web-01",
      "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5",
      "state": "Ready",
      "labels": {
        "group": "web"
      },
      "label_owners": {
        "group": "file"
      },
      "reported_labels": {
        "env": "dev"
      },
      "started_at": "2026-01-13T07:00:00Z",
      "load_average": {
        "1min": 0.32,
        "5min": 0.28,
        "15min": 0.25
      },
      "os_info": {
        "distribution": "Ubuntu",
        "version": "24.04",
        "family": "debian"
      },
      "version": "v1.4.0",
      "build": "built by this fleet, key 2",
      "binary_sha256": "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809",
      "extension_count": "3 differs",
      "extensions_differ": true,
      "gohai_version": "v1.33.0",
      "extensions": [
        {
          "name": "acme.raid",
          "kind": "collector",
          "module": "github.com/acme/gohai-raid",
          "module_version": "v1.2.0",
          "sum": "h1:Hq0e0ftbNvd7vCMBkD3jWl0HhD1a7rfiVnKmNDb3jHQ=",
          "sum_status": "verified"
        },
        {
          "name": "acme.backup",
          "kind": "behavior",
          "module": "github.com/acme/osapi-backup",
          "module_version": "v0.4.0",
          "sum": "h1:2Fm3W0E0IlqmEbmNHhv5k6sMFqlpdT6rH4uW+wgRyMs=",
          "sum_status": "private",
          "differs": "the controller has v0.5.0",
          "disabled": {
            "name": "acme.backup",
            "version": "v0.4.0",
            "by": "alice",
            "at": "2026-01-15T09:00:00Z",
            "reason": "it deletes the wrong backups"
          }
        },
        {
          "name": "acme.tape",
          "kind": "collector",
          "module": "github.com/acme/gohai-tape",
          "module_version": "v0.1.0",
          "sum_status": "devel",
          "differs": "only on this agent"
        },
        {
          "name": "acme.disk",
          "kind": "behavior",
          "module": "github.com/acme/osapi-disk",
          "module_version": "",
          "differs": "only on the controller"
        }
      ],
      "fips": "off",
      "fips_mode": "off",
      "fips_approved": false,
      "pending_changes": 1,
      "crypto": {
        "go": "go1.27.3",
        "module": "v1.0.0",
        "mode": "off",
        "enforceable": false,
        "listeners": [
          {
            "name": "metrics",
            "tls": true,
            "min_version": "TLS 1.2",
            "suites": [
              "TLS_AES_128_GCM_SHA256",
              "TLS_CHACHA20_POLY1305_SHA256"
            ],
            "groups": ["crypto/tls default"],
            "approved": false
          }
        ],
        "algorithms": [
          {
            "name": "job, join and admission signatures",
            "algorithm": "Ed25519 and ML-DSA-65",
            "standard": "FIPS 186-5, FIPS 204",
            "approved": true,
            "only_mode": true,
            "verdict": "approved in FIPS mode"
          },
          {
            "name": "secrets sealed to agents",
            "algorithm": "HPKE MLKEM768-P256, then AES-256-GCM",
            "standard": "FIPS 203, SP 800-56A, SP 800-56C, SP 800-38D",
            "approved": true,
            "only_mode": true,
            "verdict": "approved in FIPS mode"
          },
          {
            "name": "NATS operator, account and user JWTs",
            "algorithm": "Ed25519 (nkeys)",
            "standard": "FIPS 186-5",
            "approved": true,
            "only_mode": true,
            "verdict": "approved in FIPS mode"
          }
        ],
        "gaps": [
          "FIPS 140-3 mode is off: GODEBUG=fips140=off of the process turns it off; remove it",
          "metrics: crypto/tls may negotiate a suite or group that is not approved"
        ]
      },
      "nats": {
        "configured": ["tls://nats.example.com:4222"],
        "url": "tls://nats.example.com:4222",
        "server_name": "nats-1",
        "server_id": "NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267",
        "addr": "192.0.2.11:4222",
        "version": "2.15.3"
      },
      "registered_at": "2026-01-15T09:59:52Z",
      "uptime": "2 days, 3 hours",
      "memory": {
        "total": 8589934592,
        "free": 5368709120,
        "used": 3221225472
      },
      "architecture": "amd64",
      "kernel_version": "6.8.0-51-generic",
      "cpu_count": 4,
      "fqdn": "web-01.example.com",
      "service_mgr": "systemd",
      "package_mgr": "apt",
      "primary_interface": "eth0",
      "facts": {
        "acme.raid": {
          "disks": 2,
          "level": "raid1",
          "members": ["sda", "sdb"]
        }
      },
      "key_stored": false,
      "verified": false
    },
    {
      "hostname": "db-01",
      "state": "Draining",
      "started_at": "2026-01-15T08:30:00Z",
      "load_average": {
        "1min": 1.12,
        "5min": 0.94,
        "15min": 0.88
      },
      "os_info": {
        "distribution": "Rocky Linux",
        "version": "9.4",
        "family": "rhel"
      },
      "version": "v1.4.0",
      "build": "release v1.4.0",
      "binary_sha256": "5d0f6c1e2a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5",
      "extension_count": "3",
      "gohai_version": "v1.33.0",
      "fips_approved": null,
      "pending_changes": 0,
      "registered_at": "2026-01-15T09:59:52Z",
      "key_stored": false,
      "verified": false
    }
  ],
  "total_items": 2
}
```

## Permission

It needs the `agent:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Notes

The `--json` output has more system facts that the agent collects: architecture,
kernel version, FQDN, CPU count, network interfaces, service manager and package
manager. The table view does not show these fields.

## Flags

| Flag           | Description                                                                                                                                                                                                                                                                                                                        | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------- |
| `-T, --target` | Only the agents that a job to this target reaches, by the rule of the job routing: _all or _any, each agent that takes jobs; a label such as group:web, each agent whose value is web or starts with web., such as web.dev; or a hostname or a machine ID. A drained or a cordoned agent counts: it gets the job after its undrain |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
