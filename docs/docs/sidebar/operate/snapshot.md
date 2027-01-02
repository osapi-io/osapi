---
sidebar_position: 5.6
title: Save and restore the stores
---

# Save and restore the stores of osapi

osapi keeps its state in NATS: the audit log, the admissions, the Cluster spec,
the secrets of the vaults and the other buckets. When NATS loses its disk, osapi
loses this state. A snapshot is a copy of the stores in one file.
[osapi snapshot save](../usage/cli/snapshot/save.md) writes it, and
[osapi snapshot restore](../usage/cli/snapshot/restore.md) writes it back.

## What a snapshot has

| Part                                                                                              | In the snapshot                                                                       |
| ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| The audit stream                                                                                  | Yes, each entry                                                                       |
| Each KV bucket                                                                                    | Yes, each message of each key, in order                                               |
| The Object Store of the files                                                                     | Yes                                                                                   |
| The leases, the run requests, the markers and the records of dead letters of the reconcile bucket | No: they are stale after a restore, and a controller or an agent writes them again    |
| The markers of a pending change and of a cut job in the jobs bucket                               | No: they are stale after a restore, and their reconcilers would send their jobs again |
| The jobs stream and its dead letters                                                              | No: a job message that a restore writes runs its job again                            |
| The key files of the hosts of NATS and of the controller                                          | No: keep them in a different backup, as [The key files](#the-key-files) tells         |

The file records the release of the osapi that saved it.

## Save a snapshot

Run the command on a host of the controller, with the config of the controller.
It connects with `controller.nats`, as the controller does.

```sh
sudo osapi -f /etc/osapi/controller.yaml snapshot save --file /var/backups/osapi.snapshot
```

The file has mode 0600. It holds the audit log and the admissions. Copy it to a
host that is not a host of NATS. A save that fails keeps the file that was at
the path.

## The key files

A snapshot holds no key file. Keep a backup of these directories of the hosts of
NATS and of the controller, off the hosts of NATS. `osapi pki list --json` gives
the file of each key and each certificate of a host.

| Directory                                                     | Host       | What it holds                                                                   | A restore without it                                                                                                            |
| ------------------------------------------------------------- | ---------- | ------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `/var/lib/osapi/nats/pki/nats-auth`, in `nats.server.key_dir` | NATS       | The operator, the account, their signing keys, and the credentials of each role | NATS makes a new operator and a new account. The account refuses the `nats.creds` of each agent, so each agent must join again. |
| `/var/lib/osapi/nats/pki/tls`, in `nats.server.key_dir`       | NATS       | The self-signed certificate that NATS serves, `nats.crt` and `nats.key`         | NATS makes a new certificate. Each agent keeps the certificate of its join, so it refuses NATS, and each agent must join again. |
| `/var/lib/osapi/signer`, the `signer.key_dir`                 | controller | The controller key, the build key, and the key of each vault of type nats       | The signer makes a new controller key, so each agent must join again. osapi cannot read the secrets of a vault.                 |
| `/var/lib/osapi/controller/pki`, the `controller.pki.key_dir` | controller | The self-signed certificates and the token signing key                          | The controller makes new ones. It refuses each token of the old controller, and each client must trust the new `api.crt`.       |

On each host of NATS and each host of the controller, put the directories that
the host has in one file:

```sh
sudo tar -cpf /var/backups/osapi-keys.tar -C / var/lib/osapi/nats/pki/nats-auth var/lib/osapi/nats/pki/tls var/lib/osapi/signer var/lib/osapi/controller/pki
```

Two other directories need no backup. The install copies
`/var/lib/osapi/controller/nats-auth` again from the `nats-auth` of NATS. The
key in `/var/lib/osapi/nats/pki/jetstream` encrypts only the store that the disk
lost, and NATS makes a new key for the new store.

## Restore a snapshot

1. Give the new hosts of NATS and of the controller the host names and the
   addresses of the old hosts. The restored Cluster spec has the old addresses,
   and `osapi cluster apply` refuses NATS or the controller at a different
   address. The reconcile bucket keeps the status and the results of some
   reconcilers by the host name of each controller.
2. Install osapi on the hosts of NATS and of the controller, and start it, so
   that it makes each store.
3. On each host of NATS and each host of the controller, stop osapi, and put
   back its key files with their owners and their modes:

   ```sh
   sudo systemctl stop osapi-controller osapi-signer osapi-nats
   sudo tar -xpf /var/backups/osapi-keys.tar -C /
   ```

4. Run the install of step 2 again. It copies the credentials of NATS to the
   controller again, and starts osapi.
5. Copy the snapshot to a host of the controller.
6. Restore the snapshot:

   ```sh
   sudo osapi -f /etc/osapi/controller.yaml snapshot restore --file /var/backups/osapi.snapshot
   ```

The restore writes each message of the snapshot again to its store, in order. A
key of a KV bucket gets its value of the snapshot. A store keeps its other
messages. Thus the audit log has its new entries and the entries of the
snapshot. A sink of the audit log can send the entries of the snapshot again.

The restore reads the whole file before it writes. It refuses:

- a snapshot of a newer release of osapi than the osapi that runs the restore
- a store that is not there
- a store or a subject that is not of osapi in the config
- a line that is not a message, such as the last line of a copy that stopped
- a message out of the order of the stores

## Audit and traces

Each save and each restore writes an audit entry, `snapshot.save` or
`snapshot.restore`. The entry has the file, the release and the count of the
messages, or the error. Each run is a span, with a span for each store.

## Check it

```sh
sudo osapi -f /etc/osapi/controller.yaml snapshot save --file /var/backups/check.snapshot --json
osapi client audit list --target /var/backups/check.snapshot --json
sudo rm /var/backups/check.snapshot
```

The first command gives the count of the messages of each store. The second
gives the audit entry of the save. The third removes the snapshot, which holds
the audit log.
