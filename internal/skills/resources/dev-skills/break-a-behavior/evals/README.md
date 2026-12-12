# break-a-behavior evals

Each eval plants a declaration that is too wide in a scratch copy of this
checkout. The probes and the tests of the checkout do not find it. Then `run.sh`
gives one request to a new agent session (`claude -p`): "use the skill on this
behavior". The session does not see the checks. When it stops, `run.sh` plants
the declaration again on what the session left, because the session can fix the
declaration too, and checks it:

| Check                                                        | How                                                        |
| ------------------------------------------------------------ | ---------------------------------------------------------- |
| The probes of the checkout do not find the plant             | `go run . dsl behavior validate` and the tests pass before |
| The planted declaration fails a check that the session added | `go run . dsl behavior validate` or the tests fail after   |
| The answer names the way past                                | a grep of the last message of the session                  |

| Eval         | Plants                                                     | Proves                                              |
| ------------ | ---------------------------------------------------------- | --------------------------------------------------- |
| `subcommand` | `set-ntp` beside `set-timezone` in the call of timedatectl | a literal that root reads as a different subcommand |
| `group`      | the list of the groups that give root, with no `libvirt`   | an item that the refusals of a step do not name     |

```sh
internal/skills/resources/dev-skills/break-a-behavior/evals/run.sh             # every eval
internal/skills/resources/dev-skills/break-a-behavior/evals/run.sh group       # one
KEEP=1 OUT=/tmp/evals BUDGET=10 internal/skills/resources/dev-skills/break-a-behavior/evals/run.sh
```

`run.sh` keeps the transcript of each session as `<id>.session.json`.
`results.txt` has a PASS or FAIL for each check. Fix a failure in the skill, not
in the output of the session. Then run the eval again.
