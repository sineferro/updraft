# Power: the equations, line by line

Each equation that the code has for power, with its units, where it comes from, where it holds, and the function that has it.
What we worked out is marked **ours**. Where no test is named with such a number, nothing in this repository works it out again.
**Measured**, **stated** by a maker and **preprint** say what a source is. A number that nobody measured is **invented**. Numbers
in brackets are [sources](#sources), with what was read of each. What the model assumes because nobody has shown it is in [the
stand-ins](../stand-ins.md).

Watts are W, temperatures C, times s. Loads, shares, speeds and clocks are parts of a full one and have no unit.

## In a device

Package `inside`. Within a step power comes first, with the temperatures and the caps that the step before left. So nothing here
depends on what it causes in the same step.

### P1. What a part draws

    P = P_idle + l (P_busy - P_idle) c^k + g (T - T_ref)

`Part.draw` in `inside/power.go`. P is 0 for a part that is off or has no power, and the first and the last term together are
never below 0 (ours).

| Symbol | Is | Unit | In `Part` or `Input` |
|---|---|---|---|
| P_idle, P_busy | the draw without a load, and with all of it at full clock, both at T_ref | W | `Idle`, `Busy` |
| P_idle again | the same while work is set up on the part, if that differs | W | `Ready`, and `Input.Ready` for when |
| l | load, 0 to 1: a share of watts, as a mean over the step | 1 | `Load` |
| c, k | clock as a part of the one at which P_busy was measured, and its exponent | 1 | `ClockExponent` |
| g, T_ref | more draw for each degree, by leakage, and from where it counts | W/K, C | `Leaks`, `LeaksFrom` |

- **From:** two states and a load between them is the usual form. The power of the clock is a fit, as in [1], equation 2. The
  linear leakage is ours: a straight line in place of the curve in [2].
- **Load is no utilization.** With the 1.86 kW idle and 8.43 kW full of an 8-GPU system [3, table 1], GPU utilization as l is
  off by -10 to +11 % on three jobs (ours). So l means a share of watts.
- **k goes with the work, and 2 is our choice between two measurements.** For language models on one H100 c^1.5 is within 0.013 of
  the law that [1] **fitted**, for clocks from 0.6 to 1 (preprint). 15 runs chose its form (table 11), and its numbers are from a
  joint fit of 253 (table 13). How far that law is from what was measured is another matter. A dense matrix product on an H100
  that held caps of 200 to 700 W had clocks that fit a k of 2.0 if the board idles at 70 to 78 W, and of 2.4 if at 126 W [4,
  figure 3a] (preprint, measured, read from the drawing; its idle draw is not given). 1.5 to 2.5 is what we would try.
- **g is 0 unless somebody has a number.** On a K20 board of 2012 the leakage was a curve that rose by 17 W from 30 to 90 C [2]
  (measured). A straight line holds over some 30 K of it (ours). For a modern GPU no measurement at a fixed clock was found.
- **Idle has two states.** One H100 drew 72 W with nothing loaded and 122 W with a job's context open [12, page 4]
  (preprint, measured).

### P2. A cap

    P = min(P_free, max(P_cap, P_least))
    c = ((P - P_idle - g (T - T_ref)) / (l (P_busy - P_idle)))^(1/k),  from 0 to 1

`Part.draw`, and `Part.clock` for the exponent alone. P_free is P1 at c = 1. `Cap` is P_cap, and `Lowest` is P_least, which no
cap takes the part below while it works. Without a load c is 1.

- **From:** ours. The cap acts on the clock, and P1 is solved for it.
- **The exponent changes only the clock that is told, never the watts.** Example, with 126 W idle, 700 W busy at 1860 MHz and a
  cap of 400 W: k of 1.5, 2 and 2.3 give 1136, 1285 and 1348 MHz, where 1380 was measured [4]. The idle draw is that of
  other hosts [1, table 13]; this one point then asks for 2.5.
- **It acts at once.** What a real cap needs to act, and what it lets pass meanwhile, is not modeled. Under a cap leakage shows
  as lost clock and not as heat.
- If P_cap is below what the part draws without a load, the cap is not kept: c is 0 and the draw is P_idle and leakage.

### F1. What a fan or pump draws

    P = P_0 + P_1 s^3

`Mover.draw`, for each that is on. P_0 is `Still` and P_1 `Turning`, in W. s is the speed as a part of the highest: **speed and
not duty**.

