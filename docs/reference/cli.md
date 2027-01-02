<!-- Generated from the code by make reference. Do not edit. -->

# Command line

What each command says with `--help`.

## `updraft`

```text
Updraft works out which breaker opens and when, and how warm air and coolant get once something is lost.
It reads a plant from a roost: feeds, halls, racks, devices and loops of coolant.

check says whether a plant makes sense, and which of its numbers are invented. rest prints what goes on in it once nothing
changes any more, and run what becomes of it in a scenario. report writes a page about both
to hand on. serve runs a plant, and device one machine that a plant elsewhere has a link to.
The results are as good as the numbers in the roost.

All of these are off unless set. Nothing is sent to anybody without them.
  UPDRAFT_TELL        the URL that is told how the program ended, http:// only for a loopback address
  UPDRAFT_TELL_TOKEN  the bearer token for it
  UPDRAFT_TELL_CA     a PEM file to trust for that URL, in place of what the system trusts
  UPDRAFT_SENTRY_DSN  the DSN of a Sentry, which gets crashes and internal errors, without their words
  UPDRAFT_SENTRY_ENVIRONMENT  program, lab or test
  UPDRAFT_PROFILES    yes: Go's profiles at /debug/pprof/ of the operator API, for its full token alone
Behind another init in a container (docker run --init, a shell) nobody is told: leave that init out.

Usage:
  updraft [flags]
  updraft [command]

Available Commands:
  check       Check a plant, and say which of its numbers are invented
  completion  Generate the autocompletion script for bash, zsh or fish
  device      Work out one machine for a plant that is elsewhere
  report      Write a page about a plant and a scenario, to hand on
  rest        Print a plant as it is once nothing changes any more
  run         Run a scenario on a plant, and print what happens and when
  serve       Run a plant, with an API that drives it
  version     Print the version of this build

Flags:
  -h, --help[=true|false]      help for updraft
      --version[=true|false]   print the version of this build

Use "updraft [command] --help" for more information about a command.
```

## `updraft check`

```text
Read a plant of a roost, and refuse it if it is wrong, with the place. Then print how many things it has, where
its numbers come from, and each number that the plant, its halls and its racks leave out, with what is taken in its place.
Those are invented. What the files of devices and of platforms leave out is listed once for each of them,
not for each machine, with flows in m3/s. It also says where circuits of coolant were paired with loops and what
no loop can cool, each with the number of units meant, and which devices take the air of the room and not that of their
aisle.

Exit codes:
  0   done
  2   usage error: a bad flag, or a roost or file that is not there or is wrong
  5   internal error

Usage:
  updraft check --roost DIR PLANT [flags]

Flags:
  -h, --help[=true|false]   help for check
      --json[=true|false]   print JSON
      --roost string        the directory of the roost that has the plant
```

## `updraft completion`

```text
Generate the autocompletion script for bash, zsh or fish.

Exit codes:
  0   done
  2   usage error: a bad flag or argument
  5   internal error

Usage:
  updraft completion [flags]
  updraft completion [command]

Available Commands:
  bash        Generate the autocompletion script for bash
  fish        Generate the autocompletion script for fish
  zsh         Generate the autocompletion script for zsh

Flags:
  -h, --help[=true|false]   help for completion

Use "updraft completion [command] --help" for more information about a command.
```

## `updraft completion bash`

```text
Generate the autocompletion script for bash.

Exit codes:
  0   done
  2   usage error: a bad flag or argument
  5   internal error

Usage:
  updraft completion bash [flags]

Flags:
  -h, --help[=true|false]   help for bash
```

## `updraft completion fish`

```text
Generate the autocompletion script for fish.

Exit codes:
  0   done
  2   usage error: a bad flag or argument
  5   internal error

Usage:
  updraft completion fish [flags]

Flags:
  -h, --help[=true|false]   help for fish
```

## `updraft completion zsh`

```text
Generate the autocompletion script for zsh.

Exit codes:
  0   done
  2   usage error: a bad flag or argument
  5   internal error

Usage:
  updraft completion zsh [flags]

Flags:
  -h, --help[=true|false]   help for zsh
```

## `updraft device`

