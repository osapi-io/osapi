# List

List admission records.

Each node that asked to join, each node osapi admitted, and each decision
against a node. An admitted node that is not running is Offline, with when it
was last seen.

```bash
osapi client admission list [flags]
```

## Examples

```bash
osapi client admission list
osapi client admission list --state pending
```

## Result

The command prints:

```ansi
$ osapi client admission list
[1;38;2;0;213;255mAdmissions (2):[0m
  [38;2;10;143;176mMACHINE ID                        [0m[38;2;10;143;176mHOSTNAME  [0m[38;2;10;143;176mSTATE     [0m[38;2;10;143;176mONLINE  [0m[38;2;10;143;176mLAST SEEN  [0m[38;2;10;143;176mFINGERPRINT[0m
  [38;2;138;138;138meccbc87e4b5ce2fe28308fd9f2a7baf3[0m  [1mweb-03[0m    pending   yes     8s         SHA256:1f53dea6dba17...
  [38;2;138;138;138md530664edc1c431eb5ef1e9dfd6617a5[0m  [1mweb-01[0m    admitted  yes     8s         SHA256:4b2a7c6d5e8f9...
  [38;2;10;143;176mState counts:[0m  admitted:1, pending:1

  [38;2;138;138;138mtrace 26e448c9dbe1c4a8d216a98c675079c9[0m
```

With `--json`, the API's response:

