// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package fromroost_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
)

// heard makes a platform of a device of the plant, that of all units which had it, with signals that tell what a plant hears.
func heard(p *plantfile.Plant, name string) *physics.Device {
	d := p.Devices[name]
	d.Silent = false
	d.Tells = map[string]string{physics.Draw: "draw", physics.Exhaust: "exhaust"}
	for i := range d.Coolant {
		d.Coolant[i].Tells = map[string]string{physics.Heat: "heat", physics.Passes: "passes"}
	}
	delete(p.Devices, name)
	if p.Platforms == nil {
		p.Platforms = map[string]*physics.Device{}
	}
	p.Platforms[name] = d
	for unit, u := range p.Units {
		if u.Device == name {
			u.Device, u.Platform = "", name
			p.Units[unit] = u
		}
	}
	return d
}

// A machine that names signals is heard from outside where the plant says that machines are, and worked out where it does not.
// One that names none is always worked out.
func TestOutside(t *testing.T) {
	p := resolved(t, "chain")
	server := heard(p, "server")
	server.Air.Face.Intake = physics.Passage{Full: 0.05, Stops: 90}
	server.Air.Face.Misreads = 0.25
	heard(p, "tray")
	alone := built(t, p).Plant
	if alone.Kinds.Devices["server"].Outside || alone.Kinds.Devices["tray"].Outside {
		t.Error("alone, a machine is heard from outside")
	}
	server.Silent = true
	p.Outside = true
	under := built(t, p).Plant
	if k := under.Kinds.Devices["server"]; k.Outside || under.Racks["r1"].Devices["n1"].Load == nil {
		t.Error("a machine that names no signal is not worked out")
	}
	server.Silent = false
	under = built(t, p).Plant
	k := under.Kinds.Devices["server"]
	if !k.Outside || k.Cords != 1 || k.Flow != 0.1 || k.Stops != 200 || k.Misreads != 0.25 ||
		*k.Line != server.Air.Face.Total.Line ||
		*k.Intake != (plant.Intake{Flow: 0.05, Stops: 90}) || *k.InletLimit != 24 || k.Units != 2 || len(k.Parts) != 0 {
		t.Errorf("the kind of a machine that is heard is %+v", k)
	}
	if tray := under.Kinds.Devices["tray"]; !tray.Outside || tray.Circuits != 1 || tray.Flow != 0 {
		t.Errorf("the kind of a tray that is heard is %+v", tray)
	}
	if d := under.Racks["r1"].Devices["n1"]; d.Load != nil || d.Speed != nil || d.Loads != nil {
		t.Errorf("a machine that is heard is loaded: %+v", d)
	}
}

