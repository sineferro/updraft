<!-- Generated from the code by make reference. Do not edit. -->

# The plant file

What a plant is, in YAML, for `updraft check`, `updraft rest` and `updraft run`.
It begins with `apiVersion: updraft/v1` and
`kind: Plant`. [examples/hall.yaml](../../examples/hall.yaml) has one of nearly everything that has to
do with heat, [examples/power.yaml](../../examples/power.yaml) what caps, bridges and swings,
[examples/chain.yaml](../../examples/chain.yaml) chillers, loops that cool loops, and probes,
[examples/generator.yaml](../../examples/generator.yaml) a generator and a transfer switch,
[examples/pdus.yaml](../../examples/pdus.yaml) PDUs, and [the guide](../guide.md)
says how to begin. A program can build the same as a `plant.Plant`.

Kinds hold numbers, and places name a kind. A name may hold one range: `r{1..20}` stands for r1 to r20, all alike.
In what such an entry says, `{}` is the number of the one in question: `r{1..20}` may hang on
the feed `whip-{}`. For a device in a rack it is the number of the rack. A name holds no blank and no slash.

A number that is left out is 0, or refused, or filled in. `updraft check` lists what was filled in:
all of it is invented.

## The file

| Key | Value | |
|---|---|---|
| `step` | number | The longest step in seconds, 0.001 to 3600. 1 if it is left out. Longer ones take less work and are coarser: breakers, batteries and caps still act at their instants, and temperatures lag. A coolant loop has its plant step at least each time that an eighth of its volume has gone round. |
| `kinds` | object | The numbers of what the others name. |
| `kinds.breakers` | object | Trip curves. |
| `kinds.pdus` | object | Outlets, and the breakers before them. |
| `kinds.devices` | object | What draws power and gives off heat. |
| `kinds.racks` | object | How racks are built. |
| `kinds.doors` | object | Cooled doors at the back of racks. |
| `kinds.aisles` | object | How the space between two rows is closed off. |
| `kinds.airHandlers` | object | What cools the air of a room. |
| `kinds.loops` | object | Pumps, coolant and exchanger of a loop. |
| `kinds.ups` | object | Batteries that go on once a feed is lost. |
| `kinds.capping` | object | When a program caps devices and lets them go, and how long that takes. |
| `feeds` | object | By name, what carries power. |
| `pdus` | object | By name, the PDUs. A cord of a device, a pump and a chiller are plugged into one by naming it in place of a feed: each then gets an outlet that is free, from the bank with the most free ones. `r1-a/5` is one outlet of r1-a. An air handler, a door, another feed and another PDU have to name one so. |
| `rooms` | object | By name, the rooms with their aisles and air handlers. |
| `racks` | object | By name, the racks with their doors and devices. |
| `devices` | object | By name, the devices that stand in no rack. |
| `loops` | object | By name, the loops of coolant. |
| `probes` | object | By name, the probes that read a temperature somewhere, as those that are plugged into a PDU. |
| `capping` | object | By name, the programs that hold a group of devices under a limit by capping them. |
| `jobs` | object | By name, the jobs whose load goes up and down on many devices at once. |
| `pods` | object | By name, the pods that may be worked out in processes of their own. They change nothing in a plant that is worked out whole. |

## Where numbers come from

Every kind has these, and so have feeds, rooms, programs that cap, and jobs.

| Key | Value | |
|---|---|---|
| `from` | text | Where the numbers beside it and below it come from: `measured`, `data-sheet`, `published`, `fitted`, `read-off-a-figure` or `invented`. |
| `except` | object | The same for single ones, by their key, as `stores`, or by the end of their place, as `parts/gpu{1..8}/stores`. |

## A kind of breaker

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `points` | list of list of number | Pairs of a load, as a part of the rating, and the seconds after which it opens the breaker. |
| `testedFrom` | list of number | The least and the most steady load before the maker's tests, as parts of the rating. `[0, 1]` if it is left out. |
| `runsOn` | text | Which of the two readings of the curve opens it, `early` or `late`. Early if it is left out. |

