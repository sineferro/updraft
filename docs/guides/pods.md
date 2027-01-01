# A plant in several processes

`updraft serve` works out a plant in one process. If the plant names pods or halls, a process can work out each of them, and
one more the hall layer: what is in no pod, as the floor, the air handlers, loops, chillers, feeds and UPSes. Whoever asks
that sees one plant, with the same API.

**It is seldom worth it for speed**, as the table shows. It has the time of a step of 1 s in ms, in one process and in one for
the hall and each pod, over unix sockets on one computer with 32 cores that had other work too. So take them as rough.

| Devices | Pods | A step: whole | in pods |
|---|---|---|---|
| 1024 | 8 | 0.9 | 1.3 |
| 1024 | 16 | 0.8 | 1.5 |
| 2048 | 16 | 1.8 | 2.0 |
| 4096 | 16 | 3.4 | 2.4 |
| 4096 | 32 | 3.4 | 2.8 |
| 4096 | 64 | 4.8 | 6.2 |

So a step pays off from some 4000 devices on, in few and large pods, and then by a quarter. An act goes along with the next
step, and no pod is read or loaded for it. At 4096 devices a start took 0.1 s in pods and 0.03 s whole. Take pods where
parts of a site are to be started, stopped and watched apart.

## Name the pods

The layout of a hall in the roost names its pods. A pod is mostly the racks that breathe from one cold aisle, two rows that
face each other:

```yaml
pods:                    # in halls/levels.yaml of the roost
  p1: {rows: [a, b], aisle: cold}     # a pod at a contained cold aisle
  open: {rows: [d]}                   # a row on the open floor
  wet: {racks: [c/1]}                 # a rack by itself
```

A site goes by device, rack, row, pod, hall and site, and it can be cut at any of these but a device. A pod of the hall `levels`
is named `levels/p1`. A hall is a part too, by its own name, whether the roost says anything about it or not.

**`--pod` says what runs apart**: each part that it names, and no other. The rest is worked out by the hall. So a roost may name
many pods and a site run none, some or all of them in processes of their own, and a plant that is worked out whole is the same
with pods as without. `--pod p1=...` does for `--pod levels/p1=...` where no two halls have a `p1`; where two do, the hall has
to be said. A pod and its hall cannot both be named.

- **Racks on the open floor** trade coolant and power with the hall, and draw from and blow into its open air: much, little or
  nothing. An aisle that is not contained may lie at racks of two pods.
- **A hall** takes only coolant and power, so halls share feeds and loops, and no air.

The example [levels](../../examples/roost/plants/levels.yaml) has one of each.

## Start them

Each pod is empty until the hall says what it is, so it takes no plant. All pods take one token:

```sh
updraft serve --as-pod --listen unix:/run/updraft/p1 --token-file /run/updraft/pods.token
updraft serve --as-pod --listen unix:/run/updraft/p2 --token-file /run/updraft/pods.token
updraft serve --roost site big --pod p1=unix:/run/updraft/p1 --pod p2=unix:/run/updraft/p2 \
  --pod-token-file /run/updraft/pods.token
```

Start the pods first: a hall ends with an error if one does not answer. A process is one pod of one hall: two pods at one address
are refused, and a pod that has a hall refuses another with `other-hall`. A hall that ends in order lets go of its pods,
and so does one that loads a plant without them. One that was killed has them until they miss it, and the next one waits
for that. On other computers a pod needs `--cert` and `--key`, and the hall `--pod-ca` with the file of the CA that has
signed it, which may be the certificate itself. Without that the hall trusts what its system trusts. All processes have
to be of one version of updraft.

The hall may be free or `--driven`, and is asked as any plant. Do not ask a pod for what goes on in it: it has only [what its
hall needs](../reference/pod-api.json), its status and its changes.

A hall with pods cannot run as fast as a whole plant, as each step takes three or four messages. At 1.5 ms for a step it keeps up
to about 600 times real time. Beyond that its status has `late`, and time that it cannot work off is left out.

## Ask by level

The status of a plant has each device, rack, room, loop and feed by name, and GraphQL the racks of a room and the devices of
a rack. Rows are not known to a plant, and its status has nothing of pods. Only if one is lost, `old` names it. Nor does it
have sums: whoever wants the watts of a rack, a row or a pod adds up those of its devices, which are the same in parts as
whole.

## If one is lost

- **A pod.** One that fails to answer twice, by default within 5 s each (`--pod-timeout`), or whose answer does not fit, is
  lost. The hall goes on with what the pod did last: the same draw, heat and air, but no more heat than comes up in it. If it
  never answered, that is worked out from what it began with. The status is not valid, with `pod-lost` and the names in
  `lostPods`, and the changes have `pod-lost` with the name.
- **What is refused** then, with `pod-lost`: acts on what is in the pod, snapshots and restores. Acts on all else are done,
  and so are those on jobs. An act that waits for something in the pod waits on until that is back. A restore or a load that
  one of the pods does not take is done in none.
- **What is old.** `GET /v0/plant` and GraphQL have the things of the pod as they were when they were seen last. `old` has
  the pod, the instant and the things, and in GraphQL each thing has the instant as `asOf`.
- **A pod that hangs** holds up the step, for up to twice `--pod-timeout`. Meanwhile the hall goes on answering its status,
  its changes and its clock, and the other pods hear that it is there. All else waits for the step.
- **It comes back.** The hall asks every 2 s. A pod that is there again goes on from what it has, and one that was started
  anew from what the hall saw of it last. Either gets what it missed: acts, and what was told of devices outside. The
  changes have `pod-back`, and from then on `whyBefore` in the status has `pod-lost`.
- **The hall.** A pod that hears nothing for 10 s (`--parent-timeout`) has `no-parent` in its status and `hall-lost` in its
  changes. If the hall went by itself, free or by a line, the pod goes on alone at the same speed, with the last air,
  coolant and power. If it was stepped the pod stands, as nobody knows the time. It hears with each step which of the two
  holds.
- **A hall that is started anew** begins at rest, and its pods with it. To go on from before, restore a snapshot.

## Snapshots

Take and restore them at the hall. They have all pods in them, and are the same as those of a whole plant: either goes on from
one of the other. A pod that is at another step than the hall never gets into one.

## What cannot be split

A pod that the roost names may be one that cannot be cut out. It is worked out with its hall like any other, unless `--pod`
names it. Then `updraft serve` refuses it when it starts, or a load of such a plant, and says why:

- two named parts that have the same rack, as a hall and a pod in it;
- racks of a pod at a contained aisle, unless the pod is that of this cold aisle. So a row at a contained hot aisle cannot be
  cut from its hall, and the whole hall can be a part.

[The design](../design.md#411-a-plant-in-parts) says how far a plant in parts may be from a whole one.