func TestWhatStandsWhere(t *testing.T) {
	t.Run("a rack that mostly breathes at its rear is turned", func(t *testing.T) {
		p := resolved(t, "pdus")
		spots := p.Racks["pdu-rack"].Spots
		for i := range spots {
			spots[i].Breathes = layoutfile.Rear
		}
		spots[0].Breathes = layoutfile.Front
		// The roost says of an open side what it holds by the same machines.
		aisles := p.Halls["room"].Room.Physics.Aisles
		aisles[0].Holds, aisles[1].Holds = layoutfile.Hot, layoutfile.Cold
		b := built(t, p).Plant
		r := b.Racks["r1"]
		if r.Cold != "row/rear" || r.Hot != "row/front" {
			t.Errorf("it breathes from %s and blows into %s", r.Cold, r.Hot)
		}
		if !r.Devices["n1"].Aside || r.Devices["n2"].Aside {
			t.Error("the one that faces the other way than the most does not stand aside")
		}
	})
	t.Run("what has no pressure that stops it stands aside", func(t *testing.T) {
		p := resolved(t, "chain")
		p.Devices["server"].Air.Face = nil
		whole := built(t, p)
		b := whole.Plant
		if !b.Racks["r1"].Devices["n1"].Aside || b.Racks["liquid"].Devices["t1"].Aside {
			t.Error("a server without a passage is in one, or a tray without air is aside")
		}
		if len(whole.Aside) != 1 || !strings.Contains(whole.Aside[0], "the device server has no `stops`") {
			t.Errorf("it is said so: %q", whole.Aside)
		}
		if said := built(t, resolved(t, "chain")).Aside; said != nil {
			t.Errorf("where each has a passage it says %q", said)
		}
	})
	t.Run("one cooled by liquid with a little air has its loop, and is said to stand aside", func(t *testing.T) {
		p := resolved(t, "chain")
		tray, server := p.Devices["tray"], p.Devices["server"]
		tray.Air, tray.Movers = server.Air, server.Movers
		tray.Air.Face, tray.Air.Streams = nil, slices.Clone(tray.Air.Streams)
		for i := range tray.Air.Streams { // the parts stay in the coolant
			tray.Air.Streams[i].Stages = []physics.Stage{{Movers: tray.Air.Streams[i].Stages[0].Movers}}
		}
		whole := built(t, p)
		if d := whole.Plant.Racks["liquid"].Devices["t1"]; !d.Aside || len(d.Loops) == 0 || len(whole.Aside) != 1 {
			t.Errorf("%+v, and it says %q", d, whole.Aside)
		}
		if _, out := after600(t, whole.Model, 20); !(out.Loops[1].Heat > 10e3) {
			t.Errorf("the loop takes %v W", out.Loops[1].Heat)
		}
	})
	t.Run("what hangs on the mains", func(t *testing.T) {
		p := resolved(t, "chain")
		u := p.Units["r1/n1"]
		u.Feeds = []string{""}
		p.Units["r1/n1"] = u
		b := built(t, p).Plant
		if _, there := b.Feeds["always_on"]; !there || b.Racks["r1"].Devices["n1"].Feeds[0] != "always_on" {
			t.Errorf("the mains is no feed: %v", b.Racks["r1"].Devices["n1"].Feeds)
		}
		if _, there := built(t, resolved(t, "chain")).Plant.Feeds["always_on"]; there {
			t.Error("a plant in which nothing names the mains has a feed for it")
		}
	})
	t.Run("a thing with fewer cords than its rack has feeds takes the first", func(t *testing.T) {
		p := resolved(t, "chain")
		u := p.Units["r1/n1"]
		u.Feeds = []string{"pdu", "board"}
		p.Units["r1/n1"] = u
		if got := built(t, p).Plant.Racks["r1"].Devices["n1"].Feeds; !slices.Equal(got, []string{"pdu"}) {
			t.Errorf("it hangs on %v", got)
		}
	})
	t.Run("one kind for each height that a machine has", func(t *testing.T) {
		p := resolved(t, "chain")
		rack := *p.Racks["server-rack"]
		rack.Spots = slices.Clone(rack.Spots)
		rack.Spots[0].Units = 1
		p.Racks["low"] = &rack
		placed := p.Stands["r1"]
		placed.Rack = "low"
		p.Stands["r1"] = placed
		b := built(t, p).Plant
		low, high := b.Racks["r1"].Devices["n1"].Kind, b.Racks["r1"].Devices["n2"].Kind
		if low == high || b.Kinds.Devices[low].Units != 1 || b.Kinds.Devices[high].Units != 2 {
			t.Errorf("the kinds are %s and %s", low, high)
		}
	})
}

func TestNumbersOfAMachine(t *testing.T) {
	p := resolved(t, "pdus")
	d := p.Devices["redundant"]
	d.Supplies[0].Efficiency, d.Supplies[0].Loss = nil, [3]float64{0.01, 0.02, 0.03}
	kind := built(t, p).Plant.Kinds.Devices["redundant"]
	if l := kind.Supplies["psu1"].Loss; l == nil || *l != [3]float64{0.01, 0.02, 0.03} || kind.Supplies["psu2"].Loss != nil {
		t.Errorf("the loss of three numbers is %v, and of an efficiency %v", l, kind.Supplies["psu2"].Loss)
	}
	if kind.Shares != nil {
		t.Errorf("shares that no file states are given: %v", kind.Shares)
	}
	d.Feeds[0].Share, d.Feeds[1].Share = 0.75, 0.25
	d.Feeds[0].Filled, d.Feeds[1].Filled = nil, nil
	if got := built(t, p).Plant.Kinds.Devices["redundant"].Shares; !slices.Equal(got, []float64{0.75, 0.25}) {
		t.Errorf("stated shares are %v", got)
	}
}

