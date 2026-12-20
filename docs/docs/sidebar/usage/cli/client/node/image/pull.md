# Pull

Pull an image.

Runs docker pull as root, in the step pull, and answers the ID and the size of
the image that the host has after it. A pull that gets nothing new, because the
host had the image of that reference already, reports changed: false.

```bash
osapi client node image pull [flags]
```

## Examples

```bash
# Pull an image
osapi client node image pull --target web-01 --image alpine:3.20
```

## Result

Pull an image, on one host:

```ansi
$ osapi client node image pull --target web-01 --image alpine:3.20
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mIMAGE        [0m[38;2;10;143;176mIMAGE ID                                                                 [0m[38;2;10;143;176mSIZE[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  alpine:3.20  [38;2;138;138;138msha256:91ef0af61f39ece4d6710e465df5ed6ca12112358344fd51ae6a3b886634148b[0m  3634816

  1 host: [38;2;103;234;147m1 changed[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

On each host, where one cannot run it:

```ansi
$ osapi client node image pull --target _all --image alpine:3.20
[1;38;2;0;213;255mResults:[0m
  [38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATUS   [0m[38;2;10;143;176mIMAGE        [0m[38;2;10;143;176mIMAGE ID                                                                 [0m[38;2;10;143;176mSIZE[0m
  [1mweb-01[0m    [38;2;103;234;147mchanged[0m  alpine:3.20  [38;2;138;138;138msha256:91ef0af61f39ece4d6710e465df5ed6ca12112358344fd51ae6a3b886634148b[0m  3634816
  [1mweb-02[0m    [38;2;103;234;147mchanged[0m  alpine:3.20  [38;2;138;138;138msha256:91ef0af61f39ece4d6710e465df5ed6ca12112358344fd51ae6a3b886634148b[0m  3634816

  3 hosts: [38;2;103;234;147m2 changed[0m, [38;5;222m1 skipped[0m   [38;2;138;138;138mjob 550e8400-e29b-41d4-a716-446655440000[0m   [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m

[1;38;2;255;0;255mDetails:[0m
  [1march-01[0m  [38;5;222mskipped[0m  operation not supported on this OS family
```

With `--json`, the API's response:

```json
{
  "job_id": "550e8400-e29b-41d4-a716-446655440000",
  "results": [
    {
      "changed": true,
      "hostname": "web-01",
      "image": "alpine:3.20",
      "image_id": "sha256:91ef0af61f39ece4d6710e465df5ed6ca12112358344fd51ae6a3b886634148b",
      "size": 3634816,
      "status": "ok"
    }
  ]
}
```

With the default settings, each example does this on the host:

| Example       | On the host                                                                     |
| ------------- | ------------------------------------------------------------------------------- |
| Pull an image | runs `osapi agent privileged run image pull`; runs `docker pull -- alpine:3.20` |

The command fails in these cases:

| Call                                | Flags                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | Fails with |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- |
| An image that is an option          | `--image --all-tags`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | image_ref  |
| No image                            |                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | required   |
| An image longer than 512 characters | `--image aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa` | max        |

## Permission

It needs the `image:execute` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                                                                                                                  | Default |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- | ------- |
| `--image`      | The image, such as alpine:3.20 (required)                                                                                    |         |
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
