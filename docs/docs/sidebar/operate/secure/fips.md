---
sidebar_label: FIPS 140-3 Mode
---

# FIPS 140-3 mode

FIPS 140-3 is the US standard for cryptographic modules. Go has its own
cryptographic module, the Go Cryptographic Module. A Go program in FIPS 140-3
mode uses only that module for the algorithms of the standard library. An
approved algorithm is an algorithm that FIPS 140-3 approves, such as AES-GCM,
ECDH on P-256, SHA-256 and HKDF. FIPS 140-3 does not approve X25519,
ChaCha20-Poly1305, MD5, or SHA-1 for a signature.

This page tells which parts of osapi use only approved algorithms, how the
binary starts in FIPS 140-3 mode, and what does not operate in FIPS 140-3 only
mode now. FIPS 140-3 mode is not a validation of osapi. A validation applies to
a module, not to a program that uses it.

## The seal and the agent keys

The seal of job secrets, the signatures and the keys of each agent use only
approved algorithms from the Go standard library. The suite table of osapi
selects each algorithm, and the setting `crypto.suite` names the suite of each
key that a process makes. Its default is `hybrid`:

| Part                       | Algorithm                                                    |
| -------------------------- | ------------------------------------------------------------ |
| The encryption key         | ML-KEM-768 and P-256 (MLKEM768-P256), in `agent.kkey`        |
| The key-encryption key     | HPKE with HKDF-SHA256 and the export-only AEAD               |
| The job key and each value | AES-256-GCM, with a random 12-byte nonce                     |
| The fingerprint            | SHA-256                                                      |
| The signing key            | Ed25519 and ML-DSA-65, in `agent.skey` and `controller.skey` |

