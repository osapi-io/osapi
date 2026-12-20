# Get

Get a machine's admission record.

Returns one machine's admission record by machine ID.

```bash
osapi client admission get [flags]
```

## Examples

```bash
osapi client admission get --machine-id eccbc87e4b5ce2fe28308fd9f2a7baf3
```

## Result

The command prints:

```ansi
$ osapi client admission get --machine-id eccbc87e4b5ce2fe28308fd9f2a7baf3
[1;38;2;0;213;255mAdmission:[0m
  [38;2;10;143;176mMachine ID:[0m      eccbc87e4b5ce2fe28308fd9f2a7baf3
  [38;2;10;143;176mHostname:[0m        web-03
  [38;2;10;143;176mState:[0m           pending
  [38;2;10;143;176mOnline:[0m          yes
  [38;2;10;143;176mLast seen:[0m       8s
  [38;2;10;143;176mFingerprint:[0m     SHA256:1f53dea6dba17ae38388b931df5c6370076c8236018d6e8a2adecc8474ae93ef
  [38;2;10;143;176mEncryption key:[0m  AQTMxo67e2DGFI-pRXTrrtucXOXrGtacxaTXu_mkEClVQLuica6KF4vQJeooiHyogIq6j6x6RCYMbjm4gxEBVdDcuCrnYJvIA6j5J9zCwgM8sHupD8iwaBiKchTnE1eVN-aYAc4wQlHqvIs0sDrXEkbMIvdnGt9XLNaicwl2lTU1xZ18k7qleIhUrVL0jpzcisz0o0QTkvAGN4pFAokFPC6miagGmd56zGvsTCsYLjGUrMn7HOPhs4nFh5zma8aSo7FTQ9blV_-TEnrmkAfmkT1RznA4mMVEntNgJZOEgZUpx7VLn1tsl1XQpidVR3KEYSfIpYCltqnqZpVEm-FEMG1kzIECEnJ4gn3CXalrb0gjzl7SWisZnzkCzYu4IFjUaUtAzgzhysHqigR6HO2ULXisKSPJztHVY_zCSJWxaDYVsTSFauPzbks4K7FgFx7UAJAkmcagsbhwHYkJPW1yqZLJrSljCKLUTSaBaxyUKjvEeZeVFqDcvxa7yhFAVUvmmIWkd9B4rAomfoKUERy7QrrDzHMyacf4S_MVJYz4zQR3T5ypMsdBZ4V5bs14Hhe2rDInfW0UGQaBFDDahmR4SZqMlMUhqk1GY68Gf80sgjJSwd-6gAx7FoGVXeOREsL8X0oUAgRpvCInioRJSAbUNSj4rY78iGQwONnXHHmlBxDbrP9oY5bDT5gAsGcbDaPCrU27N1Gzs3SbY-Eyozbxmujzenn2xxPEi3JMgEZbKOV4ZYvIMp8MHXXQqx1jICejzI10khb1BEAQmtdjfzqxZh7nY36wbnDUwV24Gi6iXsrkUkR2EGIQNip7NcATEgtRrZssiLRSRXt1qY-jzNyxg667FoS3LD-1Q0wneQdoDozspdL7iNy0OwUKVVexnRWaYFCmEVwcSSMstRUEY-FlrNRinKSSfjzkbd0acz3SP3e0Tft7RuvkKRWUAVpKtf8AtkMyGFazsGKsKPLEz3swcWtsmlMnETloWz0rwgz1x2YmWmZmZSOTr1isJe_LUCowufa8JSTMYVqRGx3mO_FxD5-CnJGlc6lgpE1DE4plxC1BAAxgHHrRU3YzQz7bUCM4eq1QB6CYJ6Vban56KREwfg8ibp5SrjukwPFKHv6VcTUieMWkoIy7p0A8NexpzCorNk7RRbEaToWUCHI2pLp6LQA6qJ-yyXWAw84RVyfqDpnqgcyDVBZLBgLlPLM2ONrVo5Yytw9HBuuLttWYxnF2J_48AkIFg8vayUYKnVVYj_r7qM90jBYoOw6WuPlRAMqnqNEgKaQzq077ubIGegxhXVNYrO6gS0ykv1hKRS_idoy1urD7Uq7DdcMzf65EswXxOJ8SMQNmnHkBoYIcRxW1ysHIk4nMn03xksynie0jb3s3j7KRUQbqPMG5DOnWwHs2xPCbVlTjoRbGDdpoW572iTsbQjSKOshyhO7Wg_s0bSWlYrkKd45rVG5AtP18HTwBmD-FFHTDgyKXAZqAjvZJV9eQJXiYHZIxs4IWnVM6IgLpXRjxUuj8JbYVu4plSCohZ99qsoEcc7-P777Ad_HmaElNQiRDoIO5YZJU7D5rxvMCBHjNNcFhb_KaGWAQi-ErZfCimfPhpe_nZk3b4zhS5IBar2BDXvwSMURUA5G4FoO1cS_v5AEm0HC0-fxeQJ2olqQ
  [38;2;10;143;176mRequested at:[0m    20m

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "machine_id": "eccbc87e4b5ce2fe28308fd9f2a7baf3",
  "hostname": "web-03",
  "state": "pending",
  "online": true,
  "last_seen": "2026-01-15T09:59:52Z",
  "fingerprint": "SHA256:1f53dea6dba17ae38388b931df5c6370076c8236018d6e8a2adecc8474ae93ef",
  "encryption_key": "AQTMxo67e2DGFI-pRXTrrtucXOXrGtacxaTXu_mkEClVQLuica6KF4vQJeooiHyogIq6j6x6RCYMbjm4gxEBVdDcuCrnYJvIA6j5J9zCwgM8sHupD8iwaBiKchTnE1eVN-aYAc4wQlHqvIs0sDrXEkbMIvdnGt9XLNaicwl2lTU1xZ18k7qleIhUrVL0jpzcisz0o0QTkvAGN4pFAokFPC6miagGmd56zGvsTCsYLjGUrMn7HOPhs4nFh5zma8aSo7FTQ9blV_-TEnrmkAfmkT1RznA4mMVEntNgJZOEgZUpx7VLn1tsl1XQpidVR3KEYSfIpYCltqnqZpVEm-FEMG1kzIECEnJ4gn3CXalrb0gjzl7SWisZnzkCzYu4IFjUaUtAzgzhysHqigR6HO2ULXisKSPJztHVY_zCSJWxaDYVsTSFauPzbks4K7FgFx7UAJAkmcagsbhwHYkJPW1yqZLJrSljCKLUTSaBaxyUKjvEeZeVFqDcvxa7yhFAVUvmmIWkd9B4rAomfoKUERy7QrrDzHMyacf4S_MVJYz4zQR3T5ypMsdBZ4V5bs14Hhe2rDInfW0UGQaBFDDahmR4SZqMlMUhqk1GY68Gf80sgjJSwd-6gAx7FoGVXeOREsL8X0oUAgRpvCInioRJSAbUNSj4rY78iGQwONnXHHmlBxDbrP9oY5bDT5gAsGcbDaPCrU27N1Gzs3SbY-Eyozbxmujzenn2xxPEi3JMgEZbKOV4ZYvIMp8MHXXQqx1jICejzI10khb1BEAQmtdjfzqxZh7nY36wbnDUwV24Gi6iXsrkUkR2EGIQNip7NcATEgtRrZssiLRSRXt1qY-jzNyxg667FoS3LD-1Q0wneQdoDozspdL7iNy0OwUKVVexnRWaYFCmEVwcSSMstRUEY-FlrNRinKSSfjzkbd0acz3SP3e0Tft7RuvkKRWUAVpKtf8AtkMyGFazsGKsKPLEz3swcWtsmlMnETloWz0rwgz1x2YmWmZmZSOTr1isJe_LUCowufa8JSTMYVqRGx3mO_FxD5-CnJGlc6lgpE1DE4plxC1BAAxgHHrRU3YzQz7bUCM4eq1QB6CYJ6Vban56KREwfg8ibp5SrjukwPFKHv6VcTUieMWkoIy7p0A8NexpzCorNk7RRbEaToWUCHI2pLp6LQA6qJ-yyXWAw84RVyfqDpnqgcyDVBZLBgLlPLM2ONrVo5Yytw9HBuuLttWYxnF2J_48AkIFg8vayUYKnVVYj_r7qM90jBYoOw6WuPlRAMqnqNEgKaQzq077ubIGegxhXVNYrO6gS0ykv1hKRS_idoy1urD7Uq7DdcMzf65EswXxOJ8SMQNmnHkBoYIcRxW1ysHIk4nMn03xksynie0jb3s3j7KRUQbqPMG5DOnWwHs2xPCbVlTjoRbGDdpoW572iTsbQjSKOshyhO7Wg_s0bSWlYrkKd45rVG5AtP18HTwBmD-FFHTDgyKXAZqAjvZJV9eQJXiYHZIxs4IWnVM6IgLpXRjxUuj8JbYVu4plSCohZ99qsoEcc7-P777Ad_HmaElNQiRDoIO5YZJU7D5rxvMCBHjNNcFhb_KaGWAQi-ErZfCimfPhpe_nZk3b4zhS5IBar2BDXvwSMURUA5G4FoO1cS_v5AEm0HC0-fxeQJ2olqQ",
  "requested_at": "2026-01-15T09:40:00Z"
}
```

## Permission

It needs the `admission:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag           | Description                           | Default |
| -------------- | ------------------------------------- | ------- |
| `--machine-id` | The machine ID of the node (required) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
