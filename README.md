# Updraft

<img src="docs/updraft.svg" alt="" width="150" align="right">

[![ci][ci badge]][ci] [![integration][integration badge]][integration]
[![Belfry Nightly][nightly badge]][nightly] [![release][release badge]][releases]

[ci badge]: https://github.com/sineferro/updraft/actions/workflows/ci.yml/badge.svg?branch=main
[ci]: https://github.com/sineferro/updraft/actions/workflows/ci.yml?query=branch%3Amain
[integration badge]: https://github.com/sineferro/updraft/actions/workflows/integration.yml/badge.svg?branch=main
[integration]: https://github.com/sineferro/updraft/actions/workflows/integration.yml?query=branch%3Amain
[nightly badge]: https://github.com/sineferro/belfry/actions/workflows/nightly.yml/badge.svg?branch=main
[nightly]: https://github.com/sineferro/belfry/actions/workflows/nightly.yml?query=branch%3Amain
[release badge]: https://img.shields.io/github/v/release/sineferro/updraft
[releases]: https://github.com/sineferro/updraft/releases

Updraft models the power and the heat of a room full of machines: which breaker opens and when, and how warm the air and the
coolant get once a pump, an air handler or a feed is lost. **Do not take from it how long is left.** Of the air of a room,
with stored heat fitted in one of two laboratories, its times were off by up to two thirds. Without such a fit, as the command
has it, they were too short by many times. A contained aisle that loses all of its air has no answer. No measured time to a
limit of a GPU tray was found, so a time for one is a computation and no promise.

It reads a plant from a [roost](https://github.com/sineferro/roost), a directory of files, and runs a scenario on it:

```console
$ updraft run --roost examples/roost hall examples/scenarios/lost-feed.yaml
AT       WHAT               OF
0s       inlet/over-limit   row1-1/n5, row1-1/n6, row1-1/n7 and 13 more
10s      > feed/off         a
1m30.1s  breaker/opened     b
1m30.1s  device/dark        liquid/t1, liquid/t2, liquid/t3 and 197 more
1m31s    inlet/under-limit  row1-1/n5, row1-1/n6, row1-1/n7 and 13 more
...
```

## Install

Updraft runs on Linux, macOS and FreeBSD. [A release](https://github.com/sineferro/updraft/releases) can be had in three
ways, the first two from v0.2.0 on:

- **The program** for your system, as `updraft-linux-amd64`: a plain file, which `chmod +x` lets you run. The release has
  `LICENSES.txt`, the licences of what is in it, `SHA256SUMS`, and an SBOM for each program.
  `gh attestation verify FILE --repo sineferro/updraft` says which workflow made one.
- **The image** `ghcr.io/sineferro/updraft`, which serves a plant: [updraft in a container](docs/guides/container.md).
- **With Go 1.27**: `go install github.com/sineferro/updraft@latest`.

Before that, or for the newest state, `go install .` in a clone of this repository makes the command.

[The guide](docs/guide.md) goes through this hall, with rows open and contained, cooled doors, and cold plates on a loop.

- **By itself** it answers from the files of a roost what fails, and in which order.
- **Inside other programs**: [parliament](https://github.com/sineferro/parliament) steps the plant of a site with it, and tyto
  the power and heat inside a simulated machine. So software that watches them can be tested against a lost feed or a stopped
  pump. parliament has it from v0.7.0 on, and tyto from v0.17.0 on.

It is v0: files and packages may change from one release to the next. [The design](docs/design.md) says why it is as it is.

It is a small model with few numbers, not a simulation of air flow, and no tool to design a real room with. If you give it
invented numbers, its answers are invented too.

## The packages

| Package | What it does |
|---|---|
| `breaker` | Fits a breaker to its trip curve, and says when it opens under a load that changes |
| `feeds` | Sums the feeds from the leaves to the mains, heats their breakers, turns their transfer switches, starts generators, and says what is dark |
| `capping` | Holds a group of devices under a limit by capping them, as the programs do that watch a feed, and lets them go again |
| `overload` | The limits with a time of a supply, a shelf or a UPS, and whether it comes back |
| `backup` | A supply's hold-up, and a UPS: how long its battery lasts, and what charging it draws |
| `loss` | What a supply or a transformer loses, and its curve from points of efficiency |
| `inside` | What goes on inside one device: what its parts, fans and pumps draw through its supplies, and how warm they get in air and coolant |
| `room` | The air of a hall: aisles open or contained, plenums, air handlers and cooled doors, whatever of it fails |
| `loop` | A loop of coolant: pumps, trays, manifolds, the exchanger to the facility's water or the chillers, the dew point |
| `exchanger` | What heat passes between two streams, by both flows |
| `edge` | What crosses the edge of a device, and how its air follows the pressure |
| `plant` | Joins them: a plant by names, its state, its step, and acts such as a feed that is turned off |
| `device` | A machine as [roost](https://github.com/sineferro/roost) has it: worked out by `inside`, or heard at its edge |
| `plant/fromroost` | Makes a plant of one that [roost](https://github.com/sineferro/roost) has resolved, with the roost's names |
| `scenario` | Reads what is to happen to a plant from a file |
| `plantapi` | The bodies of the API of `updraft serve`, and a client of it |
| `edgeapi` | What a plant and a device in another program tell each other, with its client and server, fake and test suite |
| `plantapi/fake` | A plant with that API that works out nothing, for the tests of what asks one |
| `plantapi/planttest` | Holds a server of that API to what a caller may rely on |

Down to `device` they have no clock, file or network in them. The length of a step is an argument, state goes in and comes out,
and the same inputs are to give the same bits on every processor.

- [A plant of your own](docs/guides/plant.md), [the scenario file](docs/reference/scenario-file.md),
  [the command line](docs/reference/cli.md), [its exit codes](docs/reference/exit-codes.md),
  [the operator API](docs/reference/operator-api.json) and [its limits](docs/reference/bounds.md)
- The equations, with units, sources, how far off they are, and the function that has each: [power](docs/math/power.md),
  [caps, limits and batteries](docs/math/limits.md),
  [the heat inside a device](docs/math/inside.md), [rooms and cooled doors](docs/math/room.md), [loops](docs/math/loop.md). For
  the heat most numbers of a real device are not known, and are invented
- [When an air handler is lost](docs/containment-and-doors.md): what containment and doors do, with numbers
- [A plant in several processes](docs/guides/pods.md): a hall and its pods, and [what they ask of each
  other](docs/reference/pod-api.json)
- [Stand-ins](docs/stand-ins.md): what the model assumes because nobody has shown it
- [Contributing](CONTRIBUTING.md)

Apache-2.0, see [LICENSE](LICENSE) and [NOTICE](NOTICE).