A verifier needs both parts of a signature. Each public key, signature, sealed
key and sealed value starts with the one-byte ID of its suite, and a reader
refuses an ID that its table does not have.
[Secrets](../../architecture/secrets.md#the-wire-format) has the wire format.

A process from before the suite table had an Ed25519 key in `agent.key` or
`controller.key`, and a P-256 key in `agent.ekey`. An upgraded process makes new
keys in `agent.skey`, `controller.skey` and `agent.kkey`, and removes the old
files. Its fingerprint changes, so each agent joins again.
[Agent identity](../../architecture/agent-identity.md#an-agent-admitted-with-an-x25519-key)
has the procedure. Let the job queue empty first: a reader refuses a job from
before the upgrade.

## The binary

Each release has one binary for each platform. Its build sets
`GOFIPS140=v1.26.0`, from the `[env]` of `.mise.toml`:

- The binary links the frozen Go Cryptographic Module v1.26.0. It is the first
  module with ML-DSA. The module v1.0.0 returns an error for each ML-DSA key.
  The Go toolchain lists v1.26.0 in `lib/fips140/inprocess.txt`.
- The binary starts in FIPS 140-3 mode. In this mode, it uses the approved
  algorithms of the Go Cryptographic Module v1.26.0, and the module does its
  self-tests at startup.

FIPS 140-3 mode is the default. `GODEBUG` of the process changes it when the
process starts:

| `GODEBUG`      | Mode                                                                        |
| -------------- | --------------------------------------------------------------------------- |
| Not set        | `on`: FIPS 140-3 mode                                                       |
| `fips140=off`  | `off`: the mode is off                                                      |
| `fips140=only` | `only`: FIPS 140-3 mode, and Go refuses each algorithm that is not approved |

To see the settings of a binary, run `go version -m osapi`. It shows
`GOFIPS140=v1.26.0-cd900eea` and `DefaultGODEBUG=fips140=on`. CI fails when a
binary does not have them. The `fips140=only` job runs
`just go-fips-build-check`, and the release runs it on each binary.

To build the binary from the source, use the Go and the `GOFIPS140` of
`.mise.toml`:

```bash
mise exec -- go build -o osapi .
```

`go install` does not read `.mise.toml`. Set `GOFIPS140` yourself:

```bash
GOFIPS140=v1.26.0 go install github.com/osapi-io/osapi@latest
```

## FIPS 140-3 only mode

With `GODEBUG=fips140=only`, Go refuses each algorithm that is not approved,
with an error or a panic. One part of osapi does not operate in it:

- **The JetStream store encryption.** With `nats.server.jetstream.key_file`, the
  embedded NATS server encrypts its store with AES-256-GCM, an approved
  algorithm. But the server makes the GCM with a nonce that it selects, which
  only mode refuses. Thus in only mode the rule `no_fips_only` of the setting
  refuses `key_file` when the config loads, and the process does not start.
  osapi seals each secret that it writes to NATS itself, and the disk encryption
  of the host covers the rest. Remove `key_file`, remove the store in
  `store_dir`, and join each agent again.

The `go-fips-test` recipe runs the tests of the seal, the NATS vault, the NATS
JWTs and the agent keys in only mode. CI runs it in the `fips140=only` job.

## The crypto of each process

FIPS 140-3 mode is a setting of each process, not of the fleet. `GODEBUG` sets
it when the process starts. Thus each process reports its own crypto: the
controller, the NATS server and each agent. The report goes in each heartbeat.

| Where                                      | What it shows                                                      |
| ------------------------------------------ | ------------------------------------------------------------------ |
| `osapi client pki tls list`                | The TLS section of each component, one line each, with its summary |
| `osapi client pki tls get --component <c>` | One section in full: the reasons, certificates, listeners, crypto  |
| `osapi client health status`               | The FIPS column of the controller and NATS                         |
| `osapi client agent get --hostname <name>` | The FIPS line and the crypto of the agent                          |
| The dashboard and the agent card in the UI | The TLS summary, which opens the section                           |
| `osapi pki list` and `osapi pki key list`  | Whether FIPS 140-3 approves each key                               |

The report of a process has:

- **The Go version and the module version**, from `crypto/fips140.Version()`.
- **The mode:** `off`, `on`, or `only`.
- **Each TLS listener**, such as `api`, `nats` or `metrics`: its lowest TLS
  version, its suites and its groups. Each listener and each client of osapi
  uses only approved suites and groups, also out of FIPS 140-3 mode: the AES-GCM
  suites, and P-256, P-384, P-521 and P-256 with ML-KEM-768. Thus a listener is
  approved in each mode.

  crypto/tls has no setting for the suites of TLS 1.3. Out of FIPS 140-3 mode,
  it can select ChaCha20-Poly1305 for TLS 1.3, which is not approved: when the
  client prefers it, offers no AES-GCM, or when the CPU has no AES in hardware.
  For such a client, a listener of osapi offers TLS 1.2 only, with the approved
  suites. A client that has no approved suite or group cannot connect.

- **Each algorithm that the process uses**, with `approved` and `only_mode`. An
  approved algorithm can still fail in only mode, as the JetStream store does.
  `only_mode` says so, and `reason` says why. `standard` is the standard that an
  approved algorithm meets, such as `FIPS 186-5, FIPS 204` for Ed25519 and
  ML-DSA-65. `verdict` is `approved` and `only_mode` in words:
  `approved in FIPS mode`, `approved in FIPS mode but refused in only mode`, or
  `not approved in FIPS mode`.
- **The gaps:** each reason that the process is not in FIPS 140-3 mode with only
  approved algorithms. When the mode is off, the gap says why: `GODEBUG` of the
  process sets `fips140=off`, or the build is not one with the `GOFIPS140` of
  `.mise.toml`, so it does not start in the mode. The CLI and the UI show this
  text.

The FIPS line is the mode, then what is not approved, by kind. With nothing that
is not approved, it is the mode alone (`off`), or the mode with `approved`:

```text
off
on · approved
off · 1 TLS listener not approved
only · 2 TLS listeners and 1 algorithm not approved
```

## The TLS section of a component

`osapi client pki tls` shows one section for each component: the controller, the
NATS server and each agent. The UI shows the same section when you click the
summary on the dashboard or on the card of an agent.

```bash
osapi client pki tls list
osapi client pki tls get --component nats
osapi client pki tls get --component agent --hostname web-01
```

A section has these parts:

- **The summary:** the FIPS line and the days left of the certificate that
  expires first, such as `FIPS off · cert 62d`. The summary goes yellow when a
  certificate has 30 days or less, and red when a certificate is expired. When
  the component could not read a certificate, the expiry of the section is
  `unknown`, because that certificate can expire first.
- **FIPS 140-3:** the mode, and each reason as a sentence, with what closes it.
  In FIPS 140-3 only mode, the NATS server refuses an algorithm that FIPS 140-3
  approves: nats-server makes its own GCM nonce for an encrypted JetStream
  store. Thus the section of the NATS server shows it as a reason, and in only
  mode osapi refuses `nats.server.jetstream.key_file`.
- **Certificates:** each certificate that the component serves, from
  `pki cert list`. Each has its subject, its names, its issuer, its validity and
  the days left. Its expiry is `ok`, `soon` (30 days or less), `expired`, or
  `unknown` when the component could not read it.
- **Listeners:** each TLS listener, with its lowest version, its suites and its
  groups, and whether FIPS 140-3 approves them.
- **Versions and algorithms:** the Go version, the version of the Go
  Cryptographic Module, and each algorithm with whether FIPS 140-3 approves it.

A test holds `only_mode` to what the code does. Each algorithm that claims to
operate in only mode is in a package that the `fips140=only` job tests. For the
JetStream store, the job runs the same call that nats-server makes, and expects
it to fail. When a fix upstream makes that call operate, the test fails until
the report says so.
