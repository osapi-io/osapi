<!-- osapi:begin -->

## osapi

This repository operates hosts through osapi. Give `-j` or `--json` to a command
to read its output, and an error, as data. `osapi help <command> --json` gives
the flags of a command. The rules are in the commands and the skills, so do not
copy them here.

- Change hosts: the osapi skill. Run
  `osapi dsl behavior method get --name <behavior> --method <method> --json`
  before a request.
- Run osapi itself: the osapi-operations skill.
- Write a Go program that uses osapi: the osapi-sdk skill, and
  `osapi sdk spec get`.
- Write an extension: the write-an-extension skill, and
  `osapi extension spec get`.

`osapi skill install` writes this section and the skills. Run it again after an
upgrade of osapi. `osapi skill install --check` fails when they do not agree
with the binary. Edit the file outside this section.

<!-- osapi:end -->
