# A plant of your own

Updraft reads a plant from a roost: a directory of YAML files, of which [roost](https://github.com/sineferro/roost) has the
form. [Its reference](https://github.com/sineferro/roost/blob/main/docs/reference/roost.md) has every key of the files that
are written here: devices, racks, halls and plants. This page builds one up in three steps. Every number in it is invented.
The files and what is printed are held by a test.

| Directory | What a file of it is |
|---|---|
| `devices/` | A thing with power and heat that is no emulated machine. A machine that is one has its `physics` in `platforms/` |
| `racks/` | A rack: what can stand in it, where |
| `halls/` | A room: where its racks can stand, and its air |
| `plants/` | What carries power to them and cools them, and, under `stands`, which of them are there |

## A rack, two feeds and air

The directory begins with a file that says what it is:

```yaml
# my-site/roost.yaml
apiVersion: roost/v1
kind: Roost
```

A server draws 100 W when it does nothing and 900 W when it is busy. It has a supply on each of two cords.

```yaml
# my-site/devices/server.yaml
apiVersion: roost/v1
kind: Device
from: invented
parts:
  all: {idle: 100, busy: 900, stores: 5000, toAir: 100}
supplies:
  psu1: {cord: 1, rated: 1600, efficiency: [[0.2, 0.9], [0.5, 0.95], [1, 0.92]]}
  psu2: {cord: 2, rated: 1600, efficiency: [[0.2, 0.9], [0.5, 0.95], [1, 0.92]]}
```

Its air is left out here, so it takes that of the open room. One that is to feel the pressure in its aisle needs `air` with
`stops`, and `updraft check` names each in a rack that lacks it. `walls`, `chassis` and `hole` say what a dead fan does. Left
out they are 0: it then takes its share of the air away and no more.

A rack holds eight, and a room one row of racks:

```yaml
# my-site/racks/servers.yaml
apiVersion: roost/v1
kind: Rack
from: invented
size: [600, 2300, 1200]
units: 48
foot: 90
inset: 100
slots:
  "n{1..8}": {device: server, unit: 1, units: 2, step: 2}
```

```yaml
# my-site/halls/room.yaml
apiVersion: roost/v1
kind: Hall
from: invented
size: [3000, 3000, 3000]
rows:
  row: {at: [1200, 1200], faces: north, racks: {"1": servers}}
physics: {from: invented, volume: 100, structure: {stores: 2000000, passes: 1000}}
```

The plant says what feeds there are, what cools the room, and which racks stand where. The cords of a server take the feeds in
their order. A kind of air handler and the water of its coil are the plant's, and a unit of it is in the hall. A room with
machines in it and nothing that takes their heat away comes to no rest.

```yaml
# my-site/plants/first.yaml
apiVersion: roost/v1
kind: Plant
kinds:
  airHandlers:
    crah: {from: invented, flow: 120, fan: 1000, coil: {ua: 6000, flow: 120, water: 100}}
feeds:
  a: {}
  b: {}
  cooling: {}
halls:
  room:
    airHandlers:
      crah1: {kind: crah, set: 22, feed: cooling, water: {temperature: 10, flow: 100}}
stands:
  racks:
    r1: {at: room/row/1, feeds: [a, b]}
```

```console
$ updraft check --roost my-site first
first: feeds 3, rooms 1, devices 8, loops 0
...
```

A thing in a rack is `rack/slot`: the servers are `r1/n1` to `r1/n8`. `check` also lists each number that has a value where no
file says one, those of devices and platforms once and not for each machine, and those are invented too.

## Breakers, and a feed that is lost

Nothing opens yet. A kind of breaker is points of its trip curve, each a multiple of the rating and the seconds until it opens,
and a feed names one:

```yaml
# my-site/plants/first.yaml
apiVersion: roost/v1
kind: Plant
kinds:
  breakers:
    main: {from: invented, points: [[1.11, 1100], [1.2, 310], [1.395, 100], [1.55, 60], [1.8, 33]]}
  airHandlers:
    crah: {from: invented, flow: 120, fan: 1000, coil: {ua: 6000, flow: 120, water: 100}}
feeds:
  a: {breaker: main, rating: 6000, from: invented}
  b: {breaker: main, rating: 6000, from: invented}
  cooling: {}
halls:
  room:
    airHandlers:
      crah1: {kind: crah, set: 22, feed: cooling, water: {temperature: 10, flow: 100}}
stands:
  racks:
    r1: {at: room/row/1, feeds: [a, b]}
```

A [scenario](../reference/scenario-file.md) is a file of updraft's own, and does things to a plant at their times:

```yaml
# my-site/lose-a.yaml
apiVersion: updraft/v1
kind: Scenario
lasts: 10m
acts:
  - {at: 10s, do: feed/off, of: a}
```

```console
$ updraft run --roost my-site first my-site/lose-a.yaml
AT       WHAT            OF
10s      > feed/off      a
1m30.8s  breaker/opened  b
...
```

## Cooling that is lost

The same files take another scenario:

```yaml
# my-site/warm.yaml
apiVersion: updraft/v1
kind: Scenario
lasts: 10m
acts:
  - {at: 1m, do: feed/off, of: cooling}
```

```console
$ updraft run --roost my-site first my-site/warm.yaml
AT  WHAT        OF
1m  > feed/off  cooling
...
```

## What else there is

[examples/roost](../../examples/roost) has a plant with aisles, cooled doors and a loop of coolant (`hall`), one with chillers
and probes (`chain`), a generator and a transfer switch (`generator`), PDUs (`pdus`), and capping, a UPS and jobs with no room
at all (`power`). [The guide](../guide.md) goes through them.
