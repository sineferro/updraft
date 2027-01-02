# Inside a device: the equations, line by line

Each equation that the code has for heat and flow inside a device and at its edge, with its units, where it comes from, where it
holds, and the function that has it. The words are those of [the page on power](power.md): **ours** is what we worked out,
**measured**, **stated** and **preprint** say what a source is, and a number that nobody measured is **invented**. Numbers in
brackets are [sources](#sources). Where no test is named with a number of ours, nothing in this
repository works it out again. What the model assumes is in [the stand-ins](../stand-ins.md).

Heat rates are W, temperatures C and their differences K, times s, flows m3/s, pressures Pa. Speeds, shares and flows as parts of
the full one have no unit. A body is a part or a supply with what it is fixed to.

**None of this has been compared with a device of ours.** What others measured is [below](#compared-with-what-others-published),
misses included.

| Symbol | Is | Unit | In the code |
|---|---|---|---|
| T, C | temperature of a body, and the heat that it stores for each degree | C, J/K | `State`, `Body.Stores` |
| P | heat put into it: its draw, or what a supply loses | W | `Power` |
| R0 | from the sensor to the body, at any flow | K/W | `Body.Within` |
| T_d, C_d | temperature of the die and its package, if it has one of its own, and the heat that it stores for each degree | C, J/K | `State.Dies`, `Part.Die` |
| UA, UA1 | what a body passes to its stream for each degree: now, and at the full flow of its place | W/K | `Body.Passes` |
| G0 | what it gives to the air around at any flow | W/K | `Body.ToAir` |
| n | exponent of the flow in UA, and not in the whole resistance | 1 | `Stream.Exponent` |
| t, t_r | temperature of the stream as it comes to the body, and of the air around the device | C | `Warmth.Inlet`, `edge.Air` |
| K | what a flow takes up for each degree: rho c Q | W/K | |
| rho c | 1206 for air, about 4.17e6 for water and 4.05e6 for water with a quarter of propylene glycol [10] | J/(m3 K) | `Stream.Capacity` |
| w | share of the stream that goes to the bodies of a stage | 1 | `Place.Share` |
| f, s | flow, and speed of the movers, as parts of the full ones | 1 | `State.Speeds` |
| h | length of the step | s | `seconds` |

## Heat

### H1. A body

    C dT/dt = P - g (T - t) - G0 (T - t_r)
    sensor = T + R0 P

`cooling.step` in `inside/body.go`; the sensor is in `walk.body` of `inside/step.go`. g is H2's.

- **From:** the balance of heat of a body with one temperature (derived; [18], section 1.3). R0 is the usual resistance in series.
- **It assumes** that the body has one temperature. That holds within some 3 % where h L / k_b is below 0.1 [18]. The way from the
  sensor to the body stores nothing, so a step of P moves the sensor at once by R0 P. A real chip needs a second or so.
  `Output.Parts` has the sensors of a step.
- **G0 stands beside the stream's exchange and not in it**, because UA is 0 without a flow. Its heat goes to the air around the
  device and is told apart, as `Out.Shed`. It is measured against the air that comes to the device and not against the warmer air
  at a part behind others (ours), so that it goes on without a jump when the flow stops. For a part on a cold plate it is the
  second path.
- **G0 is known for one processor.** Without it a part whose flow is gone warms for ever. For a processor of 140 W with a plate
  0.7 to 1.0 W/K and C of 60 to 90 J/K follow from its curves (ours, from [12]). The best evidence is the bend of the slow rise
  when the pumps stop at idle, below 80 C: with G0 the curves are met within 1.1 and 1.3 K, and without it within 4.4 and 6.1 K,
  root of the mean square. The level at the end of that rise is weaker evidence, as it lies where the processor throttles. The
  fans sped up from 5000 to 16 000 rpm meanwhile, the air's temperature was not stated, and 25 C is ours. **For any other device
  G0 and C are invented** until somebody measures them, so no time to a limit is a promise.
- **What speaks against one body:** a whole server warmed with a fast and a slow part, and was not at rest after 1200 s, where one
  body with its stated numbers needs about 500 s [7] (measured).

### H1a. A die and its sink

    C_d dT_d/dt = P - k (T_d - T),                              k = 1 / R0
    C   dT/dt   = k (T_d - T) - g (T - t) - G0 (T - t_r)
    sensor = T_d

`twoBodies` and `cooling.pairStep` in `inside/body.go`. A part has this if it has both `Die` and a body with `Within`. Otherwise
it is H1. T is the sink, which is the body of H1.

- **From:** the balance of heat of two bodies with R0 between them (derived). So a step of P moves the sensor in the time of the
  die, and then in that of the sink. At rest T_d = T + R0 P, which is the sensor of H1: a die changes the way and not the end.
- **Solved exactly.** P, t and t_r stand still in a step. With x = (T_d, T), dx/dt = b - M x, G = g + G0 and M = (k / C_d,
  -k / C_d; -k / C, (k + G) / C):

      h = (k / C_d + (k + G) / C) / 2,    d = sqrt(((k / C_d - (k + G) / C) / 2)^2 + k^2 / (C_d C))
      fast = h + d,    slow = (k G / (C_d C)) / fast
      F(y) = (y(slow s) (fast - M) + y(fast s) (M - slow)) / (2 d)
      x(s) = x + s F(phi) (b - M x),    mean of x = x + s F(psi) (b - M x)

  phi and psi are those of H4, and s is here the length of the step. d > 0 always, so the two rates never meet. `slow` is a
  product and not h - d, which would lose its digits. With G = 0 `slow` is 0, which needs no case of its own. A step without end
  ends where H1 does. With G = 0 and P = 0 both take (C_d T_d + C T) / (C_d + C).
- **Heat to the stream is g (mean T - t),** and to the air G0 (mean T - t_r), as in H1.
- **C_d is invented** for any device. No test of a real chip gives it. Without `Die` the sensor jumps by R0 P.

### H2. From a body to its stream

    g = K (1 - exp(-UA / K)),    UA = UA1 f_p^n / foul,    g = 0 without a flow

`grip` in `inside/body.go`, and `stream.byFlow`. f_p is the flow at the place as a part of what the place has at full flow. `foul`
is `Input.Foul`, which multiplies R0 too.

- **From:** the exchange of a wall at one temperature with a stream (derived; [18], equation 3.22). It has the right limits: UA
  where the flow is ample, and K where it is scarce, as a stream cannot get warmer than the wall. UA takes in the metal and the
  paste.
- **n is a convention, and hardly to be measured.** For air we say 0.33 (`AirExponent`). Fins are ducts, where the exponent lies
  from 0, once the flow is developed, to 0.5 for a short plate, and 0.8 needs turbulence ([18], equations 6.68, 6.120, 7.28, 7.39a
  and 7.63; ours). The makers' tables of two GPU cards [1, 2] are met alike with 0.33, 0.5 and 0.8, within 1 K root of the mean
  square, if R0 and UA1 are fitted for each. What it costs to have n wrong is at most 1.5 K over a threefold flow (ours).
- **Do not mix it with the exponent of the whole resistance**, which has the warming of the air in it. That is 1 - (1 - n) N /
  (e^N - 1), with N = UA / K. 0.85 and 1.06, which we worked out from what [5] and [4] print, are of this kind. A body without an
  R0 fits the cards with a whole exponent of 0.42 to 0.45.
- **A cold plate has an n of its own: give two points of your plate**, at the least and the greatest flow that you use, and take
  UA and n from them. Of 16 published ones 12 want 0.05 to 0.26, two next to none, and two one below 0 (ours). The model refuses
  that, and with 0 they are up to 10 % off below 0.8 l/min. If you have one point, that at the highest flow, n = 0 is off by -14
  to +10 % in the resistance from 0.5 l/min up. For a clogged plate that may err to the hopeful side.
- **What speaks against it:** those two exponents above 0.8 for the whole. One of them is above 1, which this form cannot
  give.

### H3. Along the stream

    t_past   = t + sum of q_j / (w K) + P_m / K
    t_beside = t + P_m / K, where t is what came beside
    t_past'   = t_past + x (1 - w) (t_beside - t_past)
    t_beside' = t_beside + x w (t_past - t_beside)

`walk.pass` in `inside/step.go`. q_j is the heat that body j of the stage gives to the stream, P_m the draw of the movers in the
stage, t_past what has passed the bodies and t_beside what passed beside them, x is `Stage.Mixes`. If the next stage takes another
share, `regroup` moves the difference from one to the other with its heat.

- **From:** the balance of heat (derived). It keeps heat for any number of stages and any x: w t_past' + (1 - w) t_beside' = w
  t_past + (1 - w) t_beside. x and w are ours and **invented** for any device: 0 is a duct and 1 a stream that mixes.
- Bodies side by side in a stage give to one mix. A part behind a hot one is no hotter than its neighbours. For ducts of their own
  use streams of their own.
- **Movers give their draw to the stream at once**, all of it. If less than 0.001 W/K flows (about 1 cm3/s of air), it counts as
  no flow, and their heat goes to the air around.
- **Backwards** the stages come in the other order, and the stream has the temperature of the side that it comes from.
- **Compared with** a kind of server whose GPUs near the inlet were cooler, by some 3 K in the median [6, figure 9, by our
  reading]: this gives 3.3 K if all air passes the first row. Single GPUs there differed by up to 10 K, which the paper lays to
  the layout and to the spread between chips. The model has no such spread.

### H4. A step

    s = g + G0,   z = s h / C,   phi = (1 - e^-z) / z,   psi = (1 - phi) / z
    N = P - g (T - t) - G0 (T - t_r)
    T(h) = T + N (h / C) phi,    mean of T = T + N (h / C) psi
    heat to the stream = h g (mean - t),    to the air = h G0 (mean - t_r)

`decay` and `cooling.step` in `inside/body.go`. Where z is below 1/64 a series stands for psi, as the differences would lose
digits.

- **From:** H1 solved for P, t and t_r that stand still during the step (derived). There is no division by s, so no flow, no G0
  and steps of any length are one case. `Rest` uses the same functions with h without end.
- **Heat is kept to rounding:** C (T(h) - T) = h (P - g (mean - t) - G0 (mean - t_r)) follows from phi = 1 - z psi. Test: 5000
  random devices, 8 steps each of 0.01 to 1e5 s, to 1e-9 of the heat moved, beside what a temperature of 53 bits cannot hold.
  With a die the heat stored is that of both. In a very long step it is the 53 bits that limit it, as (g + G0) h multiplies the
  last digit of a temperature. Test: 2000 devices with dies, steps of 1e-9 to 1e9 s.
- **Nothing gets colder than its start and what comes in:** T(h) is a mean of T and of the value at rest, with weights that are
  not below 0, and t_past is one of t and the T_j. Held by the same test.
- **The first stage is exact at any h.** What comes to the later ones is the mean over the step of what the earlier give, so their
  error is of the first order in h and in the change within a step. In a test device of 18 parts that goes from idle to full load,
  leaks and loses a fan, steps of 1 s differ from those of 0.1 s by at most 0.005 K, and steps of 10 s by 0.07 K.
- **What is linked by the step:** the draw goes by the temperature at its start (leakage), and movers, caps and the room answer in
  the next one. With a die that temperature is T_d, which is a state. Without one it is found from T and the watts, as it is at
  rest for both. Leakage is refused if g_leak (R0 + 1 / s) is 0.5 or more at full flow (invented). At a lower flow it may still
  run away; it follows the temperature to 150 C and no further (invented), so that nothing goes to infinity.
- A loop or a room that takes the heat as told keeps it too, one step late. Its own link holds if h K / C of it stays below 1/4 or
  so.

## Flow

### F2. Movers side by side, and one that is out

    f = s k / sqrt(a^2 + k^2 sigma / o^2),    a = N sqrt(1 - sigma) + (N - k) H sqrt(sigma) / o,    f = 0 if k = 0

`Stream.free` in `inside/stream.go`. k of N movers turn, with the mean speed s. sigma is `Chassis`, the part of the movers'
pressure that the rest of the stream takes, H is `Hole`, what flows back through the place of a mover that is out as a part of
what a mover gives, o is `Input.Open`, 1 for air. With all turning f = s.

- **From:** a mover that gives p_0 (s^2 - (q / q_0)^2), a way that takes a pressure as the square of the flow, and a hole of the
  same kind (derived, ours). The laws of fans are exact in the formula, and not in a server, see F3.
- **It holds** for movers alike. Real fans have a dip in their curve that it lacks. If speeds differ a little the mean stands for
  them.
- **sigma and H are invented for any device.** 0 and 0 say that a mover that is out takes just its share. No published loss
  through a stopped fan or an empty bay was found.
- **Compared with** walls of 4, 9 and 16 fans behind four servers [13, table 7]: sigma was chosen as 0.4 for the first, +33 % of
  power for the same flow. The same number then says +11 and +8 % for the others, where -3 and +1 % were measured. Those servers
  had a margin, which the model does not know.
- **A fan inside a supply is out with it**, once that has failed or has no feed (`desk.input` in `plant/step.go`). See
  [the stand-ins](../stand-ins.md) for where that comes from.

### F4. Streams and places

    flow of stream i = Q_i u(s_i, p) with one p for all, so that their sum is the flow told
    share of a place = w (1 - z (1 - r)),   r = speed of its own movers / mean speed of those that turn, at most 1

`layout.spread` and `stream.lane` in `inside/stream.go`; u is F3's. z is `Walls`, and a mover that is out has the speed 0 in r.

- **From:** ours. Streams that stand between the same two sides have the same pressure on them. So a slow stream loses more of its
  flow than a fast one, and may stop. None flows against the others here, though in a real device it could.
- **What a place loses passes beside**, and no other place gains. With a fan out memory elsewhere ran 3 to 12 K warmer [15].
- **Even the sign of z is not settled.** In a cage of six fans the module right behind the one that was disconnected ran 2 C
  **cooler** than with all six (measured), as it got 20 % more air (by a simulation of the cage that measured flows bore out)
  [19]. That needs a z below 0, which the model refuses. With fins 1.5 mm shorter it ran 2 C warmer, as here. So **z is
  invented**; 0.7 is where we would start.
- **Compared with** [15] at full speed: memory behind the fan that is out went from 35 to 62 and 66 C. It takes z = 0.92 to meet
  that (a fit, with the air taken as 25 C). Memory elsewhere went to 38 to 47 C, where the model says 36. With a fan of the
  processors out it got 1, 4, 8 and 6 K warmer at 100, 70, 55 and 40 %, and the model says 0.6 to 1 K. Its fans were out one
  at a time [15, page 4]. Between z of 0.85 and 0.97 the result goes from 51 to 104 C: nobody should believe a temperature
  behind a dead fan.

### F3. What passes against a pressure

    u = Q / Q_0,   b = s^2 + dp / p_s
    (1 - L) u |u| + L s u = b
    u = 2 b / (L s + sqrt(L^2 s^2 + 4 (1 - L) |b|)),   0 if b = 0

`Part` and `Passage.Flow` in `edge/edge.go`. dp is the pressure of the cold side less that of the hot side. Q_0 is `Full`, p_s
`Stops` and L `Line`. The room solves it for its pressure, and a device for the pressure that its streams share.

- **From:** ours, a line and a square, as leaks round the fans make the curve of a real server straighter than a square root. It
  is a shape that fits, and no theory. The laws of fans are exact in the formula. L = 0 is the square root.
- **p_s is not the pressure that stops a fan.** One server stopped at 96 Pa and its fans at some 154 Pa [16]. A leak back past the
  fans explains that for this one server (ours).
- **Compared with** two servers, read off by us, as the root of the mean square in parts of the free flow at that speed, with L =
  0.6: fits of Q_0 and p_s at full speed give 0.052 and 0.023 [16, figures 15 and 16], 0.007 and 0.011 [17, figure 10]. **Tests of
  the first server fail 5 %:** at 0.68 of its speed 0.21 against a pressure and 0.053 aided, and 0.15 pushed back. So the laws of
  fans hold in the formula and not quite in a server, and it stops sooner than the model at low speed.
- **An artefact:** with a pressure that aids, u falls by up to 10 % as fans begin to turn. It never falls as the pressure rises.
- **What the front takes in is less than what passes the parts.** At no pressure 15 % came through the lid from the hot side in
  one server, and near the stop some six sevenths [17]. `edge.Face` has both passages and mixes them. By how much the sensor at
  the inlet misreads is `Misreads`: the direction was measured, by 5 K at 25 Pa [17], and the straight line of it is **invented**.

## Fans by a curve

### C1. What a mover wants

    wants = the most of f(T) over its curves,    f: straight lines between points, flat outside of them

`Curve` and `Model.wants` in `inside/curve.go`. T is what the sensor at the inlet of the device shows, or the sensor of a part. A
temperature that is no number, as of a part that nothing cools, is as hot as can be. Only a mover with curves that is told
`ByCurve` does this. Every other speed is obeyed at once. Where a curve says that a part is followed by its limit, the line is
`ByLimit`: 0.2 of full speed at 35 K below the limit, straight to 1 at it, and 85 C for a part without one. All of it is
invented.

### C2. A step

    if |wants - s| > 0.02:  s' = s + clamp(wants - s, -falls h, rises h)        else s' = s

`Model.follow` in `inside/curve.go`. s is a state (`State.Speeds`), rises and falls are `Mover.Rises` and `Mover.Falls`, 1/s.

- **From:** ours. wants goes by the temperatures as the step begins, as leakage does, and s' holds for the whole step, so a step
  never searches.
- **It does not hunt,** as a sink answers in about a minute and the speed has a rate. The band of 0.02 keeps it still once it is
  near, which also keeps the flows of a room still. It is **invented**. Test: a part of 300 W from 45 W, 1800 s in steps of 0.1
  to 60 s, ends within 0.03 of the speed of its rest and no longer changes after 1200 s.
- **A mover without power stands,** and so does each in a device whose supplies all fail. It starts from 0 again.

### C3. Rest

    s = wants(T at rest with s)

`resting.settle` in `inside/curve.go`.

- **It has an end:** wants(s) - s is not below 0 at 0 nor above it at 1, and is continuous, so there is a root between, also if
  wants does not fall with s (derived). The bracket from 0 to 1 is halved 50 times, always, so that a device has the same bits
  each time. The speed of the round before is tried first, and taken if it is off by at most 1e-9.
- **One search is enough** for all movers that follow parts, so they have the same curves. One that follows the inlet alone is set
  directly.
- **In a room** the flow that is told belongs to the speeds of the round before, `Input.Before`. Within the search the device
  takes it as told * free(s) / free(s before), with free the flow of F2 to F4 with nothing in the way. Else speed and flow would
  chase each other. Once the rounds agree the factor is 1 (ours).

## Compared with what others published

`TestPublished` of `inside` and of `edge` print each number with its source, theirs, ours, what we allow, and whether it is a fit
or a test, with `go test -v -run Published ./inside ./edge`. The table has every number that we found and could compute, and a
miss is kept as one. In `inside` 44 rows are fits and 62 are tests, and 19 of the tests are missed. We knew what some gave before
we wrote down what we allow, so none is a blind test. Most rows are of cold plates and few of anything else. Most evidence is read
off figures by eye, and comes from two laboratories, at Arlington ([3], [5], [10], [13], [15], [16]) and Binghamton ([8], [9],
[12], [14], [17]).

| What | Fit or test | Result |
|---|---|---|
| Two GPU cards, air's rise against flow, 9 points [1, 2] | Fit, 2 numbers each | Within 0.8 K |
| Two processors at a third speed [3] | Test, from two speeds | Within 0.6 K for 31 to 36 K. n from 0.2 to 0.5 does it within 1 K, but its flow is taken to go as the speed |
| Front and rear GPUs, medians [6] | Test | 3.3 for some 3 K |
| Fans that are out [13], [15] | One fit each | The others **missed**, see F2 and F4 |
| Cold plates, 16 of a plate and a coolant, 67 points [8] to [12] | UA and n from the lowest and the highest flow, 28 points. 39 tests between | 33 within 5 %. **Six missed**, by up to 10 %, all of two plates that want an n below 0. Of nine sets we took two points, so they test nothing, though the figures have more |
| Pumps that stop, loads of 25 and 100 % [12] | Fit of C and G0 | Within 10 % for 23 to 82 s |
| The same at idle [12] | Test, same server | Levels within 6 K. **Times missed:** 308 for 353 s, and never for 305 s |
| Pumps that stop, a rack of 16 servers, some of the same model [14] | Test | 37 to 42 s for 35 s. The start was read off as 40 to 47 C |
| Both pumps stop, another server at full load [15, figure 8] | Test, at 135 W, the most that its processor is rated for | **Missed:** 47 to 88 C in 35 s, for some 14 s |
| Heat of that processor into the air, at rest [12] | Test | **Missed:** 29 for 35 W, which the paper calls anticipated and did not measure |

**What the rows of [12] take on:** its leakage is stated for the whole way to 87 C, as 6, 10 and 15 % of the draw from coolant at
45 C and as 7.5, 12.8 and 37 % from 20 C. We add half of it, as the mean on the way (ours). With all of it the idle server ends at
89 and 101 C, for 86, and is at 87 C after 353 and 185 s, for 305 and 353. So these rows hang on that choice.

**Against the form, by hand.** These need no model, so they are in no table:

- The time constant of one processor grew from 78 to 202 s as its fans went from 4200 to 1800 rpm [4]. This form cannot let it
  grow faster than the flow falls, which gives 182 s.
- Eight blocks of GPUs and four of switches in one stream had a mean of 0.157 K/W at 370 CFM and 0.303 at 170 [5, abstract]. The
  resistance grew by 1.93 as the flow fell by 2.18. A body with n of 0.33 that has an eighth of the stream comes to 0.22. How the
  blocks stand behind each other is not in the abstract, so that is no clean test.
- A server of 350 and of 150 W had an outlet 6.0 and 3.15 K above its inlet [7]. Its stated flow carries 66.5 W/K, which makes 5.3
  and 2.3 K. The **difference** of the two is 2.85 K, and 3.0 by the flow. So its two sensors seem to be 0.8 K apart.

**What would refute it** on one device, with fixed speeds and loads: a time constant times g that is not the same within 15 %
over twofold flow; an outlet whose rise for each watt more is off 1 / K by over 10 %, after an hour at each load; no R0, UA1 and
n that meet the rises at three speeds; or a stopped tray that levels off at a temperature that does not go with its watts. No
measured fan failure, pressure curve or step of load of a device with eight GPUs was found, and no measured time to a limit of a
GPU that lost its coolant.

Not in the table: the loss of all fans in [15], where watts and air were not given. It shows only that some cooling is left. A
GPU's time constant of 25 s [20] is a regression on its own numbers. No measured outlet of a whole server over time is compared
here.

## Sources

Read in the parts named, in December 2026, and of [5] the abstract alone. This repository has no copies.

1. NVIDIA. *Tesla P100 PCIe GPU Accelerator, Product Brief*. PB-08248-001_v01, 2016. Tables 5 and 6. Stated by the maker,
   but the row of 37 CFM at 50 C, the top flow of our fit, is not marked as qualified there. We left out 12 CFM at 30 C.
2. NVIDIA. *RTX PRO 6000 Blackwell Server Edition GPU Accelerator, Product Brief*. SP-12355-001_v02, 2025. Tables 2-6 and 3-1.
   Stated by the maker. The limit of 80 C is taken to be the same in each row.
3. H. Modi and others. *Experimental Study of Improved Chassis and Duct Redesign for Air-Cooled Server*. 22nd IEEE ITherm, 2023.
   [doi:10.1109/ITHERM55368.2023.10177651](https://doi.org/10.1109/ITHERM55368.2023.10177651). Figures 9 to 12, measured. Its
   watts are not given and taken as steady.
4. M. Zapater and others. *Leakage-Aware Cooling Management for Improving Server Energy Efficiency*. IEEE Transactions on Parallel
   and Distributed Systems 26(10), 2015. [doi:10.1109/TPDS.2014.2361519](https://doi.org/10.1109/TPDS.2014.2361519). Figures 8 and
   10, measured.
5. O. Esan. *Experimental Thermal Characterization and Comparison of Direct Liquid Cooling and Air Cooling for a High-Density GPU
   Server Thermal Test Vehicle*. Master's thesis, University of Texas at Arlington, 2026.
   <https://mavmatrix.uta.edu/mechaerospace_theses2/8>. The abstract alone.
6. J. Stojkovic, C. Zhang, I. Goiri, E. Choukse, H. Qiu, R. Fonseca, J. Torrellas, R. Bianchini. *TAPAS: Thermal- and Power-Aware
   Scheduling for LLM Inference in Cloud Platforms*. ASPLOS 2025,
   [doi:10.1145/3676641.3716025](https://doi.org/10.1145/3676641.3716025), read as arXiv:2501.02600v1. Figure 9 and the text on
   servers whose GPUs differ. The flow of 840 CFM is that which NVIDIA's user guide of the DGX A100 states, and 400 W a GPU is
   ours.
7. M. Ibrahim. *Characterization of Server Thermal Mass*. ElectronicsCooling, 19 December 2013 (trade journal).
   <https://www.electronics-cooling.com/2013/12/characterization-server-thermal-mass/>. Figures 2 and 3, measured.
8. A. Heydari and others. *Experimental evaluation of direct-to-chip cold plate liquid cooling for high-heat-density data
   centers*. Applied Thermal Engineering 239, 2024, 122122.
   [doi:10.1016/j.applthermaleng.2023.122122](https://doi.org/10.1016/j.applthermaleng.2023.122122). Figure 5, measured.
   <https://par.nsf.gov/servlets/purl/10529800>.
9. V. Radmard and others. *Performance analysis of corrosion resistant electroless nickel-plated impinging computer numerical
   control manufactured liquid cooling cold plate*. Journal of Electronic Packaging 145, 2023, 021001.
   [doi:10.1115/1.4054972](https://doi.org/10.1115/1.4054972). Figure 10, measured.
   <https://par.nsf.gov/servlets/purl/10435668>.
10. P. Shahi and others. *Thermal, hydraulic and reliability analysis of single-phase liquid coolants for direct-to-chip cold
    plate cooling in high-performance computing systems*. InterPACK 2023,
    [doi:10.1115/IPACK2023-110576](https://doi.org/10.1115/IPACK2023-110576). Table 7 and figures 10 to 16, one for each coolant,
    measured. <https://par.nsf.gov/servlets/purl/10537461>.
11. Open Compute Project. *OAI system liquid cooling guidelines*, March 2023 (guide of an industry group). Figures 7 and 8, and
    6.3.3.
12. S. Alkharabsheh, B. Ramakrishnan, B. Sammakia. *Failure analysis of direct liquid cooling system in data centers*. InterPACK
    2017, [doi:10.1115/IPACK2017-74174](https://doi.org/10.1115/IPACK2017-74174). Figures 4 to 9, measured.
    <https://par.nsf.gov/servlets/purl/10058025>.
13. J. Fernandes, R. Eiland, B. Nagendran, V. Mulay, D. Agonafer. *Effectiveness of Rack-Level Fans, Part II: Control Strategies
    and System Redundancy*. Journal of Electronic Packaging 139(4), 2017, 041012.
    [doi:10.1115/1.4038014](https://doi.org/10.1115/1.4038014). Table 7, measured.
14. U. Puvvadi, A. Desu, T. Stachecki, S. Alkharabsheh, K. Ghose, B. Sammakia. *Flow Disruptions and Mitigation in Virtualized
    Water-Cooled Data Centers*. IEEE INDIN 2019, 1435-1442.
    [doi:10.1109/INDIN41052.2019.8972096](https://doi.org/10.1109/INDIN41052.2019.8972096). Figure 4, measured. The watts are
    those of [12].
15. U. Chowdhury, M. Sahini, A. Siddarth, D. Agonafer, S. Branton. *Characterization of an Isolated Hybrid Cooled Server With
    Failure Scenarios Using Warm Water Cooling*. InterPACK 2017,
    [doi:10.1115/IPACK2017-74028](https://doi.org/10.1115/IPACK2017-74028). <https://par.nsf.gov/servlets/purl/10058018>. Figures
    6 to 9, measured.
16. A. Siddarth, R. Eiland, J. Fernandes, D. Agonafer. *Impact of Static Pressure Differential Between Supply Air and Return
    Exhaust on Server Level Performance*. 17th IEEE ITherm, 2018.
    [doi:10.1109/ITHERM.2018.8419536](https://doi.org/10.1109/ITHERM.2018.8419536). Table 1 and figures 15 to 18, measured.
17. S. Khalili and others. *Impact of Server Thermal Design on the Cooling Efficiency: Chassis Design*. Journal of Electronic
    Packaging 141(3), 2019, 031004. [doi:10.1115/1.4042983](https://doi.org/10.1115/1.4042983). Figures 4, 10 and 13, measured.
18. J. H. Lienhard V, J. H. Lienhard IV. *A Heat Transfer Textbook*, 6th edition, 2024. <https://ahtt.mit.edu>.
19. V. Fishman. *The treacherous streams*. ElectronicsCooling, February 2001 (trade journal). Its text.
    <https://www.electronics-cooling.com/2001/02/the-treacherous-streams/>.
20. N. B. Abera, Y. Chen. *Coordinated Cooling and Compute Management for AI Datacenters*. arXiv:2601.08113v2, 2026, preprint.
    Tables I and II.
