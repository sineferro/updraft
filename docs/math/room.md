# Rooms, aisles and cooled doors: the equations, line by line

Each equation that the code has for the air of a hall, with its units, where it comes from, where it holds, and the function that
has it. What we worked out is marked **ours**. Where no test is named with such a number, nothing in this repository works it out
again. **Measured**, **simulated**, **stated** by a maker and **preprint** say what a source is. A number that nobody measured is
**invented**. Numbers in brackets are [sources](#sources). What the model assumes because nobody has shown it is in [the
stand-ins](../stand-ins.md), and [a guide](../containment-and-doors.md) shows what follows.

Temperatures are in C, differences in K, flows V in m3/s, pressures in Pa, heat in W. K = 1206 V is what a flow of air carries,
W/K. That holds at 20 C, and falls by 1 % for each 3 K. Moisture and the rise of warm air are left out.

A hall is a few **zones** of mixed air: the open room, each layer of each aisle, a floor that supplies and a ceiling that takes
back. Between
them air passes machines, gaps, tiles and doors. First all flows are settled, then all temperatures.

## Flows

Package `room`, file `room/flows.go`. A **push** is a pressure that helps the machines: that of a cold aisle or of the floor above
the room, that of a hot aisle or of the ceiling below it. So a hot aisle contained under a ceiling is the same equation as a cold
one over a floor, and a **chimney** is a contained hot aisle of one rack.

A push is what the equations use. What a plant tells is the **pressure against the open room**, above 0 where it is higher: of a
cold aisle and of the floor that is the push, and of a hot aisle and of the ceiling the push with the sign turned. So a closed hot
aisle whose units take less than the machines give is above 0, and a closed cold one that gets too little is below 0. The status
has `floorPressure` and `ceilingPressure` of a room with that plenum, `pressure` of each aisle, of a rack `drop`, the pressure of
its front less that of its back, and `leaks`, what passes it but not through its machines, from front to back. A device is told as
`backwards` where more than 1 % of its full air goes through it the other way. All are of whole aisles and plenums, and not by
layer.

### R1. A machine

The one curve of a device, [F3](inside.md), which package `edge` has:

    (1 - L) u |u| + L s u = s^2 + dp / p_s,   V = V_0 u

s is the speed of its fans, V_0 its flow with nothing in the way, p_s the pressure that stops it, L = 0.6. It serves machines that
are aided, stopped, blown through backwards, and dark ones: at s = 0 it leaks V_0 (dp / (0.4 p_s))^0.5.

### R2. A gap

    V = C sgn(dp) |dp|^0.5,   C = A (2 / (rho k))^0.5

`gap`. C in m3/s at 1 Pa is the leak of a rack or a containment, the gap of a machine that is out, a tile, a grille, or an air
handler that stands without a damper. A is an area in m2 and k its loss factor.

- **From:** the law of an orifice. It takes the flow to be turbulent, and gaps to be the same both ways.
- **Range:** compared from 1 to 30 Pa. Fits of a free power to [1] gave 0.51 to 0.68 (ours).
- **Numbers** for a rack 800 mm wide [1], measured, C ours: 0.043 as delivered, 0.016 with foam strips, 0.0047 sealed with care. A
  coil and filter with k = 144 on 1.445 m2 [7] leaks 0.156 while its fan stands.

### R3. A plenum and an aisle

    floor:    sum over running units of V_u = sum over aisles of V_a + C_floor (p) + sum over standing units of C_u (p + p_ceiling)
    aisle:    V_a = C_t (p - p_a),    V_a = sum over its racks of V_r (p_a) + C_a (p_a),    p_a = 0 while it is open

C (p) is R2 at the push p. `solver.plenums`, `takes`, `settle` and `aisle`. The ceiling is the same with its grilles. Running
units move a flow that no pressure changes, as far as they hold it (`UnitsPush`), and beyond that only what finds a way.

- **From:** what goes in comes out; ours, in the form of equation 1 of [2].
- **One root:** each branch lets more through the greater its push, so what leaves an aisle rises with p_a and what comes falls.
  In a row of nested searches each has one crossing, and halving finds it. If nothing can leave an aisle and nothing comes, any
  push would do, and it is that of its plenum.
- **It holds** for a push that is the same all along an aisle. [2] and [16] saw that it is not.
- **No aisle on either side of a rack may be contained together with the other**, so that each search has one unknown.

A containment that gives way is not part of these. Where a file says what an aisle holds, `plant` compares the size of
p - p_a with it at the end of a step, and from the next one on the aisle is open, which is p_a = 0. Ours.

### R4. A rack with a door

    V_r = sum of V_i (p - p_b) + C_r (p - p_b),    p_b = a V_r + b V_r |V_r| - p_f s_d^2

`solver.rack`, `machines` and `against`. p is the push over the rack and its door, p_b what the door sets against the machines, a
and b (`Drag`) its drag, p_f what its fans add at full speed, s_d their speed. An open door has none of it.

