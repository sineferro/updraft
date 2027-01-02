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
hears. Both sides of `=` may have ranges, of the same length.

The plant `gpu` of the examples is a room with an air handler and one rack of four servers, each with a cord on an outlet of
two switched PDUs. Their platform, `gpu-server`, is one that tyto serves. With `updraft`, `tyto`, `curl`, `jq` and
[net-snmp](http://www.net-snmp.org/) installed, write the accounts of the servers and PDUs, who may ask the PDUs by SNMP and
where the PDUs answer, in a new directory:

    roost=$HOME/updraft/examples/roost    # examples/roost of your checkout of updraft
    echo 'admin:change-this-one:Administrator' > accounts
    printf 'communities:\n  - {name: public}\n  - {name: private, write: true}\n' > pdu-snmp.yaml
    printf 'snmp: pdu-snmp.yaml\naccounts: accounts\nthings:\n' > manage.yaml
    printf '  r1-a: {address: 127.0.0.1}\n  r1-b: {address: 127.0.0.2}\n' >> manage.yaml
    chmod 600 accounts pdu-snmp.yaml

The servers run in one terminal, in that directory and with `roost` set as above:

    tyto serve --roost $roost --platform gpu-server --count 4 --deployment-id lab --addr 127.0.0.1:10443 \
        --admin-addr 127.0.0.1:9443 --admin-token-file lab.token --accounts accounts

The plant runs in a second one, set up in the same way:

    updraft serve --roost $roost gpu --listen 127.0.0.1:9600 --token-file plant.token \
        --link 'r1/n{1..4}=http://127.0.0.1:{9443..9446}' --link-token-file lab.token \
        --manage manage.yaml --manage-inventory pdus.json

The rest is typed in a third. `see` shows the air behind the rack and in the aisle there, and the first server's inlet, its
watts, how fast its fans turn and what each of its cords draws. The plant goes 20 times as fast as real time, and so do the
servers:

    plant() { curl -s -H "Authorization: Bearer $(cat plant.token)" http://127.0.0.1:9600/v0/"$@"; echo; }
    node() { curl -s -H "Authorization: Bearer $(cat lab.token)" http://127.0.0.1:9443/admin/v1/"$@"; echo; }
    see() { plant plant | jq -c 'def r: .*10|round/10; .plant.devices["r1/n1"] as $n | {outlet: (.plant.racks.r1.behind|r),
        aisle: (.plant.rooms["gpu-room"].aisles["row/rear"].temperature|r), inlet: ($n.inlet|r), watts: ($n.watts|r),
        fans: (($n.speed // 0)*100|round), cords: .told["r1/n1"].feeds}'; }
    plant clock/scale -d '{"scale":20}'
    see

**Load.** Make all four busy, by their operator APIs. The air that leaves the rack warms, and the aisle behind it:

    gpus='{"inputs":[{"signal":"gpu1.load","value":"1"},{"signal":"gpu2.load","value":"1"},
        {"signal":"gpu3.load","value":"1"},{"signal":"gpu4.load","value":"1"}]}'
    for port in 9443 9444 9445 9446; do
        curl -s -H "Authorization: Bearer $(cat lab.token)" -d "$gpus" http://127.0.0.1:$port/admin/v1/machine/inputs
    done
    sleep 15
    see

**The air handler is lost.** The room warms, so the server's inlet does, and its fans follow, as its BMC shows:

    plant airHandler/off -d '{"of":"gpu-room/crah1"}'
    sleep 15
    see
    curl -sk -u admin:change-this-one https://127.0.0.1:10443/redfish/v1/Chassis/1/Sensors/Fan1 | jq .Reading
    plant airHandler/on -d '{"of":"gpu-room/crah1"}'

**An outlet is switched off** by SNMP, the first one of the PDU `r1-a`. The first server runs on with its other cord:

    snmpset -v2c -c private -On 127.0.0.1:1161 .1.3.6.1.4.1.32473.1.1.3.1.6.1 i 2
    sleep 2
    see
    node machine/power

Then the same outlet of `r1-b`, by Redfish. The server is dark and draws nothing, and its BMC answers no more; the operator
API still does:

    jq -r '.[] | select(.thing=="r1-b").certificate' pdus.json > r1-b.pem
    outlet=https://127.0.0.2:8443/redfish/v1/PowerEquipment/RackPDUs/1/Outlets/1/Actions/Outlet.PowerControl
    curl -s -w '%{http_code}\n' --cacert r1-b.pem -u admin:change-this-one -H 'Content-Type: application/json' -d '{"PowerState":"Off"}' $outlet
    sleep 2
    see
    node machine/power

Switch both on again. The BMC boots, and the host starts by itself, as the hardware file of `gpu-server` says of a return of
power, `ac-restore: power-on`:

    snmpset -v2c -c private -On 127.0.0.1:1161 .1.3.6.1.4.1.32473.1.1.3.1.6.1 i 1
    curl -s -w '%{http_code}\n' --cacert r1-b.pem -u admin:change-this-one -H 'Content-Type: application/json' -d '{"PowerState":"On"}' $outlet
    sleep 5
    see
    node machine/power

**The plant stops.** While it drives a server, its inlet is not yours to set: the server refuses with `linked`. End the plant
with Ctrl-C in its terminal, and the server is yours again, with what it was told last, the plant's speed too:

    node machine/input -d '{"signal":"chassis.inlet","value":"20"}'
    # now press Ctrl-C in the plant's terminal
    node machine/input -d '{"signal":"chassis.inlet","value":"20"}' -w '%{http_code}'
    node clock/scale -d '{"scale":1}'

A test of tyto, [`TestStoryWithUpdraft`](https://github.com/sineferro/tyto/blob/main/testing/clients/updraft_test.go), holds all
of this on the two programs.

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
are. Before its first answer it draws nothing, and it is not told what air passes, so it goes by its own fans. The status is not
`valid` then, by `link-lost`, and the changes have `link-lost` and `link-back`. The plant tries again each second.

`GET /v0/plant` has each link with its `state`, `why` it is not linked, and `at`, the time of what is shown of it:

| `why` | |
|---|---|
| `no-answer` | nothing came |
| `bad-answer` | a number that cannot be, as more than 10 MW of heat, or another count of cords |
| `other-driver` | another plant has the machine; it is free 10 s after that was last heard |
| `no-edge` | the machine's hardware file does not tell what a plant has to know |
| `other-form` | it has other cords or circuits than the plant gives it |
| `no-cap` | a program of the plant caps it, and it takes no cap |
| `same-device` | another link has that process, by another address; a process is one device |
| `refused` | it refused for another reason |

What is said of a linked device by others, `plant/told` and the `told` of a step, is refused with `linked`.

## What is kept

A link is no part of a snapshot. A restore of the plant alone works: what is sent is whole, so one exchange later both agree. A
restored machine is as warm as it was then, and its hall is not. `updraft device` has no snapshot. A load keeps the links by
name, and lets go of one whose device is gone; the answer lists it in `unlinked`. Pods do not have links: the hall has them.
