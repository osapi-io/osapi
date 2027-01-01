# Status

System status and component health.

The table has each component that registered: its status, its active conditions,
its uptime, and the CPU and memory of its process.

```bash
osapi client health status [flags]
```

## Examples

```bash
osapi client health status
osapi client health status --component agent
osapi client health status --json
```

## Result

The command prints:

```ansi
$ osapi client health status
[1;38;2;0;213;255mController:[0m
  [38;2;10;143;176mStatus:[0m   [38;2;103;234;147mok[0m
  [38;2;10;143;176mVersion:[0m  v1.4.0
  [38;2;10;143;176mUptime:[0m   51h3m

[1;38;2;255;0;255mChecks (4):[0m
  [38;2;176;48;176mNAME         [0m[38;2;176;48;176mSTATUS[0m
  [1mnats[0m         [38;2;103;234;147mok[0m
  [1mkv[0m           [38;2;103;234;147mok[0m
  [1mjob_store[0m    [38;2;103;234;147mok[0m
  [1mreconcilers[0m  [38;2;103;234;147mok[0m

[1;38;2;255;209;0mComponents (3):[0m
  [38;2;176;143;0mTYPE        [0m[38;2;176;143;0mHOSTNAME  [0m[38;2;176;143;0mSTATUS  [0m[38;2;176;143;0mHEALTH  [0m[38;2;176;143;0mCONDITIONS  [0m[38;2;176;143;0mAGE    [0m[38;2;176;143;0mCPU %  [0m[38;2;176;143;0mMEM      [0m[38;2;176;143;0mVERSION  [0m[38;2;176;143;0mBUILD           [0m[38;2;176;143;0mFIPS  [0m[38;2;176;143;0mNATS                      [0m[38;2;176;143;0mEXTENSIONS              [0m[38;2;176;143;0mADDRESS       [0m[38;2;176;143;0mURL[0m
  [1mcontroller[0m  [1mosapi-01[0m  [38;2;103;234;147mok[0m      [38;2;103;234;147mok[0m      [38;2;138;138;138m-[0m           [38;2;138;138;138m51h3m[0m  1.20   50.0 MB  v1.4.0   release v1.4.0  off   osapi-01 127.0.0.1:4222   acme.backup, acme.disk  0.0.0.0:8080
  [1mnats[0m        [1mosapi-01[0m  [38;2;103;234;147mok[0m      [38;2;103;234;147mok[0m      [38;2;138;138;138m-[0m           [38;2;138;138;138m51h3m[0m                  2.11.4                   off                                                                   nats://localhost:4222
  [1magent[0m       [1mweb-01[0m    [38;2;103;234;147mok[0m      [38;2;103;234;147mok[0m      [38;2;138;138;138m-[0m           [38;2;138;138;138m51h2m[0m  0.40   30.0 MB  v1.4.0                         osapi-01 192.0.2.10:4222

[1;38;2;69;174;23mJobs:[0m
  [38;2;58;143;20mTotal:[0m       128
  [38;2;58;143;20mSubmitted:[0m   3
  [38;2;58;143;20mProcessing:[0m  1
  [38;2;58;143;20mCompleted:[0m   120
  [38;2;58;143;20mFailed:[0m      3
  [38;2;58;143;20mNot found:[0m   1
  [38;2;58;143;20mDLQ:[0m         0

[1;38;2;107;92;255mStreams (1):[0m
  [38;2;89;76;216mNAME  [0m[38;2;89;76;216mMESSAGES  [0m[38;2;89;76;216mBYTES     [0m[38;2;89;76;216mCONSUMERS[0m
  [1mJOBS[0m  128       256.0 KB  2

[1;38;2;0;213;255mKV buckets (2):[0m
  [38;2;10;143;176mNAME            [0m[38;2;10;143;176mKEYS  [0m[38;2;10;143;176mBYTES     [0m[38;2;10;143;176mMAX BYTES[0m
  [1mjob-queue[0m       128   512.0 KB  0 B
  [1magent-registry[0m  2     4.0 KB    0 B

[1;38;2;255;0;255mObject stores (1):[0m
  [38;2;176;48;176mNAME          [0m[38;2;176;48;176mSIZE[0m
  [1mfile-objects[0m  1.0 MB

[1;38;2;255;209;0mNATS:[0m
  [38;2;58;143;20mConfigured:[0m  tls://localhost:4222
  [38;2;58;143;20mURL:[0m         tls://localhost:4222
  [38;2;58;143;20mServer:[0m      osapi-01
  [38;2;58;143;20mServer ID:[0m   NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267
  [38;2;58;143;20mAddr:[0m        127.0.0.1:4222
  [38;2;58;143;20mVersion:[0m     2.15.3

[1;38;2;69;174;23mAgents:[0m
  [38;2;89;76;216mTotal:[0m     1
  [38;2;89;76;216mReady:[0m     1
  [38;2;89;76;216mAdmitted:[0m  1
  [38;2;89;76;216mTone:[0m      [38;2;103;234;147mok[0m

[1;38;2;107;92;255mFIPS:[0m
  [38;2;10;143;176mApproved:[0m  0
  [38;2;10;143;176mTotal:[0m     2
  [38;2;10;143;176mTone:[0m      [38;5;222mwarn[0m

[1;38;2;0;213;255mCertificates:[0m
  [38;2;10;143;176mTone:[0m  [38;2;103;234;147mok[0m

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "status": "ok",
  "version": "v1.4.0",
  "uptime": "51h3m",
  "checks": [
    {
      "name": "nats",
      "status": "ok"
    },
    {
      "name": "kv",
      "status": "ok"
    },
    {
      "name": "job_store",
      "status": "ok"
    },
    {
      "name": "reconcilers",
      "status": "ok"
    }
  ],
  "registry": [
    {
      "type": "controller",
      "hostname": "osapi-01",
      "status": "ok",
      "health": "ok",
      "age": "51h3m",
      "cpu_percent": 1.2,
      "mem_bytes": 52428800,
      "version": "v1.4.0",
      "build": "release v1.4.0",
      "binary_sha256": "9b74c9897bac770ffc029102a200c5de3a1b2c4d5e6f708192a3b4c5d6e7f809",
      "fips": "off",
      "fips_mode": "off",
      "fips_approved": false,
      "nats": {
        "configured": ["tls://localhost:4222"],
        "url": "tls://localhost:4222",
        "server_name": "osapi-01",
        "server_id": "NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267",
        "addr": "127.0.0.1:4222",
        "version": "2.15.3"
      },
      "extensions": [
        {
          "name": "acme.backup",
          "kind": "endpoint",
          "module": "github.com/acme/osapi-backup",
          "module_version": "v0.5.0",
          "sum_status": "private"
        },
        {
          "name": "acme.disk",
          "kind": "behavior",
          "module": "github.com/acme/osapi-disk",
          "module_version": "v0.2.0",
          "sum_status": "verified"
        }
      ],
      "address": "0.0.0.0:8080"
    },
    {
      "type": "nats",
      "hostname": "osapi-01",
      "status": "ok",
      "health": "ok",
      "age": "51h3m",
      "version": "2.11.4",
      "fips": "off",
      "fips_mode": "off",
      "fips_approved": false,
      "url": "nats://localhost:4222"
    },
    {
      "type": "agent",
      "hostname": "web-01",
      "status": "ok",
      "health": "ok",
      "age": "51h2m",
      "cpu_percent": 0.4,
      "mem_bytes": 31457280,
      "version": "v1.4.0",
      "fips_approved": null,
      "nats": {
        "server_name": "osapi-01",
        "addr": "192.0.2.10:4222"
      }
    }
  ],
  "jobs": {
    "total": 128,
    "submitted": 3,
    "processing": 1,
    "completed": 120,
    "failed": 3,
    "not_found": 1,
    "dlq": 0
  },
  "streams": [
    {
      "name": "JOBS",
      "messages": 128,
      "bytes": 262144,
      "consumers": 2
    }
  ],
  "kv_buckets": [
    {
      "name": "job-queue",
      "keys": 128,
      "bytes": 524288,
      "max_bytes": 0
    },
    {
      "name": "agent-registry",
      "keys": 2,
      "bytes": 4096,
      "max_bytes": 0
    }
  ],
  "object_stores": [
    {
      "name": "file-objects",
      "size": 1048576
    }
  ],
  "consumers": 2,
  "nats": {
    "configured": ["tls://localhost:4222"],
    "url": "tls://localhost:4222",
    "server_name": "osapi-01",
    "server_id": "NAIW73FSLTWVL7QVSBFSL3JY6R5FOOLCAB2ZLOATNGI2BEGHKZAFB267",
    "addr": "127.0.0.1:4222",
    "version": "2.15.3"
  },
  "agents": {
    "total": 1,
    "ready": 1,
    "admitted": 1,
    "tone": "ok"
  },
  "fips": {
    "approved": 0,
    "total": 2,
    "tone": "warn"
  },
  "certificates": {
    "tone": "ok"
  }
}
```

## Permission

It needs the `health:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Notes

Each sub-component is under its component, as a tree, with its address and its
URL. The checks tell if the controller can reach NATS and the KV buckets. The
output also has the counts of the job queue, the streams, the KV buckets and the
Object Stores. The command needs a token. --component shows one type of
component: controller, nats or agent. Use `osapi client agent list` for the
labels and the OS of each agent. When a check fails, the overall status is
`degraded`, and the check shows the error. The check `reconcilers` names each
reconciler that has an error or is paused.
`osapi client reconciler get --name <name>` shows the error. A pause does not
change the overall status.

## Flags

| Flag          | Description                                                                                                                    | Default |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------ | ------- |
| `--component` | Show only the components of this type: controller, nats or agent. The other parts of the status stay (controller, nats, agent) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
