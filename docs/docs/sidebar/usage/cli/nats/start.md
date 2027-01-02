# Start

Start the embedded NATS server.

The server makes the streams, consumers and KV buckets that the job system
needs. `osapi install` runs it as the service osapi-nats. The `nats.server`
section of the config sets the host, the port and the authentication. Refer to
[2. NATS](../../../operate/nats.md).

```bash
osapi nats start [flags]
```

## Examples

```bash
osapi nats start
```

## Result

The command prints:

```ansi
$ osapi nats start
[2m10:00AM[0m [92mINF[0m nats server started successfully [2mcomponent=[0mnats
[2m10:00AM[0m [92mINF[0m embedded NATS server running [2mcomponent=[0mnats [2maddr=[0mlocalhost:4222 [2mstore_dir=[0m.nats/jetstream/ [2mnamespace=[0mosapi [2mauth.type=[0mnone
[2m10:00AM[0m [92mINF[0m metrics server started [2mcomponent=[0mnats [2msubsystem=[0mmetrics [2maddr=[0mlocalhost:9092
[2m10:00AM[0m [92mINF[0m http(s) server started [2mcomponent=[0mnats [2msubsystem=[0mmetrics [2maddress=[0m127.0.0.1:9092
[2m10:00AM[0m [92mINF[0m registered in component registry [2mcomponent=[0mnats [2msubsystem=[0mnats.heartbeat [2mhostname=[0mweb-03 [2mtype=[0mnats [2mkey=[0mnats.web-03
```

With `--json`, the command prints:

```json
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"nats server started successfully","component":"nats"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"embedded NATS server running","component":"nats","addr":"localhost:4222","store_dir":".nats/jetstream/","namespace":"osapi","auth.type":"none"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"metrics server started","component":"nats","subsystem":"metrics","addr":"localhost:9092"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"http(s) server started","component":"nats","subsystem":"metrics","address":"127.0.0.1:9092"}
{"time":"2026-01-15T10:00:00Z","level":"INFO","msg":"registered in component registry","component":"nats","subsystem":"nats.heartbeat","hostname":"web-03","type":"nats","key":"nats.web-03"}
```

## Flags

| Flag                                     | Description                                                                                                                                                                                                                                                                                 | Default    |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- |
| `--nats-server-jetstream-max-file-store` | The most bytes of the JetStream store in store_dir, on the disk. JetStream refuses a stream or a bucket whose max_bytes the store has no room for. 0 is 75 percent of the free disk of store_dir at the start, as NATS sets it (nats.server.jetstream.max_file_store)                       |            |
| `--nats-server-max-pending`              | The most bytes that the server keeps in memory for each connection that reads too slowly. A connection that is over it is a slow consumer, and the server closes it. The memory of NATS grows by this much for each slow connection. 0 is 64 MiB, as NATS sets it (nats.server.max_pending) | `67108864` |
| `--nats-server-pprof-enabled`            | Serve the Go profiles of the NATS process, such as /debug/pprof/heap, on 127.0.0.1 at the port. Each user of the host can read them (nats.server.pprof.enabled)                                                                                                                             |            |
| `--nats-server-pprof-port`               | Port of the pprof listener on 127.0.0.1 (nats.server.pprof.port)                                                                                                                                                                                                                            | `6060`     |
| `--nats-stream-max-consumers`            | Most consumers of the stream: two for each agent, and the two that each agent shares for the jobs to any agent. Empty is the limit of the NATS server, 1000 consumers by default (nats.stream.max_consumers)                                                                                | `25000`    |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../output.md) tells how the result is printed, and what `--json` gives.
