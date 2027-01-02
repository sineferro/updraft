<!-- Generated from the code by make reference. Do not edit. -->

# Exit codes

A command's exit code says how its run ended. Codes 0 to 5 mean the same for every command: 0 success, 1 findings in what
the run examined, 2 a usage error, a wrong file or address among them, 3 what the command asks unreachable, 4 a refusal on a
safety rule, 5 an internal error. 130 is a command that a signal ended. Codes from 10 are each command's own. A command's
`--help` lists the same codes.

## `updraft check`

| Code | Meaning |
| ---- | ------- |
| 0 | done |
| 2 | usage error: a bad flag, or a roost or file that is not there or is wrong |
| 5 | internal error |

## `updraft completion`

| Code | Meaning |
| ---- | ------- |
| 0 | done |
| 2 | usage error: a bad flag or argument |
| 5 | internal error |

## `updraft completion bash`

| Code | Meaning |
| ---- | ------- |
| 0 | done |
| 2 | usage error: a bad flag or argument |
| 5 | internal error |

## `updraft completion fish`

| Code | Meaning |
| ---- | ------- |
| 0 | done |
| 2 | usage error: a bad flag or argument |
| 5 | internal error |

## `updraft completion zsh`

| Code | Meaning |
| ---- | ------- |
| 0 | done |
| 2 | usage error: a bad flag or argument |
| 5 | internal error |

## `updraft device`

| Code | Meaning |
| ---- | ------- |
| 0 | it was stopped by a signal |
| 2 | usage error: a bad flag, or a roost or file that is not there or is wrong |
| 4 | a file of a secret can be read by others |
| 5 | internal error |

## `updraft report`

| Code | Meaning |
| ---- | ------- |
| 0 | the page is written, whatever is on it |
| 1 | the plant comes to no rest, so there is nothing to report |
| 2 | usage error: a bad flag, or a roost or file that is not there or is wrong |
| 5 | internal error |

## `updraft rest`

| Code | Meaning |
| ---- | ------- |
| 0 | the plant rests, and every breaker holds what it carries |
| 1 | the plant comes to no rest, or a breaker carries more than its rating |
| 2 | usage error: a bad flag, or a roost or file that is not there or is wrong |
| 5 | internal error |

## `updraft run`

| Code | Meaning |
| ---- | ------- |
| 0 | the scenario is over, whatever happened in it |
| 1 | the plant comes to no rest from which the scenario could start |
| 2 | usage error: a bad flag, or a roost or file that is not there or is wrong |
| 5 | internal error |

## `updraft serve`

| Code | Meaning |
| ---- | ------- |
| 0 | it was stopped by a signal |
| 2 | usage error: a bad flag, or a roost or file that is not there or is wrong |
| 4 | a file of a secret can be read by others |
| 5 | internal error |

## `updraft version`

| Code | Meaning |
| ---- | ------- |
| 0 | done |
| 2 | usage error: a bad flag or argument |
| 5 | internal error |
