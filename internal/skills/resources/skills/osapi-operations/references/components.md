# Components

| Component   | Start one                | Listens on, by default       |
| ----------- | ------------------------ | ---------------------------- |
| NATS server | `osapi nats start`       | 4222 (`nats.server.port`)    |
| Controller  | `osapi controller start` | 8080 (`controller.api.port`) |
| Agent       | `osapi agent start`      | no API port                  |

`osapi start` runs all three in one process, as the user that starts it, for a
test only. On a real host each component is a service with its own system user
and its own config. Install them as root, in this order, on the host of NATS and
the controller:

```sh
sudo osapi nats service install --json         # osapi-nats, /etc/osapi/nats.yaml
sudo osapi controller service install --json   # osapi-controller, /etc/osapi/controller.yaml
sudo osapi controller service uninstall --purge --json
sudo osapi nats service uninstall --purge --json
```

`ready: false` means the component made no certificate in a minute: read its log
(`journalctl -u osapi-nats` or `journalctl -u osapi-controller`). The controller
install copies the NATS credentials that it uses from
`/var/lib/osapi/nats/pki/nats-auth` into `/var/lib/osapi/controller/nats-auth`.
Run it again after the operator of NATS changes. Then install each agent with a
join string ([join.md](join.md)).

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
