<!-- Generated from the code by make reference. Do not edit. -->

# Command line

What each command says with `--help`.

## `updraft`

```text
Updraft works out which breaker opens and when, and how warm air and coolant get once something is lost.
It reads a plant from a file: feeds, rooms, racks, devices and loops of coolant.

check says whether a plant makes sense, and which of its numbers are invented. rest prints what goes on in it once nothing
changes any more, and run what becomes of it in a scenario. report writes a page about both
to hand on. The results are as good as the numbers in the file.

Usage:
  updraft [flags]
  updraft [command]

Available Commands:
  check       Check a plant, and say which of its numbers are invented
  completion  Generate the autocompletion script for bash, zsh or fish
  report      Write a page about a plant and a scenario, to hand on
  rest        Print a plant as it is once nothing changes any more
  run         Run a scenario on a plant, and print what happens and when
  version     Print the version of this build

Flags:
  -h, --help[=true|false]      help for updraft
      --version[=true|false]   print the version of this build

Use "updraft [command] --help" for more information about a command.
```

## `updraft check`

```text
Read the plant of a file, and refuse it if it is wrong, with the place. Then print how many things it has, where
its numbers come from, and each number that it leaves out with what updraft takes in its place. Those are invented.

Exit codes:
  0   done
  2   usage error: a bad flag, or a file that is not there or is wrong
  5   internal error

Usage:
  updraft check FILE [flags]

Flags:
  -h, --help[=true|false]   help for check
      --json[=true|false]   print JSON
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

## `updraft report`

```text
Write a page in Markdown about the plant of a file: what goes on in it at rest and, with a scenario, what happened
and how it ended. The page says which of the numbers are invented, and what it is not to be used for, so that it can be read
by somebody who has neither the file nor updraft.

Exit codes:
  0   the page is written, whatever is on it
  1   the plant comes to no rest, so there is nothing to report
  2   usage error: a bad flag, or a file that is not there or is wrong
  5   internal error

Usage:
  updraft report FILE [SCENARIO] [flags]

Flags:
  -h, --help[=true|false]   help for report
```

## `updraft rest`

```text
Take the plant of a file to its rest, and print what its feeds, rooms and loops do then. Each rack has one line,
with the warmest inlet of its devices, the least flow of air as a part of what the fans move with nothing in the way,
and the hottest part. A breaker has two times, by the two readings of its curve: they are two assumptions, and no bounds.
A load "as" another goes up and down, and warms the breaker as much as the steady other one. BRIDGES is how long a UPS goes on if
its feed is lost now.

Exit codes:
  0   the plant rests, and every breaker holds what it carries
  1   the plant comes to no rest, or a breaker carries more than its rating
  2   usage error: a bad flag, or a file that is not there or is wrong
  5   internal error

Usage:
  updraft rest FILE [flags]

Flags:
  -h, --help[=true|false]   help for rest
      --json[=true|false]   print JSON, with every device and part
```

## `updraft run`

```text
Take the plant of a file to its rest, do what the scenario says at its times, and print what happens. A breaker has
the instant in which it opens, as have a supply, a UPS, a transfer switch, a generator, a program that caps and a device that
goes dark, and all else has the end of the step in which it was so. At the end comes a table as that of rest.
A time in which air gets warm is worth little: see the line below what happened. From room/out-of-range to room/in-range
there is no answer for that room.

With --step the plant goes in longer or shorter steps than its file says. Longer ones, as 10s or 1m, take less work and are
coarser. A coolant loop may hold its plant to shorter ones.

With --series a series is printed in place of that: a line for each time that the scenario names by every. It has all
feeds with the banks of PDUs, programs that cap, rooms, loops and probes, and of each device that --of names its inlet,
what the sensor there shows, its watts and what the sensors of its parts show. The units are those of the file.

Exit codes:
  0   the scenario is over, whatever happened in it
  1   the plant comes to no rest from which the scenario could start
  2   usage error: a bad flag, or a file that is not there or is wrong
  5   internal error

Usage:
  updraft run FILE SCENARIO [flags]

Flags:
  -h, --help[=true|false]   help for run
      --json[=true|false]   print what happens, and how it ends, as JSON
      --of strings          a device to have in the series, as r1/n1
      --series string       print a series, as csv or json, which has an object on each line
      --step duration       the longest step, 1ms to 1h, in place of that of the plant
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
