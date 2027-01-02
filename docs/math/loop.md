# Loops of coolant and exchangers: the equations, line by line

Each equation that the code has for a loop, with its units, where it comes from, where it holds, and the function that has it.
What we worked out is marked **ours**. Where no test is named with such a number, nothing in this repository works it out again.
**Measured**, **simulated**, **stated** by a maker or guide and **preprint** say what a source is. A number that nobody measured
is **invented**. Numbers in brackets are [sources](#sources). What the model assumes because nobody has shown it is in [the
stand-ins](../stand-ins.md).

Flows Q are in m3/s, pressures in Pa, temperatures in C, heat in W. A loop is pumps, an exchanger to the water of a facility, and
**branches** side by side: trays, some behind the manifold of a rack, or the cooled doors of [racks](room.md). What goes on inside
a tray belongs to the tray. It says what it lets through and what heat it gave, and is told its flow and the temperature.

## Flow

Package `loop`. It is settled at once in each step, as water in pipes gets there in seconds.

### L1. A path

    dp = r Q^a,    y = r^(-1/a),    Q = y dp^(1/a)

A path is given by one point, a flow and its drop (`Path`). A branch is given by what passes at 1 kPa (`Input.Passes`), 0 if it is
pulled or shut, less if it is clogged. a (`Exponent`) is one number for the whole loop.

- **From:** the usual form. a is 1 for slow, smooth flow and 2 for bends and valves.
- **Fits to published points** (ours): 1.57 for two manifolds of racks with their disconnects [2], 1.4 to 1.85 for the loops of
  trays with 14 plates and 1.8 for disconnects [9], 1.71 for a plate with fittings [10], 1.60 for eight plates side by side [11],
  simulated. **1.7 is what we would take**, and 1.4 to 1.85 what we would try.
- **Left out:** that warmer coolant is thinner. From 32 to 45 C the drop fell by 6 % [10].

### L2. How branches share

    side by side: y = sum of y_i        behind a manifold: y' = (r_m + y^(-a))^(-1/a)
    share of branch i = (y'_m / sum of y') (y_i / y_m)

`Model.divide`. The shares do not depend on the flow, so nothing is searched for. With all shut, nothing flows.

- **From:** derived. It is exact with one a for all, and no height matters in a closed loop.
- **It has all slots of a manifold alike.** In a long thin one of 30 servers the top got 28 to 33 % more than the bottom [3],
  simulated, and 2 % with a better one. To say so, give the branches of one rack other numbers.

### L3. Pumps

    push = N (H s^2 - f Q^2)            in series
    push = H s^2 - f (Q / N)^2          side by side,   f = Falls / At^2
    push = (r_unit + r_beyond) Q^a

`Model.pump`. N run at the speed s, 0 to 1. The control holds one of three things (`Hold`): the speed, the pressure over all that
lies beyond `Unit`, or the flow. If the pumps cannot, they run at full speed and the flow is what they make.

- **From:** the laws of pumps, with the curve of one pump as a constant and a square. The last case has one root, as pumps give
  less the more flows and paths take more.
- **How much of the drop all branches share** decides what a pulled tray does to the others, and few publish it. From one rack [1]
  0.2 to 0.5 of the drop beyond the unit follows (ours); 0.3 is what we would take (`Common`).
- **A pump that waits takes over at once** from one that stands or has lost its feed, and gives its place back as soon as that can
  run again: the first N that can run do (`plant`). A real unit needs some seconds to see it and to speed up. To play one that
  has no such control, say with `pumps/run` how many are left.
- **Left out:** a bypass or a least flow, which matters with most trays shut; what a pump that stands resists; and the heat of the
  pumps, which goes to no place.

## Heat

### L4. Two halves of the coolant

    (C/2) (T_r' - T_r) / h = P + K (T_s' - T_r')
    (C/2) (T_s' - T_s) / h = K (T_x - T_s')
    T_x = max(T_set, T_r' - e K_min (T_r' - T_f) / K),   never above T_r',   T_set at least the dew point + 2 K