## A kind of device

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `outside` | true or false | Whoever steps the plant says what the device draws and gives off. It then has no parts, fans, supplies or streams here. |
| `cords` | number | How many feeds it hangs on, if it is outside. Else its supplies say it. 1 if it is left out. |
| `circuits` | number | How many loops it hangs on, if it is outside. Else its streams say it. |
| `parts` | object | By name, what draws power and warms. |
| `fans` | object | By name, what moves its air and its coolant. |
| `supplies` | object | By name, what turns the power of a feed into that of the parts. If there is none it draws from one feed without loss. |
| `shares` | list of number | What each cord gives while all work, in any unit. By the ratings of the supplies if it is left out. |
| `air` | list | The streams of air through it, side by side. |
| `air[].flow` | number | With all its fans at full speed and nothing in the way: m3/s of air, l/min of coolant. |
| `air[].passes` | number | l/min that a circuit of coolant lets pass at 1 kPa. |
| `air[].stages` | list | What it passes, from the inlet to the outlet. |
| `air[].stages[].past` | list of text | The names of fans, parts and supplies. Each may hold a range. |
| `air[].stages[].share` | object | By name, the part of the stream that passes a part. Evenly if it is left out. |
| `air[].stages[].behind` | object | By name, the fans that a part gets its flow from first. All if it is left out. |
| `air[].stages[].mixes` | number | How far all of it mixes before the next stage: 0 for a duct, 1 for all. |
| `air[].exponent` | number | That of the flow in what a part passes to it, 0 to 1. 0.33 for air and 0 for coolant if it is left out. |
| `air[].walls` | number | How far a part lives by the fans that it is `behind`, 0 to 1. 0.7 if it is left out. |
| `air[].chassis` | number | The part of the pressure of its fans that the rest of the stream takes, 0 to 1. 0.4 if it is left out. |
| `air[].hole` | number | What flows back through a fan that is out, as a part of what a fan gives. 0.5 if it is left out. |
| `coolant` | list | Its circuits of coolant. |
| `coolant[].flow` | number | With all its fans at full speed and nothing in the way: m3/s of air, l/min of coolant. |
| `coolant[].passes` | number | l/min that a circuit of coolant lets pass at 1 kPa. |
| `coolant[].stages` | list | What it passes, from the inlet to the outlet. |
| `coolant[].stages[].past` | list of text | The names of fans, parts and supplies. Each may hold a range. |
| `coolant[].stages[].share` | object | By name, the part of the stream that passes a part. Evenly if it is left out. |
| `coolant[].stages[].behind` | object | By name, the fans that a part gets its flow from first. All if it is left out. |
| `coolant[].stages[].mixes` | number | How far all of it mixes before the next stage: 0 for a duct, 1 for all. |
| `coolant[].exponent` | number | That of the flow in what a part passes to it, 0 to 1. 0.33 for air and 0 for coolant if it is left out. |
| `coolant[].walls` | number | How far a part lives by the fans that it is `behind`, 0 to 1. 0.7 if it is left out. |
| `coolant[].chassis` | number | The part of the pressure of its fans that the rest of the stream takes, 0 to 1. 0.4 if it is left out. |
| `coolant[].hole` | number | What flows back through a fan that is out, as a part of what a fan gives. 0.5 if it is left out. |
| `flow` | number | m3/s of air at full speed with nothing in the way. Only of a device that is outside: else its streams say it. |
| `stops` | number | Pa against it that stop that flow at full speed. Any device needs it that has air and stands in a rack. |
| `intake` | object | The air that comes from its cold side, where that is less than all. All of it if it is left out. |
| `intake.flow` | number | m3/s at full speed with nothing in the way. |
| `intake.stops` | number | Pa that stop it. |
| `line` | number | How straight the flow falls with the pressure, 0 to 0.95. 0.6 if it is left out. |
| `misreads` | number | How far the sensor at its inlet is wrong once the pressure stops the flow, 0 to 1. 0 if it is left out. |
| `units` | number | How many rack units it takes, up to 100. 1 if it is left out. |
| `inletLimit` | number | C at the inlet above which a run says so. Nothing else follows from it. None if it is left out. |