```text
Work out a device of a roost, and serve its edge: what a plant in another program gives it, air, coolant and
power by cord, and what it does. It has no time but that of the plant's steps, and answers each with the mean of its
time. Each part is at the load of --load, but for one whose load is in watts, which draws none. It has no caps, and its
supplies neither trip nor go on without power. The calls are GET /v0/edge,
POST /v0/edge/step and /v0/edge/leave, beside status, clock and openapi.json.

It prints one line of JSON on stdout once it serves, as serve does.

Exit codes:
  0   it was stopped by a signal
  2   usage error: a bad flag, or a roost or file that is not there or is wrong
  4   a file of a secret can be read by others
  5   internal error

Usage:
  updraft device --roost DIR DEVICE [flags]

Flags:
      --cert string                   the file of the certificate of the API, PEM, with those that lead to its root
      --client-ca string              the file of the CA that signs the clients' certificates, PEM
  -h, --help[=true|false]             help for device
      --insecure-files[=true|false]   take the files of tokens and keys even if their group or others can read or write them
      --key string                    the file of the certificate's key, PEM
      --listen string                 the address of the API: IP:PORT, or unix:/path for a socket of mode 0600. Without a certificate IP is of loopback, as the API is in plain text then (default "127.0.0.1:0")
      --load float                    the load of each part, from 0 to 1 (default 1)
      --read-token-file string        a file of tokens that may only read
      --roost string                  the directory of the roost that has the plant
      --token-file string             the file of the token, mode 0600, which is made if it is not there. Without it a token is made for this run
```

## `updraft report`

```text
Write a page in Markdown about a plant of a roost: what goes on in it at rest and, with a scenario, what happened
and how it ended. The page says which of the numbers are invented, and what it is not to be used for, so that it can be read
by somebody who has neither the roost nor updraft.

Exit codes:
  0   the page is written, whatever is on it
  1   the plant comes to no rest, so there is nothing to report
  2   usage error: a bad flag, or a roost or file that is not there or is wrong
  5   internal error

Usage:
  updraft report --roost DIR PLANT [SCENARIO] [flags]

Flags:
  -h, --help[=true|false]   help for report
      --roost string        the directory of the roost that has the plant
```

## `updraft rest`

```text
Take a plant of a roost to its rest, and print what its feeds, rooms and loops do then. Each rack has one line,
with the warmest inlet of its devices, the least flow of air as a part of what the fans move with nothing in the way,
and the hottest part. A breaker has two times, by the two readings of its curve: they are two assumptions, and no bounds.
A load "as" another goes up and down, and warms the breaker as much as the steady other one. BRIDGES is how long a UPS goes on if
its feed is lost now.

Exit codes:
  0   the plant rests, and every breaker holds what it carries
  1   the plant comes to no rest, or a breaker carries more than its rating
  2   usage error: a bad flag, or a roost or file that is not there or is wrong
  5   internal error

Usage:
  updraft rest --roost DIR PLANT [flags]

Flags:
  -h, --help[=true|false]   help for rest
      --json[=true|false]   print JSON, with every device and part
      --roost string        the directory of the roost that has the plant
```

## `updraft run`

```text
Take a plant of a roost to its rest, do what the scenario says at its times, and print what happens. A breaker has
the instant in which it opens, as have a supply, a UPS, a transfer switch, a generator, a program that caps and a device that
goes dark, and all else has the end of the step in which it was so. At the end comes a table as that of rest.
A time in which air gets warm is worth little: see the line below what happened. From room/out-of-range to room/in-range
there is no answer for that room.

With --step the plant goes in longer or shorter steps than one second. Longer ones, as 10s or 1m, take less work and are
coarser. A coolant loop may hold its plant to shorter ones.

With --series a series is printed in place of that: a line for each time that the scenario names by every. It has all
feeds with the banks of PDUs, programs that cap, rooms, loops and probes, and of each device that --of names its inlet,
what the sensor there shows, its watts and what the sensors of its parts show. The units are those of the status of a plant.

Exit codes:
  0   the scenario is over, whatever happened in it
  1   the plant comes to no rest from which the scenario could start
  2   usage error: a bad flag, or a roost or file that is not there or is wrong
  5   internal error

Usage:
  updraft run --roost DIR PLANT SCENARIO [flags]

Flags:
  -h, --help[=true|false]   help for run
      --json[=true|false]   print what happens, and how it ends, as JSON
      --of strings          a device to have in the series, as r1/n1
      --roost string        the directory of the roost that has the plant
      --series string       print a series, as csv or json, which has an object on each line
      --step duration       the longest step, 1ms to 1h, in place of that of the plant
```

