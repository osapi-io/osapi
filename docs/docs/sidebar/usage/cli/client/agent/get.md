# Get

Get agent details.

This command reads the agent heartbeat registry directly. It makes no job. The
data comes from the last heartbeat of the agent. `node status` runs a full
inspection through the job system, with disk usage and more metrics.

```bash
osapi client agent get [flags]
```

## Examples

```bash
osapi client agent get --hostname web-01
```

## Result

The command prints:

```ansi
$ osapi client agent get --hostname web-01
[1;38;2;0;213;255mAgent:[0m
  [38;2;176;48;176mHostname:[0m           web-01
  [38;2;176;48;176mMachine ID:[0m         d530664edc1c431eb5ef1e9dfd6617a5
  [38;2;176;48;176mState:[0m              [38;2;103;234;147mReady[0m
  [38;2;176;48;176mLabels:[0m             group:web
  [38;2;176;48;176mLabel owners:[0m       group:file
  [38;2;176;48;176mReported labels:[0m    env:dev
  [38;2;176;48;176mAge:[0m                2d 3h
  [38;2;176;48;176mVersion:[0m            v1.4.0
  [38;2;176;48;176mBuild:[0m              built by this fleet, key 2
  [38;2;176;48;176mBinary SHA-256:[0m     9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809
  [38;2;176;48;176mExtensions:[0m         3 differs
  [38;2;176;48;176mExtensions differ:[0m  yes
  [38;2;176;48;176mGohai version:[0m      v1.33.0
  [38;2;176;48;176mFIPS:[0m               off
  [38;2;176;48;176mFIPS mode:[0m          off
  [38;2;176;48;176mFIPS approved:[0m      no
  [38;2;176;48;176mPending:[0m            1
  [38;2;176;48;176mLast seen:[0m          8s
  [38;2;176;48;176mUptime:[0m             2 days, 3 hours
  [38;2;176;48;176mArchitecture:[0m       amd64
  [38;2;176;48;176mKernel version:[0m     6.8.0-51-generic
  [38;2;176;48;176mCPU count:[0m          4
  [38;2;176;48;176mFQDN:[0m               web-01.example.com
  [38;2;176;48;176mService manager:[0m    systemd
  [38;2;176;48;176mPackage manager:[0m    apt
  [38;2;176;48;176mPrimary interface:[0m  eth0

[1;38;2;255;0;255mLoad:[0m
  [38;2;176;143;0m1 min:[0m   0.32
  [38;2;176;143;0m5 min:[0m   0.28
  [38;2;176;143;0m15 min:[0m  0.25

[1;38;2;255;209;0mOS:[0m
  [38;2;176;143;0mDistribution:[0m  Ubuntu
  [38;2;176;143;0mVersion:[0m       24.04
  [38;2;176;143;0mFamily:[0m        debian

[1;38;2;69;174;23mExtension list (4):[0m
  [38;2;58;143;20mNAME         [0m[38;2;58;143;20mKIND       [0m[38;2;58;143;20mMODULE                        [0m[38;2;58;143;20mMODULE VERSION  [0m[38;2;58;143;20mSUM STATUS  [0m[38;2;58;143;20mDIFFERS                    [0m[38;2;58;143;20mDISABLED[0m
  [1macme.raid[0m    collector  github.com/acme/gohai-raid    v1.2.0          verified
  [1macme.backup[0m  behavior   github.com/acme/osapi-backup  v0.4.0          private     the controller has v0.5.0  v0.4.0 alice 2026-01-15 09:00:00 it deletes the wrong backups
  [1macme.tape[0m    collector  github.com/acme/gohai-tape    v0.1.0          devel       only on this agent
  [1macme.disk[0m    behavior   github.com/acme/osapi-disk                                only on the controller

[1;38;2;107;92;255mCrypto:[0m
  [38;2;89;76;216mGo:[0m         go1.27.3
  [38;2;89;76;216mModule:[0m     v1.0.0
  [38;2;89;76;216mMode:[0m       off
  [38;2;89;76;216mOnly mode:[0m  no
  [38;2;89;76;216mGaps:[0m       FIPS 140-3 mode is off: GODEBUG=fips140=off of the process turns it off; remove it, metrics: crypto/tls may negotiate a suite or group that is not approved

[1;38;2;0;213;255mListeners (1):[0m
  [38;2;10;143;176mNAME     [0m[38;2;10;143;176mTLS  [0m[38;2;10;143;176mMIN VERSION  [0m[38;2;10;143;176mSUITES                                                [0m[38;2;10;143;176mGROUPS              [0m[38;2;10;143;176mAPPROVED[0m
  [1mmetrics[0m  yes  TLS 1.2      TLS_AES_128_GCM_SHA256, TLS_CHACHA20_POLY1305_SHA256  crypto/tls default  no

[1;38;2;255;0;255mAlgorithms (3):[0m
  [38;2;176;48;176mNAME                                  [0m[38;2;176;48;176mALGORITHM                             [0m[38;2;176;48;176mSTANDARD                                      [0m[38;2;176;48;176mVERDICT[0m
  [1mjob, join and admission signatures[0m    Ed25519 and ML-DSA-65                 FIPS 186-5, FIPS 204                          [38;2;103;234;147mapproved in FIPS mode[0m
  [1msecrets sealed to agents[0m              HPKE MLKEM768-P256, then AES-256-GCM  FIPS 203, SP 800-56A, SP 800-56C, SP 800-38D  [38;2;103;234;147mapproved in FIPS mode[0m
  [1mNATS operator, account and user JWTs[0m  Ed25519 (nkeys)                       FIPS 186-5                                    [38;2;103;234;147mapproved in FIPS mode[0m

[1;38;2;255;209;0mNATS:[0m
  [38;2;58;143;20mConfigured:[0m  tls://nats.example.com:4222
  [38;2;58;143;20mURL:[0m         tls://nats.example.com:4222
  [38;2;58;143;20mServer:[0m      nats-1
  [38;2;58;143;20mServer ID:[0m   NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267
  [38;2;58;143;20mAddr:[0m        192.0.2.11:4222
  [38;2;58;143;20mVersion:[0m     2.15.3

[1;38;2;69;174;23mMemory:[0m
  [38;2;89;76;216mTotal:[0m  8.0 GB
  [38;2;89;76;216mFree:[0m   5.0 GB
  [38;2;89;76;216mUsed:[0m   3.0 GB

[1;38;2;107;92;255mLimits:[0m
  [38;2;89;76;216mApplies:[0m          yes
  [38;2;89;76;216mcgroup version:[0m   v2
  [38;2;89;76;216msystemd version:[0m  255

[1;38;2;0;213;255mDirectives (3):[0m
  [38;2;10;143;176mCOMPONENT  [0m[38;2;10;143;176mUNIT                 [0m[38;2;10;143;176mDIRECTIVE   [0m[38;2;10;143;176mSET   [0m[38;2;10;143;176mREAD       [0m[38;2;10;143;176mNO EFFECT[0m
  agent      osapi-agent.service  MemoryHigh  512M  536870912
  nats       osapi-nats.service   IOWeight    200   200        vda has the scheduler mq-deadline: IOWeight needs BFQ or io.cost
  broker     osapi-work.slice     TasksMax    512   512

[1;38;2;255;0;255mSlice:[0m
  [38;2;176;48;176mName:[0m         osapi.slice
  [38;2;176;48;176mMemory:[0m       700.0 MB
  [38;2;176;48;176mMemory peak:[0m  1.0 GB
  [38;2;176;48;176mTasks:[0m        37
  [38;2;176;48;176mCPU seconds:[0m  5120.50
  [38;2;176;48;176mIO read:[0m      10.0 MB
  [38;2;176;48;176mIO write:[0m     500.0 MB

[1;38;2;255;209;0mPressure (3):[0m
  [38;2;176;143;0mRESOURCE  [0m[38;2;176;143;0mSOME 10S  [0m[38;2;176;143;0mSOME 60S  [0m[38;2;176;143;0mFULL 60S[0m
  cpu       1.50      0.80
  memory    0.50      0.20      0.10
  io        2.10      1.40      0.90

[1;38;2;69;174;23mFacts:[0m
  [38;2;58;143;20macme.raid.disks:[0m      2
  [38;2;58;143;20macme.raid.level:[0m      raid1
  [38;2;58;143;20macme.raid.members.0:[0m  sda
  [38;2;58;143;20macme.raid.members.1:[0m  sdb

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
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
        "suites": ["TLS_AES_128_GCM_SHA256", "TLS_CHACHA20_POLY1305_SHA256"],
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
  "limits": {
    "applies": true,
    "cgroup_version": "v2",
    "systemd_version": 255,
    "directives": [
      {
        "component": "agent",
        "unit": "osapi-agent.service",
        "directive": "MemoryHigh",
        "set": "512M",
        "read": "536870912"
      },
      {
        "component": "nats",
        "unit": "osapi-nats.service",
        "directive": "IOWeight",
        "set": "200",
        "read": "200",
        "no_effect": "vda has the scheduler mq-deadline: IOWeight needs BFQ or io.cost"
      },
      {
        "component": "broker",
        "unit": "osapi-work.slice",
        "directive": "TasksMax",
        "set": "512",
        "read": "512"
      }
    ],
    "slice": {
      "name": "osapi.slice",
      "memory_current": 734003200,
      "memory_peak": 1073741824,
      "tasks": 37,
      "cpu_seconds": 5120.5,
      "io_read_bytes": 10485760,
      "io_write_bytes": 524288000
    },
    "pressure": [
      {
        "resource": "cpu",
        "some_avg10": 1.5,
        "some_avg60": 0.8,
        "full_avg60": null
      },
      {
        "resource": "memory",
        "some_avg10": 0.5,
        "some_avg60": 0.2,
        "full_avg60": 0.1
      },
      {
        "resource": "io",
        "some_avg10": 2.1,
        "some_avg60": 1.4,
        "full_avg60": 0.9
      }
    ]
  },
  "facts": {
    "acme.raid": {
      "disks": 2,
      "level": "raid1",
      "members": ["sda", "sdb"]
    }
  },
  "key_stored": false,
  "verified": false
}
```

## Permission

It needs the `agent:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag         | Description                                      | Default |
| ------------ | ------------------------------------------------ | ------- |
| `--hostname` | The hostname of the agent to retrieve (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