## A part of a device

| Key | Value | |
|---|---|---|
| `idle` | number | W without a load. |
| `busy` | number | W with all of its load at its full clock. |
| `clockExponent` | number | The exponent of the clock in what it draws, 1 to 3. 2 if it is left out. |
| `leaks` | number | W more for each degree above `leaksFrom`. |
| `leaksFrom` | number | C. |
| `lowest` | number | W that no cap takes it below. |
| `stores` | number | J/K. If it is left out the part warms nothing but the air around the device, at once. |
| `within` | number | K/W from its sensor to its body. |
| `passes` | number | W/K to the stream that it stands in, at the full flow of its place. |
| `toAir` | number | W/K to the air around the device, at any flow. |
| `limit` | number | C of its sensor above which a run says so. Nothing else follows from it. None if it is left out. |

## A fan of a device

| Key | Value | |
|---|---|---|
| `still` | number | W while it is on, at any speed. |
| `turning` | number | W more at full speed. |
| `supply` | text | The supply that it is in. It stands while that has failed or has no feed, and turns on if a limit took that off. None if it is left out. |

## A supply of a device

| Key | Value | |
|---|---|---|
| `cord` | number | The cord that it is on, from 1. 1 if it is left out. |
| `rated` | number | W that it can give. |
| `efficiency` | list of list of number | Three or more pairs of a load, as a part of that, and the efficiency there, 0 to 1. No loss if it is left out. |
| `loss` | list of number | In place of `efficiency`, what it loses as a part of what it can give: at no load, and by the load and by its square. |
| `limits` | list of list of number | Pairs of a load, as a part of what it can give, and seconds: it goes off once its mean load over so many seconds is above that. Its load goes to the others. It never does if they are left out. |
| `retries` | number | How often it comes on again by itself, -1 for always. It stays off if it is left out. |
| `retryAfter` | number | s that it is off before that. |
| `forgets` | number | s on without a break after which its retries are counted anew. Never if it is left out. |
| `holdUp` | number | s that it goes on without its feed at all of what it can give, and longer with less. 0 if it is left out. |
| `stores` | number | J/K, as of a part. |
| `within` | number | K/W, as of a part. |
| `passes` | number | W/K, as of a part. |
| `toAir` | number | W/K, as of a part. |

## A kind of rack

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `leak` | number | m3/s of air past its devices at 1 Pa. 0.016 if it is left out, as of a rack with foam strips. |
| `gap` | number | m3/s through the place of a device that is out, at 1 Pa. |
| `hotShare` | number | The part of what its devices breathe that comes round or over the row from the hot side, 0 to 1, while no aisle beside it is contained. 0.2 if it is left out. |
| `byMix` | true or false | That part grows as less air is supplied. Else it stays. It needs a cold aisle that gets its air from a floor. |
| `manifold` | object | What its pipes cost the coolant of its devices. Nothing if it is left out. |
| `manifold.flow` | number | l/min. |
| `manifold.drop` | number | kPa at that flow. |

## A kind of door

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `coil` | object | Its coil. |
| `coil.ua` | number | W/K at the two flows, or `watts` and `difference` in its place. |
| `coil.watts` | number | W at the two flows. |
| `coil.difference` | number | K between what comes in on the two sides, for those watts. |
| `coil.flow` | number | Of what is cooled: m3/s of air, l/min of coolant. |
| `coil.water` | number | l/min of water. |
| `coil.exponent` | number | The exponent of the flow on the side of what is cooled, 0 to 1. 0.7 if it is left out. |
| `coil.waterExponent` | number | The same of the water. 0.7 if it is left out. |
| `coil.waterPart` | number | The part of its resistance that is on the side of the water, 0 to 1. 0.5 if it is left out. |
| `stores` | number | J/K of its metal and the water in it. |
| `drag` | list of number | What it costs the air, Pa at a flow V in m3/s: the first times V and the second times V squared. |
| `bypass` | number | The part of the air that passes beside the coil, 0 to 1. |
| `push` | number | Pa that its fans add at full speed. 0 for a passive door. |
| `fans` | number | W that they draw at full speed. |
| `passes` | number | l/min of water that it lets pass at 1 kPa. |