- **From:** ours. A door's drop as a line and a square meets two makers' curves, see below.
- **The rack's own leaks lie before the door.** They see p_b, and carry the air of behind the machines. In one measured case the
  lowest server breathed air 3 K warmer for that reason [13].
- **p_f is invented for any door.** No maker prints the curve of a door's fans. Take the drop at the rated flow, and the machines
  then see nothing of the door.

## Temperatures

### R5. What a machine breathes

    T_in = R T_hot + (1 - R) T_cold       in an open row
    R' = R / (R + (1 - R) S / V)          if `ByMix`

`hotShares`. R (`HotShare`) is the part that comes round or over the row. S / V is what the cold aisle is supplied with by what
its machines take. In a contained row R is 0, and hot air comes only through gaps and dark machines.

- **From:** the published measure R or SHI [3], [17]. In that form what R means does not depend on what passes the machines by.
- **Nobody measured how R goes with the supply.** Kept constant, an open aisle may lose supply up to 1 - (1 - R) V / S and no
  inlet warms: that is the hopeful side. `ByMix` holds the share of the mix instead, and inlets warm at once. Try both.
- **`ByMix` needs a floor.** S is what tiles bring. Where units blow into the open room no S is known, nor anything published that
  says what share of it a row gets, so such a rack is refused.
- **R is no result.** Surveys have it from 0.2 to 0.6, about 0.5 in the mean [3]. It is a number of a site, by rack if it matters.
- The air that lacks in an open aisle comes from the room (R6).
- **A device whose air hardly moves** breathes that of its cold side, whichever way next to nothing goes. Below 1 % (`Still`)
  of its full flow the share of other air fades out in a straight line.

