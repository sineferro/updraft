# Stand-ins

Nothing in updraft has been compared with a real room or device by us. Where the real thing does more than the model, or nobody
has shown what it does, updraft assumes something. This page lists that for what is built. The equations of
[power](math/power.md), [caps, limits and batteries](math/limits.md), [the heat inside a device](math/inside.md),
[rooms](math/room.md) and [loops](math/loop.md) have what others measured, and how far off it is.

| Question | What updraft does |
|---|---|
| From what load a trip curve was tested | Two readings, `Early` and `Late`, and both are told. A real breaker may open before the one or after the other |
| What a breaker is | One heated body. No magnetic part that opens at once, no electronic trip, no spread between units of a kind |
| What heats a breaker | Watts as a part of its rating, or of each line the current, if some feed names a line. The power factor is 1 |
| What a load on lines is | Steady voltages 120 degrees apart. No harmonics, and nothing is told of the neutral |
| What a transformer does to lines | It passes them on. Before one between a delta and a star the worst line has 0.58 of what is said for loads on one line, and 1.15 times that for loads between two: its breaker then opens too late here, or never |
| How a breaker warms if its lines are not alike | Each pole alone, by the curve of all. A real one with cold poles beside a hot one may open later |
| What a feed loses if its lines are not alike | As if they were, by the sum of the watts |
| What a UPS does to lines | It draws from all three alike, whatever is on those that it makes |
| By what programs cap | The watts of all lines together. A line can so open a breaker that is below its cap |
| How well one body has to fit a curve | It misses the worst point by a factor of at most 2, or the curve is refused. Invented |
| What a feed or a supply does above its rating | It goes on. Only a breaker opens, and what has `limits` |
| When something goes dark | At the end of the step in which its breaker opens. A step can be cut at that instant |
| How supplies share | At once, by their ratings and the shares of the feeds. None drifts |
| What a supply loses with nearly no load | What the curve says that was fitted above a tenth of the load, which is too much |
| How a cap acts | At once, on the clock, and as exactly as it is set |
| How the draw follows the clock | By a power of 2, unless a part has its own exponent. 1.5 to 2.5 follow from two sources, by the work |
| Leakage | None, unless a part has a number for it. Then a straight line |
| What a load does within a step | It is steady, or a swing whose amplitude and variance are given. Two swings know nothing of each other. No measurement of a feed that is fast enough to check this was found |
| How many temperatures a part has | One, and a sensor above it by its watts. With `die` two, the die and its sink, and what a die stores is invented: no test of a real chip gives it |
| What a plate or a heat sink gives to the air with no flow | One number, `ToAir`, to the air around the device and not to the air inside it. Known for one processor, and invented for all else |
| How the exchange with the air follows the flow | By a power of 0.33. The tables of makers do not tell 0.33 from 0.8 |
| How the exchange with a coolant follows the flow | Not at all, unless a stream has an exponent. Below 1 l/min that is off by up to 18 % |
| How air mixes on its way through a device | By one number between two stages, from 0 to 1. Nobody has published one |
| How much air passes the parts | What `Share` says. Without it all of it does, and rear parts get too little of the front ones' heat |
| Which parts lose their air with a fan | Those that the machine says are behind it, by `Walls`. Invented, and results behind a dead fan hang on it |
| Where the air of a dead fan goes | Past the parts. No other part gains or loses any, though both were seen |
| What a stopped fan lets through | `Hole` and `Chassis`, both invented. Where a file leaves out `walls`, `chassis` or `hole` they are 0: no part is behind one fan alone, and one that is out takes its share of the air and no more |
| Where the air is that no pressure is known to stop | A device without `stops` takes that of the open room, and not of its aisle. `updraft check` and the answer to a load name it |
| What moves heat where air hardly does | Nothing. Below 1 % of the full flow exhaust stays on the hot side, and a device stands in the air of its cold side. Invented |
| How an open aisle that nothing passes changes its air | With the room, in 10 minutes. Invented |
| When a fan inside a supply turns | While that is plugged in and works. An overload that takes the supply off leaves it on. So a specification asks for: Open Rack V3 HPR V2 12kW PSU, revision 1.0.0, source 5 of [limits](math/limits.md), page 33. That it stands without the feed is our reading: another may live off the other supplies |
| What a valve in a loose circuit does | Without a `Chassis` for that stream it has nothing to work against, and lets all through at 1 % open |
| How streams of one device share the air that a room gives it | By one pressure on all. None flows against the others |
| How fast a fan turns that nothing sets | By its curve: by the file's, else 0.2 of full speed at an inlet of 23 C to 0.7 at 41, and for each part with a body 0.2 at 35 K below its limit, or 85 C, to full at it. It goes up by 0.02 of full speed a second and down by 0.005. The default line, 0.2 of full speed at 23 C to 0.7 at 41, and the default `rises` and `falls` are invented, and so are the part lines. `updraft check` names each default curve |
| What a device may draw at most and at least, for a program that caps | With its fans at full speed, also where their curves would have them slower |
| When a flow stops | At once with its fans or pumps, though pumps were seen to take 10 to 20 s. Below 1 cm3/s or so of air there is none |
| What a part does in a flow that runs backwards | The same as in one that runs forwards |
| How dense the air is | 1206 J/(m3 K) always. No height above the sea, no humidity |
| What the parts of a later stage are told within a step | The mean over the step of what the earlier ones give |
| How far leakage goes | Up to 150 C. Then it stops growing, and the result is marked as out of range |
| What a sensor at the inlet reads | More than the truth by a straight line in the pressure, if a machine has a number for it. Invented |
| What a generator gives | All that is asked for from one instant to the next, for ever, until its breaker opens. No fuel, no dip |
| When a transfer switch turns, and for how long it gives nothing | What the file says, each time the same |
| When a program sheds load for a generator | Never by itself. A scenario does it |
| Which line an outlet of a PDU is on | That of its bank, or of its PDU. If neither names one, it draws from three alike |
| What a PDU draws itself | Nothing. Nor does an outlet take time to switch, or to come back after a loss |
| Which outlet a cord gets that names none | A free one of the bank that has the most, in the order of the devices |
| What a machine that is off does with a fan inside a supply | It stands, though the supply is plugged in |
| The valve on the far side of an exchanger | It passes what holds the set point, at once. The return that is told is of all the water that comes, mixed |
| What a chiller does | All that it can or what is asked for, at one COP. It stops from one instant to the next, and comes up in a straight line by its `ramp`, 180 s where a file says none. Invented |
| What it rejects its heat to | Nothing that is told. Neither weather nor a tower changes what it does |
| How long a chiller takes to start again | What the file says, each time the same, also after a gap of milliseconds |
| How warm it is by height in front of a rack | One temperature for each layer of air of the hall. A probe can have an `error` for it |
| What a probe behind a rack reads | What the device at its height blows out, or the layer there, or the mean of the rack without a unit |
| What a loop that caps devices knows | Exact means, at every instant. No reading is lost, late by itself, or wrong |
| How long a cap takes | One time, the same for all devices and each time |
| Whom a loop caps | All by their weights at once, and no group before another. Two loops know nothing of each other |
| When a loop lets go, and by how much | After a time and in steps that are told. Both are invented wherever they are not somebody's own |
| How a controller takes the mean for a limit with a time | Over the last seconds, and exactly. Makers do not say how. After a retry it begins from 0 |
| What a UPS does over its limit | It is dark. No bypass |
| How a battery adds up a load that changes | Each moment uses the part that a steady load would. No age, no cold, no rest, no loss without a load |
| How long a short outage is charged | In proportion to it, which is too short: 10 min after a tenth was used, a third of the measured draw is there |
| What a gap leaves in a supply | All of its hold-up, for the next gap too |
| When supplies go off that are nearly alike | Within a millisecond of each other at once, with the last of them |
| What the limit of a supply or a UPS sees of a job with short waves | The mean, and not the tops. A breaker gets the mean square |
| What a device loses while its load swings within a step | What it loses at the mean |
| What a UPS does to a swing | It passes it on while its feed has power, and smooths nothing |
| How the draw of a device that is outside goes with a job | All of it goes up and down, in proportion to `high` and `low`. What is told is its mean |
| Whom a program in a plant caps, and how far | All of its group, by the same part of what lies between the least and the most that each may draw |
| Where in an aisle, the open room or the back of a rack it is hot | One temperature for each layer of each, or for the whole in a hall of one layer |
| How high a rack is that says nothing of it | 42 units |
| Where an air handler draws and blows | Where its kind says. Else at 2000 mm and at 300 mm, both invented. One layer each |
| How much of what a device sheds past its stream the one right above takes in | The `stack` of the hall, 0.5 where its file leaves it out, which is invented. A plant without a roost has 0. Below 10 % of its full air, invented too, the upper one takes less of it, with its flow |
| What a device that has several layers blows out | All of it alike: it mixes what it takes in |
| How air moves up and down behind the machines of a rack | Only what one height gets too much goes to the next. One push for the whole back. A height that nothing comes to has the air of the hot side there |
| What moves air up and down an aisle or the room | What comes in and goes out at each height, and no buoyancy. Still air evens out by a constant of 10 minutes, invented |
| Cold air that goes over the top of an aisle with too much supply | It goes into the top layer of the room, and does not sink there |
| Where heat goes that no stream carries, as what a device sheds | Into the top layer of the open room, whatever the height of the device, but for what goes into the device right above. Else it would stay where no air passes, as nothing here is buoyant |
| Heat that a pod of a hall still owes, or gave too much | It goes into all layers of the room alike, whichever layer it was of |
| How the share of hot air in an open row goes with the supply | It stays, or the share of the mix does, by a switch. Nobody measured it |
| What a door's fans push | What the drop of the door at its rated flow is, unless somebody has their curve |
| What air handlers do against a pressure | They move a fixed flow up to a pressure, and share a plenum evenly |
| The coil of an air handler that stores heat | One temperature for its metal and water. Its valve acts at once, and is shut while no air goes forward |
| How the fan of an air handler runs up and down | In a straight line, by the `ramp` that it has, 30 s where a file says none. Invented. Switched off or without its feed it draws nothing while it runs out. It draws by the speed that it had at the end of the step before |
| How much the coil of an air handler stores | What its file says, else 60 s of the UA of its coil. Invented: metal goes by the size of a coil, and where both sides of it resist alike this is 15 s of what each passes. Say `stores` for a coil that you know |
| A closed aisle without supply | No answer. It is marked as out of range when less than half of what the machines move comes from anything but their own racks, and no temperature above 100 C or below -40 C is told. The half is ours |
| When a containment gives way | At the pressure that its file says, all of it at once, as if it were opened. Nobody measured what a panel bears. Without one no breach is worked out |
| What stores heat in a hall | Two bodies of one temperature each: one touches the open room, the other the air that units blow. Fitted in one laboratory, invented for any other hall |
| Warm air that rises, moisture | None. A coil is dry |
| Coolers that stand in a row of racks | None |
| How slots of a manifold differ | They do not |
| How coolant travels | Two mixed halves, there and back. Flow comes and goes at once |
| Heat of pumps, a bypass, the resistance of a pump that stands | None |
| How the two sides of an exchanger share its resistance | Half each, by the flow to the power of 0.7, unless given |
| When a device feels what a room, a loop or a feed does | One step later |
| What the far side of a door and of an air handler is | Water, also if it hangs on a loop of water with glycol |
| What cools a loop | Water of a given flow and temperature, another loop, or chillers with a fixed COP |
| What fans, pumps and air handlers do about heat | Nothing. They keep the speed that they were given |
| How a fan inside a device follows a curve | By its rate up and down, and it stays once it is within 0.02 of what the curve wants. Invented |
| What a machine does when it is too hot | Nothing. A limit that is passed is told |
| Where the losses of a feed go | Into no room |
| How long the controller of a PDU takes to start | No time: it answers as soon as it has power |
| The table by which a PDU answers SNMP, and its boots and engine ID | Invented, no maker's MIB. The ID is made of the PDU's name under 32473, and the boots of the computer's time |
| What a PDU tells by Redfish | Only what the plant and its kind say. A bank or PDU is `Critical` while its breaker is open, by our rule |
| What updraft fills in where a plant says nothing | One number for each key, by our choice, and `updraft check` lists it |