## A kind of aisle

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `leak` | number | m3/s through its gaps to the room at 1 Pa, while it is contained. |
| `opening` | number | m3/s through its tiles from the floor, or its grilles to the ceiling, at 1 Pa. |

## A kind of air handler

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `flow` | number | m3/s at full speed. |
| `standing` | number | m3/s that pass it at 1 Pa while it stands. 0 if it has a damper. |
| `fan` | number | W that its fan draws at full speed, and warms the air by. |
| `coil` | object | Its coil. |
| `coil.ua` | number | W/K at the two flows, or `watts` and `difference` in its place. |
| `coil.watts` | number | W at the two flows. |
| `coil.difference` | number | K between what comes in on the two sides, for those watts. |
| `coil.flow` | number | Of what is cooled: m3/s of air, l/min of coolant. |
| `coil.water` | number | l/min of water. |
| `coil.exponent` | number | The exponent of the flow on the side of what is cooled, 0 to 1. 0.7 if it is left out. |
| `coil.waterExponent` | number | The same of the water. 0.7 if it is left out. |
| `coil.waterPart` | number | The part of its resistance that is on the side of the water, 0 to 1. 0.5 if it is left out. |
| `passes` | number | l/min of water that it lets pass at 1 kPa, if it hangs on a loop. |

## A kind of loop

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `coolant` | text | `water`, or `pg25` for water with a quarter of propylene glycol. |
| `volume` | number | l. |
| `exponent` | number | The exponent of the flow in the drop of every way, 1 to 2. 1.7 if it is left out. |
| `pumps` | number | How many pumps it has. |
| `inSeries` | true or false | They are in a row, and not side by side. |
| `pump` | object | One pump at full speed. |
| `pump.head` | number | kPa without a flow. |
| `pump.falls` | number | kPa less at the flow `at`. |
| `pump.at` | number | l/min. |
| `pump.watts` | number | W that it draws at full speed. |
| `unit` | object | The way through exchanger and filter, before the place where a pressure is held. It costs nothing if it is left out. |
| `unit.flow` | number | l/min. |
| `unit.drop` | number | kPa at that flow. |
| `common` | object | The way beyond it that all branches share. It costs nothing if it is left out. |
| `common.flow` | number | l/min. |
| `common.drop` | number | kPa at that flow. |
| `exchanger` | object | What passes the heat to the water of the facility, or to the loop that cools it. |
| `exchanger.ua` | number | W/K at the two flows, or `watts` and `difference` in its place. |
| `exchanger.watts` | number | W at the two flows. |
| `exchanger.difference` | number | K between what comes in on the two sides, for those watts. |
| `exchanger.flow` | number | Of what is cooled: m3/s of air, l/min of coolant. |
| `exchanger.water` | number | l/min of water. |
| `exchanger.exponent` | number | The exponent of the flow on the side of what is cooled, 0 to 1. 0.7 if it is left out. |
| `exchanger.waterExponent` | number | The same of the water. 0.7 if it is left out. |
| `exchanger.waterPart` | number | The part of its resistance that is on the side of the water, 0 to 1. 0.5 if it is left out. |
| `passes` | number | l/min of coolant that the far side of the exchanger lets pass at 1 kPa, if another loop cools it. |
| `chillers` | object | What cools it in place of an exchanger. It has the one or the other. |
| `chillers.number` | number | How many there are. |
| `chillers.watts` | number | W of heat that each takes out at most. |
| `chillers.cop` | number | W of heat for each W that it draws, at any load. |
| `chillers.restart` | number | s from the return of its power, however short it was away, until it cools again. It has to be said, as all hangs on it. |

