# Caps, limits with a time, and batteries: the equations, line by line

What keeps a feed from its breaker, and what goes on once the mains fail. Each equation that the code has for it, with its units,
where it comes from, where it holds, and the function that has it. What we worked out is marked **ours**. Where no test is named
with such a number, nothing in this repository works it out again. **Measured**, **stated** by a maker or a specification and
**preprint** say what a source is. A number that nobody measured is **invented**. Numbers in brackets are [sources](#sources). The
breaker itself and the tree of feeds are in [power](power.md), and what the model assumes because nobody has shown it in [the
stand-ins](../stand-ins.md).

Watts are W, times s. Loads are parts of a rating or a limit and have no unit.

## The mean over a time

    A(w) = (1 / w) x the integral of the draw over the last w seconds

`internal/window`. It is kept as the spans of the steps and not as a running sum, so it does not drift, and the draw may come in
steps of any length. While a draw holds, A goes in straight lines, so the instant at which it passes a level is known exactly
(`Window.PassesIn`). What was before the first span is taken to have been as in it (ours).

## A group of devices under a limit

### C1. One cut, and a wait

    when A > X_cut L:      cap_i = min(A_i, cap_i) - g_i (A - X_target L) / (sum of g),   but not below floor_i
    in force d later, and no other cut before w more have passed

`Loop.cut` and `Loop.Step` in `capping/capping.go`.

| Symbol | Is | Unit | In `Spec` or `Member` |
|---|---|---|---|
| L | the limit | W | `Limit` |
| A, A_i | mean draw of all that hangs on the limit, and of device i, both over the last w | W | the inputs `total` and `drawn` |
| w | what the mean is taken over | s | `Window` |
| d | from a decision until the devices draw less: message, decision, command and the device's own settling | s | `Delay` |
| X_cut, X_target | where it cuts, and to where | 1 | `Cut`, `Target` |
| g_i, floor_i | the device's part of a cut, 0 for one that is only counted, and below what it is never capped | 1, W | `Weight`, `Floor` |

What a device at its floor cannot give, the others give by their weights. If all are at their floors, `State.Short` has the watts
that are missing, and the loop looks again after w.

- **From:** the form is that of two programs in use. One cuts when the draw is above 99 % of a breaker's limit, by the
  difference to a target of 95 %, down to a lowest cap for each device, goes on with others where that is not enough, and lets
  go below a third level [1, pages 6 and 7]. The other takes readings of each second, averages them **over 7 s**, a time that
  was chosen for breakers, acts at 97 % of the limit, and works out the caps from the mean draws of the devices [2, page 10 and
  algorithm 1] (preprint). That a cut is shared by weights, and the wait in this form, are ours.
- **Why the wait:** a loop that cuts again before it has seen its first cut goes far below its target. With w = 7 s and d = 1 s,
  four devices that go from 0.622 to 1.262 of the limit end at 0.37 of it without the wait, and at 0.95 with it (ours; tests).
  The first program reads every 3 s as a cap takes 2 s to settle, and its upper level reads every 9 s for the same reason
  [1, pages 5 to 7].
- **Why from the mean and not from the draw of the instant:** when A passes X_cut after a sudden rise, the draw is far above A.
  D_i - g_i (A - X_target L) is then a cut of X_cut - X_target only, and the rest has to wait for the next one: 0.95 is there
  after 12.8 s and not after 4.8 s (ours). From the means the caps add up to the target at once.
- **How long it takes:** from a steady part a of the limit to b, the cut is decided after w (X_cut - a) / (b - a), and holds d
  later. From 0.622 to 1.262 with 7 s that is 3.8 s + d. The code gives that at the instant, or within one step if the caller
  does not cut its steps there, and settles at the same draw, for steps of 0.1 to 5 s (tests).
- **A device that draws more than its cap** is cut from its cap, so the next cut goes further. Without that it would stay above.
- **What speaks against it:** we found no published draw of a feed under such a loop that is fine enough to compare with. On a
  load that swings, a cap takes the tops alone, and the mean falls further than was asked for: 1.3 and 0.7 of the limit by
  turns, capped to 0.95, have a mean of 0.825. Within d + w after a cut the loop is blind, and what rises then and has no cap is
  not seen.
- **Left out:** groups by priority, which both programs have; a loop above another loop; and devices that go to a safe cap by
  themselves when they hear nothing [2, page 11].

**The delay decides.** What was seen or stated of each part of it:

| Who acts | Time | Source |
|---|---|---|
| a cap of the processor, by the server | 2 s to settle | [1, page 5], measured |
| readings, by a program for a whole hall | under 1 s in the median, rarely 4.5 s; and under 1 s to apply | [2, page 11], preprint |
| a program above the servers, through the node manager of each | a round each 8 s; a server is within its cap in 6 s, and all within 5 % after two rounds | [3, pages 8 and 9], measured |
| from outside of the server, to the GPUs | 2 s to read; 5 s for the brake, 40 s for a cap | [4, table 1], preprint: what its study assumes |

### C2. Letting go

    when A < X_release L for t_hold:   cap_i goes up by X_raise L g_i / (sum of g over those that have a cap)

`Loop.raise`. A cap that reaches the most that its device draws (`Most`) is gone. The step waits d + w as a cut does.

- **From:** a third level against swinging is in [1, page 6]; 5 % below the level of the cut is what [4, page 8] took. Program
  [1] lets go once the draw is below that level, and does not say in how many steps; [2] after a time, some 6 min in its example
  [page 11]. **Small steps are ours.**
- **It does not swing:** `New` takes X_raise only below X_cut - X_release. So one step, from below X_release, never comes to X_cut
  unless the load itself changes. The capped draw at X_target is above X_release, so under a load that stays nothing is let go
  (tests).
- `Hold` and `Raise` have no source. 30 s and 0.05, as in the tests, are invented.
- The time below X_release is counted by whole steps, so a step up may be early or late by one step.

## Limits with a time

### O1. A supply, a shelf, a UPS

    off when A(t_i) > X_i for any i;   on again after t_retry, so many times or always

`Limit` in `overload/overload.go`. A is the mean of the load and not of its square: this is a counter in a controller, and no
heated body as [a breaker](power.md) is. t_i is `Rule.Seconds`, X_i is `Rule.Load`.

- **Stated:**

| What | Off above | Comes back | Source |
|---|---|---|---|
| rack supply, 12 kW | mean of 1.15 for 10 s, 1.20 for 0.1 s | once after 5 s, then stays off; counted anew after 30 min | [5, page 19] |
| rack supply, 3 kW | mean of 3.45 kW for 10 s, 3.6 kW for 0.1 s | every 5 s | [6, page 20] |
| UPS on the mains | 1.25 for 10 min, 1.5 for 1 min; 1.1 for ever, if that is enabled | not said | [7, page 33] |
| UPS on its battery | 1.25 for 1 min | not said | [7, page 33] |

  The limits of [5] are the least that a supply has to have. [6, page 20] also gives a limit for pulses that repeat, at 150 %, and
  one where the current is held, at 155 %. Neither is modeled.
- **How we read "average power is more than X for t":** the mean over the last t. So a load that steps up from below is off
  before t is over: from 0.6 to 1.18 after 9.5 s and not 10. It may also mean a short average that stays above X for t. The two
  differ by the load before, and by loads that swing: 1.6 and 0.9 by turns, 2 s each, never stay above 1.15 for 10 s, and by our
  reading go off after 8.3 s.
- **After a retry** the mean begins from 0 (ours).
- **A swing within a step is not seen.** The rule for 0.1 s needs steps as short as the halves of the swing.
- **It may act before the breaker does.** See the lost feed below.

## When the mains fail

### B1. A supply by itself

    t = t_1 / x

`HoldUp` in `backup/backup.go`. t_1 is the time at the rating, in s, and x the load.

- **From:** a store of energy and a load of constant watts. The table of [5, page 16] is this very line, from 20 ms at the
  rating to 13.33 ms at 1.5 of it (stated, as the least that is allowed). Below the rating it is ours.
- **Use:** a gap that is longer is darkness. Batteries on a rack's bar are told after 4 to 5 ms and are up within 5 ms more
  [8, page 10], so in at most 10 ms: within the hold-up at 1.5 too.
- **Left out:** that a gap leaves a supply with less for the next one. No time of transfer is in the model, as it is the kind's
  own.

### B2. A battery that empties

    du / dt = x^q / t_1,     dark at u = 1

`UPS.lasts`. u is the part that is used, x the load, t_1 the time at the rating in s (`Battery.Full`), q the exponent
(`Exponent`).

- **From:** a full battery at a steady load lasts t_1 x^-q, a power law. It is a fit. That the parts of a
  changing load add up is ours.
- **Compared with** a maker's table [7, page 55] (stated). For 3, 10 and 28 strings of batteries, t_1 and q are taken from the
  times at 20 and 50 kW. At 30 and 40 kW the times are then within 3 % (test). Over all 106 times for 480 V, by watts a string,
  one line with q = 1.243 is within -3 and +13 % (ours). q goes from 1.37 for the shortest times to 1.19 for the longest.
- **Range:** 5 min to 5 h there. No table for the short times of a rack's batteries was found.
- **At no load** it lasts for ever here, and does not in truth.
- **Left out:** age, cold, and rest between two loads.

### B3. A battery that is charged

    du / dt = -1 / T                 while u > k
    du / dt = -u / (k T)             below
    draws P_c T (-du / dt) on top of what the load takes

`Charger.after` and `UPS.Step`. P_c is `Watts`, T is `Seconds`, what filling all of it at P_c would take. k is `Knee`, or what was
used in the outage if that is less.

- **From:** constant current and then constant voltage. The first part is at constant power in [9, page 10], and the second
  falls as e^(-0.18 t) with t in minutes. The form in u is ours.
- **The numbers of that battery:** 20 min at full power after a full discharge, and the decay, give T = 25.6 min and k = 0.217.
  For a whole rack P_c is up to 1.9 kW, with losses, where the load is at most 12.6 kW.
- **It is the first charger of that paper**, which begins at full current after any outage. The one that they put in its place
  begins at 2 A of 5 below a discharge of 50 %, and rises in a line above [9, section III-B]. That one is not modeled.
- **Compared with** the figure 4 of [9], by our reading (measured). With the numbers from the full discharge alone, full power
  lasts 11.3 min after a discharge of 66 % and 5.7 min after 44 %, where 11.8 and 6.3 were measured. **Misses:** after 22 % it
  is 0.1 min for 1.4, and 10 min after a discharge of 11 % it draws 7 W where some 20 were measured, so short discharges are
  over too soon. The paper finds that the time at constant voltage differs by less than 4 min from one depth to another [9, page
  4], where the k T here shrinks with the depth.
- **Why it matters:** charging begins at full power however short the outage was, as was measured there of
  that first charger. After an outage all
  racks do so at once, and that has brought breakers to their limits [9, pages 3 and 4].
- **Left out:** a charger that takes less when the load is high. One UPS charges at 80 % of its rating up to a load of 0.4 and
  at 20 % at full load [7, page 33], and how it goes between is not said.

### B4. A UPS

    on the mains:      draws = given + R (a + b x + c x^2) + charging,     limits of the mains
    on its battery:    draws nothing,                                      limits of the battery
    for t_x after it turns to the other:    gives nothing

`UPS.Step` in `backup/backup.go`; `Tree.Step` in `feeds/feeds.go` has it among the feeds, also one behind another. t_x is
`Transfer`, in s. The loss is P3 of [power](power.md). A UPS that goes over a limit is **dark**. A real one may go to its bypass
instead, as [7, page 33] has limits for that too. To turn to a generator takes 10 to 20 s in all [9, page 1], see P6 of
[power](power.md).

## All of it together: a lost feed

`TestALostFeed` in `capping/story_test.go`. Four devices on two feeds, each with a breaker of 25 kW by the curve of
[power](power.md), part E1. One feed is lost, and the other goes from 0.622 to 1.262 of its rating.

| | The caps hold after | Ends |
|---|---|---|
| no cap | - | the breaker opens after 83 s by the early reading, 512 s by the late one, and all is dark |
| w = 7 s, d = 16 s | 19.8 s | at 0.92 of the rating, for ever |
| d = 42 s, as from outside of the servers | 45.8 s | the same |
| d = 90 s | too late | dark after 83 s |
| d = 16 s, supplies of 2.1 kW and not 2.7 | too late | the **supplies** go off after 9.5 s by their limit of 1.15 for 10 s |
| d = 3 s, the same supplies | 6.8 s | at 0.92 |

It ends at 0.92 and not at 0.95, as the parts give up what the cords had too much, and the supplies then lose less too. All of
this is worked out by the model, of an invented rack. It has been compared with calculation by hand, and with no real one.

## Sources

Each was opened in the parts named, in December 2026. This repository has no copies.

1. Q. Wu, Q. Deng, L. Ganesh, C.-H. Hsu, Y. Jin, S. Kumar, B. Li, J. Meza, Y. J. Song. *Dynamo: Facebook's Data Center-Wide Power
   Management System*. ISCA 2016, 469-480. [doi:10.1109/ISCA.2016.48](https://doi.org/10.1109/ISCA.2016.48). Pages 5 to 7 of the
   PDF, figures 9 and 10.
2. E. K. Ardestani, L. Piga, J. Stojkovic, P. Balaji, M. Ozdal, M. Jimenez Fernandez, M. Dimovska, L. Tadic, H. Shen and others.
   *Provisioning to Runtime Optimization of a 100 MW-Scale AI Cluster*. arXiv:2605.24461v3, 2026, preprint. Pages 10 and 11.
3. Y. Li, C. R. Lefurgy, K. Rajamani, M. S. Allen-Ware, G. J. Silva, D. D. Heimsoth, S. Ghose, O. Mutlu. *A Scalable
   Priority-Aware Approach to Managing Data Center Server Power*. HPCA 2019, 701-714.
   [doi:10.1109/HPCA.2019.00067](https://doi.org/10.1109/HPCA.2019.00067). Pages 7 to 9 of the PDF.
4. P. Patel, E. Choukse, C. Zhang, I. Goiri, B. Warrier, N. Mahalingam, R. Bianchini. *POLCA: Power Oversubscription in LLM Cloud
   Providers*. arXiv:2308.12908v1, 2023, preprint. Pages 6 and 8.
5. Open Compute Project. *Open Rack V3 HPR V2 12kW PSU*, revision 1.0.0, June 2026. Pages 16, 19, 33 and 34.
   <https://www.opencompute.org>
6. Advanced Energy. *Open Rack V3 Power System*, technical reference note, release 1.3. Page 20.
7. Schneider Electric. *Galaxy VS, UPS with Internal Batteries, Technical Specifications*, 990-91318H, 5/2025. Pages 33 and 55.
   <https://www.productinfo.schneider-electric.com>
8. Open Compute Project. *Open Rack V3 HPR V2 72kW Power Shelf*, revision 1.0.0, June 2026. Page 10. <https://www.opencompute.org>
9. S. Malla, Q. Deng, Z. Ebrahimzadeh, J. Gasperetti, S. Jain, P. Kondety, T. Ortiz, D. Vieira. *Coordinated Priority-aware
   Charging of Distributed Batteries in Oversubscribed Data Centers*. MICRO 2020, 839-851.
   [doi:10.1109/MICRO50266.2020.00073](https://doi.org/10.1109/MICRO50266.2020.00073). Pages 1, 3 to 5 and 10 of the PDF; figure
   4 was read by eye, to about 0.3 min and 10 W.

**Not opened:** IEC 62040-3, the standard for a UPS and its transfer, which is sold. Nothing here is taken from it.
