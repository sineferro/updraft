# Look at the air

The air of a room can be asked for in [GraphQL](../reference/schema.graphql) and drawn from the answer: where it is how warm, at
what pressure, and what goes where. These are questions about [the plant `hall`](../../examples/roost/plants/hall.yaml) at rest,
served as the [guide](../guide.md) shows:

```sh
updraft serve --roost examples/roost hall
```

The answers below are cut to a few of their lines, and their numbers are rounded to two decimals. A test holds them to what the
program says. Temperatures are in C, flows in m3/s, and pressures in Pa against the open room, above 0 where it is higher.

## An aisle and its racks

The cold aisle of the rows 3 and 4 is contained:

```graphql
{aisle(name: "hall/cold-3") {contained pressure layers {number from to temperature}
  breathing {name drop leaks layers {number inlet takes gives out}}}}
```

```json
{"aisle": {"contained": true, "pressure": 0.93,
  "layers": [
    {"number": 1, "from": 1, "to": 16, "temperature": 22.14},
    {"number": 2, "from": 17, "to": 32, "temperature": 22.42},
    {"number": 3, "from": 33, "to": 48, "temperature": 39.05}],
  "breathing": [
    {"name": "row3-1", "drop": 0.93, "leaks": 0.02, "layers": [
      {"number": 1, "inlet": 22.14, "takes": 0.22, "gives": 0.23, "out": 41.86},
      {"number": 2, "inlet": 22.42, "takes": 0.22, "gives": 0.23, "out": 42.1},
      {"number": 3, "inlet": 39.05, "takes": 0, "gives": 0.01, "out": 39.05}]},
    {"name": "row4-1", "drop": 0.93, "leaks": -0.02, "layers": [
      {"number": 1, "inlet": 22.14, "takes": 0.22, "gives": 0.21, "out": 19.86},
      {"number": 2, "inlet": 22.42, "takes": 0.22, "gives": 0.21, "out": 19.87},
      {"number": 3, "inlet": 39.05, "takes": 0, "gives": 0, "out": 19.87}]}]}}
```

The air has three layers, each of 16 of the 48 rack units. The aisle is above the room, as more comes through its tiles than the
servers take, and `drop` is above 0: the pressure helps their fans. No server stands in the upper third, so there is warm air
there. Row 3 leaks cold air past its servers, `leaks` above 0. The racks of row 4 have passive doors, which hold air back, and
there hot air comes back through the same gaps.

## The paths

`flows` of a room has every path that its air can take, from one place to another. `from` and `to` are where the air goes while
`flow` is above 0.

```graphql
{room(name: "hall") {flows {from to kind layer flow temperature}}}
```

```json
{"room": {"flows": [
    {"from": "ceiling", "to": "airHandler/unit-1", "kind": "return", "layer": null, "flow": 6.6, "temperature": 27.65},
    {"from": "airHandler/unit-1", "to": "floor", "kind": "supply", "layer": null, "flow": 6.6, "temperature": 22},
    {"from": "room", "to": "ceiling", "kind": "leak", "layer": 3, "flow": 6.36, "temperature": 23.55},
    {"from": "floor", "to": "aisle/cold-3", "kind": "supply", "layer": 1, "flow": 3.55, "temperature": 22},
    {"from": "room", "to": "aisle/cold-3", "kind": "gap", "layer": 3, "flow": -0.01, "temperature": 39.05},
    {"from": "aisle/cold-3", "to": "aisle/cold-3", "kind": "up", "layer": 1, "flow": 1.78, "temperature": 22.14},
    {"from": "aisle/cold-3", "to": "aisle/cold-3", "kind": "up", "layer": 2, "flow": 0.01, "temperature": 22.42},
    {"from": "aisle/cold-3", "to": "rack/row3-1", "kind": "devices", "layer": 1, "flow": 0.22, "temperature": 22.14},
    {"from": "aisle/cold-3", "to": "rack/row3-1", "kind": "past", "layer": 1, "flow": 0.01, "temperature": 22.14},
    {"from": "rack/row3-1", "to": "aisle/row3/rear", "kind": "gives", "layer": 1, "flow": 0.23, "temperature": 41.86},
    {"from": "aisle/cold-3", "to": "rack/row4-1", "kind": "devices", "layer": 1, "flow": 0.22, "temperature": 22.14},
    {"from": "aisle/cold-3", "to": "rack/row4-1", "kind": "past", "layer": 1, "flow": -0.01, "temperature": 42.66}]}}
```

- The list is the same at any time of a plant: an opened aisle, a stopped fan or a dark rack change the numbers, and no line.
  What does not flow has `flow` 0 and `temperature` null. So draw the lines once, and then only set their width and colour.
- In each place and layer but an air handler what comes is what goes.
- `layer` counts from 1 at the bottom. A path `up` goes from its layer into the one above, and one of the kind `over` comes from
  the top layer of the hot side. Between a handler and a plenum there is no layer.
- The room `hall` has 430 paths. A rack has 11 in a hall of three layers, and 14 where hot air comes round its row, so 480 racks
  have some 5000 to 7000. The [limit of a question](../reference/schema.graphql) is on the things that it visits, 30 000: all
  paths of such a room can be asked at once, but a question that asks for them five times over is refused.
- A step of a second of a hall of 320 servers takes some 0.3 ms on a computer of today. That is for the halls of the benchmark
  `BenchmarkHall320` in package `plant`: four rows, open or with a contained cold aisle, and no cooled doors. A hall with passive
  doors takes longer, up to some four times as long with a contained cold aisle.

## A device

```graphql
{device(name: "row3-1/n8") {inlet outlet speed backwards}}
```

```json
{"device": {"backwards": false, "inlet": 22.93, "outlet": 42.55, "speed": 0.55}}
```

`backwards` is true where air is blown through a device from its hot side, as a server that stands in a closed hot aisle under
pressure is. [Such stories](aisles.md) change these numbers and no path.

## Probes

`probes` of the plant, or of a room, are those that the plant file places, see [probes](../guide.md#probes). Each says what it
`reads`, and has that one of `temperature`, `pressure` and `flow`, and none while it is off or without power:

```graphql
{probes {name at side ru reads temperature pressure flow}}
```
