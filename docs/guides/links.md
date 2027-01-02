# Machines in other programs

A device of a plant may be worked out by another program: a simulated server of [tyto](https://github.com/sineferro/tyto), a
machine of `updraft device`, or your own simulator. The plant gives it air, coolant and power by cord, and it answers with what
it draws, the heat it gives off and how fast its fans turn. No parliament is needed. The plant is the client of a contract
that every such program serves, [the calls under `/v0/edge`](../reference/edge-api.json).

## One machine

Two commands, each in a terminal of its own. The first works out one server by itself, at six tenths of its load. The second
runs the chain of the examples and links its server `r1/n1` to the first.

    updraft device --roost examples/roost server --load 0.6 --listen 127.0.0.1:9700 --token-file box.token

    updraft serve --roost examples/roost chain --listen 127.0.0.1:9600 --token-file plant.token \
        --link r1/n1=http://127.0.0.1:9700 --link-token-file box.token

`GET /v0/plant` now has the link, and what the server draws is in `told` and in the devices:

    curl -s -H "Authorization: Bearer $(cat plant.token)" http://127.0.0.1:9600/v0/plant | jq '.links, .told["r1/n1"]'

Take its feed away, by `POST /v0/feed/off` with `{"of": "pdu"}`, and the machine is told that its cord is dark.

## Servers of tyto

A tyto that serves these calls on its operator API needs no option for it. The roost has to tell what of the machine a plant
hears. Both sides of `=` may have ranges, of the same length:

    tyto serve --roost ROOST --platform gpu-server --count 8 --deployment-id lab \
        --admin-addr 127.0.0.1:9443 --admin-token-file lab.token

    updraft serve --roost ROOST hall --listen 127.0.0.1:9600 --token-file plant.token \
        --link 'r1/n{1..8}=http://127.0.0.1:{9443..9450}' --link-token-file lab.token

## Many tokens and certificates

`--link` may be given again, and its devices take the one token of `--link-token-file`. `--link-ca` is the CA of those at https
addresses. For more than one token or CA there is a file, given by `--links`. The names of files in it are found from where the
file is:

```yaml
links:
  "r1/n{1..8}": {address: "http://127.0.0.1:{9443..9450}", tokenFile: lab.token}
  r1/n9: {address: "https://10.0.0.9:9443", tokenFile: n9.token, ca: n9-ca.pem}
```

A token file has mode 0600 and is read at each request. `http` is taken for loopback alone, as the token would go in plain text;
elsewhere it is `https` or a unix socket. A token of the operator of a machine is the link's too, so whoever drives a machine may
do all to it.

## How the time goes

- A **free** plant never waits. It posts what each machine is to be given, and takes in what it has heard by the next step. A
  tyto takes the speed of the plant as its own, so one `clock/scale` speeds up or holds all of it.
- A **stepped** plant, `--driven`, waits at each step for each machine that is not lost. With `updraft device` two runs then have
  the same bits. A tyto has its own time, so its runs are not repeated.
- A machine of `updraft device` has no time but the plant's steps.
- What crosses is at most a step, a tick of the machine and an exchange late. At ten times real speed and above, loads that swing
  faster than that are seen wrongly. These are counts, not measurements.

The status says `apart` if a machine's time goes at another speed than the plant's: a hall warms then at another pace than its
machines.

## When a machine is not heard

A link `waits` until its first answer, is `linked` while it answers, and is `lost` after `--link-timeout`, 2 s, without a good
answer. A lost machine goes on as it was heard last, but draws nothing from a cord that is dark, and gives off no heat when all
are. Before its first answer it draws nothing. The status is not `valid` then, by `link-lost`, and the changes have `link-lost`
and `link-back`. The plant tries again each second.

`GET /v0/plant` has each link with its `state`, `why` it is not linked, and `at`, the time of what is shown of it:

| `why` | |
|---|---|
| `no-answer` | nothing came |
| `bad-answer` | a number that cannot be, or another count of cords |
| `other-driver` | another plant has the machine; it is free 10 s after that was last heard |
| `no-edge` | the machine's hardware file does not tell what a plant has to know |
| `other-form` | it has other cords or circuits than the plant gives it |
| `no-cap` | a program of the plant caps it, and it takes no cap |
| `refused` | it refused for another reason |

What is said of a linked device by others, `plant/told` and the `told` of a step, is refused with `linked`.

## What is kept

A link is no part of a snapshot. A restore of the plant alone works: what is sent is whole, so one exchange later both agree. A
restored machine is as warm as it was then, and its hall is not. `updraft device` has no snapshot. A load keeps the links by
name, and lets go of one whose device is gone; the answer lists it in `unlinked`. Pods do not have links: the hall has them.
