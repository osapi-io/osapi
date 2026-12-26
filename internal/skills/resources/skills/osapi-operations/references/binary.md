# The binary

## Its build

```bash
osapi version --json
```

The output has the build of this binary: `version`, `commit`, `tree_state`,
`build_date`, `go_version` and `platform`. It also has `extensions`, with an
item for each extension that the binary has. An item has `name`, `kind`,
`module` and `module_version`. osapi has no extension yet, so `extensions` is
`[]`.

[`osapi version`](https://osapi-io.github.io/osapi/sidebar/usage/cli/version)
has the table and the JSON.

## Its skills in a repository

```bash
osapi skill install --tool claude,codex --json           # write the skills and the osapi section of AGENTS.md
osapi skill install --tool claude,codex --check --json   # change no file, and exit 1 when a file is not current
```

`files` has each file and its `status`: `created`, `updated`, `unchanged` or
`removed`. With `--check`, the status is what an install would do, and the
command exits 1 when `changed` is more than 0. `next` has the steps after the
command. After an install, commit the files, and run the check in CI. After a
check that found a file that is not current, run the install. Run the check
after each upgrade of osapi.

[`osapi skill install`](https://osapi-io.github.io/osapi/sidebar/usage/cli/skill/install)
has the flags and the JSON.
