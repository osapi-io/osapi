# Get

Get the disk usage of the host.

Reads the size, the used space and the free space of each local filesystem, in
bytes: the mounts of /proc/mounts, with their sizes from df. Local is ext2,
ext3, ext4, xfs, btrfs, zfs, f2fs and bcachefs. Network and special filesystems
are left out. A device that is mounted at more than one path, such as a btrfs
filesystem with a subvolume at / and at /home, is one disk, at its shortest
path. A read in part, such as a btrfs allocation that the agent cannot read,
keeps the filesystems and gives the parts that failed as warnings.

```bash
osapi client node disk get [flags]
```

## Examples

```bash
# A host with one local filesystem
osapi client node disk get --target web-01

# A btrfs filesystem with subvolumes at /home, / and /var
osapi client node disk get --target web-01

# A btrfs filesystem whose allocation the agent cannot read
osapi client node disk get --target web-01
```

## Result

A host with one local filesystem, on one host:

```ansi
$ osapi client node disk get --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDISKS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /      -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node disk get --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDISKS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /      -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /      -

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "disks": [
        {
          "free": 31457280000,
          "name": "/",
          "total": 52428800000,
          "used": 20971520000
        }
      ],
      "hostname": "web-01",
      "status": "ok"
    }
  ]
}
```

A btrfs filesystem with subvolumes at /home, / and /var, on one host:

```ansi
$ osapi client node disk get --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDISKS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /      -

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node disk get --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDISKS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /      -
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /      -

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "disks": [
        {
          "free": 31457280000,
          "name": "/",
          "total": 52428800000,
          "used": 20971520000
        }
      ],
      "hostname": "web-01",
      "status": "ok"
    }
  ]
}
```

A btrfs filesystem whose allocation the agent cannot read, on one host:

```ansi
$ osapi client node disk get --target web-01
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDISKS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /      btrfs 0b9e1c2a-1111-4222-8333-444455556666: read /sys/fs/btrfs/0b9e1c2a-1111-4…

  1 host: [38;2;103;234;147m1 ok[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node disk get --target _all
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS  [0m[38;2;10;143;176mDISKS  [0m[38;2;10;143;176mWARNINGS[0m
  [1mweb-01[0m    [38;2;103;234;147mok[0m      /      btrfs 0b9e1c2a-1111-4222-8333-444455556666: read /sys/fs/btrfs/0b9e1c2a-1111-4…
  [1mweb-02[0m    [38;2;103;234;147mok[0m      /      btrfs 0b9e1c2a-1111-4222-8333-444455556666: read /sys/fs/btrfs/0b9e1c2a-1111-4…

  3 hosts: [38;2;103;234;147m2 ok[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "disks": [
        {
          "free": 31457280000,
          "name": "/",
          "total": 52428800000,
          "used": 20971520000
        }
      ],
      "hostname": "web-01",
      "status": "ok",
      "warnings": [
        "btrfs 0b9e1c2a-1111-4222-8333-444455556666: read /sys/fs/btrfs/0b9e1c2a-1111-4222-8333-444455556666/allocation/data/total_bytes: read /sys/fs/btrfs/0b9e1c2a-1111-4222-8333-444455556666/allocation/data/total_bytes: is a directory"
      ]
    }
  ]
}
```

## Permission

It needs the `disk:read` permission. `osapi controller role get --name <role>`
shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--no-wait`    | Do not wait for the host: answer 202 at once, with the job ID. osapi client job get reads the result. The target is one host |         |
| `-T, --target` | Target: _all, _any, hostname, or label (group:web.dev) (required)                                                            |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../../output.md) tells how the result is printed, and what `--json`
gives.