func TestLoads(t *testing.T) {
	p := resolved(t, "power")
	u := p.Units["box1"]
	u.Load = 0.25
	p.Units["box1"] = u
	b := built(t, p).Plant
	if *b.Devices["box1"].Load != 0.25 || *b.Devices["box2"].Load != 1 {
		t.Errorf("the loads are %v and %v", *b.Devices["box1"].Load, *b.Devices["box2"].Load)
	}
	d := p.Devices["box"]
	d.Parts[0].Idle, d.Parts[0].Busy, d.Parts[0].Load = 0, 1, "load"
	u.Loads = map[string]float64{"all": 700}
	for name, of := range p.Units {
		if of.Device == "box" {
			of.Loads = u.Loads
			p.Units[name] = of
		}
	}
	if got := built(t, p).Plant.Devices["box1"].Loads["all"]; got != 700 {
		t.Errorf("the watts of a part are %v", got)
	}
}

// What is filled in is told at its place, whether the roost filled it or plant.New did.
func TestFilled(t *testing.T) {
	b := built(t, resolved(t, "hall"))
	places := map[string]bool{}
	for _, f := range b.Filled {
		if !strings.HasPrefix(f.Place, "/") {
			t.Errorf("%s is no place", f.Place)
		}
		places[f.Place] = true
	}
	for _, place := range []string{
		"/halls/three/airHandlers/unit-1/speed",         // of the plant's file
		"/halls/three/physics/aisles/row-1/front/depth", // of the hall
		"/racks/door-rack/door/bypass",                  // of the door
		"/kinds/devices/chips/supplies/psu1/efficiency", // of plant.New
	} {
		if !places[place] {
			t.Errorf("%s is not told: %v", place, b.Filled)
		}
	}
}

// Pumps in a unit hang on its cords. In a rack with PDUs these have outlets, which the two share.
func TestPumpsInAUnitOnAPDU(t *testing.T) {
	p, chain := resolved(t, "pdus"), resolved(t, "chain")
	p.Kinds.Loops = chain.Kinds.Loops
	l := chain.Loops["facility"]
	l.From, l.Feeds, l.ChillerFeeds, l.Serves = []string{"r1/n1"}, p.Units["r1/n1"].Feeds, nil, nil
	p.Loops = map[string]plantfile.PlantLoop{"own": l}
	crah := p.Halls["room"].AirHandlers["crah1"]
	crah.Water, crah.Loop = nil, "own"
	p.Halls["room"].AirHandlers["crah1"] = crah
	b := built(t, p)
	if got := b.Plant.Loops["own"]; !slices.Equal(got.From, l.From) || !slices.Equal(got.Feeds, l.Feeds) {
		t.Errorf("the pumps stand in %v and hang on %v", got.From, got.Feeds)
	}
	l.From = nil
	p.Loops["own"] = l
	if _, err := fromroost.Build(p); err == nil || !strings.Contains(err.Error(), "is plugged into") {
		t.Errorf("pumps that stand elsewhere share an outlet: %v", err)
	}
}

func TestWhatServesWhat(t *testing.T) {
	p := resolved(t, "hall")
	if b := built(t, p); len(b.Paired) != 0 || len(b.Uncooled) != 0 {
		t.Errorf("paired %v, uncooled %v", b.Paired, b.Uncooled)
	}
	// A loop that serves the air-cooled servers of a rack, and one that sends coolant round.
	for _, unit := range []string{"n1/node-1", "n1/node-2", "pumps/cdu"} {
		l := p.Loops["doors"]
		l.Serves = append(l.Serves, unit)
		p.Loops["doors"] = l
	}
	want := []fromroost.Counted{{Text: "doors takes no heat from the device chips, which has no circuit of coolant", Units: 2}}
	if got := built(t, p).Uncooled; !slices.Equal(got, want) {
		t.Errorf("uncooled %v", got)
	}
	p = resolved(t, "chain")
	d := p.Devices["tray"]
	second := d.Coolant[0]
	second.Name = "second"
	second.Stages = []physics.Stage{{Parts: []physics.Place{{Index: 0, Share: 0.5}, {Index: 1, Share: 0.5}}}}
	d.Coolant[0].Stages = []physics.Stage{{Parts: []physics.Place{{Index: 2, Share: 0.5}, {Index: 3, Share: 0.5}}}}
	d.Coolant = append(d.Coolant, second)
	trays := 0
	for name, u := range p.Units {
		if u.Device == "tray" {
			trays++
			u.Loops = []string{"plates", "facility"}
			p.Units[name] = u
		}
	}
	want = []fromroost.Counted{{Text: "circuits of the device tray: main on plates, second on facility", Units: trays}}
	if got := built(t, p).Paired; !slices.Equal(got, want) || trays < 2 {
		t.Errorf("paired %v of %d trays", got, trays)
	}
}

