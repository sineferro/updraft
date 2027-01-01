// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"strings"
	"testing"

	"github.com/sineferro/updraft/loss"
)

// A device that stands aside is in its rack, and breathes the air of the open room.
func TestAside(t *testing.T) {
	p := aHall(1, "cold", "")
	at := func(aside bool) (float64, float64, string) {
		q := p
		r := q.Racks["r1-{1..10}"]
		r.Devices = map[string]Device{"n": {Kind: "server", Feeds: []string{"a1", "b1"}, Aside: aside}}
		q.Racks = map[string]Rack{"r1": r}
		m := model(t, q)
		_, out := rest(t, m)
		return out.Devices[0].Inlet, out.Rooms[0].Room, m.Layout().Devices[0].Rack
	}
	if inlet, room, rack := at(true); inlet != room || rack != "r1" {
		t.Errorf("aside it breathes %v in a room of %v, in the rack %q", inlet, room, rack)
	}
	if inlet, room, _ := at(false); inlet == room {
		t.Errorf("in its rack it breathes the %v of the room", inlet)
	}
	p.Devices = map[string]Device{"lone": {Kind: "server", Feeds: []string{"a1", "b1"}, Room: "hall", Aside: true}}
	if _, err := New(p); err == nil || !strings.Contains(err.Error(), "aside: it stands in no rack") {
		t.Errorf("a device in no rack stands aside: %v", err)
	}
}

// A supply's loss may be said by its three numbers, which come to what an efficiency that fits them does.
func TestLossByThreeNumbers(t *testing.T) {
	three := [3]float64{0.01, 0.02, 0.03}
	curve := loss.Curve{Fixed: three[0], Linear: three[1], Square: three[2]}
	with := func(s Supply) (float64, error) {
		p := aHall(1, "", "")
		k := server()
		s.Rated = 1500
		one, two := s, s
		one.Cord, two.Cord = 1, 2
		k.Supplies = map[string]Supply{"psu1": one, "psu2": two}
		p.Kinds.Devices["server"] = k
		m, err := New(p)
		if err != nil {
			return 0, err
		}
		_, out := rest(t, m)
		given := out.Devices[0].Inside.Power.Supplies[0]
		near(t, "what is drawn", given.Drawn, given.Given+curve.Watts(1500, given.Given), 1e-6)
		return given.Drawn, nil
	}
	if _, err := with(Supply{Loss: &three}); err != nil {
		t.Fatal(err)
	}
	both := Supply{Loss: &three, Efficiency: [][2]float64{{0.1, 0.9}, {0.5, 0.96}, {1, 0.94}}}
	if _, err := with(both); err == nil || !strings.Contains(err.Error(), "supplies/psu1/loss") {
		t.Errorf("a loss and an efficiency: %v", err)
	}
}

// The open side of a row is an aisle with a slash in its name, which a probe finds. No other name may have one.
func TestAnAisleOfARow(t *testing.T) {
	p := aHall(1, "", "")
	room := p.Rooms["hall"]
	room.Aisles["row-1/front"] = Aisle{Side: "cold", Volume: 3}
	p.Probes = map[string]Probe{"p": {Aisle: "hall/row-1/front"}}
	model(t, p)
	p.Feeds["a/b"] = Feed{}
	if _, err := New(p); err == nil || !strings.Contains(err.Error(), "/feeds/a/b") {
		t.Errorf("a feed with a slash: %v", err)
	}
}
