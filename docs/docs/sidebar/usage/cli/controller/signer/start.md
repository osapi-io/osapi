# Start

Start the signer of the controller.

The signer holds the controller key, the build key and the key of each vault of
type nats. The controller cannot read them: it asks the signer for each use, on
the socket of signer.socket. The signer answers only the user of signer.peer.
`osapi install` runs it as the service osapi-signer. Refer to
[3. Controller](../../../../operate/controller.md).

```bash
osapi controller signer start [flags]
```

## Examples

```bash
osapi controller signer start
```

## Result

The command prints:

```ansi
$ osapi controller signer start
[2m10:00AM[0m [92mINF[0m signer listening [2msubsystem=[0msigner [2msocket=[0m/run/osapi-signer/signer.sock [2mkey_dir=[0m/var/lib/osapi/signer [2mpeer=[0mosapi-controller
```

With `--json`, the command prints:

```json
{
  "time": "2026-01-15T10:00:00Z",
  "level": "INFO",
  "msg": "signer listening",
  "subsystem": "signer",
  "socket": "/run/osapi-signer/signer.sock",
  "key_dir": "/var/lib/osapi/signer",
  "peer": "osapi-controller"
}
```

## Flags

| Flag              | Description                                                             | Default                         |
| ----------------- | ----------------------------------------------------------------------- | ------------------------------- |
| `--signer-socket` | The Unix socket where the signer answers the controller (signer.socket) | `/run/osapi-signer/signer.sock` |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