- **From:** the cube follows from the affinity laws of fans. The constant is a fit.
- **Compared with** measured servers: 7.0 + 70.8 s^3 gives 7.7, 16.5, 45.1 and 77.8 W for 9, 15, 45 and 78 W of five fans, read
  off figure 6 of [5] to 1 W. 7.5 + 39.4 s^3 is within 1.2 W of nine points from 9.5 to 46 W [6, figure 9]. Both are fits of two
  numbers, and no tests.
- Pressure changes the draw at the same speed, which is left out.

### P3. How supplies share, and what they lose

    given_i = G w_i / sum of w_j over the supplies that work,   G = sum of P + sum of P_fan
    x_i = given_i / R_i
    drawn_i = given_i + R_i (a + b x_i + c x_i^2)

`Model.power` in `inside/power.go`, `Curve.Watts` in `loss/loss.go`. R is `Rated`, in W. a, b and c have no unit.

- **The weight w_i** is R_i, so that all that work have the same x. If the device's feeds share unevenly, as `Shares` has it, w_i
  is R_i s_f / (sum of the R on feed f), with s_f the share of its feed. So each feed gives its share while all supplies work; one
  that is out leaves its feed with less; and a lost feed leaves all of it to the others (ours).
- **From:** a constant, a linear and a square part are the usual losses of a converter.
- **It holds for x from 0.1 to 1.** Fitted to four measured points of a supply of 3 kW each, it misses by 0.11 points of
  efficiency at worst [7] (ours; four points and three numbers, so no test). Leave one point out and it misses that by 0.2 inside
  and 0.7 at the ends. **Near no load it is too high:** one supply (SO-2522) lost 5.9 W with no load, where the fit has
  22.7 W. In between it errs the other way: at 5 % of its load that supply lost 28.9 W, and the fit has 23.1 W.
- **Why no straight line:** a lost feed doubles x. With the numbers of one measured supply (SO-2198) a load of 8 kW on six and
  then on three supplies of 3 kW loses 321 and then 378 W. A line through the same points falls, from 374 to 336 W.
- **N+1 and N+N are not said anywhere.** They follow from how many supplies there are, and on which feeds.
- **A share between feeds** is even unless you have a number. Up to 65 to 35 was seen on servers with two cords
  [8, page 3] (measured). Within a shelf that balances actively it is a few percent.
- A supply above its rating goes on, with x above 1. A limit of its own is [O1](limits.md).

`Fit` in `loss/loss.go` finds a, b and c from points of an efficiency curve, by the least sum of
(1/efficiency - 1 - a/x - b - c x)^2. It is refused if the loss would be below 0 anywhere.

### P4. What each feed gives

    D_f = sum of drawn_i over the supplies on feed f

`Power.Feeds`. The feeds' sum is what parts, movers and losses take, to rounding (test: 20 000 random devices, to 1e-12 of it).

## From the mains to a device

### P5. A tree of feeds

    G_n = sum of D_c over the feeds c that hang on n + what devices draw from n
    D_n = G_n + R_n (a + b G_n / R_n + c (G_n / R_n)^2)
    D_n = 0 if n is off, or if one is off that it hangs on
    M_n = (D_n / R_b)^2 + sum over swings j of (A_nj / R_b)^2 v_j

`Tree.carry` in `feeds/feeds.go`. D_n is what feed n draws and G_n what it gives, both in W. The loss is that of a transformer or
of cables, by P3's form. M_n is the mean square of the load of its breaker, which E1 takes, with R_b the breaker's rating in W.
A_nj is the sum of the amplitudes of swing j over all that hangs behind n, in W, and v_j the variance of its wave within the step.

- **From:** the balance of power at each node. Leaves first, so one pass is enough. Amplitudes add where loads swing in step, as
  those of one job do. Variances add where they know nothing of each other (derived). How a swing changes the losses is left out:
  a quarter of c at most, which is 0.6 to 1.3 % of a rating for the supplies of [7].
- **A PDU is no node of another kind.** Its inlet, its banks and its outlets are feeds, each on the one before (`plant/pdu.go`).
- **Watts stand for amperes** where no feed names a line: the voltage is constant, the lines are alike and the power factor is 1.
  At 20 % of its load and above a measured supply had a power factor of 0.97 or more [7], so of these the lines matter most: with
  loads of 1.2, 0.9 and 0.9 the worst pole gets 1.44 times the heat (ours). P5a has them.

