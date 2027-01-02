// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package fromroost_test

import (
	"reflect"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"

	"github.com/sineferro/updraft/plant"
)

func is(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s is %+v, want %+v", what, got, want)
	}
}

// All that a device says is in its kind, also what the examples leave at nothing.
func TestAllOfADevice(t *testing.T) {
	p := resolved(t, "pdus")
	d := p.Devices["redundant"]
	part := &d.Parts[0]
	part.ClockExponent, part.Leaks, part.LeaksFrom, part.Lowest, part.Limit = 2.5, 0.5, 40, 90, new(88.)
	part.Die = 25
	part.Body = physics.Body{Stores: 700, Within: 0.03, Passes: 13, ToAir: 0.4}
	d.Movers[0].In = "psu1"
	d.Movers[0].Curve = &physics.Curve{Inlet: []physics.CurvePoint{{Temperature: 20, Speed: 0.4}}, Rises: 0.1, Falls: 0.2}
	d.Movers[0].Filled = nil
	d.Supplies[0].Limits = []physics.Trip{{Load: 1.1, Seconds: 10}, {Load: 1.2, Seconds: 1}}
	d.Supplies[0].Retries, d.Supplies[0].RetryAfter, d.Supplies[0].Forgets, d.Supplies[0].HoldUp = 2, 3, 4, 0.5
	d.Supplies[0].Body = physics.Body{Stores: 500, Within: 0.01, Passes: 5, ToAir: 0.3}
	air := &d.Air.Streams[0]
	air.Exponent, air.Walls, air.Chassis, air.Hole = 0.4, 0.6, 0.3, 0.2
	last := &air.Stages[len(air.Stages)-1]
	last.Mixes = 0.5
	last.Parts[0].Behind = []int{1}
	d.Supplies[1].Body = d.Supplies[0].Body
	last.Parts[0].Share, last.Parts[1].Share = 0.3, 0.2
	last.Supplies = []physics.Place{{Index: 0, Share: 0.3}, {Index: 1, Share: 0.2}}
	kind := built(t, p).Plant.Kinds.Devices["redundant"]
	is(t, "the part", kind.Parts["cpu1"], plant.Part{Idle: 80, Busy: 350, ClockExponent: new(2.5), Leaks: 0.5, LeaksFrom: 40,
		Lowest: 90, Die: 25, Stores: 700, Within: 0.03, Passes: 13, ToAir: 0.4, Limit: new(88.)})
	is(t, "the fan", kind.Fans["fan1"], plant.Fan{Still: 2, Turning: 18, Supply: "psu1",
		Curve: &plant.Curve{Inlet: [][2]float64{{20, 0.4}}, Rises: new(0.1), Falls: new(0.2)}})
	is(t, "the supply", kind.Supplies["psu1"], plant.Supply{Cord: 1, Rated: 1600,
		Efficiency: [][2]float64{{0.2, 0.94}, {0.5, 0.96}, {1, 0.91}}, Limits: [][2]float64{{1.1, 10}, {1.2, 1}}, Retries: 2,
		RetryAfter: 3, Forgets: 4, HoldUp: 0.5, Stores: 500, Within: 0.01, Passes: 5, ToAir: 0.3})
	stream := kind.Air[0]
	is(t, "the stream", []float64{*stream.Exponent, *stream.Walls, *stream.Chassis, *stream.Hole}, []float64{0.4, 0.6, 0.3, 0.2})
	at := stream.Stages[len(stream.Stages)-1]
	is(t, "what is behind", at.Behind, map[string][]string{"cpu1": {"fan2"}})
	is(t, "the mixing", at.Mixes, 0.5)
	is(t, "the shares", at.Share, map[string]float64{"cpu1": 0.3, "cpu2": 0.2, "psu1": 0.3, "psu2": 0.2})
}

// All that the file of a plant says is in the plant, also what the examples leave at nothing.
func TestAllOfAPlant(t *testing.T) {
	p := resolved(t, "pdus")
	f := p.Feeds["row-1"]
	f.Loss, f.Rating = &plantfile.Loss{Rated: 50000, Efficiency: [][2]float64{{0.1, 0.9}, {0.5, 0.98}, {1, 0.97}}}, 0
	p.Feeds["row-1"] = f
	strip := p.PDUs["r1-a"]
	strip.Line = ""
	p.PDUs["r1-a"] = strip
	k := p.Kinds.PDUs["strip"]
	k.Breaker, k.Rating = "bank", 9000
	p.Kinds.PDUs["strip"] = k
	h := p.Halls["room"]
	h.Push = 150
	h.Room.Physics.Floor = &layoutfile.Plenum{Volume: 20, Leak: 6}
	h.Room.Physics.Ceiling = &layoutfile.Plenum{Volume: 30, Leak: 12}
	p.Halls["room"] = h
	kind := p.Kinds.AirHandlers["crah"]
	kind.Standing, kind.Stores, kind.Ramp = 30, 5000, 12
	p.Kinds.AirHandlers["crah"] = kind
	probe := p.Probes["r1-front"]
	probe.Offset, probe.Error = [3]float64{100, 200, 300}, 0.5
	p.Probes["r1-front"] = probe
	b := built(t, p).Plant
	is(t, "the transformer", b.Feeds["row-1"].Loss, &plant.Loss{Rated: 50000, Efficiency: f.Loss.Efficiency})
	is(t, "the PDU", []any{b.Kinds.PDUs["strip"].Breaker, b.Kinds.PDUs["strip"].Rating, b.Kinds.PDUs["strip"].Volts,
		b.Kinds.PDUs["strip"].Banks[1].Line}, []any{"bank", 9000., 120., "L2-L3"})
	room := b.Rooms["room"]
	is(t, "the push", room.Push, 150.)
	is(t, "the floor", room.Floor, &plant.Plenum{Volume: 20, Leak: 0.1})
	is(t, "the ceiling", room.Ceiling, &plant.Plenum{Volume: 30, Leak: 0.2})
	is(t, "what passes a fan that stands", b.Kinds.AirHandlers["crah"].Standing, 0.5)
	unit := b.Kinds.AirHandlers["crah"]
	is(t, "the metal and the ramp of a handler", []any{unit.Stores, unit.Ramp}, []any{new(5000.), new(12.)})
	is(t, "the probe", []any{b.Probes["r1-front"].Offset, b.Probes["r1-front"].Error}, []any{[3]float64{0.1, 0.2, 0.3}, 0.5})
}

// A rack whose file says nothing of its air has the numbers that plant.New takes.
func TestARackWithoutPhysics(t *testing.T) {
	p := resolved(t, "hall")
	b := built(t, p).Plant
	if k := b.Kinds.Racks[b.Racks["pumps"].Kind]; k.Leak != nil || k.HotShare != nil || k.Manifold != nil {
		t.Errorf("its kind is %+v", k)
	}
	if k := b.Kinds.Racks[b.Racks["t1"].Kind]; k.Manifold == nil || *k.Manifold != (plant.Drop{Flow: 24, Drop: 15}) ||
		*k.Leak != 0.016 || k.Gap != 0.003 || *k.HotShare != 0.1 {
		t.Errorf("the kind of a rack with pipes is %+v", k)
	}
}
