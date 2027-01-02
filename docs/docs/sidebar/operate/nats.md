---
sidebar_position: 2
title: 2. NATS
---

# 2. Set up NATS

Each osapi process talks through NATS. The controller sends each job on NATS,
and each agent takes its jobs and writes its results there. osapi also keeps its
state in JetStream: the jobs, the agent registry, the facts, the files, the
secrets and the audit log.

This page has three decisions: osapi's NATS or yours, the type of auth, and TLS.

## Select the type of auth

Each osapi process connects as a NATS user with a **role**. The server lets the
user use the subjects of its role, and nothing else. An agent cannot read a
secret, send a job, or make a stream.

| Role         | Who connects as it                                        |
| ------------ | --------------------------------------------------------- |
| `setup`      | `osapi nats setup`, and osapi's NATS server itself        |
| `controller` | the controller, and the local `osapi controller` commands |
| `agent`      | each agent                                                |
| `join`       | an agent with a join string, before its join              |

osapi makes the credentials of each role for you. Each secret goes to a file of
mode 0600, and none is on the command line.

| Type     | Command                           | Join over NATS | Use it when                                                                                |
| -------- | --------------------------------- | -------------- | ------------------------------------------------------------------------------------------ |
| Operator | `osapi nats auth operator create` | Yes            | Recommended. Each agent gets its own NATS user, which can expire and renew.                |
| Password | `osapi nats auth password create` | Yes            | Your server has static users. The agents share one user.                                   |
| Nkey     | `osapi nats auth nkey create`     | No             | Your server uses nkeys. Each agent needs its nkey in its config.                           |
| Callout  | your server's `auth_callout`      | Yes            | Your server asks osapi about each connection. A revocation applies at the next connection. |
| None     | nothing                           | Yes            | Development only.                                                                          |

A shared NATS user does not let one agent answer for another. The controller
admits each agent by its own key, and checks the signature of each answer
([Agent identity](../architecture/agent-identity.md)).

## osapi's NATS

Do these steps on the host of NATS and the controller.

1. Nothing to make for the auth. osapi's NATS server runs in operator mode by
   default. At its first start it makes an operator, an account for osapi, a
   credentials file for each role and two scoped signing keys for the join, in
   `nats-auth` of `nats.server.key_dir`, `/var/lib/osapi/nats/pki/nats-auth`.
   `osapi install` copies the credentials of the controller and the signing keys
   from there, and the controller mints the users of a join with the signing
   keys. Keep a copy of `operator.nk` and `account.nk` offline: they sign the
   accounts.

   To run the controller on another host, run `osapi install --nats` on the host
   of NATS, and then `osapi install --controller` on the host of the controller
   ([osapi install](../usage/cli/install.md)). `--nats-auth -` gives it the
   credentials.

   To make the credentials yourself, run
   `osapi nats auth operator create --dir /etc/osapi/nats` and merge its
   `osapi-nats.yaml` into `/etc/osapi/nats.yaml` and
   `/etc/osapi/controller.yaml`. A server with `nats.server.auth.resolver_file`
   uses those, and makes nothing.

