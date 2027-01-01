// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// chance makes plants and acts of a seed.
type chance struct{ *rand.Rand }

func (r chance) from(low, high float64) float64 { return low + float64(r.Float64()*(high-low)) }
func (r chance) is(part float64) bool           { return r.Float64() < part }
func (r chance) of(all ...string) string        { return all[r.IntN(len(all))] }

// aPlant is a hall of one to three rows whose sizes, leaks and wiring are by chance, in parts, and some of what may stand in it.
func (r chance) aPlant() (Plant, int) {
	rows := 1 + r.IntN(3)
	n := digits(rows)
	p := inPods(aHall(rows, "cold", r.of("", "passive")), rows)
	h := p.Rooms["hall"]
	h.Volume, h.Structure = r.from(50, 400)*float64(rows), Structure{Stores: r.from(0.2e6, 10e6), Passes: r.from(1e3, 20e3)}
	if h.Floor = nil; r.is(0.8) {
		h.Floor = &Plenum{Volume: r.from(5, 100), Leak: r.from(0, 2)}
	}
	if r.is(0.3) { // over hot aisles that open into it
		h.Ceiling = &Plenum{Volume: r.from(5, 100), Leak: r.from(0.05, 2)}
	}
	p.Rooms["hall"] = h
	change(p.Kinds.Aisles, "doors", func(k *AisleKind) { k.Leak, k.Opening = r.from(0, 0.3), r.from(0.3, 5) })
	p.Kinds.Aisles["shut"] = AisleKind{}
	if h.Ceiling != nil {
		change(h.Aisles, "h{1.."+n+"}", func(a *Aisle) { a.Kind = "shut" })
	}
	change(p.Kinds.Racks, "rack", func(k *RackKind) {
		k.Leak, k.Gap, k.HotShare = new(r.from(0, 0.1)), r.from(0, 0.01), new(r.from(0, 0.5))
		k.ByMix = h.Floor != nil && r.is(0.15)
	})
	change(p.Kinds.AirHandlers, "crah", func(k *AirHandlerKind) {
		if k.Flow = r.from(3, 14); r.is(0.4) {
			k.Standing = r.from(0.01, 1)
		}
	})
	if r.is(0.3) {
		p.Racks["nv-{1..2}"] = Rack{Kind: "rack", Room: "hall", Devices: map[string]Device{
			"n{1..8}": {Kind: "server", Feeds: []string{"a1", "b1"}, Load: new(0.6)}}}
		p.Pods["nv"] = Pod{Of: []string{"nv-{1..2}"}}
	}
	if r.is(0.3) { // a room of its own
		p.Rooms["lab"] = aHall(1, r.of("cold", "hot"), "").Rooms["hall"]
		k := p.Racks["r1-{1..10}"]
		k.Room, k.Cold, k.Hot = "lab", "c1", "h1"
		p.Racks["l-{1..10}"], p.Pods["lab"] = k, Pod{Room: "lab", Of: []string{"l-{1..10}"}}
	}
	if r.is(0.3) {
		p.Kinds.Capping = map[string]CappingKind{"quick": {Delay: new(4.)}}
		p.Capping = map[string]Capping{"row": {Kind: "quick", Feed: "b1", Limit: r.from(20e3, 45e3)},
			"own": {Kind: "quick", Of: []string{"r1-{1..10}"}, Limit: r.from(20e3, 60e3)}}
	}
	if r.is(0.3) {
		p.Jobs = map[string]Job{"train": {Of: []string{"r{1.." + n + "}-{1..10}/n{1..10}"}, High: 1, Low: 0.1,
			Period: r.from(0.5, 30), Share: new(r.from(0.1, 0.9))}}
	}
	if r.is(0.3) {
		change(p.Kinds.Devices, "server", func(k *DeviceKind) {
			for _, name := range []string{"psu1", "psu2"} {
				change(k.Supplies, name, func(s *Supply) {
					s.Rated, s.Limits = r.from(300, 700), [][2]float64{{1.1, 7.3}}
					s.Retries, s.RetryAfter, s.HoldUp = -1, 11, 0.02
				})
			}
		})
	}
	row := Feed{On: "1-main", Breaker: "row", Rating: r.from(12e3, 50e3)}
	if r.is(0.3) {
		lasts := r.from(3, 20)
		p.Kinds.UPS = map[string]UPSKind{"box": {Rated: 100e3, Runtimes: [][2]float64{{1, lasts}, {0.5, 3 * lasts}},
			Charge: Charge{Watts: 1000}}}
		p.Feeds["ups"], row.On = Feed{On: "1-main", UPS: "box"}, "ups"
	}
	p.Feeds["a{1.."+n+"}"] = row
	return p, rows
}