## A kind of UPS

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `rated` | number | W that it can give. |
| `efficiency` | list of list of number | Three or more pairs of a load, as a part of that, and the efficiency there, 0 to 1, while its feed has power. No loss if it is left out. |
| `runtimes` | list of list of number | Pairs of a load and the seconds that a full battery lasts at it. Two or more are fitted. One is enough with `exponent`. |
| `exponent` | number | By which power of the load a battery with one runtime lasts shorter, 1 to 2. 1.24 if it is left out. |
| `transfer` | number | s that it gives nothing when it goes to its battery, and when it goes back. 0 if it is left out, as of one that always turns the power twice. |
| `charge` | object | How its battery is filled. |
| `charge.watts` | number | W that it draws for that at first, on top of its load. |
| `charge.seconds` | number | s that an empty battery would take at those watts. 1533 if it is left out. |
| `charge.knee` | number | The part that is still missing when it begins to draw less and less, above 0 and up to 1. 0.217 if it is left out. |
| `limits` | list of list of number | Pairs of a load and seconds, as of a supply, while its feed has power. What goes off so is dark until `ups/reset`. |
| `batteryLimits` | list of list of number | The same while it is on its battery. |

## A kind of program that caps

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `cut` | number | It caps the devices once the mean draw is above this. 0.97 if it is left out. |
| `target` | number | The draw that it caps them to. 0.95 if it is left out. |
| `release` | number | It lets them go in steps while the mean draw is below this. 0.9 if it is left out. |
| `window` | number | s that the mean is taken over. 7 if it is left out. |
| `delay` | number | s from a decision until the devices draw less: report, command and what a device takes to settle. It has to be said, as all hangs on it. |
| `hold` | number | s below `release` before a step up. 30 if it is left out. |
| `raise` | number | That step, as a part of the limit, less than `cut` less `release`. 0.05 if it is left out. |

## A feed

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `on` | text | The feed that it hangs on. The mains if it is left out. |
| `breaker` | text | The kind of its breaker. None if it is left out, and then it never opens. |
| `rating` | number | W, the load at which the curve of its breaker has 1. If it has three lines, that of all three together when they are alike: each may carry the current of a third, and the first that is too hot opens all. On one line or two it is the load itself. |
| `line` | text | The line that it is on, of those of the feed that it hangs on: `L1`, `L2` or `L3` for one and neutral, and `L1-L2`, `L2-L3` or `L3-L1` for two. If it is left out it has all that the other has, and what draws from three lines draws from each alike. |
| `loss` | object | What a transformer in it loses. Nothing if it is left out. |
| `loss.rated` | number | W that it can give. |
| `loss.efficiency` | list of list of number | Three or more pairs of a load, as a part of that, and the efficiency there, 0 to 1. |
| `ups` | text | The kind of UPS that it is. What hangs on it goes on for a while once the feed that it is `on` has no power. It has neither a breaker nor a loss: they go to the feed before it, to those behind it, and into its kind. None if it is left out. |
| `transfer` | object | It is behind a transfer switch, which turns it to another feed once the one that it is `on` is dark. None if it is left out. |
| `transfer.other` | text | The feed that it turns to, as that of a generator or of a second utility. |
| `transfer.waits` | number | s that the first feed has to be dark until it calls for the generator behind the other. It turns once the other has power. |
| `transfer.gap` | number | s that it gives nothing when it turns, and when it turns back. 0 for one that never lets go of both. |
| `transfer.returns` | number | s that the first feed has to have power again until it turns back. It does so at once if the other is dark. |
| `generator` | object | It is a generator, or a set of them. It hangs `on` nothing, and runs while a transfer switch calls for it. |
| `generator.starts` | number | s from the call until it gives power, 1 or more. It has to be said. |

## A kind of PDU

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `breaker` | text | The kind of breaker that all of it is behind. None if it is left out. |
| `rating` | number | W, of that breaker. |
| `volts` | number | V between a line and neutral, for the amperes in its status. None are told if it is left out. A PDU that has them names its line, or its banks do, as amperes hang on that. |
| `outlets` | number | How many outlets it has, if they are in no banks. |
| `banks` | list | Its banks. Outlets are numbered from 1, bank by bank. |
| `banks[].breaker` | text | The kind of its breaker. None if it is left out. |
| `banks[].rating` | number | W, of its breaker. |
| `banks[].outlets` | number | How many it has. |
| `banks[].line` | text | The line of the PDU that it is on, as that of a feed. |

