<!-- Generated from the code by make reference. Do not edit. -->

# The scenario file

What happens to a plant, for `updraft run`. [examples/scenarios/lost-pump.yaml](../../examples/scenarios/lost-pump.yaml) is one.

| Key | Value | |
|---|---|---|
| `apiVersion` | text | `updraft/v1`. |
| `kind` | text | `Scenario`. |
| `lasts` | text | How long it goes on, as `10m`. |
| `every` | text | How far the lines of a series are apart. It changes nothing else. A hundredth of all if it is left out. |
| `startsAt` | number | C of everything at the start. If it is left out the plant begins at rest. |
| `acts` | list | What is done, by rising time. |
| `acts[].at` | text | How long after the start, as `1m30s`. |
| `acts[].do` | text | One of the acts below |
| `acts[].of` | text | The name of what it is done to. It may have ranges, as `r{1..20}/n{1..8}` |
| `acts[].to` | number | What some acts take |

What is done at one time is done in the order of the file, and shows from the next step on.

## The acts

| `do` | `of` | `to` |
|---|---|---|
| `airHandler/off` | an air handler, as `hall/crah1` |  |
| `airHandler/on` | an air handler, as `hall/crah1` |  |
| `airHandler/set` | an air handler, as `hall/crah1` | C |
| `airHandler/speed` | an air handler, as `hall/crah1` | 0 to 1 |
| `aisle/open` | a contained aisle, as `hall/c1` |  |
| `aisle/shut` | a contained aisle, as `hall/c1` |  |
| `breaker/close` | the feed whose breaker it is |  |
| `breaker/open` | the feed whose breaker it is |  |
| `cap` | a device for all of its parts, or one of them, as `r1/n1/gpu2` | W |
| `cap/clear` | a device for all of its parts, or one of them, as `r1/n1/gpu2` |  |
| `capping/off` | a program that caps, by its name in `capping` |  |
| `capping/on` | a program that caps, by its name in `capping` |  |
| `chiller/off` | a loop for all of its chillers, or one of them by its number, as `chilled/1` |  |
| `chiller/on` | a loop for all of its chillers, or one of them by its number, as `chilled/1` |  |
| `device/off` | a device, as `r1/n1` |  |
| `device/on` | a device, as `r1/n1` |  |
| `door/open` | the rack whose door it is |  |
| `door/shut` | the rack whose door it is |  |
| `door/speed` | the rack whose door it is | 0 to 1 |
| `door/startWater` | the rack whose door it is |  |
| `door/stopWater` | the rack whose door it is |  |
| `fan/curve` | a device for all of its fans, or one of them, as `r1/n1/fan2` |  |
| `fan/off` | a device for all of its fans, or one of them, as `r1/n1/fan2` |  |
| `fan/on` | a device for all of its fans, or one of them, as `r1/n1/fan2` |  |
| `fan/speed` | a device for all of its fans, or one of them, as `r1/n1/fan2` | 0 to 1 |
| `feed/off` | a feed |  |
| `feed/on` | a feed |  |
| `job/start` | a job |  |
| `job/stop` | a job |  |
| `load` | a device for all of its parts, or one of them, as `r1/n1/gpu2` | 0 to 1, or W for a part whose load is in watts |
| `loop/set` | a loop | C |
| `probe/off` | a probe |  |
| `probe/on` | a probe |  |
| `probe/stick` | a probe |  |
| `pump/off` | a loop for all of its pumps, or one of them by its number, as `cdu/1` |  |
| `pump/on` | a loop for all of its pumps, or one of them by its number, as `cdu/1` |  |
| `pumps/hold` | a loop | in the unit of what they hold |
| `pumps/run` | a loop | how many run. The others wait, and take over from one that stands or has no power |
| `supply/fail` | a device for all of its supplies, or one of them, as `r1/n1/psu1` |  |
| `supply/mend` | a device for all of its supplies, or one of them, as `r1/n1/psu1` |  |
| `supply/reset` | a device for all of its supplies, or one of them, as `r1/n1/psu1` |  |
| `ups/reset` | the feed that is a UPS |  |
| `water/flow` | a loop or an air handler that has water of a facility | l/min |
| `water/temperature` | a loop or an air handler that has water of a facility | C |

Names are those of the plant: what is in a rack is `rack/slot`, what is in a hall `hall/name`,
and the open side of a row the aisle `hall/row/front` or `hall/row/rear`. The number is in the units of the status
of a plant, as air in m3/s, where a roost has m3/min. `breaker/close` goes on from the heat that is left in the
breaker, so it may open again at once. `door/open` lets the air pass the coil by.