### P5a. Three lines

    W_p = sum of D over the loads on line p + sum of D / 2 over those between p and another + D_3 / 3
    X_p = sum of D over those between p and the line after it - sum of D over those between p and the line before it
    I_p V = sqrt(W_p^2 + X_p^2 / 12)
    M_p = (I_p V / (R_b / 3))^2 + sum over swings j of (the same of A_j)^2 v_j

`feeds/lines.go`, used for each feed that has three lines once any feed names one. W_p is what line p carries in step with its
voltage V to neutral, in W. X_p counts what is out of step with it, and D_3 is what draws from all three alike, the feed's own
loss too. The lines follow each other as L1, L2, L3, L1. I_p V is in VA. Each pole of a breaker has a heat of its own by E1 with
its M_p, and may carry a third of the rating R_b. The first that opens takes the others along. The load that is told is that of
the worst.

- **From:** the sum of currents as vectors (derived, ours). A load D between two lines draws D / (V sqrt(3)), 30 degrees ahead of
  the voltage of one line and 30 behind that of the other. That is D / (2 V) in step and D / (2 sqrt(3) V) across it, with a sign
  for each side.
- **By hand:** alike on all three pairs, a line carries sqrt(3) times the current of one pair, and I_p V is D. All of it on one
  pair, the two poles are at 1.73 times what the sum of watts says; on one line, at 3 times.
- **It holds** for voltages that are alike and 120 degrees apart, and a power factor of 1. Harmonics and the current of the
  neutral are not in it.
- **A UPS makes lines of its own**, and draws from its source alike on each.
- **A transformer passes the lines on as they are, and one between a delta and a star does not.** There the current of a line
  before it is the difference of two behind it, by sqrt(3). For one load D behind it, I_p V of the three lines before it in units
  of D (ours):

  | Load behind it | Here | Between a delta and a star |
  |---|---|---|
  | on a line and neutral | 1, 0, 0 | 0.58, 0.58, 0 |
  | between two lines | 0.58, 0.58, 0 | 0.67, 0.33, 0.33 |

  So for loads on one line the breaker before it opens too soon here. **For loads between two lines the worst line carries 1.15
  times what is said here, with 1.33 times the heat: that breaker opens too late here, or never.** Loads that are alike are right
  in both.
- **Each pole is a body of its own, on the curve of the whole breaker.** If a maker tested with all poles loaded, poles that are
  cold beside a hot one slow a real breaker down, and it opens later than here. By how much we do not know.
- **Losses go by the watts of all lines** (P5). With all of the load on one line the square part is up to 3 times as much, and
  between two up to 2 times.
- **A cap goes by watts** (`capping/capping.go`), so a line can open a breaker while all three together are below the cap.
- **Test:** 2000 random trees against currents that are added as complex numbers (`TestLinesAgainstVectors`).

### P6. A transfer switch and a generator

    the first is dark for t_w:                              it calls for the generator behind the other
    it has called, and the other has power:                 turns to the other, and gives nothing for t_g
    the first has power for t_r, or while the other is dark: turns back, and gives nothing for t_g
    a generator that is called for:                         gives power after t_s

`feeds/standby.go`. t_w is `waits`, t_g `gap`, t_r `returns` and t_s `starts`, all in s. A time that is interrupted begins anew.
In P5 a feed behind a switch hangs on the one that it is turned to, and gives nothing in the gap.

- **From:** ours, a list of what happens in which order. No equation is in it, and it has been compared with no real switch.
- **Each has an instant**, at which `Tree.Step` ends, so no length of step changes them by more than some microseconds (tests).
- **The times are the file's.** One paper says that the whole switch-over to a generator takes 10 to 20 s, so t_w, t_s and t_g
  together: source 9 of [limits](limits.md), page 1. We know
  no source for the others, so there is no number that is taken if one is left out.
- **A generator is a source without a limit** but for its breaker. That its voltage and speed fall when much is put on it at once,
  that it may give less when it is hot, its fuel, and that it runs on to cool down are left out. More than one side by side
  are one here, with the rating of all.
- **Refused:** a switch whose first hangs on a generator. That runs only while a first is dark, so it would start and stop for
  ever.

### E1. A breaker

    d theta / dt = (m^2 - theta) / tau,      opens when theta reaches k

`body` in `breaker/body.go`. m is the load as a part of the rating, theta the heat, as the square of the load that would hold it
there. For a step of h seconds in which the mean of m^2 is M:

    theta(t + h) = M + (theta - M) exp(-h / tau)
    time to open = tau ln((m^2 - theta) / (m^2 - k)),  or never if m^2 <= k