## A PDU

| Key | Value | |
|---|---|---|
| `kind` | text | Its kind. |
| `on` | text | The feed that it hangs on. The mains if it is left out. |
| `line` | text | The line of that feed that it is on, as that of a feed. |

## A room

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `volume` | number | m3 of the open room. |
| `structure` | object | What warms and cools with its air: racks, floor, coils. Nothing if it is left out. |
| `structure.stores` | number | J/K. |
| `structure.passes` | number | W/K from the air. |
| `floor` | object | The space that its air handlers blow into. The room if it is left out. |
| `floor.volume` | number | m3. |
| `floor.leak` | number | m3/s to the room at 1 Pa. |
| `ceiling` | object | The space that they draw from. The room if it is left out. |
| `ceiling.volume` | number | m3. |
| `ceiling.leak` | number | m3/s to the room at 1 Pa. |
| `push` | number | The most Pa that they hold between such a space and the room. |
| `dewPoint` | number | C below which water forms on what is cold. Loops keep 2 K above that of the rooms that they serve. 10 if it is left out. |
| `aisles` | object | By name, the spaces between rows. |
| `airHandlers` | object | By name. |

## An aisle

| Key | Value | |
|---|---|---|
| `kind` | text | The kind of what closes it off. No gaps, tiles or grilles if it is left out. |
| `side` | text | `cold` if devices breathe from it, `hot` if they blow into it. |
| `contained` | true or false | It is closed off from the room. |
| `volume` | number | m3. |

## An air handler

| Key | Value | |
|---|---|---|
| `kind` | text | Its kind. |
| `set` | number | C that it gives its air, if it can. |
| `speed` | number | Of its fan, 0 to 1. 1 if it is left out. |
| `feed` | text | The feed of its fan. The mains if it is left out. |
| `loop` | text | The loop whose coolant comes to its coil. |
| `water` | object | The water that comes to its coil, if it hangs on no loop. |
| `water.temperature` | number | C. |
| `water.flow` | number | l/min. |

## A rack

| Key | Value | |
|---|---|---|
| `kind` | text | Its kind. All numbers of a kind are filled in if it is left out. |
| `room` | text | The room that it stands in. |
| `cold` | text | The aisle that its devices breathe from. The open room if it is left out. |
| `hot` | text | The aisle that they blow into. The open room if it is left out. |
| `door` | text | It has a cooled door, of this kind. None if it is left out. |
| `doorLoop` | text | The loop that feeds the door. |
| `doorWater` | object | The water that comes to the door, if it hangs on no loop. |
| `doorWater.temperature` | number | C. |
| `doorWater.flow` | number | l/min. |
| `doorFeed` | text | The feed of the fans of the door. The mains if it is left out. |
| `devices` | object | By name, what stands in it. The device n1 of the rack r1 is r1/n1. |

## A device

| Key | Value | |
|---|---|---|
| `kind` | text | Its kind. |
| `room` | text | The room that a device without a rack stands in. If it is left out it has air of its own, of the temperature `air`. |
| `air` | number | C, for a device in no room. 22 if it is left out. |
| `feeds` | list of text | The feeds that it hangs on, by cord. |
| `loops` | list of text | The loops that it hangs on, by circuit. |
| `load` | number | Of each part, 0 to 1. 1 if it is left out. |
| `loads` | object | By name of a part, where that differs. W for a part with an `idle` of 0 and a `busy` of 1. |
| `speed` | number | Of its fans, 0 to 1. 1 if it is left out. No fan here follows a temperature. |
| `ru` | number | The lowest rack unit that it takes, from 1 at the bottom. Each next one of a range stands on the one before. Only a probe behind the rack asks for it. |
| `aside` | true or false | It stands in its rack, but breathes from the open room and blows into it, as what faces the other way than the rest. |

## A loop