## `updraft serve`

```text
Run a plant of a roost, and serve an operator API that tells what goes on in it and does what can be done to it,
until SIGINT, SIGTERM or SIGHUP. The plant begins at rest. By default it is free and goes by the computer's clock. With
--driven a parent says the time: by its steps, or by a line that it goes by until the next step.

Without --roost and a plant it waits for one, which the call plant/load brings, and its status has the reason no-plant
until then. The call takes the JSON that "roost plant NAME --json" prints.

A plant that names pods can be worked out by several processes. Start one with --as-pod and no file for each pod, and then the
hall, with the plant and --pod NAME=ADDRESS for each. Without --pod the plant is worked out here, whole.

A device of the plant may be worked out by another program, a machine of tyto or "updraft device", which --link or
--links names. A stepped plant waits for its linked devices at each step, and a free one never waits. "GET plant" says of
each whether it is linked.

It prints one line of JSON on stdout once it serves: api is the URL of the API, and tokenFile the file of its token, or
token the token that was made for this run.

Exit codes:
  0   it was stopped by a signal
  2   usage error: a bad flag, or a roost or file that is not there or is wrong
  4   a file of a secret can be read by others
  5   internal error

Usage:
  updraft serve [--roost DIR PLANT] [flags]

Flags:
      --as-pod[=true|false]           be a pod, empty until a hall says which. It takes no plant
      --cert string                   the file of the certificate of the API, PEM, with those that lead to its root
      --client-ca string              the file of the CA that signs the clients' certificates, PEM
      --driven[=true|false]           move only by the steps and lines of a parent
      --graphql[=true|false]          answer questions in GraphQL about what hangs on what (default true)
  -h, --help[=true|false]             help for serve
      --insecure-files[=true|false]   take the files of tokens and keys even if their group or others can read or write them
      --key string                    the file of the certificate's key, PEM
      --link NAMES=ADDRESSES          a device of the plant that another program has, as NAMES=ADDRESSES, as 'r1/n{1..8}=http://127.0.0.1:{9443..9450}'. It may be given again
      --link-ca string                the file of the CA that signs the certificates of the devices of --link at https addresses, PEM. Without it those are trusted that the system trusts
      --link-timeout duration         how long a linked device may give no good answer before it counts as lost (default 2s)
      --link-token-file string        the file of the token that the devices of --link take, mode 0600
      --links string                  a file of links, each with its address, tokenFile and ca
      --listen string                 the address of the API: IP:PORT, or unix:/path for a socket of mode 0600. Without a certificate IP is of loopback, as the API is in plain text then (default "127.0.0.1:0")
      --manage string                 a file that says which PDUs of the plant answer by Redfish or SNMP, at which addresses and to whom
      --manage-inventory string       a file of mode 0600 to write the addresses, certificates and logins of the PDUs of --manage to
      --parent-timeout duration       how long a driven plant hears nothing before it says that it has no parent (default 10s)
      --pod NAME=ADDRESS              where a pod or hall of the plant is worked out, as NAME=ADDRESS, with the address that the pod prints as api. It may be given again (default [])
      --pod-ca string                 the file of the CA that signs the certificates of pods at https addresses, PEM. Without it those are trusted that the system trusts
      --pod-timeout duration          how long a pod may take to answer before it counts as lost (default 5s)
      --pod-token-file string         the file of the token that all pods take, mode 0600
      --read-token-file string        a file of tokens that may only read
      --roost string                  the directory of the roost that has the plant
      --token-file string             the file of the token, mode 0600, which is made if it is not there. Without it a token is made for this run
```

## `updraft version`

```text
Print the version of this build.

Exit codes:
  0   done
  2   usage error: a bad flag or argument
  5   internal error

Usage:
  updraft version [flags]

Flags:
  -h, --help[=true|false]   help for version
```
