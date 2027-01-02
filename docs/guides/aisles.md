# What containment does to the air

Six stories of the two closed aisles of [the plant `hall`](../../examples/roost/plants/hall.yaml): the hot one of the rows 5
and 6, and the cold one of the rows 3 and 4. Pressures are in Pa against the open room, above 0 where it is higher. The hall is
invented: the stories show which way things go, and no more. A test holds them to that, and that the
[paths of the air](air.md#the-paths) are the same all along.

## A hot aisle that is drawn too little

[The air handlers slow down](../../examples/scenarios/hot-aisle-short.yaml) to 30 %, and two servers of a rack of each row of
the aisle are switched off.

```console
$ updraft run --roost examples/roost hall examples/scenarios/hot-aisle-short.yaml
AT   WHAT                OF
10s  > device/off        row5-1/n{1..2}
10s  > device/off        row6-1/n{1..2}
10s  > airHandler/speed  hall/unit-{1..3} to 0.3
10s  device/dark         row5-1/n1, row5-1/n2, row6-1/n1, row6-1/n2
30s  inlet/over-limit    row1-1/n5, row1-1/n6, row1-1/n7 and 13 more
...
  hot-5       33.7  2.8
...
```

- The hot aisle, which is a little above the room at rest, as its grilles are small for its servers, rises further.
- Hot air came back past the servers already, and more does now: `leaks` and `drop` of the racks go further below 0.
- The servers that stand are blown through from behind, and those beside them breathe warmer air.
- The others move less at the same speed of their fans. Their fans turn faster for the warmth, so their flow may still rise.

## The hot aisle opened

[Somebody opens it](../../examples/scenarios/hot-aisle-opened.yaml), while the air handlers run as before.

```console
$ updraft run --roost examples/roost hall examples/scenarios/hot-aisle-opened.yaml
AT   WHAT          OF
10s  > aisle/open  hall/hot-5
...
  hot-5       31.7  0.0
...
```

Its pressure, and what leaks past its racks, go to 0. The hot air goes to the room over the top, and comes back over the rows:
the upper servers of the racks breathe warmer air. The lower ones do not, as nothing leaks back to them any more.

## A cold aisle that gets too little

[The air handlers slow down](../../examples/scenarios/cold-aisle-short.yaml) to 30 %.

```console
$ updraft run --roost examples/roost hall examples/scenarios/cold-aisle-short.yaml
AT   WHAT                OF
10s  > airHandler/speed  hall/unit-{1..3} to 0.3
30s  inlet/over-limit    row1-1/n5, row1-1/n6, row1-1/n7 and 13 more
35s  inlet/over-limit    row6-1/n5, row6-2/n5, row6-3/n5, row6-4/n5
36s  inlet/over-limit    row6-1/n6, row6-1/n7, row6-1/n8 and 9 more
40s  inlet/over-limit    row5-1/n5, row5-1/n6, row5-1/n7 and 13 more
...
  cold-3      29.8  -2.6
...
```

Less comes through the tiles than the servers take, so the aisle falls below the room, and hot air comes back past the servers.
They get warmer, their fans turn faster, and that takes the aisle further down.

## A cold aisle that gets too much

[The servers of both rows go nearly idle](../../examples/scenarios/cold-aisle-over.yaml).

```console
$ updraft run --roost examples/roost hall examples/scenarios/cold-aisle-over.yaml
AT   WHAT    OF
10s  > load  row{3..4}-{1..4}/n{1..8} to 0.1
...
  cold-3      22.0  3.8
...
```

Their fans slow down, more comes through the tiles than they take, and the aisle rises. Cold air is lost through the gaps to the
room, in every layer.

## What a containment holds

A containment is mostly acrylic and tape. One that gives way shows more often a fault of how it was put up than a limit that
was passed, though a limit can be passed too. `holds` of an aisle is the pressure against the room, either way, that its weakest
panel bears. Above it the aisle is open from the next step on, as if somebody had opened it, with the event `aisle/burst`. It
stays open until the act `aisle/shut`, and holds no more than before then. `holds` is compared once, at the end of each step, so a
short peak within a step, as while an air handler changes its speed, is not seen, and whether an aisle gives way can hang on the
length of the step.

An aisle that stands open says so, in the status and in GraphQL, with its member `opened`. Its `by` is `act`, or `burst` for one
that gave way, and then `pressure` is what it was under at that moment, in Pa. A shut aisle has no `opened`, and neither has one
that is not contained. The act `aisle/open` on an aisle that gave way leaves it at `burst`.

Without `holds` no breach is worked out. That does not say that a panel never goes: in a sound containment the fans of the
servers are in trouble from the back pressure long before one does.

In this hall one panel of the hot aisle was put up badly and goes at 4 Pa. The number is invented. A sound one would bear far
more than anything that this hall can make.

## The air handlers stop, and a panel goes

[All three air handlers stop](../../examples/scenarios/burst-containment.yaml).

```console
$ updraft run --roost examples/roost hall examples/scenarios/burst-containment.yaml
AT     WHAT              OF
10s    > airHandler/off  hall/unit-{1..3}
30s    inlet/over-limit  row1-1/n5, row1-1/n6, row1-1/n7 and 13 more
...
3m33s  aisle/burst       hall/hot-5 at 4.04 Pa
...
  hot-5       37.0  0.0
...
```

The hall gets warm whether the aisle holds or not, as nothing cools it. The hot aisle still lets air out, through the grilles to
the ceiling, through units that stand, and through its gaps. So its pressure rises and settles, and does not grow without end.

- The servers of the aisle work against it: each moves less at the same speed of its fans, here some 2 %. Their fans turn faster,
  mostly for the warmth, so their flow may still rise.
- The panel goes. The pressure and what leaks past the racks go to 0, and the servers have their flow back.
- The hot air goes to the room over the top: the upper servers of the open rows get warmer than they would have, and the lower
  ones hardly at all.

With a sound containment the same goes on to some 4.7 Pa and stays there: the fans go on working against it, and the parts of
the servers end hotter than behind the breach.

## Somebody pins the fans at full speed

Nothing fails. [An operator sets the fans](../../examples/scenarios/fans-burst-containment.yaml) of the servers of the hot aisle
to full.

```console
$ updraft run --roost examples/roost hall examples/scenarios/fans-burst-containment.yaml
AT   WHAT         OF
10s  > fan/speed  row{5..6}-{1..4}/n{1..8} to 1
11s  aisle/burst  hall/hot-5 at 6.87 Pa
...
  hot-5       27.7  0.0
...
```

The servers give more than the air handlers take and the grilles pass at little pressure, so the panel goes at once. In the
story before the cause is the cooling, and here it is the operator. The air handlers run, so the chips of the aisle are cool, by
their fans, while the top of the room and of the racks at the aisle gets warmer with the hot air that now goes there.
