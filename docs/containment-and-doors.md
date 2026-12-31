# When an air handler is lost: what containment and doors do

A row of 20 racks of 12 kW between a cold and a hot aisle, and three air handlers that together move just what the machines take,
at 22 C. Then one of the three stops, and nobody does anything. Its damper shuts. Each rack leaks a little past its machines, as
with foam strips, and has no door, a passive cooled one, or one with fans. The doors have water of 18 C, 40 l/min each.

| Aisle | Door | Inlet before | after 1 min | 10 min | at rest | Flow of the machines | Behind them |
|---|---|---|---|---|---|---|---|
| open | none | 22.0 | 26.8 | 27.5 | 28.2 | 100 % | 40.8 |
| open | passive | 22.2 | 22.3 | 22.2 | 22.2 | 96 % | 35.3 |
| open | with fans | 22.0 | 22.0 | 22.0 | 22.0 | 100 % | 34.5 |
| cold contained | none | 22.0 | 24.6 | 24.6 | 24.6 | 77 % | 40.8 |
| cold contained | passive | 21.7 | 24.3 | 24.0 | 23.5 | 77 % | 39.7 |
| cold contained | with fans | 22.0 | 24.6 | 24.4 | 24.1 | 77 % | 40.3 |
| hot contained | none | 22.0 | 24.6 | 24.6 | 24.6 | 77 % | 40.8 |
| hot contained | passive | 21.7 | 24.2 | 24.0 | 23.5 | 77 % | 39.7 |
| hot contained | with fans | 22.0 | 24.5 | 24.4 | 24.1 | 77 % | 40.3 |

Temperatures are in C, and the flow is by what a machine takes with nothing in its way. They are computed by the model of
[rooms](math/room.md), and a test keeps this page the same as the model. **The hall is invented**, and so are its numbers: the
page shows which way things go, and no more. What stores heat where the supply passes is that of one small laboratory, so do not
take how fast things go from here: with another number the minutes change, and the rows at rest do not.

**What to read from it:**

- **In an open row the air that lacks is hot air.** The machines get all the air that they want, 6 K warmer.
- **In a contained aisle there is less air, and it stays cool.** The inlets warm by 2.6 K, but a quarter of the air is missing,
  so behind the machines it is as hot as in the open row: the same heat leaves with the same supply. Look at the temperature of
  the parts and at the speed of the fans, not at the aisle. The fans of real machines would speed up; here their speed is held.
- **A door in an open row makes the loss nearly harmless.** What comes round the row has been cooled already.
- **A door in a contained aisle does little for the machines.** The air handlers that are left decide how much air there is. The
  door does cool the room and what goes back to them.
- **A passive door costs air at all times**: 4 % of the flow here, and more for a rack that moves more. Fans in the door make up
  for that.
- **Cold or hot aisle contained is the same**, as long as all air has to pass either the containment or the machines.

**Opening the containment turns cool and little into warm and enough:**

| Aisle | Shut, at rest: inlet, flow | Opened, 10 min later: inlet, flow |
|---|---|---|
| cold contained | 24.6 C, 77 % | 28.2 C, 100 % |
| hot contained | 24.6 C, 77 % | 25.1 C, 100 % |

With the hot aisle opened the room is still warming after ten minutes: it was the cold side, and its floor and racks store heat.

**If all air handlers stop, there is no table.** With the containment shut the machines breathe what leaks back through their own
racks, and how fast they warm hangs on gaps that hardly anybody has measured. The model marks that as out of range from the first
second. In a laboratory whose one blower was stopped, machines took 9 to 40 minutes to pass 27 C, and the model says 4 seconds.

**What this cannot tell:** which rack of the row suffers. The model has one temperature for an aisle, and where one of two air
handlers was lost in a real room, places in front of the same row came to differ by 12 K. [The equations](math/room.md) have that
and the other comparisons, also those that failed.
