---
sidebar_position: 3
title: 3. Controller
---

# 3. Set up the controller

The controller serves the API and the UI. It sends each job, checks each answer,
and admits each host. Do these steps on the host of the controller.

## 1. Make a signing key

The controller signs each API token with a key. Make one of 32 characters or
more:

```yaml
controller:
  api:
    security:
      signing_keys:
        - id: '2026-11'
          key: <openssl rand -hex 32>
```

The first key of the list signs. Each key of the list verifies the tokens that
have its `id`. Thus you change the key with no break: add the new key first, and
remove the old key after each old token expires
([Authentication](secure/authentication.md#change-the-signing-key)).

## 2. TLS for the API

The API serves HTTPS by default. With no `cert_file`, the controller makes a
self-signed certificate, `api.crt`, in `controller.pki.key_dir` at its first
start. To serve a certificate of your own, such as one from your CA:

```yaml
controller:
  api:
    tls:
      cert_file: /etc/osapi/tls/api.crt
      key_file: /etc/osapi/tls/api.key
```

The CLI on the controller's host trusts the self-signed `api.crt` with no
setting. A CLI on another host needs it as `controller.client.tls.ca_file`, or a
certificate of a CA that it trusts. Or pin the one certificate to trust, with no
file to copy, by its fingerprint from `osapi pki cert get --name api`:

```yaml
controller:
  client:
    url: https://ops.example.com:8080
    tls:
      fingerprint: SHA256:9f2c4e7a1b8d3f6e0c5a9b2d7e4f1a8c3b6d9e2f5a8c1b4d7e0f3a6b9c2d5e8f
```

The pin takes the place of the roots, of `ca_file` and of the check of the name.
A join over HTTPS pins the certificate too.

`osapi pki cert list` shows each certificate of osapi on the host: its source,
its key and signature algorithms, whether FIPS approves them, and when it
expires. `osapi pki cert rotate --name api` makes a new self-signed certificate,
and the controller serves it at its next handshake, with no restart. Join tokens
made from then on carry its fingerprint, and a token made before it no longer
joins. Give the new `api.crt`, or its fingerprint, to each CLI on another host:
a CLI with the old pin refuses the new certificate. A certificate of your own,
in `cert_file`, is served the same way when you replace its files.

`osapi pki cert list` reads only the host that it runs on.
`osapi client pki cert list` reads the fleet through the API, from any machine
with a client config: the certificates of the controller's host, and the ones
that each agent reports at each heartbeat, each with its host.

## 3. Start the controller

Install NATS, the controller and the agent of this host as services, as root,
with one command. `--url` is where a person reaches the controller, and the
install writes it as `controller.api.url` and `controller.ui.url`. An `https`
URL also turns on `controller.api.tls.enabled`, and the controller makes a
self-signed certificate that names the host of the URL:

```bash
sudo osapi install --url https://ops.example.com
```

The service of the controller runs `osapi controller start` as the user
`osapi-controller`, with no capability, and reads `/etc/osapi/controller.yaml`.
The install writes that file only when the host does not have it. With
`--tls-credentials`, it also sets the TLS keys of the credentials in a file that
the host has ([osapi install](../usage/cli/install.md)). Put the settings of
steps 1 and 2 in that file, then run `sudo osapi install --url <url> --restart`.
The install copies the NATS credentials and the signing keys of the join that
the controller uses from the NATS server of this host into
`/var/lib/osapi/controller/nats-auth`, because the controller cannot read the
directory of NATS. Run it again after the operator of NATS changes.
[Least privilege](secure/least-privilege.md#the-units-of-nats-and-the-controller)
has the files and their modes. `sudo osapi uninstall --purge` removes the
services, the configs and the state, the vault key too.

At the first start of the controller, the signer makes the key pair of the
controller, the build key and the key of the `default` secrets vault
([The signer](#the-signer)).

## 4. Make an admin token

```bash
osapi controller token generate -r admin -u admin@example.com
```

Give the token to the CLI of each person, in their config:

```yaml
controller:
  client:
    url: https://controller.example.com:8080
    security:
      bearer_token: <the token>
```

`osapi cluster apply` writes this config for its own admin token, with the
fingerprint of the certificate, in `osapi.yaml` beside its cluster file.

Give each person the role that their work needs, not `admin`. `-t group:web`
limits a token to some hosts. `osapi controller role list` shows each role and
its permissions. [Authentication](secure/authentication.md) tells how a token is
checked.

## 5. Open the UI

The controller serves the UI at the address of its API. Sign in with a token.
The UI shows only the controls that the roles of the token permit.
`controller.ui.enabled: false` turns it off.

## The signer

The controller runs the code of each extension that the build has: its `init`,
its routes and its validators. Thus the controller does not keep the controller
key, the build key and the vault keys in its process. The signer keeps them, as
a process of its own, and the controller asks it for each use of a key: a
signature of a job or of a build, and the encryption of a secret.

The install runs the signer as the service `osapi-signer`, as the user
`osapi-signer`, with no network. The service of the controller starts after it,
and a restart of the controller restarts the signer too. The signer keeps the
keys in `signer.key_dir` (`/var/lib/osapi/signer`), with the group
`osapi-admin`, which the controller is not in. It listens on `signer.socket`
(`/run/osapi-signer/signer.sock`). The controller reaches the socket through the
group `osapi-signer`. The kernel gives the user of each process that connects,
and the signer answers only the user of `signer.peer` (`osapi-controller`). It
refuses each other process.

```bash
journalctl --namespace osapi -u osapi-signer   # one record of each request: op, key, peer_uid, code
osapi pki key list                    # the keys that the signer holds, as the admin
```

Each request has the audit entry `signer.<op>` of the controller, such as
`signer.sign`, with the key and the result, and the span `signer.<op>`. No entry
and no span has a key, a signature or a value. When the signer does not answer,
the controller does not start, and a job fails with `reach the signer`.

Before each start of the signer, root moves the keys that an older install kept
in the state of the controller to `signer.key_dir`, and gives them to
`osapi-signer`. Thus an upgrade keeps the keys, and no agent needs a new
admission. The audit entry `signer.adopt` names the files that moved, and the
span `signer.adopt` has their count. A move that fails writes the entry with the
code 500, the error and the files that moved before it.
`osapi client pki key rotate` and `osapi client build key rotate` rotate the
controller key and the build key through the signer.

<!-- osapi:config signer -->

| Key              | Type   | Default                         | Environment            | Description                                                                                                                       |
| ---------------- | ------ | ------------------------------- | ---------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `signer.socket`  | string | `/run/osapi-signer/signer.sock` | `OSAPI_SIGNER_SOCKET`  | The Unix socket where the signer answers the controller.                                                                          |
| `signer.key_dir` | string | `/var/lib/osapi/signer`         | `OSAPI_SIGNER_KEY_DIR` | The directory of the controller key, the build key and the key of each vault of type nats. Only the signer and the admin read it. |
| `signer.peer`    | string | `osapi-controller`              | `OSAPI_SIGNER_PEER`    | The user whose processes the signer answers: the user of the controller. The signer refuses each other process.                   |
| `signer.timeout` | string | `10s`                           | `OSAPI_SIGNER_TIMEOUT` | How long the controller waits for one answer of the signer. Go duration format.                                                   |

<!-- /osapi:config -->

## Secrets vault

A vault keeps secrets for the controller, such as a registry password that a job
uses. A config with no `controller.secrets.vaults` has one vault, `default`. The
signer keeps the key of each vault of type `nats` in
`/var/lib/osapi/signer/vault-<name>.key`, and makes it at the first start of the
controller, with mode 0640 and the group `osapi-admin`. Keep a copy of the key:
without it, no value in the vault decrypts.

```bash
sudo osapi pki key rotate --name vault:default   # change the key; the signer reads it at its next call
```

A secret setting of the config can be a reference to a vault, in place of the
value, such as `secret://default/jwt-signing-key`. A NATS password cannot be a
reference, because osapi needs it before it can read a vault.
[Secrets](secure/secrets.md) tells how to write and read a secret.

<!-- osapi:config controller.secrets nats.secrets -->

| Key                                   | Type   | Default                                                           | Environment                        | Description                                                                                                                                                                                                              |
| ------------------------------------- | ------ | ----------------------------------------------------------------- | ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `controller.secrets.vaults`           | list   | `[{"Name":"default","Type":"nats","Targets":null,"Config":null}]` | `OSAPI_CONTROLLER_SECRETS_VAULTS`  | The vaults that a reference such as secret://default/registry-token names, each with name, type, targets and config. The signer holds the key of each vault of type nats.                                                |
| `controller.secrets.timeout`          | string | `3s`                                                              | `OSAPI_CONTROLLER_SECRETS_TIMEOUT` | The longest that the controller waits for a vault to answer the read of its health at each heartbeat, as a Go duration. A vault that does not answer in this time sets the condition VaultUnreachable of the controller. |
| `nats.secrets.bucket`                 | string | `secrets`                                                         | `OSAPI_NATS_SECRETS_BUCKET`        | KV bucket for the encrypted values of each nats vault.                                                                                                                                                                   |
| `nats.secrets.history`                | int    | `10`                                                              | `OSAPI_NATS_SECRETS_HISTORY`       | How many versions of each secret the bucket keeps, from 1 to 64.                                                                                                                                                         |
| `nats.secrets.storage`                | string | `file`                                                            | `OSAPI_NATS_SECRETS_STORAGE`       | Storage backend: 'file' or 'memory'.                                                                                                                                                                                     |
| `nats.secrets.replicas`               | int    | none: empty is nats.replicas                                      | `OSAPI_NATS_SECRETS_REPLICAS`      | Number of KV replicas.                                                                                                                                                                                                   |
| `controller.secrets.vaults[].name`    | string | none                                                              | none                               | The name that a reference gives, such as default in secret://default/registry-token.                                                                                                                                     |
| `controller.secrets.vaults[].type`    | string | none                                                              | none                               | The type of the vault, such as nats.                                                                                                                                                                                     |
| `controller.secrets.vaults[].targets` | list   | none                                                              | none                               | The targets that the secrets of the vault can go to, such as group:prod. Empty is each host.                                                                                                                             |
| `controller.secrets.vaults[].config`  | map    | none                                                              | none                               | The settings of the type. The struct of the type gives its keys.                                                                                                                                                         |

<!-- /osapi:config -->

## Check it

```bash
osapi client health status         # the controller, NATS, and each stream and bucket
osapi pki key get --name controller   # the key that each agent gets at its join
```

Then open the UI and sign in.

Next: [4. Join hosts](join.md).