// What cannot be worked out is refused at the place in the roost that is at fault.
func TestRefused(t *testing.T) {
	for name, of := range map[string]struct {
		plant, at string
		change    func(p *plantfile.Plant)
	}{
		"a machine that tells no exhaust": {"chain", "/platforms/tray/physics: ", func(p *plantfile.Plant) {
			delete(heard(p, "tray").Tells, physics.Exhaust)
			p.Outside = true
		}},
		"a device that runs away": {"chain", "/devices/server.yaml: ", func(p *plantfile.Plant) {
			p.Devices["server"].Parts[0].Leaks = 1e6
		}},
		"a hall without air": {"chain", "/halls/small/physics: ", func(p *plantfile.Plant) {
			h := p.Halls["small"]
			h.Room.Physics = nil
		}},
		"a unit without physics":   {"chain", "/stands: ", func(p *plantfile.Plant) { delete(p.Devices, "server") }},
		"a rack that is not there": {"chain", "/stands/racks/r1: ", func(p *plantfile.Plant) { delete(p.Racks, "server-rack") }},
		"fewer feeds than cords": {"pdus", "/stands: ", func(p *plantfile.Plant) {
			u := p.Units["r1/n1"]
			u.Feeds = u.Feeds[:1]
			p.Units["r1/n1"] = u
		}},
		"a loop that serves a door which says nothing": {"hall", "/racks/door-rack/door: ", func(p *plantfile.Plant) {
			p.Racks["door-rack"].Door.Physics = nil
		}},
		"a door on the side that is breathed from": {"hall", "/stands/racks/d1: ", func(p *plantfile.Plant) {
			for i := range p.Racks["door-rack"].Spots {
				p.Racks["door-rack"].Spots[i].Breathes = layoutfile.Rear
			}
		}},
		"pipes of two costs": {"hall", "/racks/own-rack/manifolds: ", func(p *plantfile.Plant) {
			p.Racks["own-rack"].Manifolds[0].Serves = []string{"tray-1"}
			l := p.Loops["own-loop"]
			l.Serves = []string{"own/main", "own/tray-2"}
			p.Loops["own-loop"] = l
		}},
		"the name of the mains": {"chain", "/feeds/always_on: ", func(p *plantfile.Plant) {
			p.Feeds["always_on"] = plantfile.Feed{}
			u := p.Units["r1/n1"]
			u.Feeds = []string{""}
			p.Units["r1/n1"] = u
		}},
		"a device in a rack, by plant.New": {"chain", "/stands/racks/r1/slots/n1: ", func(p *plantfile.Plant) {
			u := p.Units["r1/n1"]
			u.Feeds = []string{"nowhere"}
			p.Units["r1/n1"] = u
		}},
		"a device by itself, by plant.New": {"power", "/stands/devices/box1: ", func(p *plantfile.Plant) {
			u := p.Units["box1"]
			u.Feeds = []string{"nowhere"}
			p.Units["box1"] = u
		}},
		"an aisle, by the room": {"chain", "/halls/small", func(p *plantfile.Plant) {
			p.Halls["small"].Room.Physics.Aisles[0].Volume = -1
		}},
		"an aisle, by its side": {"chain", "/halls/small/physics/aisles/cold", func(p *plantfile.Plant) {
			p.Halls["small"].Room.Physics.Aisles[4].Holds = "warm"
		}},
		"a curve, by its place in the plant's file": {"chain", "/kinds/breakers/main: ", func(p *plantfile.Plant) {
			k := p.Kinds.Breakers["main"]
			k.Points = nil
			p.Kinds.Breakers["main"] = k
		}},
		"an air handler": {"chain", "/halls/small/airHandlers/crah1", func(p *plantfile.Plant) {
			u := p.Halls["small"].AirHandlers["crah1"]
			u.Speed = 2
			p.Halls["small"].AirHandlers["crah1"] = u
		}},
	} {
		t.Run(name, func(t *testing.T) {
			p := resolved(t, of.plant)
			of.change(p)
			_, err := fromroost.Build(p)
			if !errors.Is(err, fromroost.ErrRefused) {
				t.Fatalf("it is %v", err)
			}
			if !strings.Contains(err.Error(), of.at) {
				t.Errorf("%q does not say %q", err, of.at)
			}
		})
	}
	if _, err := fromroost.Build(nil); !errors.Is(err, fromroost.ErrRefused) {
		t.Errorf("no plant is %v", err)
	}
}