```json
{
  "total_items": 2,
  "state_counts": {
    "admitted": 1,
    "pending": 1
  },
  "items": [
    {
      "machine_id": "eccbc87e4b5ce2fe28308fd9f2a7baf3",
      "hostname": "web-03",
      "state": "pending",
      "online": true,
      "last_seen": "2026-01-15T09:59:52Z",
      "fingerprint": "SHA256:1f53dea6dba17ae38388b931df5c6370076c8236018d6e8a2adecc8474ae93ef",
      "encryption_key": "AQTMxo67e2DGFI-pRXTrrtucXOXrGtacxaTXu_mkEClVQLuica6KF4vQJeooiHyogIq6j6x6RCYMbjm4gxEBVdDcuCrnYJvIA6j5J9zCwgM8sHupD8iwaBiKchTnE1eVN-aYAc4wQlHqvIs0sDrXEkbMIvdnGt9XLNaicwl2lTU1xZ18k7qleIhUrVL0jpzcisz0o0QTkvAGN4pFAokFPC6miagGmd56zGvsTCsYLjGUrMn7HOPhs4nFh5zma8aSo7FTQ9blV_-TEnrmkAfmkT1RznA4mMVEntNgJZOEgZUpx7VLn1tsl1XQpidVR3KEYSfIpYCltqnqZpVEm-FEMG1kzIECEnJ4gn3CXalrb0gjzl7SWisZnzkCzYu4IFjUaUtAzgzhysHqigR6HO2ULXisKSPJztHVY_zCSJWxaDYVsTSFauPzbks4K7FgFx7UAJAkmcagsbhwHYkJPW1yqZLJrSljCKLUTSaBaxyUKjvEeZeVFqDcvxa7yhFAVUvmmIWkd9B4rAomfoKUERy7QrrDzHMyacf4S_MVJYz4zQR3T5ypMsdBZ4V5bs14Hhe2rDInfW0UGQaBFDDahmR4SZqMlMUhqk1GY68Gf80sgjJSwd-6gAx7FoGVXeOREsL8X0oUAgRpvCInioRJSAbUNSj4rY78iGQwONnXHHmlBxDbrP9oY5bDT5gAsGcbDaPCrU27N1Gzs3SbY-Eyozbxmujzenn2xxPEi3JMgEZbKOV4ZYvIMp8MHXXQqx1jICejzI10khb1BEAQmtdjfzqxZh7nY36wbnDUwV24Gi6iXsrkUkR2EGIQNip7NcATEgtRrZssiLRSRXt1qY-jzNyxg667FoS3LD-1Q0wneQdoDozspdL7iNy0OwUKVVexnRWaYFCmEVwcSSMstRUEY-FlrNRinKSSfjzkbd0acz3SP3e0Tft7RuvkKRWUAVpKtf8AtkMyGFazsGKsKPLEz3swcWtsmlMnETloWz0rwgz1x2YmWmZmZSOTr1isJe_LUCowufa8JSTMYVqRGx3mO_FxD5-CnJGlc6lgpE1DE4plxC1BAAxgHHrRU3YzQz7bUCM4eq1QB6CYJ6Vban56KREwfg8ibp5SrjukwPFKHv6VcTUieMWkoIy7p0A8NexpzCorNk7RRbEaToWUCHI2pLp6LQA6qJ-yyXWAw84RVyfqDpnqgcyDVBZLBgLlPLM2ONrVo5Yytw9HBuuLttWYxnF2J_48AkIFg8vayUYKnVVYj_r7qM90jBYoOw6WuPlRAMqnqNEgKaQzq077ubIGegxhXVNYrO6gS0ykv1hKRS_idoy1urD7Uq7DdcMzf65EswXxOJ8SMQNmnHkBoYIcRxW1ysHIk4nMn03xksynie0jb3s3j7KRUQbqPMG5DOnWwHs2xPCbVlTjoRbGDdpoW572iTsbQjSKOshyhO7Wg_s0bSWlYrkKd45rVG5AtP18HTwBmD-FFHTDgyKXAZqAjvZJV9eQJXiYHZIxs4IWnVM6IgLpXRjxUuj8JbYVu4plSCohZ99qsoEcc7-P777Ad_HmaElNQiRDoIO5YZJU7D5rxvMCBHjNNcFhb_KaGWAQi-ErZfCimfPhpe_nZk3b4zhS5IBar2BDXvwSMURUA5G4FoO1cS_v5AEm0HC0-fxeQJ2olqQ",
      "requested_at": "2026-01-15T09:40:00Z"
    },
    {
      "machine_id": "d530664edc1c431eb5ef1e9dfd6617a5",
      "hostname": "web-01",
      "state": "admitted",
      "online": true,
      "last_seen": "2026-01-15T09:59:52Z",
      "fingerprint": "SHA256:4b2a7c6d5e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2f3a4b",
      "encryption_key": "Aex7UM3cg2D5ixibrHPTle-UezfYRTiGolMmn3sYuet4wbYyEkcaD5eXk_mTaz9Jb0tTlOppwqNXKfkcaI9ru7hkzV6HEIZ2xAFMK6mCBPkRvsrjOnHoMqwBK7gnV4gQlV-Mbi0mwLF7e6V0mQiEVGuli_Z4VyHzhU9DTP6mAuhZXHFkLo1McJNLflTGOPWhPhoTa8hlZea0CrwWPKZWULr5U957uZsTisG2lQIxA8m0F4U8nULlT9uBYXRlnYWng-PUYT2xy7qmP7ZnpKY2gEtsSughrF1lVmiLqx3BDWd5tIXGPA3ay5GDfE_zQC5iFBiAcrQYajnGW95STGg8ldPItl43EE9VG2o2Au2lC3hxgtcDrGoiFCi0VT47mcKyUe9kLjElbDKbIdEkanFFb85wDX9Qz-U5Chw3vBM4CfECwikUoUAsIFwFErczr-6gRBHKXrsLypOSse4jk16xlgJHMtqiofeTWObnS3PJZannR3jcaSFEKxkyj2IWpegUzMBjmoY6Q3phTe9aYfOIUhUQEbBKN7vHjB66TY0bOhYioN_3TSXHMauypf5ZGfg1vT3ZczDLt9ugt0JgyWNAIWDEAX2SJWo3E8nnfqD0kBrMvThxVRF4TJ7Ch92Fp2nggYVLMqupMio4QPYGUTMijEGFGvy0DqUJz7uGFF-4hTzhTGSWkRNrhmCwB387L52oLUg8FBTDmpd3ZliZExqDNvuChICYbfECYo0QtUI5zCAjFFfUu7cBb3YClmHxT_01MuL4SU4WE0MHMKuRVoPDyMTbK0NzowV6CX4jMzYFOYsVzE1qw_vQcy8hAmuwzVH7c4p0BGcRTnxmJWuDACLyjAKDks_4AT1hfHeke72hHEpSL48rSfKCLMBjOGBWcfykUY35s8UGUyycyjF1Mw-HM84Ryz_YuVI5zuvJSDy2i_9DtiKRH89KnFfCJsqji_CwgVNZmfVzAWsUVj7Egm3CgdurxjOGih2QPVkgf8ZiopNzUIXAH0C1tWy7eV7Kv61wnWEcrHPqyleXaCE8GMlpxZvlj872vdioUZKQfNB3P4Hqokvgfg1iDpaFrLDGsPVLR9_7UQOEJBxLcz_gjayyhSsrdMwBTpdKXp2zXYDXuDrTHaFIegFwun-8HFUabx7stXIIQYCyVpYnSNXjIAtzGsfDkoWFoVOxZ8kqSM2RZox3NwfAVK8Wqnv6yqFhpiBgDo0IzJdgGlM5HaAkfl_KYM0btl7AQXF3qet4zeWqHfrjTpSEF7PMCyI4A_X0Dorjo4KEj_gMQYWCQHZCOuTBN70wvYHwQJXCCgHgpJ9mT48rf2v2qZCZPLwFlqUUzOvFeMZBjoJZA64RrFKDHGpIxncnQJ7XJ07qA-7zIJQnGwLUU1VjqkkkomZocaS2kFQMeLBgQ7yjHKTkKgNlDsq3R5IBchfRBhXQrN7hJOMiLJDXk2Igfk93eeCXUBzxQLGjQx7gzyeyOlA3PVmXbYK1sc4WX0qhNhFXr61WQIHIV3dYTdYFihpGY7UyNNcmT7rGh3NR0ZKMZ4D3fUcgkzcnHjBTcN-a7_t018dd5VwAbisqBHqT8YM9pvfEIm-MBTkrqQYm5O2BvJ3_VzqiQwVfCKVn4pV3zo2voIKX5rBKd5vthSuV7ArBTgSxy1jrZWRVutk",
      "admitted_at": "2026-01-15T09:40:00Z"
    }
  ]
}
```

## Permission

It needs the `admission:read` permission.
`osapi controller role get --name <role>` shows what a role grants.

## Flags

| Flag      | Description                                                                                                   | Default |
| --------- | ------------------------------------------------------------------------------------------------------------- | ------- |
| `--state` | Only the records in this state: pending, admitted, rejected or revoked (pending, admitted, rejected, revoked) |         |

## Global flags

| Flag               | Description                                                                      | Default                  |
| ------------------ | -------------------------------------------------------------------------------- | ------------------------ |
| `-d, --debug`      | Enable or disable debug mode                                                     |                          |
| `-j, --json`       | Enable JSON output                                                               |                          |
| `-f, --osapi-file` | Path to config file; without one at the default path, osapi runs on the defaults | `/etc/osapi/osapi.yaml`  |
| `--url`            | Base URL the CLI client connects to (controller.client.url)                      | `https://localhost:8080` |

[Output](../../output.md) tells how the result is printed, and what `--json`
gives.
