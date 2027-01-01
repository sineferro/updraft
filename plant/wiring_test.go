// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"strings"
	"testing"
)

// A state has the names of its plant, and with them what its lists go by. One of the same names that is wired another way would
// go on wrongly and say nothing: a breaker that nobody can close, no water at all, air that no step changes.
func TestAStateOfOtherWiring(t *testing.T) {
	// One of the two air handlers has its water from the loop, and the other from the facility.
	onLoop := func(which string) Plant {
		p := lived()
		all := p.Rooms["hall"].AirHandlers
		u := all["crah{1..2}"]
		delete(all, "crah{1..2}")
		all["crah1"], all["crah2"] = u, u
		u.Water, u.Loop = nil, "cdu"
		all[which] = u
		return p
	}
	standing := func(room string, air float64) Plant {
		p := cascade()
		p.Rooms = map[string]Room{"hall": {From: Invented, Volume: 900}}
		d := p.Devices["d"]
		if d.Room = room; room == "" {
			d.Air = &air
		}
		p.Devices["d"] = d
		return p
	}
	capped := func(which string) Plant {
		p := lived()
		p.Capping["program"] = Capping{Kind: "program", Limit: 1e5, Of: []string{which}}
		return p
	}
	// A door of one rack is on one of two loops.
	doorOn := func(loop string) Plant {
		p := lived()
		p.Loops["cdu2"] = p.Loops["cdu"]
		rack := p.Racks["r1-{1..10}"]
		delete(p.Racks, "r1-{1..10}")
		p.Racks["r1-{3..10}"] = rack
		p.Racks["r1-1"] = Rack{Kind: rack.Kind, Room: rack.Room, Cold: rack.Cold, Hot: rack.Hot, Door: rack.Door, DoorLoop: loop,
			Devices: rack.Devices}
		rack.DoorLoop = "cdu2"
		p.Racks["r1-2"] = rack
		return p
	}
	onLine := func(line string) Plant {
		p := cascade()
		p.Feeds["x"] = Feed{On: "a", Line: line}
		return p
	}
	limited := cascade()
	supply := limited.Kinds.Devices["load"].Supplies["s1"]
	supply.Limits = [][2]float64{{10, 2000}, {100, 1500}}
	limited.Kinds.Devices["load"].Supplies["s1"] = supply
	noBreaker := cascade()
	noBreaker.Feeds["a"] = Feed{}
	rated := cascade()
	rated.Feeds["a"] = Feed{Breaker: "quick", Rating: 2000}
	for _, c := range []struct {
		name    string
		of, to  Plant
		refused bool
	}{
		{"a breaker is gone", cascade(), noBreaker, true},
		{"water that is the facility's now", onLoop("crah1"), onLoop("crah2"), true},
		{"a device that left its room", standing("hall", 0), standing("", 25), true},
		{"a program caps another device", capped("r1-1/n1"), capped("r1-1/n2"), true},
		{"a door is on another loop", doorOn("cdu"), doorOn("cdu2"), true},
		{"a line is named", onLine(""), onLine("L1"), true},
		{"a supply has a limit now", cascade(), limited, true},
		{"another rating", cascade(), rated, false},
		{"other air of a device in no room", standing("", 25), standing("", 35), false},
	} {
		from, to := model(t, c.of), model(t, c.to)
		s, _ := step(t, from, from.Start(20), 1)
		_, _, err := to.Step(s, nil, 1)
		refused := err != nil && strings.Contains(err.Error(), "another plant")
		if refused != c.refused || !c.refused && err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		// What a server tells a state of another plant by.
		if other := from.Start(20).Of != to.Start(20).Of; other != c.refused {
			t.Errorf("%s: another plant: %v", c.name, other)
		}
	}
}

// A device that left its room has the air that the plant says from then on, though all names are as before.
func TestADeviceThatLeftItsRoom(t *testing.T) {
	p := cascade()
	p.Rooms = map[string]Room{"hall": {From: Invented, Volume: 900}}
	d := p.Devices["d"]
	d.Room = "hall"
	p.Devices["d"] = d
	m := model(t, p)
	s, _ := step(t, m, m.Start(20), 1)
	air := 35.
	d.Room, d.Air = "", &air
	p.Devices["d"] = d
	_, _, got, c := carried(t, m, s, p)
	if got.Devices[0].Air.Temperature != 35 || !c.Whole {
		t.Errorf("its air has %v C, and it tells %+v", got.Devices[0].Air.Temperature, c)
	}
}

// Other air of a device in no room is no other wiring. A state that has the old air takes the new with its first step.
func TestOtherAirOfADeviceInNoRoom(t *testing.T) {
	warm := func(air float64) *Model {
		p := cascade()
		d := p.Devices["d"]
		d.Air = &air
		p.Devices["d"] = d
		return model(t, p)
	}
	from, to := warm(25), warm(35)
	s, _ := step(t, from, from.Start(20), 1)
	next, out := step(t, to, s, 1)
	if next.Devices[0].Air.Temperature != 35 || out.Devices[0].Inlet != 35 {
		t.Errorf("its air has %v C, and its inlet %v", next.Devices[0].Air.Temperature, out.Devices[0].Inlet)
	}
}
