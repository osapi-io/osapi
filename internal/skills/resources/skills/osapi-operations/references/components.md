# Components

| Component   | Start one                | Listens on, by default       |
| ----------- | ------------------------ | ---------------------------- |
| NATS server | `osapi nats start`       | 4222 (`nats.server.port`)    |
| Controller  | `osapi controller start` | 8080 (`controller.api.port`) |
| Agent       | `osapi agent start`      | no API port                  |

On a real host each component is a service with its own system user and its own
config. One command installs them as root, and the agent of the host joins its
controller with a join token of one use:

```sh
sudo osapi install --json              # osapi-nats, osapi-controller and osapi-agent
sudo osapi install --dry-run --json    # each step that it would change
sudo osapi uninstall --purge --json    # also the configs and the state
```

The install writes a config only when the host does not have it, so a second run
keeps an edit. It restarts a component only when its unit, its config or the
binary changed; `--restart` restarts each one. When NATS makes no certificate in
a minute, the install fails: read its log (`journalctl -u osapi-nats`). The
install copies the NATS credentials that the controller uses from
`/var/lib/osapi/nats/pki/nats-auth` into `/var/lib/osapi/controller/nats-auth`
at each run. Install each other agent with a join string ([join.md](join.md)).

The state of each component is in `/var/lib/osapi/<component>`: the JetStream
store in `/var/lib/osapi/nats/jetstream`, the keys of NATS in
`/var/lib/osapi/nats/pki`, and the keys of the controller and the vault key in
`/var/lib/osapi/controller`. A command of the admin on this host, as root, finds
each of them with no config. The controller and each agent connect to NATS
through `controller.nats.*` and `agent.nats.*`, which must point at the server
and use the same `namespace` as `nats.server.namespace`.

An agent's name is `agent.hostname`, or the host's own name when that is empty.
Its `agent.labels`, at most five, are what a `group:web` style target matches.

Each component also has a metrics port, `*.metrics.port`, which serves
`/metrics`, `/health` and `/health/ready` without a token, for a process
supervisor or a load balancer.
