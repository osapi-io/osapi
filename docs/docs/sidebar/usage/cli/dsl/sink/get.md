# Get

Describe one sink type: each key of its config block.

It prints each key of the config block of a sink of the type, under
controller.audit.sinks\[].config: its name, its type, whether it is required,
its default, its validate rules and its doc. The keys come from the struct of
the type, as osapi config get describes a key of osapi.

```bash
osapi dsl sink get [flags]
```

## Examples

```bash
osapi dsl sink get --name webhook
osapi dsl sink get --name webhook --json
```

## Result

The command prints:

```ansi
$ osapi dsl sink get --name webhook
[1;38;2;0;213;255mSink type:[0m
  [38;2;10;143;176mName:[0m    webhook
  [38;2;10;143;176mDoes:[0m    Posts each batch as one JSON document to an HTTPS URL, signed with HMAC-SHA256.
  [38;2;10;143;176mSource:[0m  built-in

[1;38;2;255;0;255mKeys (3):[0m
  [38;2;176;48;176mNAME         [0m[38;2;176;48;176mTYPE    [0m[38;2;176;48;176mREQUIRED  [0m[38;2;176;48;176mDEFAULT  [0m[38;2;176;48;176mVALIDATE           [0m[38;2;176;48;176mDOC[0m
  [1murl[0m          [1mstring[0m  yes       none     required,http_url  The HTTPS URL that the webhook posts each batch to.
  [1msecret[0m       [1mstring[0m  yes       none     required           The reference, secret://<vault>/<key>, of the key of the HMAC-SHA256 signature…
  [1mtls.enabled[0m  [1mbool[0m    no        no       none               Connect with TLS. A URL that starts with https:// uses TLS without it.
```

With `--json`, the command prints:

```json
{
  "name": "webhook",
  "does": "Posts each batch as one JSON document to an HTTPS URL, signed with HMAC-SHA256.",
  "keys": [
    {
      "name": "url",
      "type": "string",
      "required": true,
      "validate": "required,http_url",
      "doc": "The HTTPS URL that the webhook posts each batch to."
    },
    {
      "name": "secret",
      "type": "string",
      "required": true,
      "validate": "required",
      "doc": "The reference, secret://\u003cvault\u003e/\u003ckey\u003e, of the key of the HMAC-SHA256 signature of each batch, which the header X-Osapi-Signature carries."
    },
    {
      "name": "tls.enabled",
      "type": "bool",
      "required": false,
      "default": false,
      "doc": "Connect with TLS. A URL that starts with https:// uses TLS without it."
    }
  ]
}
```

## Flags

| Flag     | Description                                        | Default |
| -------- | -------------------------------------------------- | ------- |
| `--name` | The sink type, from osapi dsl sink list (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                 |
| ------------------ | -------------------------------------------------------------------------------- | ----------------------- |
| `-d, --debug`      | Enable or disable debug mode                                                     |                         |
| `-j, --json`       | Enable JSON output                                                               |                         |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
