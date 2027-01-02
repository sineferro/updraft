# A first plant

Updraft reads a plant from a roost, a directory of files, and says what happens in it: which breaker opens and when, how warm
air, coolant and parts get. This page goes through one hall and four stories. All its files are in [examples](../examples), and
what is shown here is what they print, held by a test. `...` marks lines that are left out.
[A plant of your own](guides/plant.md) builds one up step by step.

**The hall is invented.** So is nearly every number in it. Take from this page how to ask, and not how long a real hall lasts.

You need Go 1.27. In a clone of this repository:

    make build
    alias updraft=./updraft

## The hall

[The plant `hall`](../examples/roost/plants/hall.yaml) has six rows of four racks, and a rack on a loop of coolant.

| Row | Aisles | Doors |
|---|---|---|
| 1, 2 | open | on row 2 |
| 3, 4 | the cold one between them is contained | on row 4 |
| 5, 6 | the hot one between them is contained | on row 6 |

Doors take their water from the loop `chilled`, and the cold plates of the rack `liquid` from the loop `plates`. Three air
handlers blow under one floor. Every machine has a cord on feed `a` and one on feed `b`. Fans, pumps and air handlers of the
hall hang on a third feed that nothing happens to.

The files are a roost, [examples/roost](../examples/roost). `devices/` has the machines, `racks/` what stands where in a rack,
`halls/` where racks stand and the air around them, and `plants/` what feeds and cools them. `row1-{1..4}` stands for four
racks that are alike. [roost's reference](https://github.com/sineferro/roost/blob/main/docs/reference/roost.md) has every key.

## Is it a plant, and whose numbers are these?

```console
$ updraft check --roost examples/roost hall
hall: feeds 3, rooms 1, devices 200, loops 2
numbers in the roost: 252 invented, 11 read-off-a-figure. Filled in where it says none, all invented: 100
/devices/liquid-tray/parts/gpu{1..4}/die: left out, so their sensors jump with the load
/devices/node/movers/fan{1..4}/curve: left out, so they follow the default curve, which is invented
/devices/node/parts/cpu{1..2}, gpu{1..4}/die: left out, so their sensors jump with the load
  /halls/hall/airHandlers/unit-1/speed           1
  /halls/hall/airHandlers/unit-2/speed           1
  /halls/hall/airHandlers/unit-3/speed           1
...
```

Each block of a file may say where its numbers come from, by `from`. What the plant, its halls and its racks leave out and a
plant needs has a value all the same, and `check` lists each: they are invented, by us. Those of a file of a device or of a
platform are listed once, not for each machine, with flows in m3/s. Fans for which the file of a device states neither a speed nor
a curve follow the default curve, and parts that warm and have no `die` are named too.
A file that is wrong is refused with its line or its place, and the command ends with 2.

## At rest

```console
$ updraft rest --roost examples/roost hall
FEED     kW     LOAD  OPENS EARLY  LATE
a        154.8  63 %  never        never
b        154.8  63 %  never        never
cooling  15.9
...
RACK              kW    INLET C  FLOW   BEHIND C  DOOR kW  HOTTEST PART  C
liquid            42.5  23.5            23.5               t1/gpu1       72.8
row1-1 to row1-4  11.1  25.3     100 %  43.3               n5/gpu1       66.9
row2-1 to row2-4  11.1  22.7     97 %   42.8      11.4     n2/gpu1       65.7
row3-1 to row3-4  11.1  22.9     101 %  41.9               n5/gpu1       65.4
row4-1 to row4-4  11.1  22.9     98 %   42.8      11.6     n5/gpu1       65.7
row5-1 to row5-4  11.1  22.8     99 %   42.7               n5/gpu1       65.6
row6-1 to row6-4  11.1  23.0     96 %   43.1      11.3     n5/gpu1       66.0
...
```

`LOAD` is that of the breaker, as a part of its rating. `FLOW` is the air that the machines get, as a part of what their fans move
with nothing in the way: a door takes some of it. `never` means that the breaker holds what it carries now.

## A feed is lost

[lost-feed.yaml](../examples/scenarios/lost-feed.yaml) turns feed `a` off after ten seconds, and nobody does anything.

```console
$ updraft run --roost examples/roost hall examples/scenarios/lost-feed.yaml
AT       WHAT            OF
10s      > feed/off      a
1m30.1s  breaker/opened  b
1m30.1s  device/dark     liquid/t1, liquid/t2, liquid/t3 and 197 more
...
```

A `>` marks what the scenario did. The rest followed: feed `b` had to carry all, its breaker opened after 80 seconds, and the
hall went dark.

**Do not believe the 80 seconds.** The curve was read off a figure that does not say from what load the breaker was tested, so
there are two readings of it. The file goes by the early one. With `runsOn: late` the same breaker holds for over eight minutes.
A real one may open before the first or after the second. What holds under both is that it opens.

In [lost-feed-shed.yaml](../examples/scenarios/lost-feed-shed.yaml) somebody takes three rows down to a tenth of their load, 20
seconds after the feed went:

```console
$ updraft run --roost examples/roost hall examples/scenarios/lost-feed-shed.yaml
AT   WHAT        OF
10s  > feed/off  a
30s  > load      row{4..6}-{1..4}/n{1..8} to 0.1
...
FEED     kW  LOAD  OPENS EARLY  LATE
a        dark
b        216.4  88 %  never  never
...
```

The breaker stays closed, by both readings.

## An air handler is lost

In [lost-air-handler.yaml](../examples/scenarios/lost-air-handler.yaml) one of three stops. Ten minutes later somebody opens the
contained cold aisle of the rows 3 and 4, to help.

```console
$ updraft run --roost examples/roost hall examples/scenarios/lost-air-handler.yaml
AT     WHAT              OF
1m     > airHandler/off  hall/unit-3
11m    > aisle/open      hall/cold-3
11m1s  inlet/over-limit  row3-1/n5, row3-1/n6, row3-1/n7 and 13 more
...
RACK              kW    INLET C  FLOW   BEHIND C  DOOR kW  HOTTEST PART  C
liquid            42.5  24.4            24.3               t1/gpu1       72.9
row1-1 to row1-4  11.1  26.6     100 %  43.6               n5/gpu1       67.6
row2-1 to row2-4  11.1  22.8     97 %   42.9      11.4     n2/gpu1       65.8
row3-1 to row3-4  11.1  28.6     100 %  44.5               n5/gpu1       68.9
row4-1 to row4-4  11.1  24.1     97 %   43.3      11.8     n5/gpu1       66.4
row5-1 to row5-4  11.1  23.1     97 %   43.2               n5/gpu1       66.2
row6-1 to row6-4  11.1  23.4     95 %   43.6      11.4     n5/gpu1       66.7
...
```

Do not plan by such times: a room that a run calls out of range has no answer at all, and in others they were off by
many times against real rooms, see [the comparisons](math/room.md#compared-with-what-others-published).

No inlet passes its limit, 27 C in this file, while the cold aisle stays contained, as the fans of the servers follow their
curves, draw less air than at full speed, and two units give enough. To open the aisle gives the others air back, and pushes
the upper machines of row 3 over the limit. Row 1 is open all along, and its upper machines are the warmest before anything
happens: what comes back over the row falls on the highest that stand there, and each also has a little of the heat of the one
below it. [When an air handler is lost](containment-and-doors.md) has more on what containment and doors do, and
[what containment does to the air](guides/aisles.md) tells of the pressures.

## The pumps are lost

In [lost-pump.yaml](../examples/scenarios/lost-pump.yaml) one of the two pumps of the cold plates stops, and a minute later the
other.

```console
$ updraft run --roost examples/roost hall examples/scenarios/lost-pump.yaml
AT     WHAT             OF
30s    > pumps/run      plates to 1
1m30s  > pumps/run      plates to 0
1m35s  part/over-limit  liquid/t1/gpu1, liquid/t1/gpu2, liquid/t1/gpu3 and 29 more
...
```

One pump is enough here. With none the chips pass their limit in five steps of a second, and in some three seconds by finer ones.
At the end of the run they are far hotter than a chip gets: updraft tells that a limit was passed and goes on. That a machine
slows down or turns itself off is the machine's own doing, and in a scenario you do it, by `load`, `cap` or `device/off`.

## The chillers are lost

In [the plant `chain`](../examples/roost/plants/chain.yaml) all cooling is one chain. Two chillers cool a loop of facility water,
and that goes to the air handlers of a room and to a CDU, whose loop serves cold plates. A loop says what cools it: `water` of a
given flow and temperature, another `loop`, or the `chillers` of its kind. The chillers hang on a feed of their own, which
[lost-chillers.yaml](../examples/scenarios/lost-chillers.yaml) takes away for two minutes:

```console
$ updraft run --roost examples/roost chain examples/scenarios/lost-chillers.yaml
AT      WHAT               OF
1m      > feed/off         mechanical
1m      chiller/stopped    facility/1, facility/2
3m      > feed/on          mechanical
6m6s    inlet/over-limit   r1/n2, r1/n3, r1/n4 and 21 more
6m7s    inlet/over-limit   r1/n8, r2/n8, r3/n8, r4/n8
8m      chiller/runs       facility/1, facility/2
8m25s   inlet/over-limit   r1/n1, r2/n1, r3/n1, r4/n1
9m59s   inlet/under-limit  r1/n1, r2/n1, r3/n1, r4/n1
11m     chiller/full       facility/1, facility/2
11m36s  inlet/under-limit  r1/n2, r1/n3, r1/n4 and 21 more
11m38s  inlet/under-limit  r1/n8, r2/n8, r3/n8, r4/n8
...
```

Two minutes without power are seven without cooling, as a chiller needs five to start again. The file has to say that number, and
all hangs on it and on the volume of the water. A chiller then takes three more minutes to come up to all that it can, by its
`ramp`. The water warms from 12 to 24 C. The valve of the CDU holds the cold plates at their 32 C all the same, and the room gets
warm. Then the chillers run flat out for minutes, at 45 kW where they drew 17 before, so a feed that was sized for the usual draw
may open just then.

## The utility is lost

In [the plant `generator`](../examples/roost/plants/generator.yaml) the room hangs on a utility and on a generator, by a transfer
switch:

```yaml
feeds:
  utility: {}
  generator: {generator: {starts: 12}, breaker: main, rating: 85000, from: invented}
  board: {on: utility, transfer: {other: generator, waits: 3, gap: 0.1, returns: 600}, from: invented}
  critical: {on: board, ups: battery}
```

[lost-utility.yaml](../examples/scenarios/lost-utility.yaml) turns the utility off for ten minutes, as it would any feed:

```console
$ updraft run --roost examples/roost generator examples/scenarios/lost-utility.yaml
AT       WHAT              OF
1m       > feed/off        utility
1m       ups/on-battery    critical
1m       chiller/stopped   facility/1, facility/2
1m3s     generator/starts  generator
1m15s    generator/runs    generator
1m15s    transfer/other    board
1m15.1s  ups/on-mains      critical
4m15.1s  chiller/runs      facility/1, facility/2
7m16s    chiller/full      facility/1, facility/2
11m      > feed/on         utility
21m      ups/on-battery    critical
21m      transfer/back     board
21m      generator/stops   generator
21m      chiller/stopped   facility/1, facility/2
21m0.1s  ups/on-mains      critical
24m0.1s  chiller/runs      facility/1, facility/2
27m1s    chiller/full      facility/1, facility/2
...
```

The UPS carries the servers for the 15 s, and nobody notices. What takes longer is the chillers: they have no UPS, so they need
three more minutes. The room draws 55 kW, but once they run, flat out for what has got warm, the generator has to give 76. **A
generator that is sized for the usual draw may open its breaker just then.**

Ten minutes after the utility is back the switch returns. It gives nothing for a tenth of a second, and that is enough to stop the
chillers a second time. With `gap: 0`, for a switch that never lets go of both, they go on.

To try a generator that does not start, turn it off first: `{at: 30s, do: feed/off, of: generator}`. Two transfer switches may
have one generator as their other, and the other may be a second utility as well.

## A PDU is lost

A PDU has outlets, in banks behind a breaker each, or behind one for all. In [the plant
`pdus`](../examples/roost/plants/pdus.yaml) a rack has two:

```yaml
pdus:
  r1-a: {kind: strip, on: row-1}
  r1-b: {kind: strip, on: row-2}
stands:
  racks:
    r1: {at: room/row/1, feeds: [r1-a, r1-b]}
```

A cord that names the PDU gets a free outlet, from the bank with the most free ones. `r1-a/5` names one. In
[lost-pdu.yaml](../examples/scenarios/lost-pdu.yaml) A is lost, and B gets all of it:

```console
$ updraft run --roost examples/roost pdus examples/scenarios/lost-pdu.yaml
AT      WHAT            OF
1m      > feed/off      r1-a
4m5.4s  breaker/opened  r1-b/bank2
4m5.4s  device/dark     r1/n2, r1/n5, r1/n8
4m8.9s  breaker/opened  r1-b/bank1
4m8.9s  device/dark     r1/n1, r1/n4, r1/n7
...
PDU   kW   BANKS             OUTLETS IN USE  SWITCHED OFF  AMPERES
r1-a  0.0  dark, dark, dark  8 of 24                       L1 0.0, L2 0.0, L3 0.0
r1-b  2.5  open, open, 76 %  8 of 24                       L1 12.0, L2 0.0, L3 12.0
...
```

Two banks of B have three servers each, and go to 1.14 of their rating. They open, and six servers go dark though B itself is
well. The third bank has two servers and holds. The probe that was plugged into A reads nothing any more.

All of a PDU is feeds, so `feed/off` of `r1-a` takes everything, of `r1-a/5` one outlet, and `breaker/close` of `r1-b/bank1`
closes a bank again.

### Lines

Each bank there is between two of three lines: `line: L1-L2`, `L2-L3` or `L3-L1` in the kind of the PDU. With the `volts` to
neutral beside them, the status has the amperes of each line, bank and outlet. Once B has only its third bank left, that is all on
L1 and L3.

A feed, a bank and a PDU can name a line: `L1` for a load to neutral, `L1-L2` for one between two. What is behind it is on it too.
A breaker of three lines then warms by each on its own, and the worst opens all three: `rating` is the sum of three that are
alike, so 6 kW between two lines are too much for 9 kW. In a plant that names no line all are taken to be alike. A PDU of one line
needs its `line` too, once its kind has `volts`.

## A CDU

A CDU is a loop with what is in the box. Put its pumps on one feed, and its sensors too, so that they go with it. If it has two
cords, that feed has the switch within:

```yaml
feeds:
  cdu1: {on: row-1, transfer: {other: row-2, waits: 0, gap: 0.05, returns: 5}, from: invented}
loops:
  cdu1: {kind: cdu, loop: facility, set: 32, feeds: [cdu1, cdu1], running: 1}
probes:
  cdu1-supply: {loop: cdu1, side: supply, feed: cdu1, lag: 5}
  cdu1-return: {loop: cdu1, side: return, feed: cdu1, lag: 5}
```

`pump/off` of `cdu1/1` fails a pump, and the one that waits takes over. `loop/set` sets what it is to give, `feed/off` of `cdu1`
takes all of it, and `feed/off` of `row-1` one cord. With `--json` its status has each pump, and
the water on the other side with what comes back.

## A supply fails

Many supplies have a fan inside, which helps to cool the machine. Say which with `supply`, and it goes when the supply does:

```yaml
movers:
  "fan{1..6}": {turning: 20}
  "inner{1..2}": {turning: 10, in: "psu{1..2}"}
air:
  streams:
    main: {full: 6, past: ["fan{1..6}", "inner{1..2}", "cpu{1..2}"]}
```

A fan moves the air of the stream that has it in a stage. One that is in none only draws, and `updraft check` names it.

`{at: 1m, do: supply/fail, of: r1/n1/psu1}` then puts the load on the other supply and its feed, and takes a fan away. The machine
moves less air. If many do so in a contained aisle, the pressure in it changes as well, and with that the air of all others there.
`supply/mend` undoes it. Without its feed such a fan stands too, and `fan/off` stops it alone, which the supply survives.

## Probes

A probe reads one temperature, pressure or flow, and a temperature if it does not say, as those do that are plugged into a PDU.
It names its place:

```yaml
probes:
  "r{1..4}-rear": {rack: "r{1..4}", side: rear, unit: 18, offset: [0, 50, 0], feed: pdu, lag: 60}
  under-floor: {hall: small, side: floor, feed: pdu, lag: 60}
```

- **At a rack** it has a side (`front`, `rear`, or `door` for behind a cooled door), a rack unit `unit`, and an `offset` in
  millimetres from the middle of that unit: to the right, away from the rack, and up. Behind the rack it reads what the device
  at that height blows out, which the slots of a rack say.
- **Height** counts by the layers of air of the hall. In front of a rack, in an aisle and in the open room a probe with a `unit`
  reads the layer of that unit, and one without reads the mean. The first two offsets change nothing.
- **Elsewhere:** in a room, its floor or its ceiling, in an aisle, at an air handler (`supply` or `return`), in a loop (also
  `cooled`, what leaves its chillers or its exchanger), or at a `device` (`inlet` or `outlet`).
- **`reads: pressure`** is in Pa against the open room: of a `floor` or `ceiling`, of an aisle, or of a rack, where it is the
  pressure that its fans have with them or against them, and has no side.
- **`reads: flow`** is in m3/s: at an air handler, at a device, or what an aisle is supplied with.
- **`lag`** is how long it takes to follow, **`error`** how much it reads too much in the unit of what it reads, and **`feed`**
  the PDU without which it reads nothing.

A scenario may take one away (`probe/off`), or have it show the same for ever (`probe/stick`). `--series` has all of them.

## A lost feed, and what saves the other

[The plant `power`](../examples/roost/plants/power.yaml) has no rooms, but three small groups of devices on 25 kW breakers and one
behind a UPS, with what decides once a feed is lost. A program holds each of the 25 kW breakers: it reads the mean draw of the
last 7 s, and caps the devices to 95 % of the rating once that is above 97 %. From there it takes 16 s until they draw less.
Everything hangs on that number, so the file has to say it.

In [power-capped.yaml](../examples/scenarios/power-capped.yaml) the first group loses a feed:

```console
$ updraft run --roost examples/roost power examples/scenarios/power-capped.yaml
AT     WHAT          OF
10s    > feed/off    a1
29.9s  capping/caps  hold-b1
...
FEED     kW  LOAD  OPENS EARLY  LATE
a1       dark
...
b1       23.8  95 %          never  never
...
```

The breaker stays closed. With the program off (`capping/off`), or with one that takes 90 s, it opens after 84 s by the
early reading.

The second group is the same but for its supplies, which are smaller. Each may give 1.15 of its rating for 10 s, and no
more. That is quicker than the program:

```console
$ updraft run --roost examples/roost power examples/scenarios/power-small-supplies.yaml
AT     WHAT          OF
10s    > feed/off    a2
19.5s  supply/off    small1/b1, small1/b2, small1/b3 and 9 more
19.5s  device/dark   small1, small2, small3, small4
24.5s  supply/on     small1/b1, small1/b2, small1/b3 and 9 more
24.5s  device/live   small1, small2, small3, small4
29.8s  capping/caps  hold-b2
...
```

The breaker is saved here too, and all the work is lost. The supplies come on by themselves once, after 5 s. So a program that is
quick enough for the breaker may be too slow for the supplies, and it is the shorter of the two times that counts.

## A UPS

A feed with a `ups` goes on once the feed before it has no power, for as long as its battery lasts. In
[power-battery.yaml](../examples/scenarios/power-battery.yaml) the mains are gone for two minutes, and come back for five:

```console
$ updraft run --roost examples/roost power examples/scenarios/power-battery.yaml
AT        WHAT            OF
10s       > feed/off      utility
10s       ups/on-battery  ups
2m10s     > feed/on       utility
2m10s     ups/on-mains    ups
7m10s     > feed/off      utility
7m10s     ups/on-battery  ups
12m30.6s  ups/empty       ups
12m30.6s  device/dark     box1, box2, box3, box4
...
```

It bridges the first outage. While it is charged it draws 1.5 kW on top of its load, and the breaker before it has to carry
that. Five minutes are not enough to fill it, so the second time it is empty after 5 min 20 s, and a full one has 6 min 14 s.
`updraft rest` shows under `BRIDGES` how long that is now.

It takes 8 ms to go to its battery. The supplies last for 20 ms at their rating without a feed, by their `holdUp`, so nobody sees
it. A supply without `holdUp` would go dark.

## A job that swings

The five devices of the third group run one job: half of each second at full load, the other half at nearly none. A
breaker is warmed by the mean of the square, so 12.1 kW that swing warm it like 14 kW that do not. The table says `48 % as 56 %`.
In [power-swing.yaml](../examples/scenarios/power-swing.yaml) a feed is lost:

```console
$ updraft run --roost examples/roost power examples/scenarios/power-swing.yaml
AT       WHAT            OF
10s      > feed/off      a3
3m22.7s  breaker/opened  b3
3m22.7s  device/dark     train1, train2, train3 and 2 more
...
```

The program `hold-b3` does nothing: the mean is 96.8 % of the rating, just below its 97 %, and it reads no more than
that. [The same mean without a swing](../examples/scenarios/power-steady.yaml) holds:

```console
$ updraft run --roost examples/roost power examples/scenarios/power-steady.yaml
AT   WHAT        OF
0s   > job/stop  training
0s   > load      train{1..5} to 0.525
10s  > feed/off  a3
...
b3       24.2  97 %  never  never
...
```

The devices of one job go up and down together. Two jobs know nothing of each other. A job whose period is longer than a step is
played high and low, and one that is not goes by its mean and its mean square, as here.

## A page to hand on

`updraft report` writes one page in Markdown: what the plant is like at rest and, with a scenario, what happened and how it
ended. It says which numbers are invented and what the page is not to be used for, for a reader who has nothing but the page:

    updraft report --roost examples/roost power examples/scenarios/power-small-supplies.yaml > lost-feed.md

It does not say when it was written, so the same files give the same page.

## To draw it

`--series csv` prints a line for each `every` of the scenario, with all feeds, rooms and loops, and the devices that you name:

    updraft run --roost examples/roost hall examples/scenarios/lost-pump.yaml --series csv --of liquid/t1 > pump.csv

`--json` gives what happened and how it ended, for a program. [The scenario file](reference/scenario-file.md) lists every act.

## How long a step is

A plant steps by 1 s, unless `run` is told `--step`. A breaker opens at its instant all the same,
as a step is cut there, and what hangs on it is dark from then on. So have batteries, supplies and programs that cap their
instants. All else is off by an error that shrinks with the step. In a test with a rack of machines and a loop, steps of 1 s and
of 0.1 s were apart after a minute by at most 0.1 K for an aisle and 0.2 K for a part or the coolant. A part that warms within a
second or two wants shorter steps.

**If a coarse view is enough, take long steps**, up to an hour:

    updraft run --roost examples/roost power examples/scenarios/power-battery.yaml --step 1m

Nothing swings by that, and what is at rest is the same. On the way there temperatures are off by more. In a test where an air
handler slows down, against steps of 0.1 s:

| Step | Room off by at most | Part off by at most | Work, without a coolant loop |
|---|---|---|---|
| 5 s | 0.1 K | 0.2 K | a fifth of that by 1 s |
| 10 s | 0.1 K | 0.4 K | a tenth |
| 30 s | 0.2 K | 1 K | a thirtieth |
| 1 min | 0.3 K | 2.5 K, in the first minute | a fiftieth |

- **A coolant loop sets a limit of its own.** Its plant steps at least each time that an eighth of the loop's volume has gone
  round, often after some seconds, or loop and devices would swing. So with a loop there is little to gain beyond that: the hall
  of the examples steps by at most 8.7 s, and that takes a third or so of the work of steps of 1 s.
- **A chip on a cold plate is off by far more than the table while its pumps fail**, as it warms by some kelvin in a second. In
  [lost-pump.yaml](../examples/scenarios/lost-pump.yaml) it is off by up to 3.5 K by steps of 1 s, and by up to 15 K by 5 s and
  more. Take 0.1 s to look at that.
- **When air or a part passes a limit is told at the end of the step**, so up to a step late, and what comes and goes within a
  step is not told.
- **A job whose period is no longer than the step goes by its mean.** A breaker still warms by its swings, and a program that
  caps does not see them. So the same job may be capped by short steps and not by long ones.
- A line of a series between two steps costs a step too, so have `every` no shorter than the step.

A Go program may change the length as it goes: a state of one `Step` goes on in a model of the same plant with another.
A job that is played by the one and not by the other begins its period there.

## Run it as a service

`updraft serve` runs a plant and takes calls over HTTP. It prints one line with its address and its token.

    updraft serve --roost examples/roost hall --listen 127.0.0.1:8080 --token-file token
    auth="Authorization: Bearer $(cat token)"
    curl -H "$auth" -d '{"of": "a"}' -H "Content-Type: application/json" http://127.0.0.1:8080/v0/feed/off
    curl -H "$auth" http://127.0.0.1:8080/v0/plant
    curl -H "$auth" -d '{"scale": 2}' -H "Content-Type: application/json" http://127.0.0.1:8080/v0/clock/scale

The first call takes feed `a` away, the second reads all that goes on, and the third has the time go twice as fast. With
`--driven` a parent says the time: by its steps, `POST /v0/plant/step`, or by a line, `POST /v0/clock/line`. With a line the
plant goes by itself until the next step or line, and is told of the devices outside by `plant/told`. The first line says where
the time begins; from then on it never goes back. A free plant refuses a line with `free`, and a driven one a scale with
`driven`. A driven plant that hears nothing of its parent for `--parent-timeout` says `no-parent`. A call with the right number
is a sign of it, also if it is refused, and so is a load or a snapshot. Acts are not, as anybody may send them.

The status says by `valid` and `why` whether the plant is as it was asked to be, and by `whyBefore` what has been the matter
in this run. When `no-parent` and `stands` begin and end is among the changes, with the key `on` or `off`.

What comes of an act is in `GET /v0/plant` and in the changes, and may come after the answer to the act. Wait for the change. A
later version, or another server of this API, may answer with members and words that you do not know, and may refuse a scale or
a snapshot. Pass over what you do not know, and take any refusal as one.

[The operator API](reference/operator-api.json) has every call, and [the limits](reference/bounds.md) say how much each takes.

## Learn how it ended

Updraft can tell a URL of yours how it ended: by itself, with an error, by a crash or without a word. It can also tell a
Sentry of its errors, without their words. All is off unless a variable of the environment asks for it.

| Variable | Holds |
|---|---|
| `UPDRAFT_TELL` | The URL that is told, `http://` only for a loopback address |
| `UPDRAFT_TELL_TOKEN` | The bearer token for it, of 16 or more printable characters |
| `UPDRAFT_TELL_CA` | A PEM file to trust for that URL, in place of what the system trusts |
| `UPDRAFT_SENTRY_DSN` | The DSN of a Sentry |
| `UPDRAFT_SENTRY_ENVIRONMENT` | `program` (also if not given), `lab` or `test` |
| `UPDRAFT_PROFILES` | `yes`: Go's profiles at `/debug/pprof/` of the operator API, for its full token alone |

Updraft takes them out of its environment, so no program that it starts gets them. With `UPDRAFT_TELL` or
`UPDRAFT_SENTRY_DSN` it starts a second process of itself, which sends once the first has ended. To try it, send SIGQUIT.
[libhootl's guide on watching](https://github.com/sineferro/libhootl/blob/main/docs/guides/watching.md) says what is sent, and
what never is.

## Ask what hangs on what

The service answers questions in GraphQL at `/v0/graphql`, by `POST` or `GET`. [The schema](reference/schema.graphql) has all
that can be asked. With the hall of the examples, what stops with the feed of the cooling:

```graphql
{feed(name: "cooling") {airHandlers {name room {name temperature}} pumps {number loop {name devices {name}}}}}
```

And who breathes from an aisle, how warm each gets its air, and on which feeds it hangs:

```graphql
{aisle(name: "hall/cold-3") {temperature breathing {name devices {name inlet feeds {name live}}}}}
```

An answer is of one moment, and `extensions.seq` is the number of the newest change in it. Follow the changes from there. A
question that asks for too much is refused, by [the limits](reference/bounds.md). `--graphql=false` answers none.
[Look at the air](guides/air.md) asks for what is needed to draw a room: pressures, layers and every path of its air.

[Machines in other programs](guides/links.md) tells of a plant whose servers another program works out, by `--link`.

## Send it a plant

Without `--roost` and a plant the service waits for one, and its status says `no-plant` until it has it. Until then
steps, acts, the schedule, snapshots and what-if are refused with `no-plant`, and a driven one uses up no step number. The call
`POST /v0/plant/load` takes a plant as [roost](https://github.com/sineferro/roost) resolves it, which `roost plant NAME --json`
prints. updraft reads no file of the sender's roost, so it may be on another computer.

    updraft serve --listen 127.0.0.1:8080 --token-file token
    auth="Authorization: Bearer $(cat token)"
    roost plant hall --roost examples/roost --json | jq '{plant: .}' |
      curl -H "$auth" -H "Content-Type: application/json" -d @- http://127.0.0.1:8080/v0/plant/load

The same call changes the plant while it runs. What the new plant has in common with the old one goes on as it was, by name,
and the answer says what was kept, what is new, what is gone and what is something else now. With `"anew": true` all begins at
rest. `step` beside `plant` is the longest step of the model, in seconds, in place of the plant's. The answer names the numbers
that nobody states, as `check` does. A plant that is wrong is refused with `bad-plant` and its place, and changes nothing.

## Manage its PDUs

`updraft serve --manage FILE` answers for PDUs of the plant as their controllers would, by Redfish, by SNMP or by both. Each PDU
has an address of its own. The plant `pdus` of the examples has two, and their kind names the table that shows them by SNMP. The
file says which answer, and where. A name and an address may have ranges of the same length. `snmp:` turns SNMP on, and
`accounts:` turns Redfish on; without them nothing is served.

```yaml
snmp: pdu-snmp.yaml                  # communities and users, mode 0600, beside this file if no path is given
accounts: pdu-accounts               # who may log in to Redfish, mode 0600
things:
  "r1-a": {address: 127.0.0.1}
  "r1-b": {address: 127.0.0.2}
```

`pdu-snmp.yaml` says who may ask, and who may write too:

```yaml
communities:
  - {name: public}
  - {name: private, write: true}
users:
  - {name: admin, auth: SHA-256, authPassword: change-this-one, privacy: AES-128, privacyPassword: and-this-one, write: true}
```

`pdu-accounts` has one `user:password:role` per line, the role `Administrator`, `Operator` or `ReadOnly`:

    admin:change-this-one:Administrator

    chmod 600 pdu-snmp.yaml pdu-accounts
    updraft serve --roost examples/roost pdus --manage manage.yaml --manage-inventory pdus.json

`pdus.json`, of mode 0600, says of each PDU where it answers, the certificate to trust and a login.

### By Redfish

A PDU is `PowerEquipment/RackPDUs/1` of the service at its address, on port 8443, always by TLS. Its certificate is made for the
run unless the file has `cert: {file: pdus.pem, key: pdus.key}`. Take the one of the inventory, list the outlets with their state,
switch outlet 5 of `r1-a` off and read it:

    jq -r '.[0].certificate' pdus.json > r1-a.pem
    pdu=https://127.0.0.1:8443/redfish/v1/PowerEquipment/RackPDUs/1
    curl --cacert r1-a.pem -u admin:change-this-one "$pdu/Outlets?\$expand=." | jq '.Members[] | {Id, PowerState}'
    curl --cacert r1-a.pem -u admin:change-this-one -H 'Content-Type: application/json' \
      -d '{"PowerState":"Off"}' $pdu/Outlets/5/Actions/Outlet.PowerControl
    curl --cacert r1-a.pem -u admin:change-this-one $pdu/Outlets/5

`PowerState` is `On`, `Off` or `PowerCycle`: off now, and on after the delay of the kind, by the plant's time. A tripped bank is
closed again by `{"PowerState":"On"}` to `Branches/{n}/Actions/Circuit.BreakerControl`. A kind that does not switch offers
neither. The service has the mains, the banks as branches, the outlets, the PDU's power and a sensor for each reading and for
each temperature probe plugged into it. Nothing can be changed by `PATCH`. What the plant does not know, such as energy or power
factor, is left out.

`PowerState` and `PowerEnabled` follow a switch at once, and what happens upstream of the outlet from the next step of the
plant on. Readings are those of the last step.

### By SNMP

Outlet 5 of `r1-a` is read, switched off and read again with the programs of [net-snmp](http://www.net-snmp.org/). Column 3 of
the table of outlets is their power and column 6 their command, each 1 for on and 2 for off:

    snmpget -v2c -c public -On 127.0.0.1:1161 .1.3.6.1.4.1.32473.1.1.3.1.3.5
    snmpset -v2c -c private -On 127.0.0.1:1161 .1.3.6.1.4.1.32473.1.1.3.1.6.5 i 2
    snmpwalk -v2c -c public -On 127.0.0.1:1161 .1.3.6.1.4.1.32473.1.1.3.1.3
    snmpget -v3 -u admin -l authPriv -a SHA-256 -A change-this-one -x AES -X and-this-one -On 127.0.0.1:1161 1.3.6.1.2.1.1.3.0

A command is the act that an operator does, `POST /v0/feed/off` of `r1-a/5`, and is among the changes as that. The command of
an outlet reads as what was asked for at once, and its power as what came of it from the next step on. A command of 3 cycles the
power: off now, and on again the `cycleSeconds` of the PDU's kind later, in the plant's time, as by Redfish. A later command
by SNMP or Redfish that switches the outlet, its bank or the whole PDU takes back the "on" that still waits. A `feed/on` or
`feed/off` of the operator does not. One SET of several outlets switches all of them or none, and its error index says which one
was refused. The outlets of a kind that is not `switched` refuse every command with `notWritable`.

- **Addresses and ports.** The ports are 8443 and 1161 unless `ports: {redfish: N, snmp: N}` says others, for all or for one
  entry; 443 and 161 need a right of the system. Linux has all of 127.0.0.0/8 without setup. updraft binds what it is told,
  and makes no address.
- **Who can reach it.** SNMP 2c sends its community in plain text, so an address that other computers reach needs `public: true`,
  for either face.
  Version 3 has SHA-1, SHA-256 and SHA-512, and AES-128, and not MD5 or DES. A user is answered at its own level only.
- **A PDU without power** says nothing: it takes no TCP connection, and its Redfish sessions are gone. Its controller hangs
  before its own breaker, so one whose breaker has tripped still answers, and one on a dead feed does not. With power back
  it answers at once, its `sysUpTime` from then, by the plant's time, and its engine with more boots. After a restore of a
  snapshot it counts from the start of the plant.
- **A PDU with power that cannot be served by Redfish**, as when another program has its port, is tried again each second. The log
  says so once, and once more when it is served.
- **Another plant that is loaded** may lack a PDU of the file of `--manage`, or a table for one. That one says nothing from then
  on, and the log says why.
- **The table is invented.** No maker's MIB is copied, and 32473 is the number that RFC 5612 keeps for examples. Another can be
  given: it is a file `snmp/NAME.yaml` of the roost, which a kind of PDU names by `manage: {snmp: NAME}`, and `roost check` holds
  it. [This one](../examples/roost/snmp/strip.yaml) shows the form.

## From here

- [The command line](reference/cli.md) and [its exit codes](reference/exit-codes.md).
- [Stand-ins](stand-ins.md): what the model assumes because nobody has shown it.
- A Go program builds a plant as a `plant.Plant`, without a file, and steps it with `plant.New`, `Start`, `Act` and `Step`.
