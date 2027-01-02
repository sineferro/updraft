# Updraft: design

Updraft is a library and a command. **Parliament** embeds `plant` for a site, and **tyto** `inside` for a machine; both are
programs of their own, and updraft needs neither. This page says why updraft is as it is and where its borders are. The equations
are in [power](math/power.md), [limits and batteries](math/limits.md), [the heat inside a device](math/inside.md),
[rooms](math/room.md) and [loops](math/loop.md), and [the guide](guide.md) shows how to use it.

**[n]** is a source in [part 10](#10-sources). **(ours)**: worked out here, and where no test is named, nothing in this repository
works it out again. **(invented)**: nobody measured it. **(trial)**: computed with a throwaway script for this design, which is
not in the repository. T is in C, P in W, t in s.

## 1. What it is, and what it is not
A simulator of a site knows which feed powers which machine and which loop cools it. By itself it can add up watts and say
when a feed gives more than it can, but nothing comes of it, and a lost loop warms nothing. **Updraft says what follows**:
which breaker opens and when, and how warm air and coolant are at each machine. How soon is an estimate that no real hall bore
out. It is a **model** (a Go library with no clock, network or file in it) and a **command** that runs one file, and other
programs embed the model.

It is not:
- a simulation of air flow. It has no place finer than a machine, and finds no hot spot that nobody told it of;
- an electrical transient program: no fault current and no inrush, however short a step is;
- a model of a chip. A part has a sensor above its body by its watts, and an inlet has one; what a machine makes of them is
  its own affair;
- evidence about a real room. It is as good as the numbers it is given, and it repeats where each came from.

## 2. Who it is for, and one story
**The user that it was designed for:** somebody whose software watches racks over Redfish and must shed load when a feed is lost.
The machines that the software sees are tyto's, the site around them parliament's, and what a lost feed does to both is updraft's.

A rack has twelve trays (1000 W on, 100 W off), two switch trays (500 W) and two power shelves on one bus, with no battery. Each
shelf draws 50 W for itself and hangs on a feed of its own, behind a breaker rated 10 kW: the load at which its curve has its 1.
All of it is invented but the curve, a rack's [3].

| After | What is so (trial) | What the software sees over Redfish |
|---|---|---|
| before | Each feed carries 6550 W, 0.66 of its rating | Two shelves, about 6.5 kW each |
| 0 s | whip-1 is off. whip-2 carries 13 050 W, 1.31 of its rating | The BMC of shelf-1 is gone |
| 1 to 3 s | The breaker warms from 0.36 to 0.39 of what opens it | shelf-2 shows 13 kW |
| 20 s | The software turns four trays off: 9450 W. The breaker is at 0.61 | Four trays are off |
| later | It nears 0.72 and holds for as long as the feed is off | shelf-2 shows 9.4 kW |
| or 1m9s | The software did nothing. **The breaker opens** | No BMC of the rack answers |

**There are two numbers, as the points of the curve allow two readings** (4.4). The run goes by the first, 1m9s; the second has
7m4s. Shedding at 20 s keeps the bus up by both, and doing nothing loses it by both: for these two readings the verdict holds,
though a real breaker may hold for longer than either. A tool that sheds between the two times has no verdict.

**Left out here:** a limit of shelf-2 itself, which is taken to give 13 kW. A real one may act first, and the rack is dark before
the breaker opens; a plant can give its supplies such a limit. A shelf's losses also rise with its load, where a platform
today has a fixed number: at an efficiency of 0.96 (invented) the load is 1.35 and the times are 57 s and 5m53s.

**The second story**: a rack of 115 kW on a coolant loop loses its pumps, and its plates go from 70 to 90 C in 12 s. With one of
two pumps left they settle at 72 to 87 C, by how the exchange falls with the flow. With the facility's water stopped it takes 2
minutes (trial; all invented: believe the order, not the seconds). The tool sees heat, and the flow sensor go critical.

## 3. The facts, and who owns each
All that is physics or plant is here, and what embeds it is thin.

| Fact | Owner | Others |
|---|---|---|
| How a hall and a rack are built: where aisles, doors and manifolds are | parliament's site | it hands that over |
| What hangs on which feed and loop; a feed's `capacity` | parliament's site file | updraft is told |
| What a machine draws, and the air and coolant that it moves | the machine, in tyto, which may use `inside` for it | updraft is told, and tells it air, coolant and power |
| The numbers of breakers, doors, aisles, air handlers and loops, each with where it comes from | the plant in its roost | |
| Breakers, PDUs with banks and outlets, transfer switches, generators, aisles, rooms, loops, chillers, doors, probes, what is dark; their state, their step and the acts on them | **updraft** | parliament drives it, and relays acts and status |
| Throttling, shutdown for heat, and what its telemetry shows, which may go by the sensors that updraft works out | the machine, by its platform's data | updraft tells of a limit, and goes on |

Updraft imports none of these programs, and none of them has an equation, a number or a curve of a plant. If it runs alone, the
roost says all of it, the inside of the machines too.

**The loop between draw and temperature is settled by nobody**, on purpose. Updraft steps with the draw as last told and hands
back temperatures; the machine takes them and draws what it draws. Trcka and others recommend this loose coupling with small steps
over iterating [1]. Part 4.5 says when it is stable.

## 4. How it works

### 4.1 Parts

`breaker`, `overload`, `capping`, `backup`, `loss`, `feeds`, `inside`, `room`, `loop` and `exchanger` each hold the
physics of one thing, and `edge` what crosses between a device and the rest. They know no name, file or clock. `plant`
joins them: it knows names, takes a `plant.Plant`, and has the state, the step and the acts, and can cut a plant into a
hall and pods (4.11). `device` takes a machine's physics as [roost](https://github.com/sineferro/roost) has resolved it
from a hardware file: `inside` works it out, and its signals are told, or, for a machine that works itself out, they say
what crosses its edge. A fan whose file sets it by no signal follows the curve of the file, by the inlet and
by its parts, and a part with a `die` is seen at the die. `plant/fromroost`
makes a `plant.Plant` of a plant that roost has resolved, whose names it keeps:
a thing in a rack is `rack/slot`, and the open side of a row is the aisle `row/front` or `row/rear`. Of the pods of the
roost it names those of rows at a cold aisle, each `hall/name`. It works out nothing that roost has and fills in
nothing, and what only the equations can refuse it refuses at the place in the roost. A thing that faces the other way
than most of its rack, or of which no file says what pressure stops its air, stands aside: in its rack, with the air of
the open room. Of one without `stops` the check and the answer to a load say so. `scenario` reads what is to happen to a
plant, and `internal/command` is the command line. `updraft serve` is the service: `internal/host` runs one plant in
time, `internal/api` serves its API, `internal/graph` answers GraphQL, and `plantapi` has the bodies and the client.
`edgeapi` is what crosses the edge of a device in another program, with its client, its fake and the suite
`edgeapi/edgetest` that holds a server of it. A
plant is sent to the service as roost resolves it, in JSON, and built there as here, so a sender and the service need
share no files. Imports go down only, and a test holds them to a closed table. All that is named here before `device`
takes the standard library and itself alone, and only `device` and what is above it may import roost.

**A plant is as easily built as read.** A plant of a roost becomes a Go struct, and all checks of it are in `plant.New`. So
a program that knows its hall from elsewhere builds a `plant.Plant`, and no file says it again.

### 4.2 Told or worked out
A device is of one of two sorts. One has parts, fans, supplies and streams in the file, and updraft works out what goes on in
it. The other is `outside`: whoever steps the plant says at each step what it draws, how much heat it gives off and how fast its
fans turn, and reads what air, coolant and power it gets. A plant may have both.

### 4.3 The step
**The length of a step is an argument**, in seconds, and the default is 1 s. It is part of the file, as results depend on it. A
state may go on by another length, from one model of a plant to another: the clock goes on, and a new grid begins there.
`Step` takes any length and cuts it into steps of that size, on a grid that the state keeps: ten steps of 1 s and one of 10 s
give the same bits.

One step goes in this order:
1. The devices, with the air, coolant and power that they had at the end of the last step.
2. The feeds, with what the devices drew. If a breaker opens within the step, the step is cut there, and the devices are run again
   for the shorter one. So a cascade opens in its order, and does not take a step for each level. A supply that goes off or on, a
   UPS whose battery is empty, and a program whose caps come into force cut a step in the same way.
3. The rooms, with the heat and the pull of the devices, and with the doors.
4. The loops, with the heat of devices, doors and air handlers.
5. Each device is told its new air, coolant and power.

So what crosses between two of them is one step late, and no more. Each of them is solved for its own step by itself, stable at
any length. The one link that could swing is between a loop and what hangs on it: a loop cuts the step to the time in which an
eighth of its volume goes round, and one that would need less than 0.01 s is refused.

**Steps share the flows of air**, within one call and from one call to the next, as long as fans, doors and aisles stay as they
are, with the same bits as if each worked them out. That is most of the work of a room. The model keeps the flows of each room
with a copy of all that they are worked out from, and no state has them.

**The error is of first order in the length.** Tests hold how far steps of 1 s, and of 5 s to 1 min, are from those of 0.1 s; [the
guide](guide.md) has the numbers. Loads that swing within a step count in the breaker by their mean square, worked out exactly.
What happens within a second was not checked against a meter that is fast enough to see it.

### 4.4 The breaker, and what is not known of it
**The rule.** Over a time s of constant load theta goes to m^2 + (theta - m^2) exp(-s/tau), and it opens after tau ln((m^2 -
theta)/(m^2 - k)), or never if m^2 <= k. So it remembers the load before, cools by the same tau, and does not depend on the step
or on where one begins. A run starts as after a long time at its first load, at most 1.

**The numbers** come from the points of a curve and from `testedFrom`, the steady load before the maker's test: 0 is cold, 1 is
the rating. `breaker` finds the k and tau whose worst miss of a point, as a factor, is the least, and refuses this fit if it
misses by more than 2 (invented). **It gives two curves:** *early* has tau shorter, until no point is opened later than given,
and *late* has it longer, until none is opened sooner. If the maker does not say what load came before, `testedFrom` has both
ends: early is then read as tested cold, late as tested at the rating. The one that `runsOn` names opens the breaker, and every
table and status has both. If the other passes its k first, its theta runs on, and while its heat is 1 or more it is said to
open in 0 s.

Our points are of the one figure found for data centers, by load in a large company's rooms [3]. It calls its lines lower bounds,
and does not say from what load the tests began. For a rack (trial):

| | k | m1^2 - k | tau | The fit never opens below | Worst miss of the fit | Of this curve | 1.305 after a long 0.655 | 1.305 after a long 0.95 |
|---|---|---|---|---|---|---|---|---|
| early, read as tested cold | 1.232 | 1.46e-7 | 69 s | 1.110 | 1.52 | 2.32 | 1m9s | 37 s |
| late, read as tested at the rating | 1.225 | 6.78e-3 | 432 s | 1.107 | 1.18 | 1.39 | 7m4s | 3m43s |

**So the two readings are up to a factor of 6 apart, and both are of a lower bound: a real breaker may open later than late.** A
maker's sheet that says what load came before narrows it. m1 is the lowest point. The fit searches m1^2 - k, which needs three
digits; k would need nine. Times close to m1 are worth little: from cold a gap of 1e-3 fits as well, with 491 s there.

**Outside of the points there is no answer.** Below the lowest a breaker may hold or take hours; above the highest it may open at
once, by a part that is not modeled. At a load above 1 and below the first point, or above the last, both curves run on, a
table says `not known` where the time would be, and a run has no verdict on that breaker. **The
figure's first point, 1900 s at 1.02, is not used**, so 1.02 to 1.11 is open. A row's panel begins at the same 1900 s, at 1.01, so
it reads as where the drawing starts. With it the fit from cold misses by 2.6.

**A load that swings** counts by its mean square, smoothed by tau. The model has an answer where both curves agree: 1.35 and 0.55
in turn, after a long 0.95, hold for 2 h by both with a period of 10 or 30 s. It has none where they part: with 120 s early opens
in the first high half and late holds. Early is the sooner at a steady load within the points after a steady one of at most 1
(trial), and not always else: at 1.11 after a long 1.10 late opens after 511 s and early after 823 s. So for a changing load the
two are readings, not bounds. As parliament reads once a
second, a period of 1 s may look like a steady 1.35 or a steady 0.55. No changing load was compared with a real breaker.

### 4.5 Time, scale and the loop with the machines
This part is about updraft inside parliament. Alone it knows no scale.

Site time may run up to 60 times as fast as real time. **Updraft's own state can be reproduced at any scale**, as steps are
counted in site time. **What crosses to the machines is late.** A machine samples each second (1 s), parliament reads it ten
times a second, updraft steps (1 s here), an act is sent 0.1 to 0.25 s of real time ahead, and the machine shows it at its next
second. At scale F that is up to 3 + 0.35 F seconds of site time: 3.4 s at scale 1, 6.5 s at 10 and 24 s at 60 (ours, from
parliament's stated limits, not measured). A trip is late by the same.

Where a warmer inlet changes the draw of a body with time constant T0, so that the gain round the loop is G = (dP/dT)(dT/dP), a
round trip of d seconds is stable at any d for -1 <= G < 1, and never for G > 1: a real runaway, which updraft shows. For G < -1,
as with hard throttling, d must stay below T0 arccos(1/G) / sqrt(G^2 - 1), or 2.06 T0 for G = -1.5 (from [7], and a trial).

**Today G is 0** between machines and plant, as no platform can make its draw follow a temperature: the loop closes only through
the tool under test, or an operator, turning something off. There lateness is what spoils a test: at scale 60 a tool sees an
overload up to 24 s late, of the 69 s that it has. A site has to say when its scale is too coarse for its fastest time constant,
and a run beyond that has no verdict on the tool.

### 4.6 The plant in a roost
A plant is written in a [roost](https://github.com/sineferro/roost), whose
[reference](https://github.com/sineferro/roost/blob/main/docs/reference/roost.md) has all keys, as a machine is written there
once for all that simulate it. [examples/roost](../examples/roost) is one. What was decided:
- **Kinds hold numbers, places name a kind.** A number is written once, however many machines have it.
- **A number says where it comes from**, by `from` on its block: `measured`, `data-sheet`, `published`, `fitted`,
  `read-off-a-figure` or `invented`. One that says nothing is counted as such.
- **What nobody states is told as invented**, each with its place. What cannot be guessed is refused if it is missing.
- **Containment and doors are two choices that know nothing of each other.** Each aisle and each rack has its own.
- **roost refuses what is wrong in form, updraft what its equations cannot bear**, each with its place in the roost.

### 4.7 The command
`updraft check --roost DIR PLANT` refuses a wrong plant, by its line or place, and lists what was filled in. `updraft rest`
prints the plant once nothing changes any more. `updraft run --roost DIR PLANT SCENARIO` does acts at their times and prints
what happened and when, or a series. [The reference](reference/cli.md) has the flags. No clock is in it: ten minutes of a plant
take as long as their arithmetic.

`updraft report --roost DIR PLANT SCENARIO` writes a page of both for somebody who has neither, with what is invented and what
the page is not to be used for.

`updraft device --roost DIR DEVICE` works out one machine by itself and serves [its edge](reference/edge-api.json), for a
plant that is elsewhere, a test, or somebody's own simulator. It has no time but the steps it is given. Each step passes
its seconds, in parts of a second at most, and is answered with the mean of that time. It is the inside of a device as a
plant works it out, without what only a plant does: caps, the trips of supplies and their ride through a loss of power.

Not built: one that scores a plant by itself, by the worst loss of one feed, by how much warmer the supply may be, and by
how long each loop lasts without its pumps. Today each of these is a scenario.

### 4.8 Acts, state, and when updraft is absent
**Acts** are a noun and a verb, a name, and for some a number: `feed/off`, `breaker/close`, `pumps/run`, `door/open`. [The
reference](reference/scenario-file.md) lists them. An act gives a new state and shows from the next step on. One that names
nothing, or has a wrong number, is refused and changes nothing. A breaker that is closed again starts from the heat that is left
in it, so one closed at once under the same load soon opens again.

**The state is one value.** It holds what `room`, `loop`, `feeds` and `inside` keep, by position, and which acts are in force. It
survives JSON to the last bit, so a snapshot is that value, and a run that goes on from it ends as the one that was not cut. It
belongs to its plant: another one refuses it, and so does one with the same names that is wired another way, in which a place of
a list stands for something else, as a breaker that a feed no longer has. A changed number, such as a rating, is no other
wiring. **A start** is at one temperature or at rest.

**A plant that changes while it runs** is another plant, and `Carry` takes the state over by name. `Names` says what the lists of
a state go by, and of some things what they are: whether a feed has a breaker or a switch, the pumps of a loop and what cools it,
the parts of a device. What is in both plants goes on as it was: temperatures, charges, the heat of breakers, what is off and
what is set. So a default that the file changes for a thing that stays does not take effect. What is new, or something else now,
is as in the state that is gone on in, which for `updraft serve` is the new plant at rest. The air of a
device in no room is a number of the plant and not of the state: every step takes it from there.

**The heat of what is gone leaves the plant with it**: that of its parts, its coolant or its air is dropped, and nothing else
gets it. What is new brings the heat that it has at rest. So the plant's heat jumps at the change, and no balance holds across it.

**Rating and capacity.** A breaker goes by the `rating`, which only the plant has. Parliament's `over` goes by a feed's
`capacity`, which only the site has. A site that states none may take the rating.

### 4.9 Where numbers are invented, and how a reader learns of it
In the file, by `from`. In what every command prints, by the count of each word and of what was filled in. And in [the
stand-ins](stand-ins.md), which list what the model assumes. No result is called accurate.

### 4.10 Who holds a cap
A program in a plant works out a cap for each device of its group. A device that the plant works out keeps to it. For one that is
`outside` nobody here can do that: `Model.Cap` says what it may draw from all its feeds, to be read before each step and handed
to whoever works it out, and it shows in what is told of the next step. **The time that a cap takes is in the program**, by
`delay`. If the device outside takes time of its own, `delay` has to be the shorter by that.

A cap is of the draw at the cords that the limit is of. If a device leans more on the held feed later, it may draw less in all.

### 4.11 A plant in parts
A plant may name pods, and `Model.Split` cuts it into parts and a hall: into the pods and rooms that it is given by name, as
`Model.PartName` has them, or into all pods. Each part is a `plant.Model` of its own. `Hall.Step` steps the hall by the same
code as a whole plant, and reaches the pods by an interface, `Far`, which takes and gives plain values. `updraft serve` has
it over HTTP: `--pod` says which parts run apart, and the hall sends each the plant that it built, as JSON, with the parts
that it has cut it into. Of the forms at hand this one needs nothing but the plant, where the roost's resolved JSON would
have each pod build it again with the hall's `--step`, and could not hold a plant built in code. [A guide](guides/pods.md)
says how to run one.

**What crosses.** The hall tells a pod which feeds are live, its coolant and its caps. The pod tells what it draws, its heat
to each loop, when one of its supplies or programs turns next, and the air of its aisle, as a curve of its push over the flow:
[R9](math/room.md#r9-a-hall-and-its-pods).

**A part is a rack, a row, a pod or a hall**, or several of a kind. What is in no part is the hall layer's.

| Part | Named by | Its own | Trades |
|---|---|---|---|
| Racks on the open floor: one, or whole rows | `of` | Racks | Coolant, power, and the air of the room and of the open aisles beside it |
| A pod | `aisle`, `of` | Racks, their cold aisle, and the hot ones that nobody shares | The same, and what comes through its tiles |
| A hall | `room`, `of` | All that stands in the room, and its air | Coolant and power |

Devices that stand in no room are a part too, which trades no air. An aisle that is not contained is the hall layer's
wherever racks of two parts stand at it, or where it opens to a ceiling, and always beside racks on the open floor. The hall
then says how warm it is, and the part what it draws there and what it blows.

**A step has three messages**: `begin`, `reply` and `end`. A pod changes nothing for good before `end`. So where a breaker
opens within the step, the hall sends another `begin` that is shorter, and the order of a cascade is the same as in one
process. `reply` is sent again as long as it moves the push of the floor by more than 0.001 Pa, twice at most, and a
third time where next to no push is left, less than 1 Pa (invented): where all fans stopped and devices outside took heat, two
left inlets 0.74 K apart, and three 0.002 K. Where little changes, once is enough. What is still apart is paid back in
the next step, so no heat is lost. A report has that debt apart from the heat of the step, and the hall takes it once.
Supplies that turn within a millisecond turn at once, also where they are in different parts.

**Each message says for whom it is**: the digest of the plant, the run of the hall, the pod, the number of the load that it
goes by, and its own number. A pod refuses what is for another, and takes one hall at a time. So an answer is always that of
the pod that was asked. A step that one of the pods cannot do is taken back in all by `undo`. A pod that does not hear that,
or a load, goes on from what the hall has once it is back.

**The promise:** at a step of 1 s the inlets are within 0.5 K of those of the whole plant, and breakers, limits and supplies
turn at most one step apart. 2655 plants made by chance ran for 240 s whole and in parts, with one to three things done to each
every 20 s: air handlers, feeds, fans, pumps, doors and aisles went and came back. They were with and without a raised floor, a
ceiling, a second room, UPSes, limits, programs that cap, jobs and racks on the open floor. The farthest inlet was 0.09 K off, and
of 2.2 million events each had its like within a step. 24 such plants are a test, with fixed seeds. Others hold it for an air
handler, the pumps and a feed that are lost, all power at once, all air handlers at once without a raised floor, an aisle that is
opened, one pod alone, a pod with its own room, fans that follow the heat, caps of the hall and of a pod, a UPS that runs out,
supplies with limits, and jobs that start at once. They run for 30 s to 4 minutes with pods of 102 devices.

Racks on the open floor and open aisles that are shared came within 0.0001 K, as no pressure hangs on them, for the loss of one
or all air handlers, of the pumps and of a feed, for fans that all stop and for jobs that start at once. A site of two halls on
one loop and one feed, cut at a rack, a row, a pod, a hall and all of them, had the same sums of watts, heat and flow at each
of these levels, within a part in 100,000.

Nor do they drift apart. Two halls with an air-cooled pod, an open row and liquid-cooled racks ran for 6 hours with 288 small
changes of loads, fans and set points, whole and in parts. The inlets were never more than 0.000001 K apart, and no more so at
the end than at the start.

**Its limits:**
- The bits are not those of the whole plant. Two runs in the same parts do have the same bits.
- A contained aisle is a border only if it is a cold one, and then all racks at it are one pod. A contained hot aisle at a
  part is refused, unless the part is the whole hall.
- No row is known to the plant, and no pod to its status: [a caller](guides/pods.md#ask-by-level) sums those itself.
- The hall works out the whole plant once, when it finds its rest and at each load. So it needs the memory for all of it.
- A `begin` has the acts of before it. So an act costs no message, and a pod that missed a step is brought to now by what the
  hall keeps: its own state or the last one seen, the time, the acts, and what was told of devices outside.
- While a pod or a hall is lost nothing of this holds, and the status says so. A pod that is lost goes on with the heat of its
  last step, but never with more than comes up in it. So where it is lost as all fans stop, the heat that was still in its
  devices is missing in the hall until it is back.

### 4.12 A device in another program
`updraft serve --link` makes a unit of the plant outside and asks the program that has it, by the contract of `edgeapi`: what it
is given from now on goes, and what it does comes back, in one exchange for each device and step. Each link has one request at
a time, outside the host's lock, so a slow device delays no other. A free plant never waits; a stepped one waits for all that
are not lost, and asks after each step for the next. A lost one goes on as heard last, dark where its cords are.
[The guide](guides/links.md) has the rest.

## 5. Seams
What a program that embeds updraft does for it:
- It builds a `plant.Plant`, from a file or from what it knows, and steps it in its own time.
- It relays acts and status, and takes the power from what hangs on a breaker that has opened.
- Of a machine that it works out itself it tells the draw by feed, the heat and the pull of the fans, and gives it the air, the
  coolant and the power that come back.
- A machine whose physics is in a roost goes through `device`: its `Edge` names the signals that are read for the former, and
  those that take the latter.

## 6. What is left out
On purpose, until somebody needs it:
- **Fuel of a generator, how it takes a load, more than one that share one, and a bypass of a UPS.** What a UPS stands above its
  rating is in the file: an old one 1.33 for 10 s [8].
- **Programs that cap in an order**, one group before another, or that know of each other. The lowest cap holds.
- **Fans that follow heat, throttling, shutdown.** They are the machine's. In a plant that runs alone a scenario does them.
- **An API of the library.** The model stays on the standard library. `updraft serve` serves [one plant over
  HTTP](reference/operator-api.json), and parliament may embed the library or ask such a service. A device that lives in
  another program and the plant that it stands in speak by the contract of `edgeapi`, whose package comment is for whoever
  serves it.
- Floor plans, a matrix of who breathes whose air, networks of pipes, run-down of pumps, chillers with a curve, towers, weather,
  humidity, two phases, fitting to telemetry, cost.

## 7. What holds it
### 7.1 Tests, by layer
- **Each package of physics** against forms that were worked out by hand, against what others published, and by what must always
  hold: heat and power balance, nothing gets colder than what cools it, and a step may be cut anywhere.
- **plant:** the power that goes in comes out as heat of rooms, coolers and loops once it is at rest. The same inputs give the
  same bits, however a run is cut into calls, and with the state saved as JSON in between. Shorter steps agree within a stated
  error. Every act changes what it names and nothing else. Every wrong number, name and list is refused at its place.
- **the file:** what the reader lets through, `plant.New` refuses or steps, whatever is in it. A fuzz target holds that.
- **the command:** what the examples print is held in full, and what the guide shows is part of it.
- **the service:** `plantapi/planttest` holds any server of its API to what a caller may rely on: the real one, free and driven,
  by steps and by lines, and `plantapi/fake`, which works out nothing, also where that answers late, in unknown words, and
  refuses what it may.

### 7.2 Against what others published
- **A room that loses its cooling** [9], figure 1, computed by its maker's mixed model. **Done once for this design, against a
  like model, and in no test**: it can catch a slip in our equations, and refute neither. The chilled water is one mixed volume
  with a chiller of limited power, and five numbers that the paper does not give were chosen to fit the room's curve, to 0.63 K
  rms. The supply's curve is then met within 2.1 K. The chiller starts at 11 minutes, as in the figure; with the 12 of the paper's
  text the same numbers give 1.35 K rms. With a guess of 10 m3 of water in place of 0.5 the room is 13 K off.
- **A rack of 16 servers whose pumps stop** [10]: throttling after 35 s; with the facility's water stopped, half an hour until the
  fans run at full speed. Neither volume nor start is stated, so only the order is
  worth something: with a start as read off, [inside](math/inside.md) has 37 to 42 s.
- **Marconi100** [11], 2.5 years of a real machine's sensors, cooling too, CC BY 4.0 on its record. Not opened: it is tens of GB,
  and we did not see its metrics' names. It is a check of normal running only: fit one period, foretell another with a different
  load, print the error. That can refute the heat of [devices](math/inside.md), [rooms](math/room.md)
  and [loops](math/loop.md). It checks neither story: we know of no stopped pump or lost feed in it.
- The trip times of [3] are an input, and prove nothing. A maker's curve that has a cold and a warm band could refute the one
  heated body ([E1](math/power.md)).

We ship none of their figures, as those are others'.

## 8. Risks, and what we are least sure of
1. **That people believe the seconds.** They come from curves and volumes that are mostly invented. `from` is the only guard. The
   12 s and 2 minutes of the second story rest on an invented heat capacity and volume: read them as an order of size.
2. **The breaker.** The two readings are a factor of 6 apart in the first story, and both are of a lower bound. The best heated
   body misses the points by up to 1.52, and early by 2.32. This wants a maker's curve that says from what load it was tested. And
   a breaker feels amperes of its worst line: updraft knows that only where a plant names its lines.
3. **The hot air that a rack breathes in an open row** (`hotShare`, [R5](math/room.md)). Nobody has a value for it without a
   measurement, and a room in which racks differ needs one for each.
4. **UA with flow.** With one of two pumps left, n of 0 to 0.8 leaves 18 to 3 K below the limit, and n = 1 passes it by 2 K.
5. **One temperature for each machine.** A chip leads its body by far. A platform may add a rise, which then follows with no lag.

## 9. What was decided
1. **The controller of a power strip or a coolant unit is not here as a computer.** Updraft stays a library and a command.
   Its service shows a strip to those who manage one: a face on the plant's status and its acts, with no state of its own.
2. **Throttling and shutdown for heat are the machine's**, by its own data.
3. **Marconi100 is a check of normal running only.** It checks neither story. Nothing was fitted to it and foretold with it so
   far.
4. **A feed may state two numbers:** its breaker's `rating`, and a `capacity` that a planner may set lower and never higher. The
   breaker goes by the first, `over` by the second (4.8).
5. **A power shelf has no limit of its own.** Its supplies may have one, each for itself.
6. **Apache-2.0**, after a look at what others have that updraft may want to use:

| | Licence, as its own page or record says | How updraft could use it |
|---|---|---|
| ExaDigiT's AutoCSM and RAPS: a cooling plant and power of a supercomputer | Apache-2.0 and MIT | Port a part, or compare |
| Modelica Buildings Library, with models of data centers | BSD-3-Clause with a paragraph on contributions | Compare; an exported model beside it |
| pandapower and pandapipes: grids, and networks of pipes | BSD-3-Clause | Compare; a tool beside it |
| OpenDSS: distribution of power | BSD, by its record | Compare |
| FMI, the interface of exported models | BSD-2-Clause for the code | The way to run somebody's plant model |
| OpenFOAM, waLBerla: air flow | GPL-3.0 | A program beside it, whose result is a file |
| OpenLB: air flow | GPL-2.0 | The same |

- **None is written in Go**, so none goes into the program as it is. What can go in is a
  ported part or data, and that comes under BSD, MIT or Apache-2.0. Apache-2.0 takes in all three with a line in NOTICE.
- **Air flow programs are under the GPL.** Taken into updraft they would put parliament's program, which embeds it, under the GPL
  too. So they stay programs of their own: one makes the matrix of a room once, and updraft reads the file.
- **Apache-2.0 has a grant of patents.** The grant is from those who contribute, and is no shield against others.
- Not settled: the licence of the fast fluid dynamics code within the Buildings Library, of EnergyPlus, TESPy, 3D-ICE and
  GridLAB-D. We did not find their own words. To be read before anything of them is used.

## 10. Sources
What we read of each is in brackets.
1. Trcka, Hensen, Wetter, *Co-simulation of innovative integrated HVAC systems in buildings*, 2009, doi:10.1080/19401490903051959,
   and *Co-simulation for performance prediction*, 2010 (comparison of strategies, conclusions).
2. Brewer and others, *A digital twin framework for liquid-cooled supercomputers*, arXiv 2410.05133 (its loop).
3. Wu and others, *Dynamo*, ISCA 2016, doi:10.1109/isca.2016.48 (section II, and figure 3 by its drawn lines).
4. Sun, Stolf, Pierson, *Spatio-temporal thermal-aware scheduling*, 2017, doi:10.1016/j.future.2017.02.005 (equations 2 to 4).
5. Lienhard V and Lienhard IV, *A Heat Transfer Textbook*, 6th edition, ahtt.mit.edu (section 3.3).
6. Sun and others, *Energy-efficient and thermal-aware resource management*, arXiv 1410.3104 (equations 3 and 4). The matrix is
   after Tang and others, doi:10.1109/tpds.2008.111, not read.
7. Nishiguchi, arXiv 2109.10426 (introduction). It credits the critical delay to its reference 39, not read.
8. Zhang and others, *Flex*, ISCA 2021, doi:10.1109/isca52012.2021.00033 (UPS tolerance).
9. Lin, Zhang, VanGilder, Schneider Electric white paper 179 on cooling outages (example 1 and figure 1, in a trade site's copy).
10. Puvvadi and others, *Flow disruptions and mitigation in virtualized water-cooled data centers*, 2019,
    doi:10.1109/indin41052.2019.8972096 (section III).
11. Borghesi and others, *M100 ExaData*, 2023, doi:10.1038/s41597-023-02174-3, and zenodo.org/records/7589131 (summary, licence).

Not read, and wanted: Erden's thesis on the transient response of air-cooled data centers (Syracuse, 2013), said to have more
measured servers; IEC 60255-149 on thermal relays; UL 489, which is sold.
