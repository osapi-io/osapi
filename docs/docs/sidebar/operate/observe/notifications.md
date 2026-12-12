# Notifications

OSAPI monitors component health through condition evaluation and notifies when
conditions change. The notification system watches the registry KV bucket for
condition transitions and dispatches events through a pluggable backend.

## How it works

Every component (agent, controller, NATS server) evaluates conditions on each
heartbeat and writes them to the registry KV bucket. The `conditions` reconciler
of the controller finds each change:

- **Fired**: a condition becomes active, for example when `DiskPressure` goes
  over the limit
- **Resolved**: a condition becomes inactive, for example when the disk use goes
  below the limit
- **Unreachable**: the heartbeat of a component expires (the TTL ends)

Active conditions are re-fired at a configurable interval so they remain visible
in logs and alerts.

## Conditions

| Condition               | Components              | Description                                               |
| ----------------------- | ----------------------- | --------------------------------------------------------- |
| `MemoryPressure`        | agent                   | Host memory usage exceeds threshold (default 90%)         |
| `HighLoad`              | agent                   | Load average exceeds CPU count × multiplier (default 2.0) |
| `DiskPressure`          | agent                   | Any disk usage exceeds threshold (default 90%)            |
| `ProcessMemoryPressure` | agent, controller, nats | Process RSS exceeds configured byte threshold             |
| `ProcessHighCPU`        | agent, controller, nats | Process CPU usage exceeds configured percent threshold    |
| `ComponentUnreachable`  | agent, controller, nats | Heartbeat expired (TTL timeout)                           |

Only agents calculate the host conditions. All components calculate the process
conditions. The reconciler sends `ComponentUnreachable` when the TTL of a
heartbeat expires. It is not in the registration of the component, because the
component is already gone.

## Notifier backends

The notification system uses a pluggable `Notifier` interface. Currently one
backend is available:

### Log (default)

Writes condition events to the structured log. Fired conditions log at WARN
level, resolved conditions at INFO. `component` is the controller, which writes
the line. `source` is the component that has the condition:

```
WRN condition fired component=controller source=agent hostname=web-01 condition=DiskPressure active=true reason="/ 92% used"
INF condition resolved component=controller source=agent hostname=web-01 condition=DiskPressure active=false
WRN condition fired component=controller source=nats hostname=nats-01 condition=ComponentUnreachable active=true reason="heartbeat expired"
```

### Future backends

- **Slack**: post to a webhook URL
- **Email**: send through SMTP
- **Webhook**: POST to a URL that you set

## Re-notification

By default, a condition fires once when it becomes active and once when it
resolves. To keep active conditions visible, configure `renotify_interval`:

```yaml
controller:
  notifications:
    enabled: true
    notifier: 'log'
    renotify_interval: '5m'
```

With `renotify_interval: '5m'`, an active `DiskPressure` condition re-fires
every 5 minutes until resolved. Uses Go duration format (`1m`, `5m`, `1h`). Set
to `'0'` to disable re-notification.

## Configuration

| Key                 | Env Variable                                       | Description                               |
| ------------------- | -------------------------------------------------- | ----------------------------------------- |
| `enabled`           | `OSAPI_CONTROLLER_NOTIFICATIONS_ENABLED`           | Send the notifications (default: `false`) |
| `notifier`          | `OSAPI_CONTROLLER_NOTIFICATIONS_NOTIFIER`          | Backend: `"log"` (default)                |
| `renotify_interval` | `OSAPI_CONTROLLER_NOTIFICATIONS_RENOTIFY_INTERVAL` | Re-fire interval (default: `"0"`)         |

Refer to [Configuration](../plan.md#the-config-file) for the full reference.

## Architecture

The `conditions` [reconciler](../../development/reconcilers.md) sends the
notifications. It runs only in the controller that holds its lease. It watches
the registry KV bucket. For each key that changes, it reads the registration and
the record of what it sent, and sends a `ConditionEvent` for each difference.

A key whose TTL ended leaves no key and no delete marker, so the watch does not
show it. Thus when the reconciler starts in a leader, and each 10 minutes after
that, it also reads the registry key of each record. It finds a heartbeat that
expired while no controller ran, or with no change of the key.

The record is in the `reconcile` bucket, at `conditions.<registry key>`. Thus a
new leader does not send a notification again. A notification that the notifier
does not send is not in the record, and the next reconcile sends it again. The
reconciler removes the record of a component 24 hours after its heartbeat
expired.