`Model.Step`. T_s goes to the branches and T_r comes back, C is the heat that the coolant stores for a degree, K = rho c Q what it
carries, P the heat that the branches gave, T_f the facility's water. ' is the end of the step of h seconds.

- **From:** balance of heat, ours. It is kept at any h, as the loop adds just what its branches say that they gave.
- **The two halves are ours**, and stand for the way there and back. A real loop is a pipe: a change arrives late and all at once,
  here at once and bit by bit.
- **A device is stepped apart from the loop**, with the supply of the step before. That swings if steps are long. `Longest` is the
  step in which a quarter of the supply half is replaced: V / (8 Q). For 150 l and 130 l/min that is 8.7 s.
- **A loop cools a loop:** T_f and the flow of the far side are then the supply of the other loop before the step, and what its
  branch gets. The heat that the first gives up is what the second gets in that same step, so none is lost between them. The first
  is a branch of the second by `passes`. The far side counts as water in X1, also if it has glycol, which is 3 % off.
- **Facility lost:** the coolant warms by P / C, and by the devices' own heat besides.
- **Rule of 2 K:** [12], page 17. `Wet` says that a supply is below the dew point all the same, as when it was cold before.

### L5. Chillers

    T_x = max(T_set, T_r' - n W / K),   never above T_r'
    n = sum over those that cool of the mean of u over the step,   u' = min(1, u + h / t_ramp)
    draw = P_x / COP,   shared by u

`chilled` in `loop/loop.go`, in place of the exchanger in L4, with n from `chilling` in `plant/chiller.go`. W is the heat that
each takes at most, u how far it has come up, 0 to 1, t_ramp its `ramp`, and P_x the heat that they took. A chiller without
power, or that is off, is at 0 at once. Once it has both again it waits for its restart, and then u rises in a straight line. The
mean is that of the line, so a step may go past its end. With a `ramp` of 0 a chiller takes all of W from one instant to the next.
At rest u = 1.

- **From:** the definition of COP, and a balance of heat (ours). The straight line is ours too, and 180 s, which stands where a
  file says no `ramp`, is **invented**.
- **A real one is not like that:** its W and COP hang on the temperatures of the water and of what it rejects heat to, and on
  its load. It starts one compressor after another and does not run at all below some part of its load. None of it is here.
- **The restart is not known to us.** So a file has to say it.
- **Compared with nothing.** The tests hold that no heat is lost, and that steps of 1 min and of 0.1 s agree within 0.5 K, and
  on the way up steps of 1 s and of 0.5 s within 0.05 K.

### L6. Dew point

    g = ln(RH / 100) + 17.625 T / (243.04 + T),    T_dew = 243.04 g / (17.625 - g)

`DewPoint`. From [8], whose vapour pressure is within 0.4 % from -40 to 50 C. RH is in %.

## Exchangers

Package `exchanger`. It serves the unit of a loop, the coil of an air handler and the door of a rack.

### X1. What passes

    N = UA / K_min,  c = K_min / K_max,  e = (1 - exp(-N (1 - c))) / (1 - c exp(-N (1 - c))),   e = N / (1 + N) if c = 1
    1 / UA = ((1 - x) (Q_h / Q_h0)^-n + x (Q_c / Q_c0)^-m) / UA_0

`Exchanger.Passes` returns e K_min, W/K for each degree between the two streams as they come in. `Rate` turns a line of a data
sheet into UA_0. x (`ColdPart`) is the part of the cold side in the resistance, at the flows Q_h0 and Q_c0 of that line. If one
side stands nothing passes.

- **From:** the textbook's result for counterflow, and two films in a row with the wall left out (ours).
- **A coil is no pure counterflow.** UA is then a number that stands for it, and e is some hundredths too high.
- **Where nothing is known** x = 0.5 and n = m = 0.7, both **invented**; for coils in air 0.2, 0.5 and 0.8 met two doors.
- **It takes UA not to change with temperature or load.** One example of a guide bends by 10 % with load [6].

### X2. A valve that holds a set point

    leaves = min(shut(T_in), max(T_set, full(T_in)))
    full(T_in) = T_in - e K_min (T_in - T_far) / K,   shut(T_in) = T_in

`Cooled.Out`. It cools as far as it can and never warms. `full` and `shut` are the straight lines (`Line`) that leave the coil
with its valve open and shut. A coil that stores heat has others, see [R7](room.md). Where such streams go round into the place
that they are drawn from, `Settle` finds the one temperature in closed form, piece by piece.

## Compared with what others published

`go test -v -run Published ./loop ./exchanger` prints each number with its source, theirs, ours, the error we allow, and whether
it is a fit, a test, or a computation of the same equations by hand or by another program. A miss is kept as one. We knew the
numbers before we wrote down what we allow, so none is a blind test.

| What | Fit or test | Result |
|---|---|---|
| Six loops, 45 l/min held, three pulled one after the other: drop and speed [1] | Fit at 6 and 3 loops | At 5 and 4: 13.5 and 17.8 psi for 13.6 and 18.0. **Any a from 1.4 to 2 does that**, so it says nothing of a |
| 60 kPa held, 5, 4 and 3 loops: flow of a loop by that with six [1] | Test, with 0.3 shared | 1.05, 1.10, 1.15. From the measured drops of the loops 1.06, 1.09, 1.10 follow with the exponent 1.57 (worked out, and so no test of that). **Missed by the unit's meter:** 1.17 and 1.29. The paper's own three ways disagree |
| One of two pumps in series lost [5] | Test, but a weak one: a from 1.55 to 2.1 does it | 0.67 of the flow for 0.68 |
| Conductance of a liquid-to-air unit at 55 and 94 l/min from 80 [4] | Test, invented x and n | 6.5 and 8.0 for 6.3 and 7.9 kW/K. The flow of air did not change, so **the far side was never tested** |
| Its effectiveness [4] | Fit at 80, test at 55 and 94 | Within 0.02 |
| Approach at 1.5 l/min a kW [6], stated target | Test, from an example at 0.45 l/min a kW | Within 1 K of 5 K |
| 100 l that lost their facility [7], an example | By hand | 641 s for 628 s: the half of the loop that goes out lags behind the one that comes back, and the step counts |
| Top and bottom of a long manifold [3], simulated | Test | **Missed:** 1.31, and we have 1 |
| Dew point of two states of air [8] | Another program | Within 0.05 K |

The rows of [6], [7] and [8] are arithmetic, and say nothing of a real loop. Six ports of one manifold were 0.2 to 0.5 l/min
apart [2, figure 3], and here they are all alike.

**Not compared**, as a number that it needs is not published: racks that lost facility water had their fans at full speed after
1189 s [13] and 1872 s [14] in like tests of one laboratory, without the volume of the loop. A time of that kind is good to
a factor of 1.6 then. How flow falls once pumps stop was measured as gone within 10 to 20 s [5]; here it is gone at once.

## What speaks against it

- Two racks are all that was measured of the flow, both from one laboratory, and no row or hall.
- No measured time of a GPU tray to a limit after a loss was found. Such a time from this model is a computation.
- Leaks, air in the coolant, water hammer, height and coolant that boils are left out.

**What would refute it:** in a rack at a held pressure, a pulled tray that changes the others' flow by more than twice, or less
than half, of what the shared part says; a loop without its facility whose first rise is off P / C by more than 15 %; or an
exchanger that passes more than 10 % less than X1 has at half of the facility's flow.

## Sources

Read in the parts named, in December 2026. This repository has no copies. An address at par.nsf.gov is the authors' copy.

1. A. Heydari, A. Gharaibeh, M. Tradat and others. *Guidelines and experimental hydraulic performance evaluation for single-phase
   CDUs under steady and transient events*. IEEE ITherm 2023.
   [doi:10.1109/ITHERM55368.2023.10177633](https://doi.org/10.1109/ITHERM55368.2023.10177633). Figures 3 and 5, measured.
   <https://par.nsf.gov/servlets/purl/10435660>.
2. P. Shahi, A. Heydari, P. Bansode and others. *Experimental and CFD analysis of a rack manifold for high power density
   liquid-cooled rack*. InterPACK 2023, [doi:10.1115/IPACK2023-114351](https://doi.org/10.1115/IPACK2023-114351). Figures 2 (drop)
   and 3 (ports), measured. <https://par.nsf.gov/servlets/purl/10537453>.
3. M. Kadhim, N. Kapur, J. Summers, H. Thompson. *Rack level study of hybrid liquid/air cooled servers: The Impact of Flow
   Distribution and Pumping Configuration on Central Processing Units Temperature*. Heat Transfer Engineering 41, 2020, 1683.
   [doi:10.1080/01457632.2019.1640467](https://doi.org/10.1080/01457632.2019.1640467). Simulated.
4. A. Heydari and others. *Parameters of performance: a deep dive into liquid-to-air CDU assessment*. Case Studies in Thermal
   Engineering 64, 2024, 105461. [doi:10.1016/j.csite.2024.105461](https://doi.org/10.1016/j.csite.2024.105461). Table 4 and
   figure 11, measured. <https://par.nsf.gov/servlets/purl/10611018>.
5. S. Alkharabsheh, B. Ramakrishnan, B. Sammakia. *Failure analysis of direct liquid cooling system in data centers*. InterPACK
   2017, [doi:10.1115/IPACK2017-74174](https://doi.org/10.1115/IPACK2017-74174). Figure 4 and the text, measured.
   <https://par.nsf.gov/servlets/purl/10058025>.
6. Open Compute Project. *Liquid to liquid CDU test methodology and performance rating*, revision 1.0, 2024 (guide). Figure 6, an
   example and no measurement.
7. Open Compute Project. *Modular technology cooling system for "cloud scale"*, 2025 (guide). Appendix H.
8. O. Alduchov, R. Eskridge. *Improved Magnus' form approximation of saturation vapor pressure*. DOE/ER/61011-T6, 1997.
   [doi:10.2172/548871](https://doi.org/10.2172/548871). Table II, and its error in table III.
9. A. Heydari and others. *Experimental evaluation of direct-to-chip cold plate liquid cooling for high-heat-density data
   centers*. Applied Thermal Engineering 239, 2024, 122122.
   [doi:10.1016/j.applthermaleng.2023.122122](https://doi.org/10.1016/j.applthermaleng.2023.122122). Figure 6, measured.
   <https://par.nsf.gov/servlets/purl/10529800>.
10. V. Radmard and others. *Performance analysis of corrosion resistant electroless nickel-plated impinging computer numerical
    control manufactured liquid cooling cold plate*. Journal of Electronic Packaging 145, 2023, 021001.
    [doi:10.1115/1.4054972](https://doi.org/10.1115/1.4054972). Figure 9, measured.
    <https://par.nsf.gov/servlets/purl/10435668>.
11. Open Compute Project. *OAI system liquid cooling guidelines*, March 2023 (guide). Section 6.2, simulated.
12. ASHRAE TC 9.9. *Water-cooled servers: common designs, components, and processes*, 2019 (white paper). Pages 12 and 17.
13. U. Puvvadi, A. Desu, T. Stachecki, K. Ghose, B. Sammakia. *An Adaptive Approach for Dealing with Flow Disruption in
    Virtualized Water-Cooled Data Centers*. IEEE CLOUD 2019, 296.
    [doi:10.1109/CLOUD.2019.00057](https://doi.org/10.1109/CLOUD.2019.00057).
    The text on a stopped pump of the facility's side, measured. <https://par.nsf.gov/servlets/purl/10162330>.
14. U. Puvvadi, A. Desu, T. Stachecki, S. Alkharabsheh, K. Ghose, B. Sammakia. *Flow Disruptions and Mitigation in Virtualized
    Water-Cooled Data Centers*. IEEE INDIN 2019, 1435-1442.
    [doi:10.1109/INDIN41052.2019.8972096](https://doi.org/10.1109/INDIN41052.2019.8972096). Figure 5 and the text, measured.
    <https://par.nsf.gov/servlets/purl/10162329>.