// anAct does something to a row or to all of them, and power comes back more often than it goes.
func (r chance) anAct(rows int, doors bool) Act {
	row := digits(1 + r.IntN(rows))
	if r.is(0.3) {
		row = "{1.." + digits(rows) + "}"
	}
	crah, servers, main := "hall/crah"+row, "r"+row+"-{1..10}/n{1..10}", r.of("1-main", "2-main", "{1..2}-main")
	to := func(low, high float64) *float64 { return new(r.from(low, high)) }
	all := []Act{{Do: AirHandlerOff, Of: crah}, {Do: AirHandlerOn, Of: crah}, {Do: AirHandlerSpeed, Of: crah, To: to(0, 1)},
		{Do: AirHandlerSet, Of: crah, To: to(10, 30)}, {Do: WaterTemperature, Of: crah, To: to(5, 30)},
		{Do: WaterFlow, Of: crah, To: to(0, 900)}, {Do: FanSpeed, Of: servers, To: to(0, 1)},
		{Do: Load, Of: servers, To: to(0, 1)},
		{Do: DeviceOff, Of: servers}, {Do: DeviceOn, Of: servers}, {Do: FanOff, Of: servers}, {Do: FanOn, Of: servers},
		{Do: AisleOpen, Of: "hall/c" + row}, {Do: AisleShut, Of: "hall/c" + row}, {Do: FeedOff, Of: main}, {Do: FeedOn, Of: main},
		{Do: FeedOn, Of: main}}
	if doors {
		all = append(all, Act{Do: DoorOpen, Of: "r" + row + "-{1..10}"}, Act{Do: DoorShut, Of: "r" + row + "-{1..10}"},
			Act{Do: PumpOff, Of: "cdu"}, Act{Do: PumpOn, Of: "cdu"}, Act{Do: LoopSet, Of: "cdu", To: to(10, 30)})
	}
	return all[r.IntN(len(all))]
}

// Any plant to which anything is done is in parts what it is whole. Before air that hardly moves carried no heat, one in six of
// such plants had inlets more than 0.5 K apart, up to 8 K.
func TestAnyPlantInPartsAsWhole(t *testing.T) {
	notInBrowser(t)
	kinds := make(chan []What, 24)
	t.Run("seeds", func(t *testing.T) {
		for seed := range uint64(cap(kinds)) {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				r := chance{rand.New(rand.NewPCG(seed, 1))}
				p, rows := r.aPlant()
				var acts []timed
				for at := 10; at < 100; at += 15 {
					for range 1 + r.IntN(3) {
						acts = append(acts, timed{at, r.anAct(rows, p.Loops != nil)})
					}
				}
				d := compare(t, p, 110, nil, acts, nil)
				kinds <- d.kinds
				// As in TestInPartsAsWhole: promised are 0.5 K and a step.
				if !(d.inlet <= 0.25) || !(d.event <= 1) || len(d.missed) > 0 {
					t.Errorf("inlets are %v K apart, events %v s, and there is no other for %v", d.inlet, d.event,
						d.missed[:min(3, len(d.missed))])
				}
			})
		}
	})
	close(kinds)
	var all []What
	for some := range kinds {
		all = append(all, some...)
	}
	for _, want := range []What{BreakerOpened, DeviceDark, RoomOutOfRange, RoomInRange, UPSEmpty, SupplyOff, CappingCaps} {
		if !slices.Contains(all, want) {
			t.Errorf("in none of them there was %s", want)
		}
	}
}