// A rack's kind has the cost of pipes only where a loop serves the manifold that has it, and one manifold to a loop at most.
func TestPipes(t *testing.T) {
	p := resolved(t, "hall")
	l := p.Loops["own-loop"]
	l.Serves = []string{"own/tray-1", "own/tray-2"}
	p.Loops["own-loop"] = l
	b := built(t, p).Plant
	if k := b.Kinds.Racks[b.Racks["own"].Kind]; k.Manifold != nil {
		t.Errorf("no loop serves the manifold, and it costs %+v", k.Manifold)
	}
	p = resolved(t, "hall")
	rack := p.Racks["own-rack"]
	two := rack.Manifolds[0]
	two.Name, two.Serves = "second", []string{"tray-2"}
	rack.Manifolds[0].Serves = []string{"tray-1"}
	rack.Manifolds = append(rack.Manifolds, two)
	l = p.Loops["own-loop"]
	l.Serves = []string{"own/main", "own/second"}
	p.Loops["own-loop"] = l
	if _, err := fromroost.Build(p); err == nil || !strings.Contains(err.Error(), "two ways to the loop") {
		t.Errorf("two manifolds with pipes on one loop: %v", err)
	}
	// Two manifolds on two loops, whose pipes differ in what they cost.
	p = resolved(t, "hall")
	rack = p.Racks["own-rack"]
	two = rack.Manifolds[0]
	two.Name, two.Serves, two.Drop = "second", []string{"tray-2"}, &layoutfile.Drop{Flow: 12, Drop: 15}
	rack.Manifolds[0].Serves = []string{"tray-1"}
	rack.Manifolds = append(rack.Manifolds, two)
	l = p.Loops["trays"]
	l.Serves = append(l.Serves, "own/second")
	p.Loops["trays"] = l
	u := p.Units["own/tray-2"]
	u.Loops = []string{"trays"}
	p.Units["own/tray-2"] = u
	if _, err := fromroost.Build(p); err == nil || !strings.Contains(err.Error(), "cost more for one than another") {
		t.Errorf("two costs of pipes in one rack: %v", err)
	}
}

// What the roost has in m3/s from l/min is that number of l/min again, and what it says of an exponent is kept.
func TestUnitsAndExponents(t *testing.T) {
	b := built(t, resolved(t, "hall")).Plant
	if c := b.Kinds.Devices["plate"].Coolant[0]; c.Passes != 0.6 || c.Flow != 6 {
		t.Errorf("a circuit lets pass %v and has %v l/min", c.Passes, c.Flow)
	}
	litre := 1. / 60000
	p := resolved(t, "hall")
	p.Devices["plate"].Coolant[0].Passes = 3.9 * litre // which a division does not undo to the bit
	if c := built(t, p).Plant.Kinds.Devices["plate"].Coolant[0]; c.Passes != 3.9 {
		t.Errorf("a circuit lets pass %v", c.Passes)
	}
	p = resolved(t, "power")
	ups := p.Kinds.UPS["cabinet"]
	ups.Exponent = 1.5
	p.Kinds.UPS["cabinet"] = ups
	if e := built(t, p).Plant.Kinds.UPS["cabinet"].Exponent; e == nil || *e != 1.5 {
		t.Errorf("the exponent is %v", e)
	}
	// As many at the front as at the rear turn no rack.
	p = resolved(t, "pdus")
	spots := p.Racks["pdu-rack"].Spots
	for i := range spots[:4] {
		spots[i].Breathes = layoutfile.Rear
	}
	if r := built(t, p).Plant.Racks["r1"]; r.Cold != "row/front" || !r.Devices["n1"].Aside || r.Devices["n8"].Aside {
		t.Errorf("it breathes from %s", r.Cold)
	}
}

// The roost has no speed of a fan: they turn fully, and that is said, and not left to plant.New to choose.
func TestFansTurnFully(t *testing.T) {
	b := built(t, resolved(t, "chain"))
	if s := b.Plant.Racks["r1"].Devices["n1"].Speed; s == nil || *s != 1 {
		t.Errorf("the speed is %v", s)
	}
	if b.Plant.Racks["liquid"].Devices["t1"].Speed != nil {
		t.Error("a tray without fans has a speed of them")
	}
}
