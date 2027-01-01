// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sineferro/updraft/plantapi"
)

// A site of 4096 devices, with parts and fans enough for an air cooled server of eight accelerators and a PDU at each rack. All
// that goes on in it has to fit in what the client reads.
func TestAnswerOfALargeSite(t *testing.T) {
	big := `apiVersion: updraft/v1
kind: Plant
kinds:
  pdus:
    strip: {from: invented, outlets: 64}
  devices:
    node:
      from: invented
      parts:
        cpu{1..2}: {idle: 60, busy: 180, stores: 400, within: 0.05, passes: 10, toAir: 0.3, limit: 95}
        gpu{1..8}: {idle: 40, busy: 240, stores: 600, within: 0.04, passes: 14, toAir: 0.3, limit: 85}
        nic{1..8}: {idle: 10, busy: 20, stores: 100, within: 0.04, passes: 14, toAir: 0.3, limit: 95}
      fans:
        fan{1..16}: {still: 1, turning: 15}
      supplies:
        psu{1..6}: {cord: 1, rated: 3000, efficiency: [[0.1, 0.9], [0.5, 0.96], [1, 0.94]]}
      air:
        - {flow: 0.1, stages: [{past: ["fan{1..16}"]}, {past: ["cpu{1..2}", "gpu{1..8}", "nic{1..8}"]}]}
      stops: 170
rooms:
  hall: {from: invented, volume: 9000}
pdus:
  pdu-{1..128}: {kind: strip}
racks:
  row{1..128}: {room: hall, devices: {"node-{1..32}": {kind: node, feeds: ["pdu-{}"]}}}
`
	h, ask := serving(t, spec(t, big), true)
	p, err := h.Plant()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(p.Plant.Devices); n != 4096 {
		t.Fatalf("%d devices", n)
	}
	t.Log(fmt.Sprint(len(b), " bytes"))
	if len(b) > plantapi.MaxAnswer*3/4 {
		t.Errorf("GET plant of 4096 devices has %d bytes, and a client reads %d", len(b), plantapi.MaxAnswer)
	}
	if status, got := ask("POST", `{devices {name feeds {name} inlet}}`); status != 200 {
		t.Errorf("asked of all devices: %d %s", status, got.Reason)
	}
}