1. NATS serves TLS by default. With no `cert_file`, the server makes a
   self-signed certificate, `nats.crt`, in `nats.server.key_dir` at its first
   start. It names this host, `localhost` and the host of `nats.server.url`, so
   set the URL that the agents use before that start. `osapi install --url` sets
   it. The controller and an agent on the same host trust it with no setting.
   `osapi pki cert get --name nats` shows it. Each joined agent pins it, so
   `osapi pki cert rotate --name nats`, on the controller's host, rotates it
   with an overlap and no restart:

   - The controller reads the certificate that NATS serves with a handshake, and
     writes a request to the state bucket, at `pki.cert.nats`. The controller's
     key signs it.
   - NATS reads the record every 10 seconds. For a request that a controller key
     that it trusts signed, it makes the next certificate, `nats.next.crt`, in
     its `tls` directory, and writes an offer at `pki.cert.nats.offer`. The key
     of the certificate that it serves signs the offer. The key of NATS never
     leaves the NATS process.
   - The `nats-cert` reconciler of the controller takes the offer only when the
     key of the current certificate signed it, NATS serves that certificate, and
     the serial is the one of the request. It writes the next certificate to the
     record.
   - In 10 seconds, each agent adds the next certificate to the ones that it
     trusts, and `osapi client agent get` shows it as `nats_cert_next`.
   - When each admitted agent trusts it, or
     `controller.pki.rotation_grace_period` ends, the controller writes the
     switch, with the reason `trusted` or `grace`. NATS renames the next files
     into place, the key first, and serves the new certificate at its next
     handshake. The agents' connections stay up. The reconciler looks every 10
     seconds, and when NATS serves the new certificate, it writes the record of
     the switch.
   - NATS takes a request or a switch only when it agrees with its own files,
     and each reader keeps the serial of the last record that it took. Thus a
     record of an earlier rotation that someone writes again changes nothing.
   - NATS refuses a rotation of a `cert_file` of its own.
     `osapi client pki nats get` shows the reason, and `requested_at` while NATS
     has not answered.
   - An agent that was away for the whole overlap trusts the new certificate
     from the record in 10 seconds, if it still has a connection. Otherwise, it
     joins again.

   A certificate of your own, in `cert_file`, is served the same way when you
   replace its files. At each handshake, NATS reads them again and compares
   their content, so a copy that keeps the file times, such as `cp -p`, is
   served too. To serve one:

   ```yaml
   nats:
     server:
       tls:
         cert_file: /etc/osapi/tls/nats.crt
         key_file: /etc/osapi/tls/nats.key
   ```

   Give the URLs of `controller.join.urls` the scheme `tls://`. When a CA of the
   system's roots or of `controller.nats.tls.ca_file` issued the certificate,
   the join string has that CA and the name of the server. Otherwise it has the
   fingerprint of the certificate, and an agent refuses a server with a
   different certificate ([TLS to your server](#tls-to-your-server)).

1. As an option, encrypt the store on the disk. Do this before the first start
   of NATS, because NATS makes the key only for a store that has no stream.
   Before the install, write `/etc/osapi/nats.yaml` with a key file in the
   directory that the install makes for it. The install keeps a config that the
   host has, so also give it the settings that the install writes:

   ```yaml
   nats:
     server:
       store_dir: /var/lib/osapi/nats
       key_dir: /var/lib/osapi/nats/pki
       url: tls://ops.example.com:4222
       jetstream:
         key_file: /var/lib/osapi/nats/pki/jetstream/jetstream.key
   ```

   At its first start, NATS makes a random key in the file, with mode 0640, and
   encrypts the store with AES-256-GCM. The directory gives the key the group
   `osapi-admin`, so `osapi pki key get --name jetstream` shows its ID with no
   root. The audit log has the key as `key.create`, with the actor `system` and
   the user `nats`, and never the key. When the file does not exist and the
   store has streams, the server does not start: a new key cannot read the
   streams, so osapi does not replace a lost key. Keep a copy of the key apart
   from the backup of `nats.server.store_dir`: without it, the server cannot
   read the store and does not start.

   To encrypt a store that already has streams, write the key yourself. At its
   next start, NATS encrypts each stream and bucket of the plain store with the
   key:

   1. Stop NATS:

      ```bash
      sudo systemctl stop osapi-nats
      ```

   1. Write a random key of 32 bytes, as hex, with the owner `osapi-nats`, the
      group `osapi-admin` and the mode 0640:

      ```bash
      key=/var/lib/osapi/nats/pki/jetstream/jetstream.key
      openssl rand -hex 32 | sudo tee "$key" > /dev/null
      sudo chown osapi-nats:osapi-admin "$key"
      sudo chmod 0640 "$key"
      ```

   1. Set `nats.server.jetstream.key_file` to that file in
      `/etc/osapi/nats.yaml`, and start NATS:

      ```bash
      sudo systemctl start osapi-nats
      ```

   Keep a copy of the key before you start NATS. After the start, the store is
   encrypted, and a lost key makes it unreadable.

   In FIPS 140-3 only mode (`GODEBUG=fips140=only`), the rule `no_fips_only`
   refuses `key_file` when the config loads, and NATS does not start: the server
   makes the GCM of the store with a nonce that it selects, which only mode
   refuses. osapi seals each secret that it writes to NATS, so it does not need
   this key for a secret. To leave only mode on, remove `key_file`, remove the
   store in `store_dir`, and join each agent again.

   To rotate the key, write the new key to a file, then give the file to
   `osapi pki key rotate` on the host of NATS:

   ```bash
   umask 077 && openssl rand -hex 32 > jetstream.new
   sudo osapi pki key rotate --name jetstream --key-file jetstream.new
   ```

   The command stops `osapi-nats` and moves the store to `rotate/jetstream/` in
   `store_dir`. It copies each stream and KV bucket, with its consumers, to a
   new store with the new key, and compares the counts of messages and
   consumers. Then it writes the new key to `key_file`, starts `osapi-nats`, and
   removes `rotate/`. The controller and each agent connect again when NATS
   starts, and a job that no agent acknowledged comes again. The file system of
   `store_dir` needs free space for a second copy of the store. When a step
   fails, the command puts back the old key and the old store. The audit log has
   the rotation as `key.rotate`, with the ID of the new key and the counts, and
   never a key.

   A stop of the command, or a loss of power, can leave `rotate/jetstream/`.
   Then the server starts only when `key_file` has the key whose ID is in
   `rotate/key_id`, and logs a warning: remove `rotate/`. With the old key, the
   server does not start, and its error tells you to remove `jetstream/`, move
   `rotate/jetstream/` back to `jetstream/`, and remove `rotate/`. NATS does not
   use its own rotation, `prev_encryption_key`, because it does not encrypt the
   consumers again
   ([nats-server #8884](https://github.com/nats-io/nats-server/issues/8884)).

   A store that an osapi before osapi-io/osapi#1528 encrypted uses
   ChaCha20-Poly1305, and the server does not open it with AES-256-GCM. Stop
   NATS and the controller, remove `nats.server.store_dir`, and start them
   again. The store holds the admissions, the vault, the jobs and the audit log,
   so each agent joins again and each vault value is written again.

1. As an option, give the server a name in `nats.server.name`. Each client reads
   it as the server that it is on. Empty is the host name. Without a name, NATS
   names the server by its ID, which it makes again at each start. NATS refuses
   a name with a space, and `osapi config validate` refuses it first. A new name
   keeps the store:

   ```yaml
   nats:
     server:
       name: nats-1
   ```

1. Install NATS as a service, as root, with the controller and the agent of this
   host. NATS makes osapi's streams and buckets when it starts:

   ```bash
   sudo osapi install --url https://ops.example.com
   ```

   The service of NATS runs `osapi nats start` as the user `osapi-nats`, with no
   capability, and reads `/etc/osapi/nats.yaml`. Its store and its keys are in
   `/var/lib/osapi/nats`, and its certificate is in
   `/var/lib/osapi/nats/pki/tls`, which only NATS writes.
   [Least privilege](secure/least-privilege.md#the-units-of-nats-and-the-controller)
   has the files and their modes. `sudo osapi uninstall --purge` removes the
   services, the configs and the state.

## Your NATS

This part is for the administrator of a NATS server that osapi does not run. Use
it for a cluster too. osapi's NATS server is one server: it refuses to start
when its `resolver_file` has a `cluster` block, a route, a `gateway` block or a
remote of a `leafnodes` block: each one connects the server to other servers.
Your server needs:

- **JetStream**, on the account of osapi.
- **A user for each role**, with the subjects of the role.
  `osapi nats permissions get --role <role>` prints them for your config and
  namespace, and the flags of `nsc add user`. The inbox of an agent and of a
  join user has `{{subject()}}`, the ID of the user. A scoped signing key puts
  in the public key of the user. For another user, put in its username or its
  public key. Each key and job consumer of an agent has `{{name()}}`, its
  machine ID. A scoped signing key puts in the name of the JWT, which osapi sets
  to the machine ID. Thus an agent writes only the keys of its own host. For a
  user that more than one agent shares, put `*` in place of the token.
- **The streams and buckets of osapi.** `osapi nats setup` makes them, or
  changes them to match the config. Run it one time, and again after an upgrade
  that changes a stream or a bucket. On a cluster, set `nats.replicas` first,
  such as 3 for three servers. It is the replicas of each stream and bucket that
  does not set its own. One server refuses more than one replica.

### A cluster of servers

osapi's NATS server is one server, for a small install. When the jobs must
continue after a server stops, run a cluster of NATS servers, and connect the
controller and the agents to it:

| NATS                | A stop of one server                                           | Who runs NATS                                           |
| ------------------- | -------------------------------------------------------------- | ------------------------------------------------------- |
| osapi's NATS server | stops the jobs until the server starts again                   | osapi                                                   |
| your cluster        | moves each client to a different server, and the jobs continue | you: the servers, their upgrades and their certificates |

1. Load the auth of osapi on each server: include the `resolver.conf` that
   `osapi nats auth operator create` writes ([Operator mode](#operator-mode)),
   and set `max_control_line: 32KB`.
1. Give each server a certificate of one CA. Each certificate names the name
   that the clients use, or each server announces its own name with
   `client_advertise`.
1. Give the controller each server and the CA, the join each server, and each
   stream and bucket three replicas:

   ```yaml
   controller:
     nats:
       urls:
         - tls://nats-1.example.com:4222
         - tls://nats-2.example.com:4222
         - tls://nats-3.example.com:4222
       tls:
         enabled: true
         ca_file: /etc/osapi/nats/ca.crt
     join:
       urls:
         - tls://nats-1.example.com:4222
         - tls://nats-2.example.com:4222
         - tls://nats-3.example.com:4222
   nats:
     replicas: 3
   ```

1. Run `osapi nats setup`.

A join string then names each server, and carries the CA
([TLS to your server](#tls-to-your-server)). An agent that joins with it trusts
each server that has a certificate of the CA. nats.go connects to one server of
the list, and moves to a different one when its server stops.

### When someone else runs the server

osapi cannot add an operator to a server that it does not run: the operator is
in the server's own config. It needs an account, and a key that lets it make the
users of that account. Ask the administrator of the server for one of these, one
time. After it, a host that joins or leaves needs nothing from them.

| Ask for                                                                                           | Then                                                                            |
| ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| An account for osapi with JetStream, and two scoped signing keys with the agent and join subjects | [Operator mode](#operator-mode): osapi makes the NATS user of each agent itself |
| An `auth_callout` block that names osapi's issuer key, and an nkey callout user                   | [Auth callout](#auth-callout): osapi decides each connection to its account     |
| A join user and an agent user, with the subjects of each role                                     | [Static users](#static-users): the agents share one user                        |

`osapi nats permissions get --role <role>` prints the subjects to give them.
Each way also needs the controller's user and setup's user in the same account.

### Operator mode

```bash
osapi nats auth operator create --dir /etc/osapi/nats --print
```

1. Load `resolver.conf` into the config of your server, with `include`. It has
   the operator, the system account and osapi's account with JetStream.
1. Set `max_control_line: 32KB` in the config of your server. A user JWT has the
   subjects of its role, and the controller's JWT is about 7 KB.
1. Merge `osapi-nats.yaml` into the controller's config, without its
   `nats.server` part. It has the controller's credentials and the two scoped
   signing keys. The controller makes the NATS user of each agent with them, and
   the template of each key limits what the controller can give.
1. Run `osapi nats setup`.

To use an account that you have already, add two scoped signing keys to it with
`nsc edit signing-key`. Give them the subjects that
`osapi nats permissions get --role agent` and `--role join` print. Then set
`controller.join.scoped: true`, `signing_key_file` (the key of the agents) and
`join_signing_key_file`. For a controller on a different host from NATS, add a
third scoped key with the role `controller-key`, which may publish
`<namespace>.controller.key` and subscribe `_INBOX_ck_{{subject()}}.>`, and set
`controller_key_signing_key_file`.

### Static users

```bash
osapi nats auth password create --dir /etc/osapi/nats --print
```

1. Load the `authorization` block of `nats-server.conf` into the config of your
   server. It has a user for each role.
1. Give the controller its user, and the two users of the join, from the same
   file:

   ```yaml
   controller:
     nats:
       auth:
         type: user_pass
         username: controller
         password: <from nats-server.conf>
     join:
       urls:
         - tls://nats.example.com:4222
       user:
         username: join
         password: <from nats-server.conf>
       agent:
         username: agent
         password: <from nats-server.conf>
   ```

1. Run `osapi nats setup` as the setup user.

### Nkeys

```bash
osapi nats auth nkey create --dir /etc/osapi/nats --print
```

1. Load the `authorization` block of `nats-server.conf` into the config of your
   server. It has an nkey for the setup, controller and agent roles.
1. Give the controller `controller.nk`, and run `osapi nats setup` with
   `setup.nk`, as `osapi-nats.yaml` shows.

A join over NATS needs a password or a JWT for its bootstrap user. With nkeys,
give each agent `agent.nk` in its config. Then it joins over HTTPS, or an admin
admits it ([4. Join hosts](join.md)).

### Auth callout

With auth callout (NATS 2.10 or later), your server sends each new connection to
the controller, and the controller decides it:

- A connection with a join token that admits now gets the join role, for 10
  minutes at most.
- A connection with the NATS user key of an admitted agent, which signs the
  server's nonce with it, gets the agent role.
- The controller refuses each other connection. It refuses a revoked agent at
  its next connection.

Each decision is an entry of the audit log, `nats.connect`.

1. Make the issuer key and the nkeys:

   ```bash
   osapi nats auth operator create --dir /etc/osapi/nats   # account.nk is the issuer
   osapi nats auth nkey create --dir /etc/osapi/nats-nkeys
   ```

   The second command makes an nkey for setup, for the controller and for the
   agents. With auth callout each agent connects with its own key, so no agent
   uses `agent.nk`: use it as the callout user.

1. Give your server an account for the callout user, an account for osapi with
   JetStream, and the `auth_callout` block. The callout user, the controller and
   setup are in `auth_users`, so the callout does not decide them:

   ```text
   accounts {
     AUTH  { users: [ { nkey: "<callout user, U...>" } ] }
     OSAPI {
       jetstream: enabled
       users: [ { nkey: "<controller, U...>" }, { nkey: "<setup, U...>" } ]
     }
   }
   authorization {
     auth_callout {
       issuer: "<public key of account.nk, A...>"
       auth_users: [ "<callout user>", "<controller>", "<setup>" ]
       account: AUTH
     }
   }
   ```

   Make the callout user an nkey. A server offers each connection a nonce only
   when it has an nkey user, and an agent proves its key by signing the nonce.

1. Give the controller the callout:

   ```yaml
   controller:
     join:
       urls:
         - tls://nats.example.com:4222
       agent_ttl: 1h
       callout:
         issuer_key_file: /etc/osapi/nats/account.nk
         account: OSAPI
         auth:
           type: nkey
           nkey_file: /etc/osapi/nats-nkeys/agent.nk
   ```

   `agent_ttl` is how long an agent's connection lasts before the server asks
   the controller again. Thus it is the longest time that a revoked agent stays
   connected.

1. Run `osapi nats setup` as the setup user, and make a join token. The join
   string has no user: the agent connects with its token.

### TLS to your server

Give the controller the CA of your server:

```yaml
controller:
  nats:
    tls:
      enabled: true
      ca_file: /etc/osapi/tls/ca.crt
```

An agent that joins needs no CA of its own: it trusts the servers as the
controller trusts them. `osapi controller join token create` reads the
certificate of a server, and checks it against the roots of the controller, the
system's and `ca_file`, and its name, `server_name` or the host of the URL:

- When a CA issued the certificate, the join string carries that trust: `ca`,
  the certificates of `ca_file`, and `sn`, the `server_name`. The agent checks
  each server against them, or against the roots of its system and the host that
  it dials. A new server, or a renewed certificate, of the same CA needs nothing
  from the agents.
- When no CA issued it, as for the self-signed certificate of osapi's NATS, the
  join string has the fingerprint of the certificate, which the agent pins. A
  list of servers needs a CA, because each server has its own certificate. Thus
  the command refuses a list whose certificate no CA issued.

An agent that you configure by hand needs `agent.nats.tls`, with the same keys.

## Namespace

Each subject, stream and bucket of osapi starts with the namespace, `osapi` by
default. Two fleets on one server use two namespaces. Set the same value in
`nats.server.namespace`, `controller.nats.namespace` and `agent.nats.namespace`.
A join string carries it to each agent.

## Check it

```bash
osapi config validate -f /etc/osapi/osapi.yaml
osapi nats permissions get --role agent     # the subjects that an agent may use
```

After the controller starts, `osapi client health status` shows NATS and each
stream.

Each process reports the NATS server that it is on, in its heartbeat. The NATS
column of `osapi client health status` and of `osapi client agent list` shows
the name of the server and the address that its URL resolved to.
`osapi client agent get` and the NATS section of `health status` show each
field: the URLs that the process was given, the URL, the name and the ID of the
server, its address and version, the other members that it announced, and the
time of the last reconnect. The name is `nats.server.name`, or the host name of
the NATS server. After NATS moves, the name and the address show where each
agent reconnected.

The credentials of `operator create` have the subjects of the version that made
them, and so has the template of the agents' signing key in `resolver.conf`. At
each start, osapi's NATS server compares them with the ones of its version. It
compares the templates of the scoped signing keys in `account.jwt`, and the
users of `setup.creds`, `controller.creds` and `agent.creds`: their permissions,
and that the account key signed each of them with no expiry. When one of them is
not the same, the server signs the account and the credentials again before it
reads `resolver.conf`. The signing keys stay, so each agent keeps its user. The
three users of the credentials files get new keys. The server writes the audit
entry `natsauth.update` and the span `nats.operator.update`. Restart the
controller after that, for its new credentials.

For a server that osapi does not run, sign them again after an upgrade that
changes a subject, such as `join.rotate` for the rotation of an agent's keys,
the `reconcile` bucket of the reconcilers, the `cluster` bucket of the Cluster
spec, or the inbox of each user:

```bash
osapi nats auth operator update --dir /etc/osapi/nats
```

Then restart the NATS server, which reads `resolver.conf` at its start, and the
controller, for its new credentials. The keys do not change, so each agent keeps
its NATS user and no agent joins again. Until then, the server refuses each
subject that the old credentials do not have, and its log has a
`Permissions Violation` for each.
[NATS subjects and roles](../architecture/nats.md) tells why each role has its
subjects.

Next: [3. Controller](controller.md).