- **From:** the balance of one heated body whose heat goes with the square of the current. Ours in this form, and an old one.
- **Any length of step gives the same result for a steady load**, but for the step in which a breaker opens: it goes on heating
  until that step ends, so a long one leaves it hotter than it could get. For a load that swings within a step, M makes the result
  right to within one swing. The mean of m would not do: 1.6 and 0.32 in turn, each for half a second, open the rack's breaker
  below after 3 minutes, and the square of their mean never does (tests).
- **A trip has an instant.** `Breaker.TripsIn` gives it, and `Tree.Step` ends there by itself. So a cascade has the same instants
  at any length of step (test).
- **A start** is as after a long time at a load, at most the rating.

**The numbers.** k and tau are fitted to the points of a trip curve. For a k the best tau is known: with t_i the time of point i
and u_i(k) = ln((m_i^2 - theta_0) / (m_i^2 - k)), any tau has the misses t_i / (tau u_i). `fit` takes the k for which the largest
ratio t_i / u_i is the least multiple of the smallest one, and refuses a curve that the best tau misses by more than a factor of 2
(invented). theta_0 is the square of the load before the maker's tests, which a sheet seldom says. So there are two readings:

| Reading | theta_0 | tau |
|---|---|---|
| `Early` | the coldest that the tests may have begun from | the least t_i / u_i: no point is opened later than the curve says |
| `Late` | the warmest | the greatest: none is opened sooner |

**They are two assumptions, and no bounds.** For the curve of a rack's breaker, read off figure 3 of [9], which does not say
the load before. Its dots are tests by makers, and its lines, which we took, the lower bound of the time for each kind:

| | k | tau | From 0.655 to 1.305 of the rating | Worst miss of the best fit |
|---|---|---|---|---|
| early, tested cold | 1.232 | 69 s | 69 s | 1.52 |
| late, tested at the rating | 1.225 | 432 s | 424 s | 1.18 |

- **Close to the first point there is a cliff.** The first point that we took is 1.11 of the rating with some 1100 s. There
  `Early` opens in 985 to 1100 s after loads of 1 to 0, and `Late` in 1527 to 2248 s. At 1.10 neither ever opens,
  where the paper says in its text that racks sustain 10 % over for around 17 minutes. `Covers` says no below the first point: ask
  it.
- **The drawn line begins sooner**, near 1.02 with some 1900 s. That point was left out: with it the fit from cold misses by
  2.6.
- **`Early` is early on top of early.** The lines of that figure are the lower bound of what the makers' tests gave [9, caption of
  figure 3].
- **What speaks for one body:** a breaker of 1 A, measured at loads from 1.38 to 3.7 of its rating [10]. Fitted to four of the
  loads, 1.4, about 1.95, 2.4 and 3.7 with 65, 35, 22 and 10 s, one body from cold misses them by less than a factor of 1.25.
  That is a fit, and no prediction. That it was cold is our guess, as the text does not say. The lowest is left out: 150 s at
  1.38, beside 65 s at 1.40, is the scatter near the limit. Loads that were switched by hand also added up over the cycles
  there, as they do here.
- **What speaks against it:** a maker's sheet with a cold and a warm band [11, page 92 of the PDF] (stated, and called
  preliminary there). The times within a band differ by a factor of 3.4 to 4.5 at 3 times the rating. Fitted to one edge of the
  cold band, one body opens 2.0 to 3.0 times later than the same edge of the warm band has it from 1.4 of the rating on, and up to
  10 times at 1.3 (ours). Fitted to both from 1.5 on, it misses by up to a factor of 1.4 there, and by more than 2 near the limit.
- **Beside it:** breakers of a standard class are said to hold 1.6 for at least 30 s in a system that loads them to 0.8 before
  [8, page 3]. From there early has 25 s and late 157 s.
- **Electronic trips are not heated bodies.** Neither are the magnetic parts that open at once at several times the rating.
  `Covers` tells which loads the curve speaks of.

## The numbers

`exp`, `ln` and powers are in `internal/num`, as package `math` gives other bits on other processors. x = n ln 2 + r, and
Taylor's series for e^r to the 13th power; ln m = 2 artanh((m - 1)/(m + 1)), with 12 terms. Compared with 300-bit arithmetic at
20 000 points: `Exp` is off by at most 2^-52 of its result, and `Log` by 2^-51. Every product is rounded by itself, so the
results have the same bits on amd64 with and without fused products and in WebAssembly, as tests with a hash of them show. CI
runs them on arm64.