| Key | Value | |
|---|---|---|
| `kind` | text | Its kind. |
| `water` | object | The water of the facility that comes to its exchanger, if neither another loop nor chillers cool it. |
| `water.temperature` | number | C. |
| `water.flow` | number | l/min. |
| `loop` | text | The loop that cools it: that one's coolant comes to its exchanger in place of the water. |
| `set` | number | C that it gives its coolant, if it can. |
| `hold` | text | What the pumps hold: `speed` as a part of the full one, `pressure` in kPa or `flow` in l/min. The speed if it is left out. |
| `held` | number | How much of that. The full speed if it is left out. |
| `running` | number | How many pumps are to run. The others wait, and take over from one that stands or has no power. All if it is left out. |
| `feeds` | list of text | The feed of each pump. The mains if it is left out. |
| `from` | list of text | The devices that its pumps stand in, as `rack/name`. An outlet that one of them is plugged into serves its pumps too. |
| `chillerFeeds` | list of text | The feed of each chiller. The mains if it is left out. |

## Chillers

| Key | Value | |
|---|---|---|
| `number` | number | How many there are. |
| `watts` | number | W of heat that each takes out at most. |
| `cop` | number | W of heat for each W that it draws, at any load. |
| `restart` | number | s from the return of its power, however short it was away, until it cools again. It has to be said, as all hangs on it. |

## A probe

It reads one temperature, and changes nothing.

| Key | Value | |
|---|---|---|
| `rack` | text | The rack that it hangs at. |
| `ru` | number | The rack unit at whose middle it hangs, from 1 at the bottom. Behind a rack it reads what the device there blows out. If it is left out it reads the mean of the rack. |
| `offset` | list of number | m from there: to the right as one looks at the front of the rack, away from the rack, and up. Up is what may bring it to another device. The others change nothing, as there is one temperature in front of a rack and one for an aisle. |
| `room` | text | The open room that it is in. |
| `aisle` | text | The aisle, as `hall/c1`. |
| `airHandler` | text | The air handler, as `hall/crah1`. |
| `loop` | text | The loop. |
| `side` | text | Of a rack: `front`, `rear`, or `door` for behind its cooled door. Of a room: `floor` or `ceiling` for a plenum, or nothing. Of an air handler or a loop: `supply` or `return`. |
| `feed` | text | The feed without which it reads nothing, as that of the PDU that it is plugged into. It draws nothing itself. The mains if it is left out. |
| `lag` | number | s by which it trails what is around it: after that time it has gone 63 % of the way. None if it is left out. |
| `error` | number | K that it reads too much, or too little below 0. |

## A program that caps

It also has the keys of [where numbers come from](#where-numbers-come-from).

It watches one feed or a group of devices, and says to each device how much it may draw. All give the same
part of what they have to give.

| Key | Value | |
|---|---|---|
| `kind` | text | Its kind. |
| `feed` | text | The feed whose draw it holds, with all that hangs on it. If it is left out it holds what the devices of the group draw. |
| `limit` | number | W. The rating of the breaker of that feed if it is left out. |
| `of` | list of text | The devices that it caps: racks for all in them, as `r{1..4}`, or devices, as `r1/n{1..8}`. All that hang on the feed if it is left out. |
| `floor` | number | W below which no device of it is capped, at the cords that the limit is of. If it is left out, what one draws with its parts as low as they go, or 0 for one that is outside. |
| `most` | number | W that a device draws at most, for those that are outside. It has to be said if there is one. Of the others it is what they draw with all of their load. |

## A job

It also has the keys of [where numbers come from](#where-numbers-come-from).

| Key | Value | |
|---|---|---|
| `of` | list of text | The devices that it runs on, as `r1/n{1..8}`, or parts of them, as `r1/n1/gpu{1..4}`. A device has one job at most. |
| `high` | number | The load while it is high, as that of a device. Of a device that is outside: a part of its draw, in proportion to `low`. |
| `low` | number | The load while it is low. |
| `period` | number | s from one high to the next. If that is no longer than `step`, all goes by the mean, and breakers by the mean square. |
| `share` | number | The part of the period that is high, 0.01 to 0.99. 0.5 if it is left out. |