### R6. Zones

    C_z (T_z' - T_z) / h = sum over what comes in of K (T_from' - T_z') + heat of z
    C_m (T_m' - T_m) / h = H (T_room' - T_m')
    C_s (T_s' - T_s) / h = H_s (T_supply' - T_s')
    T_x = (sum of K T over what comes behind the machines + their exhaust) / sum of K

`Model.heat` in `room/heat.go`. T' is at the end of the step of h seconds. C_z = 1206 J/(m3 K) times its volume, C_m (`Structure`)
is what stands in the room, H what it passes. C_s and H_s (`Supply`) are the same for what the supply passes: coils, floor and
tiles. T_supply is the zone that units blow into: the floor, or the room if there is none. T_x is behind the machines of a rack,
where no heat is stored. What a zone has too much or too little goes to or comes from the room, so all flows add up to 0 in each
zone, whatever fails.

- **From:** balance of heat, ours; the form is that of [4]. Heat that a machine sheds past its stream goes to the room.
- **Air that hardly moves carries no heat.** The exhaust of a machine is of the air that passed in the step before. Where that has
  stopped, what is left of a flow is what the search for it left, with a sign that says nothing. So of the exhaust E air takes

      E min(1, (V / (0.01 V_0))^2)

  (`carried`), V_0 the full flow. A rack is taken whole, with all air that comes behind its machines, and a machine that is blown
  through backwards alone, for what goes to the cold side. The rest stays where it is made, in the air of the hot side. Above 1 %
  nothing of this is felt. The 1 % and the square are ours.
- **An open aisle that no air passes** changes its air with the room in 600 s (`alone`, invented). What blows through it counts
  toward that, and above it nothing is added. A closed aisle has only its leaks.
- **At the end of the step**, so it is stable at any h and nothing gets colder than the coldest that it began with or that cools.
  The error is of the first order: 1 s against 0.1 s differs by less than 0.25 K 20 s after half of the units stopped, and by less
  than 0.1 K after 200 s.
- **Air handlers** give what comes to them, cooled to their set point or as far as their coil can (X1 and X2 in
  [loops](loop.md)). Warm metal of a coil never warms it further than it came in. Air that is drawn forward through a unit that
  stands still crosses its coil. The metal of the coil and the ramp of the fan are in R7.
- **The four numbers of what stores heat are known for no room but one**, and there they are a fit: 15.2 MJ/K and 15.4 kW/K in the
  room and 5.6 MJ/K and 77 kW/K where the supply passes, for 215 m2 [9]. For any other hall they are invented. See
  [below](#what-the-supply-stores-which-data-fit-it-and-which-test-it).

- **A closed aisle without supply has no answer.** Its machines then breathe what leaks through their own racks, warmer with
  each round, and only leaks to the rest of the hall end that. The equations go on, past 1000 C. Only what a device is given
  of coolant ends there, as package `inside` takes none that is hotter. In the one laboratory that shut its blower off [10]
  they are wrong within seconds. So `Output.OutOfRange` marks it as soon as less than half of what the machines at a closed
  aisle move comes from the units, a plenum or the room: from the first second on, while all is still cool, and also if less
  than 1 % of their free flow comes. It marks air outside of -40 to 100 C as well, and temperatures in `Output` stop there.
  `State` goes on, so that heat is kept. The half is ours. All 12 missed times of [10] are marked, and no other row of the
  two laboratories is while a unit or the floor feeds the aisle.

### R7. The coil of a door and of an air handler

    C_d dT_d/dt = g_a (T_x - T_d) - g_w (T_d - T_w)
    T_o = T_x - (1 - beta) g_a (T_x - T_d) / K,    heat to the water = g_w (T_d - T_w)
    g_a = K (1 - exp(-UA_a / K)),    1 / g_w = 1 / (e K_min) - 1 / g_a

`passage` in `room/coil.go`, and `Exchanger.Halves`. T_d is its metal with the water in it, C_d (`Stores`) what they store,
T_w the water that comes. Below 0.1 % of the coil's rated air g_w goes over to what it is with no air, UA's water side alone,
without a jump. K is of the air that passes the coil, 1 - beta of all (`Bypass`). K_min is the lesser of that and of the
water's, and e is X1's, so at rest a door is just its exchanger. UA_a is the conductance of its air side alone.

- **From:** ours. The equation is linear, and is solved exactly for the T_x of the end of the step.
- **Water stopped:** g_w = 0, and the metal goes to T_x. **Open:** beta = 1 and no drag. **Fans stopped:** the drag stays.
- **It holds** for a dry coil: keep the water above the dew point. Water in the door that stands is mixed with the metal.
- **Compared with** one door whose water stopped [13]: C_d = 50 kJ/K was fitted to all seven points.

An air handler (`Unit`) with `Stores` has the same metal, all of its air through it, and a valve that holds a set point:

    full(T_in) = T_o with the water,   shut(T_in) = T_o with g_w = 0
    leaves = min(shut(T_in), max(T_set, full(T_in))),   at T_set:  T_d' = T_in - K (T_in - T_set) / g_a
    heat to the water = K (T_in - leaves) - C_d (T_d' - T_d) / h

T_in is what it draws, warmed by its fan, T_d' the metal at the end of the step. On `full` and `shut` T_d' is that of the
equation above. With the valve part open T_d' is the metal that gives the set point. So heat is kept on all three lines, and at
rest C_d cancels. `handling` in `room/coil.go`.

- **From:** ours. The valve is ideal: it has no time of its own.
- **No air forward:** the metal stays as it is, and no water takes from it. Air that goes back through a unit that stands does
  not meet it.
- **Without `Stores`** the coil is there at once, as X2 has it.
- **Nobody measured `Stores` or `Ramp` of an air handler** that we know of: they are invented.

A fan with a `Ramp` of r seconds goes to what it is set at by at most h / r in a step, and to 0 when it is off or has no power.
Flow and watts go by the speed at the end of the step, and it draws nothing while it runs out. Without `Ramp` it is there at
once. **From:** ours, a straight line. `Model.speeds`.

### R8. Two measures

    RTI = sum of V_i / sum of V_u,    SHI = sum of K_i (T_in - T_supply) / sum of K_i (T_out - T_supply)

`Model.indices`. T_out is behind the machine and **before** the door. They are results, after [17] and [18], not in percent. RTI
near 1 can hide air that passes by and hot air that comes round, of the same size.

### R9. A hall and its pods

A room may be worked out in parts: a pod is a cold aisle `c` with the racks that breathe from it, or racks alone, and the hall
is all else.
Nothing new is assumed. Two things cross the border, the air through the tiles and the air that the pod gives to the room, and
R3 and R6 hold for both only if hall and pod agree on them. In a step they tell each other what follows until they do.

Through its tiles a pod takes `Q = A sqrt(p_f - p_c)`, and `p_f`, the push of the floor, is the hall's to find, as it hangs on
what all others take. What the aisle does with `Q` is the pod's to find. So the pod tells the hall the curve of its aisle,

    p_c(Q) = p_0 + a (Q - Q_0) + b (Q |Q| - Q_0 |Q_0|)

where `Q_0` and `p_0` are what it has worked out, `a + 2 b |Q_0|` is the slope there by R1, R2 and R4, and `a` and `b` are
such that `p_c = 0` at the flow which the machines move with no push at all. Neither is below 0. With that the hall solves R3
for all pods at once, and answers each with `p_f`, the temperatures of floor and room, and the heat that it reckons to have
from the pod. The pod works the step out again with these. They go on until `p_f` changes by less than 0.001 Pa, which is one
round where little changes, and two at most, or three where the push is below 1 Pa (invented): above that more gained
nothing.

A straight line in place of the curve is not enough: where all fans of a hall stop at once it took six steps to come to rest
and left inlets 3 K off.

**Open aisles and racks on the open floor** need no curve, as no pressure hangs on them. For each layer of the room, and of
each aisle that is the hall's, a pod tells what comes into it, `Q_in` at a mean temperature, and what it takes out, `Q_out`. The
hall adds to the balance of that zone

    rho c_p Q_in (T_in - T),    and Q_in - Q_out to its air,

and answers with its temperature `T` at the end of the step. The hall alone moves air up in the room and in the shared aisles
(R11), mixes still air there, and has the structure and the units. Of `Q_in` a pod also says what is still air that the top of
its own open aisle changes with the room, as that passes no layer. Over all these layers `Q_in - Q_out` adds up to what comes
through the tiles, `Q`. Where the hall finds another `Q` than the pod reckoned with, the difference goes into the room: over
the top of an open aisle, and into all layers alike through the gaps of a closed one. `Model.fix`, `Port.supplying`,
`Model.beside`. Where the share of hot air goes by the mix (R4), it also answers with what the floor supplies there as a part
of what all machines at the aisle take in.

What is left apart at the end of a step is not lost. The pod keeps the difference between the heat that it gave and the heat
that the hall reckoned with, and tells it in J beside the heat of the next step, W. The hall takes it over that step, once. The
same holds for the heat that it gives to a loop.

## Layers

The air of each aisle and of the open room may have `Layers`, up to 8, one above the other and all with as much air; 0 and 1 are
the one temperature of the equations above. The space behind the machines of a rack has the same layers. `w(i, l)` is the
part of machine i that is in layer l (`Machine.Layers`), 1 / L in each for one of no known place. The flows in all are those of
R1 to R4. All of this is **ours**.

**Heights in a plant.** All layers of a hall are as high: the hall is as high as its highest rack in rack units of 44.45 mm, or
42 units with none, and layer l has the units above (l - 1) U / L up to l U / L. A rack has 42 units unless its kind says
otherwise, or its highest device stands higher. A device has `w` by the units that it takes, and one of no known unit 1 / L. An
air handler draws from and blows into the layer of its `draws` and `blows`, mm above the floor that the racks stand on, 2000
and 300 if left out, both invented: `min(L - 1, floor(z L / (44.45 U)))` counted from 0. A device with parts in several layers
is told the air of each with its share (`edge.Air.Layers`). `Model.heights`.

### R10. Machines by layer

A machine takes f w(i, l) from layer l of its cold side and gives its exhaust heat in the same parts. Its inlet is
`sum of w(i, l) T_in(l)`. A side without an aisle is the open room, by its layers. `Model.racks`.

### R11. Up an aisle

| Flow | Layer of the aisle | Layer of the room |
|---|---|---|
| supplied from the floor into a cold aisle | bottom | bottom, in a hall without a floor |
| drawn from a hot aisle, into the ceiling or the room | top | top |
| leaks past the machines of a rack | each 1 / L | the same, where that side is the room |
| to and from the room: open cold aisle with tiles, and any open hot one | top: it goes over the top | top |
| to and from the room: open cold aisle without tiles | each what it lacks: air comes along the floor | the same layer |
| to and from the room: closed aisle | each 1 / L: its gaps | the same layer |

What a layer then has too much goes up: `up(l) = up(l-1) + gains(l)`, downwards below 0. Two layers of one place, one above the
other, also change `max(0, V / L / 600 - min(I(l), I(l+1)))` of air with each other, I the air that comes into a layer, and the
top of an open aisle `max(0, V / L / 600 - I(L))` with the top of the room. So still air evens out: a closed aisle by a factor of
e in 600 s, and three layers of an open one, of which only the top meets the room, in some 3000 s. `Model.aisle`, `Model.room`.

### R12. Behind the machines of a rack

Each layer behind a rack is mixed air that stores nothing. Into it come the machines that blow forward, each by w(i, l), with
the mean of their inlet and their exhaust heat in the same parts; leaks, 1 / L each; and, where the back sucks, air of its layer
of the hot side. With `n(l)` what comes in less what goes back through machines and leaks there, and Q what passes the back:

    gives(l) = Q max(s n(l), 0) / sum of max(s n, 0),   s the sign of Q
    up(l)    = up(l-1) + n(l) - gives(l),   downwards below 0

Where all alike, nothing goes up or down and each layer blows out what it took. Each pair of layers has air one way only, so
the layers are solved one after the other. A layer to which nothing comes has the temperature of its layer of the hot side, and
the heat of machines that stand there goes there. A door takes one coil's heat from the mean, and each layer leaves it at
`keeps T(l) + adds`, so its heat is that of a rack without layers. The push of a rack is one, as before. `Behind` and `Out` of a
rack are the means by what each layer gives. The inlet sensor of a machine reads toward the air behind its layers.
`Model.racks`, `Model.heights`.

### R13. Round the row

The part R of what a rack breathes (R5) comes from the **top** layer of its hot side. It falls on the highest layers first: with
Q = R V of what the machines take in all, from the top down a layer takes `q(l) = min(Q left, f(l))` of the f(l) that its machines
take, and its share is q(l) / f(l). So the mean is R, as published for a rack, and with R = 0.1 and even machines in three layers
the top breathes 0.3 of hot air and the others none. **Simulated** inlets have that form, cold up to a height and then a sharp
step. It counts where no aisle beside the rack is closed, also where both sides are the room. `Model.fromTheTop`.

### R14. The open room

| | Layer of the room |
|---|---|
| units that draw from the room (no ceiling) | `Unit.Draws` |
| units that blow into the room (no floor) | `Unit.Blows` |
| a unit that stands, through which air goes backwards | the same two, the other way; the heat of its fan where it draws |
| what the floor leaks | bottom |
| what the ceiling sucks in through its gaps, or gives | top |
| heat that is given to the room (`Input.Heat`) | top |
| `Shed` of a machine in a rack, less what R16 passes up | top |
| `Structure` | each layer touches a body of its own, with 1 / L of what it stores and passes |
| `Supply` without a floor | bottom |

Then `up` and still air as in R11, after all other zones have met the room. All flows of a hall add to 0, so nothing is left at
its top. `Model.room`.

### R16. From a device to the one above it

Of what a machine sheds past its stream in a step, `Shed`, the part k goes into the air of the machine right above it, and the
rest into the room as R14 has it. k is the `stack` of the hall, and is invented. A machine takes the heat along with its air, so
below 10 % of its full air, which is invented too, it takes less of it, in proportion to its flow V:

    k' = k min(1, V(above) / (0.1 full(above)))
    T_in = T_in by R10 and R13 + k' Shed(below) / (c V(above))

and leaves behind the rack as much warmer. So the rise is never more than k Shed / (c 0.1 full), and fans that start or stop
make no jump. Right above is the next one in the same rack with no free rack unit between. All goes to the room where there is no
such machine, and where it stands or is blown through backwards. A `Shed` below 0 passes nothing up. No heat is made or lost.
What came from below goes on with the stream and not with `Shed`, so a stack does not add it up. The temperatures that are told
of a rack are those of its layers, without it. `Model.risen`.

### R15. Units that draw at different heights

All that units give is one mean m, which comes into the floor, or into the layers of the room by the flow that is blown there.
So each zone is `still(z) + follows(z) m`, and wanted is the m with

    m = sum of c_i out_i(still(z(i)) + follows(z(i)) m) / sum of c_i

z(i) is the zone that unit i draws from. The right side is made of straight lines, never falls and rises by less than 1, so there
is one m, found piece by piece as in R6. The return of a unit is the temperature of its zone. Where all draw from one zone, this
is R6. `exchanger.SettleApart`.

- **No force of buoyancy.** That warm air rises is only in where air comes and goes.
- **The ten minutes** of still air are invented.
- **Cold air over the top** of an aisle with too much supply goes into the top of the room, and does not sink there. The balance
  is right, and the room is then somewhat too cold above and too warm below.
- **Still layers of the room.** Where a floor leaks little into a large room, the ten minutes of still air alone say how cold it
  is near the ground.
- **Heat that no stream carries** goes into the top layer of the room, wherever it is given off. There is no force of buoyancy
  here, and in a layer that little air passes it would else gather to temperatures that no hall has.
- **The layer of a unit** is all that is known of where it draws and blows.

## Compared with what others published

`go test -v -run Published ./room` prints each number with its source, theirs, ours, the error we allow, and whether it is a
fit, a test, or a run of another program for the same equations. A miss is kept as one. We knew the numbers before we wrote
down what we allow, so none is a blind test. Most are read off figures, to 2 % of the scale. Of the tests of a real room
**more fail than hold**. How the two laboratories that lost their cooling were set up, and what of it is assumed, is in
`room/lost_test.go`.

| What | Fit or test | Result |
|---|---|---|
| Leaks of racks at 1 to 23 Pa, 18 points [1] | Fit, one number for each of 4 | Within 10 %, but for one point with strips and **four of five of a room with four racks** |
| Flow through servers that are off in an enclosed rack at 6 Pa from that at 30 Pa [8] | Test. A line in the paper, fitted there to dots that scatter (R^2 = 0.898), through servers that are off | 0.0047 for 0.0046 m3/s |
| 2U servers that are switched off [1] | Test, from the curve of another server | 0.0052 for 0.0041 to 0.0059 |
| Sealed aisle with a sixth too little air [2], simulated | Test | 0 K over the supply, for at most 1 K at servers 1 to 17 of each rack |
| The same with gaps [2], simulated | Test, as an open aisle | 1.4 K for 1.4 to 1.6 K |
| Weak switches among servers, 8 % too little air [2], simulated | Test, fitted at 12 % | **Missed:** 42 % of their flow for 50 % |
| Supply that passes by, one site [3], trade article | Test, but only of the form: R, balance and by-pass hang together by its own equations | 0.22 and 0.20 for 0.21 and 0.18 |
| First rise after a loss, 3 cases [4] | Fit: the best of several sums of masses | Within 20 %. By its air alone 38, 72 and 183 times too fast |
| Chiller lost, the hall of [9], aisle shut, server 1: minutes to 27, 32 and 35 C | Fit A | 17, 37 and 52 for 18, 36 and 52 |
| The same before two more servers, aisle shut | Test of A | 4 of 6 held. **Two missed:** 24 and 25 min to 27 C for 20 and 16 |
| The same, aisle open, three servers | Test of A | 3 of 9 held. **Six missed**, by 3 to 20 min of 14 to 55 |
| Blower lost, the same hall [10], doors shut, and opened after 5 min | Test, with racks as delivered | **All 12 missed.** 27 C after 4 s for 9 to 40 min |
| Pressure in that aisle as the blower stopped [10] | Test, with racks as delivered | **Missed:** -19 for -11 Pa |
| Another laboratory [20], aisle open: inlets and room after 3 and 8 min | Test. What the supply passes has no part in it | 3 of 4 within 2 K, and one 4 K too warm |
| The same: under the floor after 8 min | Test | **Missed:** 11.5 for 15.8 C |
| The same, aisle shut: push, and flow through the tiles with three loads | One fit, three tests | -27 for -23 Pa, 1.51 for 1.37 (fit), 1.89 for 1.69 m3/s. **One missed:** 0.61 for 0.50 |
| The same, inlets after 3, 8 and 18 min | Test of A by the floor's area; of B | A within 1 K. **B missed all:** 3 to 4 K too warm |
| The same, room after 5, 10 and 20 min | Test of A; of B | **A missed all:** 2 to 5 K too cold. **B missed two of three**, by 2 and 3 K |
| The same, under the floor after 3, 8 and 18 min | Test of A; fit B | **A missed all:** 3 to 4 K too cold. B within 1 K |
| The same, minutes until the warmest inlet has 35 C, for three loads and three set points | Test of A; of B | A: 6 of 9 within a fifth, the others 27 to 61 % late. **B missed 7 of 9**, 23 to 52 % early |
| Effectiveness of a door [13] | Fit at 1868 CFM, test at 800 | 0.75 for 0.72 |
| The same door, water stopped [13] | Fit of C_d | Within 1 K for 55 to 285 s |
| Conductance of a door, 18 points [14], stated | Fit, 4 numbers | Within 3 % |
| Heat of another door, 6 points [15], stated | One fit, 5 tests | Within 0.8 kW of 7 to 29 |
| Drag of the two doors, 12 points [14], [15], stated | Fit, 2 numbers each | Within 3 % of the flow |

**The last time of fit A is weaker than it looks.** 52 min to 35 C is from the tables of [9], which call their times estimated. In
its figure 4a that inlet comes to about 34.6 C some 47 min after the loss, as the cooling returns, and goes no higher.

### What the supply stores: which data fit it, and which test it

Written before the fit. Heat has to be stored where the supply passes too: the coil, the floor and its tiles. In [20] the room
rose by 13 K in 8 min while the air under the floor rose by 3 K, as nothing drew it. With the aisle shut both rose. So one body
that touches the room alone cannot serve, and neither can one that touches both, as it would have one temperature. The form is a
**second body in the zone that units blow into**, with two numbers of its own, C_s and H_s. We chose it with the figures of both
laboratories seen.

| | |
|---|---|
| Fit A, C_s and H_s | Three times of [9]: chiller lost, aisle shut, server 1. The room's body stays 15.2 MJ/K and 15.4 kW/K |
| Tests of A | The other 15 times of [9], all of [10], and all of [20] with both bodies by the area of the floor, 72 to 215 m2 |
| Fit B, C_s and H_s for [20] alone | Three temperatures under the floor, aisle shut, 45.9 kW, 3, 8 and 18 min after the loss |
| Tests of B | Its inlets and its room, and the eight times with other loads and set points |
| Never fitted | The leaks, the flows, the room's body, the pressures that stop machines. No result changes them afterwards |

Two numbers on three points say little about a fit. If A fails in [20] and B holds, the form is right and its numbers belong to
a hall. If B fails, the form is wrong as well.

**What came out.** A is 5.6 MJ/K and 77 kW/K. The three times pin C_s to some 5 %, and H_s hardly: from 40 kW/K up all do. B is
1.24 MJ/K and 6.3 kW/K, where A by the area has 1.9 and 26.

- **B failed.** With the air under the floor right, the inlets are 3 to 4 K too warm and reach 35 C too soon. So the form is not
  right either: something between floor and inlets is missing, such as heat stored in the aisle, or a tighter rack.
- **A held at the inlets of [20] for a wrong reason.** Its floor and its room are both 2 to 5 K too cold there. Two errors
  cancel, and nobody can say that they do in another hall.
- **The loss of a blower did not move.** Its 12 times hang on what passes the racks when nothing is supplied, and not on what is
  stored.

Before, with nothing stored where the supply passes, none of the 18 times of the first laboratory and none of the 9 of the second
held. So the second body is worth having, and its numbers are `invented` for any other hall. Other data that we looked for: a
thesis on this very question could not be opened, and what else was found is simulated, prints no measured temperature, or
gives a loss without its flow.

Two sets are from programs of our own for the same equations, written apart from this code: a starved row with and without doors,
and what a door takes from the flow of machines. They agree but for three numbers. Two are of a leaky rack behind a passive door
with more supply than it takes: they let the surplus leave before it mixes with what leaks, and we mix first, so our inlets are
0.3 K cooler. The third is a row with doors and no air handler at all, 4.5 K over the water there and 3.6 K here. By hand
T_w + dT (1/e - 1) with the e of [14] gives ours.

**Not compared**, as a number that it needs is not published:

- how far the inlet sensor of a machine reads too warm. With the aisle shut, those of [10] passed 27 C after 6, 8 and 9 min, and
  sensors beside them after 40, 20 and 20. `Misreads` is a straight line and invented;
- a chimney rack that went from 8 to 26 Pa as fans sped up [5], and the draw of fans under a passive chimney [19], which need the
  control of those fans;
- the fall of the push from -11 to -21 Pa over 45 min [10], for the same reason;
- doors for which a maker states a range of watts but not at which flow.

## What speaks against it

- **No loss of all supply to a closed aisle**, see R6. What it says there is not told as an answer.
- One temperature for each height of an aisle or of the room. End of row does not come out of it, and sources differ even on
  which is hotter, the end of a row or the top of a rack.
  Where one of two units was lost, places in front of one row came to differ by 12 K (measured) [11]. In a large cloud racks of a
  row differed by up to 2 K, and rows by up to 1 K [12] (measured, preprint).
- What was measured of a loss is from two laboratories with one aisle each: 16 racks of some 5 kW [9], [10], and 8 cabinets of 6
  kW [20]. No measurement on air alone was found for racks of 30 kW and more, for a door with a hot aisle or chimney, or for a
  wall of fans.
- Air handlers in a real room do not share a floor evenly: one may rule an aisle's pressure and another hardly [16].
- A trained model of one room reached some 1 K, and a simulation tuned by sensors was 4 K off when cooling failed, by reports that
  we did not check. Nobody should claim better for this one.

**What would refute it:** supply cut by a fifth to a sealed aisle, and the air at its inlets (not the machines' sensors) rises by
more than 2 K; a leak whose power of the pressure is outside 0.45 to 0.75; in an open row with doors, inlets that move by more
than 2 K when one of three units stops; or a door that changes the inlets of a contained row by more than 2 K at the same supply.

## Sources

Read in the parts named, in December 2026, but [17] was not read again when the others were checked. This repository has no
copies. An address with a number at par.nsf.gov is the authors' copy.

1. M. Tatchell-Evans, N. Kapur, J. Summers, H. Thompson, D. Oldham. *An experimental and theoretical investigation of the extent
   of bypass air within data centres employing aisle containment, and its impact on power consumption*. Applied Energy 186, 2017,
   457-469. [doi:10.1016/j.apenergy.2016.03.076](https://doi.org/10.1016/j.apenergy.2016.03.076). Figure 5 and the open data
   (<https://archive.researchdata.leeds.ac.uk/36>), measured, to 10 %.
2. S. Khalili, M. Tradat, K. Nemati, M. Seymour, B. Sammakia. *Impact of Tile Design on Thermal Performance of Open and Enclosed
   Aisles*. InterPACK 2017, [doi:10.1115/IPACK2017-74339](https://doi.org/10.1115/IPACK2017-74339). Equation 1, figures 13 to 16,
   simulated. <https://par.nsf.gov/servlets/purl/10057698>.
3. M. Salim, R. Tozer. *Data Center Air Management Metrics - Practical Approach*. Building Operating Management, February 2010.
4. S. Shields. *Dynamic Thermal Response of the Data Center to Cooling Loss During Facility Power Failure*. Master's thesis,
   Georgia Institute of Technology, 2009. Section 4.6 and table 4.6-1, measured.
5. S. Khalili and others. *Impact of Server Thermal Design on the Cooling Efficiency: Chassis Design*. Journal of Electronic
   Packaging 141(3), 2019, 031004. [doi:10.1115/1.4042983](https://doi.org/10.1115/1.4042983). Figures 8, 10 and 14, measured.
6. A. Siddarth, R. Eiland, J. Fernandes, D. Agonafer. *Impact of Static Pressure Differential Between Supply Air and Return
   Exhaust on Server Level Performance*. IEEE ITherm 2018.
   [doi:10.1109/ITHERM.2018.8419536](https://doi.org/10.1109/ITHERM.2018.8419536). Figures 14 and 15, measured: the servers of the
   "open servers" rows.
7. H. Erden, M. Yildirim, M. Koz, H. Khalifa. *Experimental Investigation of CRAH Bypass for Enclosed Aisle Data Centers*. 15th
   IEEE ITherm, 2016, 1293-1299. [doi:10.1109/ITHERM.2016.7517697](https://doi.org/10.1109/ITHERM.2016.7517697). Table 2,
   measured.
8. H. Moazamigoodarzi and others. *Modeling Temperature Distribution and Power Consumption in IT Server Enclosures with Row-Based
   Cooling Architectures*. Applied Energy 261, 2020, 114355.
   [doi:10.1016/j.apenergy.2019.114355](https://doi.org/10.1016/j.apenergy.2019.114355). Figure 6a, measured.
9. M. Tradat, B. Sammakia, H. Alissa, K. Nemati. *Experimental Analysis of Chiller Cooling Failure in a Small Size Data Center
   Environment Using Wireless Instrumentation*. InterPACK 2018,
   [doi:10.1115/IPACK2018-8334](https://doi.org/10.1115/IPACK2018-8334). Tables 2 and 3 and figure 4, measured.
   <https://par.nsf.gov/servlets/purl/10094472>.
10. M. Tradat, U. Puvvadi, B. Sammakia, K. Ghose and others. *The Impact of Cold Aisle Containment Pressure Relief on IT
    Availability*. 17th IEEE ITherm, 2018, 944-952.
    [doi:10.1109/ITHERM.2018.8419557](https://doi.org/10.1109/ITHERM.2018.8419557). Tables 3 and 4 and figure 2, measured.
    <https://par.nsf.gov/servlets/purl/10074935>.
11. A. Heydari, A. Gharaibeh, M. Tradat and others. *Exploring the Impact of CRAH Unit Partial Failure in Hybrid-Cooled Data
    Centers*. InterPACK 2024, [doi:10.1115/IPACK2024-139031](https://doi.org/10.1115/IPACK2024-139031). Figure 2, measured.
    <https://par.nsf.gov/servlets/purl/10611040>.
12. J. Stojkovic and others. *TAPAS: Thermal- and Power-Aware Scheduling for LLM Inference in Cloud Platforms*. ASPLOS 2025, read
    as arXiv:2501.02600. Measured, months of a large cloud.
13. K. Nemati, H. Alissa, M. Tradat, B. Sammakia. *Transient Thermal Performance of Rear Door Heat Exchanger in Local Contained
    Environment during Water Side Failure*. InterPACK 2017,
    [doi:10.1115/IPACK2017-74148](https://doi.org/10.1115/IPACK2017-74148). Section 4.4, figures 16 and 19, measured. It says 205
    s until the door cools no more, and about 500 s in its conclusions. <https://par.nsf.gov/servlets/purl/10057697>.
14. nVent. *Passive rear door 21130-801*, 800 by 2000 mm, data sheet, 2018. Curves of conductance and drop, stated by the maker.
15. ColdLogik. *CL21*, passive rear door, data sheet. Table of heat, water and drop, stated by the maker.
16. D. S. Kattimani Math, V. A. Kunchapu, S. Rangarajan, K. Ghose, B. Sammakia, M. Tradat. *Integrating Experimental, Numerical
    and Machine Learning Models for Real-Time, Efficient Data Center Cooling Control*. IEEE ITherm 2025.
    [doi:10.1109/ITHERM55376.2025.11235577](https://doi.org/10.1109/ITHERM55376.2025.11235577).
    <https://par.nsf.gov/servlets/purl/10627290>.
17. A. Capozzoli, G. Serale, L. Liuzzo, M. Chinnici. *Thermal metrics for data centers: a critical review*. Energy Procedia 62,
    2014, 391-400. [doi:10.1016/j.egypro.2014.12.401](https://doi.org/10.1016/j.egypro.2014.12.401). Equations 1 to 13.
18. US Department of Energy. *Air Management Tool, Engineering Reference*, version 3, 2023. It names Herrlin (2008) for RTI.
19. S. Khalili, H. Alissa, A. Desu, B. Sammakia, K. Ghose. *An Experimental Analysis of Hot Aisle Containment Systems*. 17th IEEE
    ITherm, 2018, 748-760. [doi:10.1109/ITHERM.2018.8419555](https://doi.org/10.1109/ITHERM.2018.8419555). Measured.
    <https://par.nsf.gov/servlets/purl/10074942>.
20. Panduit. *Benefits of Cold Aisle Containment During Cooling Failure*. Technology brief RKTB01--WW-ENG, Rev. 0, January 2013.
    Figures 4 to 11 and pages 2 to 11, measured by a maker of containment and reviewed by nobody that we know of. One of its staff
    is an author of [10] too. Sizes are from a drawing and points from figures, both by eye.