## Sources

Read in the parts named, in December 2026. This repository has no copies.

1. J. Wang, J. Singh, H. Xu, X. Li, M. Yan, S. Liu, Y. Li, Y. Chen, W. Cui. *LLM-PowerTrace: A Dataset of Time-Resolved GPU Power
   Traces for AI Compute*. arXiv:2610.38315v1, 2026, preprint. Equation 2, tables 11, 13
   and 14.
2. D. C. Price, M. A. Clark, B. R. Barsdell, R. Babich, L. J. Greenhill. *Optimizing performance-per-watt on GPUs in high
   performance computing*. Computer Science - Research and Development 31(4), 2016, 185-193.
   [doi:10.1007/s00450-015-0300-5](https://doi.org/10.1007/s00450-015-0300-5), read as arXiv:1407.8116v3. Pages 5 and 7.
3. I. Latif, A. C. Newkirk, M. R. Carbone, A. Munir, Y. Lin, J. Koomey, X. Yu, Z. Dong. *Single-Node Power Demand During AI
   Training: Measurements on an 8-GPU NVIDIA H100 System*. IEEE Access 13, 2025, 61740-61747.
   [doi:10.1109/ACCESS.2025.3554728](https://doi.org/10.1109/ACCESS.2025.3554728). Table 1, read in the preprint
   arXiv:2412.08602v2, which has the title *Empirical Measurements of AI Training Power Demand on a GPU-Accelerated Node*.
4. A. Ujeniya, J. Eitzinger, G. Hager, G. Wellein. *Architectural Trade-offs in the Energy-Efficient Era: A Comparative Study of
   power-capping NVIDIA H100 and H200*. arXiv:2604.11391v2, 2026, preprint. Figure 3a, page 8.
5. H. Modi, P. Shahi, V. S. Simon, L. S. R. Chintaparthy, G. Gupta, A. Sivakumar, S. Saini, P. Bansode, D. Agonafer.
   *Experimental Study of Improved Chassis and Duct Redesign for Air-Cooled Server*. 22nd IEEE ITherm, 2023.
   [doi:10.1109/ITHERM55368.2023.10177651](https://doi.org/10.1109/ITHERM55368.2023.10177651). Figure 6.
6. M. Zapater, O. Tuncer, J. L. Ayala, J. M. Moya, K. Vaidyanathan, K. Gross, A. K. Coskun. *Leakage-Aware Cooling Management for
   Improving Server Energy Efficiency*. IEEE Transactions on Parallel and Distributed Systems 26(10), 2015, 2764-2777.
   [doi:10.1109/TPDS.2014.2361519](https://doi.org/10.1109/TPDS.2014.2361519). Figure 9.
7. 80 PLUS Verification and Testing Reports SO-2011, SO-2198 and SO-2522, 2022 to 2024, measured at 230 V.
   <https://www.clearesult.com/80plus>. In full.
8. Y. Li, C. R. Lefurgy, K. Rajamani, M. S. Allen-Ware, G. J. Silva, D. D. Heimsoth, S. Ghose, O. Mutlu. *A Scalable
   Priority-Aware Approach to Managing Data Center Server Power*. HPCA 2019, 701-714.
   [doi:10.1109/HPCA.2019.00067](https://doi.org/10.1109/HPCA.2019.00067). Pages 3 and 7 to 10 of the PDF.
9. Q. Wu, Q. Deng, L. Ganesh, C.-H. Hsu, Y. Jin, S. Kumar, B. Li, J. Meza, Y. J. Song. *Dynamo: Facebook's Data Center-Wide Power
   Management System*. ISCA 2016, 469-480. [doi:10.1109/ISCA.2016.48](https://doi.org/10.1109/ISCA.2016.48). Section II and
   figure 3, by its drawn lines.
10. Z. Shao. *Employing UPS for Safe and Efficient Power Oversubscription in Data Centers*. Master's thesis, Ohio State
    University, 2013, osu1366050387 at etd.ohiolink.edu. Pages 17 and 32 of the PDF.
11. ABB. *SACE Tmax XT*, catalogue 1SDC210033D0201. Pages 91 and 92 of the PDF, digitized.
12. S. S. Vadari. *The Model Parking Tax: Configuration-Induced Idle Power in GPU LLM Inference Serving*. arXiv:2605.23918v3,
    2026, preprint. Pages 3 and 4.
