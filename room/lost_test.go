// SPDX-License-Identifier: Apache-2.0

package room

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/internal/published"
)

// Two laboratories that lost their cooling, set up as their papers have them. What was not measured there is said to be assumed.

// What the first laboratory stores, and its floor. The structure met three times of [9] for the hall as one box of air. What the
// supply passes was fitted to the same times with the whole network, the structure as it is.
var (
	fitted       = Structure{Stores: 15.2e6, Passes: 15.4e3}
	fittedSupply = Structure{Stores: 5.6e6, Passes: 77e3}
	fittedFloor  = 215.0 // m2
)

// aisleOf16 is the laboratory of [9] and [10]: 215 m2, 4.37 m high, over a floor of 0.91 m. One unit blows just what the sixteen
// racks of one cold aisle take, whose doors are shut or open. What the servers store, 7 kJ/K each and invented, is put to the
// air, their fans run at 0.49 of their speed, and the racks leak as delivered. The coil and its water are assumed as well.
func aisleOf16(shut bool, watts, servers, flow, inlet float64) (Spec, Input) {
	const racks, speed = 16, 0.49
	spec := Spec{
		Volume: 215*4.37 + servers*7000/1206, Structure: fitted, Supply: fittedSupply,
		Floor: &Plenum{Volume: 215 * 0.914}, UnitsPush: 500,
		Units: []Unit{{Flow: flow, Standing: 0.156, Coil: exchanger.Exchanger{UA: 20e3, HotFlow: 7.79, HotPower: 0.5,
			ColdFlow: 4 * 60 * litre, ColdPower: 0.8, ColdPart: 0.2}}},
		Aisles: []Aisle{{Volume: 12, Contained: shut, Opening: 10}},
	}
	in := Input{Opened: make([]bool, 1), Doors: make([]DoorInput, racks),
		Units: []UnitInput{{On: true, Speed: 1, Set: inlet,
			Water: exchanger.Fluid{Temperature: 7, Flow: 4 * 60 * litre}}}}
	for i := range racks {
		spec.Racks = append(spec.Racks, Rack{Cold: 0, Hot: Open, Leak: delivered})
		spec.Machines = append(spec.Machines, Machine{Rack: i, Face: face(flow/speed/racks, 172)})
		in.Machines = append(in.Machines, MachineInput{In: true, Speed: speed, Exhaust: watts / racks})
	}
	return spec, in
}

// run is what a hall went through after a loss: the output at each step, from the rest before it.
type run struct {
	before Output
	states []State
	outs   []Output
	every  float64 // s
}

// lose rests a hall, changes the input, and goes on for some minutes. Later may change it more, at a time in s.
func lose(t *testing.T, spec Spec, in Input, minutes float64, loss func(*Input), later func(*Input, float64)) run {
	t.Helper()
	m := model(t, spec)
	s, before, rests := m.Rest(m.Start(20), in)
	if !rests {
		t.Fatal("it does not come to rest before the loss")
	}
	loss(&in)
	r := run{before: before, every: 2}
	for now := 0.0; now < 60*minutes; now += r.every {
		if later != nil {
			later(&in, now)
		}
		var out Output
		s, out = m.Step(s, in, r.every)
		r.states, r.outs = append(r.states, s), append(r.outs, out)
	}
	return r
}

// at returns the output some minutes after the loss.
func (r run) at(minutes float64) (State, Output) {
	i := int(minutes*60/r.every) - 1
	return r.states[i], r.outs[i]
}

// until returns the minutes until the first machine breathes some temperature, and +Inf if it does not.
func (r run) until(limit float64) float64 {
	for i, out := range r.outs {
		if out.Machines[0].Inlet >= limit {
			return float64(i+1) * r.every / 60
		}
	}
	return math.Inf(1)
}

func waterStops16(in *Input) { in.Units[0].Water.Flow = 0 }
func unitStops(in *Input)    { in.Units[0].On = false }

// doorsOpen is what [10] did in its second run, five minutes after the loss.
func doorsOpen(in *Input, now float64) { in.Opened[0] = now >= 300 }

// never stands for a time that was not reached before the cooling came back.
const never = -1

// server is what one sensor before a server had: its temperature before the loss, and the minutes to 27, 32 and 35 C, 0 where
// nothing is told.
type server struct {
	start  float64
	times  [3]float64
	misses [3]bool
}

var allMiss = [3]bool{true, true, true}

func TestLossesOfCoolingAgainstOneLaboratory(t *testing.T) {
	var all []published.Check
	for _, c := range []struct {
		what, source string
		loss         func(*Input)
		later        func(*Input, float64)
		shut         bool
		watts, flow  float64
		machines     float64
		back         float64 // minutes after which the cooling came back
		servers      [3]server
	}{
		{"chiller lost, aisle shut", "[9], table 2 and figure 4", waterStops16, nil, true, 74e3, 7.79, 206, 47, [3]server{
			{18.8, [3]float64{18, 36, 52}, [3]bool{}}, {17, [3]float64{20, 46, never}, [3]bool{true}},
			{16.6, [3]float64{16, 46, never}, [3]bool{true}}}},
		{"chiller lost, aisle open", "[9], table 3 and figure 4", waterStops16, nil, false, 74e3, 7.79, 206, 55, [3]server{
			{19.4, [3]float64{18, 40, never}, [3]bool{false, true, true}},
			{17.6, [3]float64{19, 30, 38}, [3]bool{false, true, true}},
			{18.8, [3]float64{14, 34, 50}, [3]bool{true, true}}}},
		{"blower lost, doors shut", "[10], tables 2 and 3, figure 4", unitStops, nil, true, 88e3, 5.8, 242, 46, [3]server{
			{16, [3]float64{40, never}, allMiss}, {16.2, [3]float64{20, never}, allMiss}, {16.5, [3]float64{20, 44}, allMiss}}},
		{"blower lost, doors opened after 5 min", "[10], tables 2 and 4, figure 4", unitStops, doorsOpen, true, 88e3, 5.8, 242,
			25, [3]server{{16, [3]float64{14, never}, allMiss}, {16.2, [3]float64{12, never}, allMiss},
				{16.5, [3]float64{9, 26}, allMiss}}},
	} {
		for i, one := range c.servers {
			spec, in := aisleOf16(c.shut, c.watts, c.machines, c.flow, one.start)
			r := lose(t, spec, in, 180, c.loss, c.later)
			near(t, "the inlet before the loss", r.before.Machines[0].Inlet, one.start, 0.05)
			// Where nothing is supplied to a closed aisle the model says itself that it has no answer.
			if _, soon := r.at(1); soon.OutOfRange != strings.HasPrefix(c.what, "blower") {
				t.Errorf("%s: after a minute it is marked: %v", c.what, soon.OutOfRange)
			}
			for j, limit := range []float64{27, 32, 35} {
				if one.times[j] == 0 {
					continue
				}
				check := published.Check{What: fmt.Sprintf("%s, server %d: minutes to %v C", c.what, i+1, limit),
					Source: c.source + ", measured", Kind: published.Test, Published: one.times[j], Computed: r.until(limit),
					Within: 3, Misses: one.misses[j]}
				if one.times[j] == never {
					check.Published, check.Least = c.back, true
				}
				if i == 0 && c.what == "chiller lost, aisle shut" {
					check.Kind = published.Fit // of the supply
				}
				all = append(all, check)
			}
		}
	}
	spec, in := aisleOf16(true, 88e3, 242, 5.8, 16)
	_, first := lose(t, spec, in, 1, unitStops, nil).at(1)
	published.Compare(t, append(all, published.Check{What: "blower lost, doors shut: push in the aisle, Pa",
		Source: "[10], figure 2, measured", Kind: published.Test, Published: -11, Computed: first.Aisles[0].Push, Within: 5,
		Misses: true}))
}

func celsius(f float64) float64 { return (f - 32) / 1.8 }

const floorOf8 = 72.0 // m2

// aisleOf8 is the laboratory of [20]: eight cabinets of load banks along one cold aisle, each channel with 4.17 kW and 475 CFM.
// Its sizes are read off a drawing. The tiles and the unit that stands pass what was measured with a load of 45.9 kW. What the
// cabinets leak, as with foam strips, what pressure stops a load bank, and the structure of the room, that of the first
// laboratory by the area of the floor, are assumed.
func aisleOf8(supply Structure, shut bool, channels int, tiles, back float64) (Spec, Input) {
	const racks, watts, strips = 8, 4170.0, 0.016
	flow := tiles * cfm
	by := floorOf8 / fittedFloor
	spec := Spec{
		Volume: floorOf8 * 3.3, Floor: &Plenum{Volume: floorOf8 * 0.46}, UnitsPush: 500,
		Structure: Structure{Stores: fitted.Stores * by, Passes: fitted.Passes * by},
		Supply:    supply,
		Units:     []Unit{{Flow: flow, Standing: 0.305, Coil: coil}},
		Aisles:    []Aisle{{Volume: 9.4, Contained: shut, Opening: 0.915}},
	}
	in := Input{Units: []UnitInput{{On: true, Speed: 1, Set: back - watts*float64(channels)/(1206*flow),
		Water: exchanger.Fluid{Temperature: 0, Flow: 1}}}, Opened: make([]bool, 1), Doors: make([]DoorInput, racks)}
	for range racks {
		spec.Racks = append(spec.Racks, Rack{Cold: 0, Hot: Open, Leak: strips})
	}
	for i := range channels {
		spec.Machines = append(spec.Machines, Machine{Rack: i % racks, Face: face(475*cfm, 172)})
		in.Machines = append(in.Machines, MachineInput{In: true, Speed: 1, Exhaust: watts})
	}
	return spec, in
}

// allStops is a unit that cools by a compressor of its own, switched off.
func allStops(in *Input) { in.Units[0].On, in.Units[0].Water.Flow = false, 0 }

// What the supply passes in the second laboratory is told in two ways: carried over from the first by the area of the floor, with
// nothing fitted here, and fitted to three temperatures under this floor.
func TestLossesOfCoolingAgainstAnotherLaboratory(t *testing.T) {
	const carried, fittedHere = 0, 1
	var all []published.Check
	by := floorOf8 / fittedFloor
	for way, supply := range []Structure{{Stores: fittedSupply.Stores * by, Passes: fittedSupply.Passes * by},
		{Stores: 1.24e6, Passes: 6.3e3}} {
		add := func(what, source string, is, ours, within float64, misses [2]bool) {
			all = append(all, published.Check{What: []string{"carried over: ", "fitted here: "}[way] + what,
				Source: "[20], " + source + ", measured by a maker", Kind: published.Test, Published: is, Computed: ours,
				Within: within, Misses: misses[way]})
		}
		fits := func() { all[len(all)-1].Kind = published.Fit }

		// 45.9 kW with a return of 80 F, in both ways of the aisle.
		inlet := func(_ State, out Output) float64 { return out.Machines[0].Inlet }
		hall := func(s State, _ Output) float64 { return s.Room }
		under := func(s State, _ Output) float64 { return s.Floor }
		for _, c := range []struct {
			what, source string
			shut         bool
			of           func(State, Output) float64
			points       []point   // min, F
			misses       [][2]bool // carried over, and fitted here
		}{
			{"aisle open, mean inlet", "figure 6", false, inlet, []point{{3, 89}, {8, 98.5}}, [][2]bool{{true, true}, {}}},
			{"aisle open, room", "figure 6", false, hall, []point{{3, 93.5}, {8, 103}}, [][2]bool{{}, {}}},
			{"aisle open, under the floor", "figure 6", false, under, []point{{8, 60.5}}, [][2]bool{{true, true}}},
			{"aisle shut, mean inlet", "figure 7", true, inlet, []point{{3, 74}, {8, 81.5}, {18, 91}},
				[][2]bool{{false, true}, {false, true}, {false, true}}},
			{"aisle shut, room", "figure 11", true, hall, []point{{5, 92}, {10, 97.5}, {20, 106}},
				[][2]bool{{true, false}, {true, true}, {true, true}}},
			{"aisle shut, under the floor", "figure 7", true, under, []point{{3, 64}, {8, 74}, {18, 84.8}},
				[][2]bool{{true, false}, {true, false}, {true, false}}},
		} {
			spec, in := aisleOf8(supply, c.shut, 11, 5300, celsius(80))
			r := lose(t, spec, in, 21, allStops, nil)
			if _, late := r.at(20); late.OutOfRange {
				t.Errorf("%s: it is marked, though a floor feeds the aisle", c.what)
			}
			for i, p := range c.points {
				add(fmt.Sprintf("%s after %v min, C", c.what, p.at), c.source, celsius(p.is), c.of(r.at(p.at)), 2, c.misses[i])
				if way == fittedHere && c.what == "aisle shut, under the floor" {
					fits()
				}
			}
		}

		// The aisle shut, with three loads and three set points of the return.
		for _, c := range []struct {
			channels    int
			tiles, left float64 // CFM through the tiles before and after
			times       []point // return in F, minutes until the warmest inlet has 95 F
			flowMisses  bool
			misses      [][2]bool
		}{
			{15, 7150, 3580, []point{{75, 16}, {80, 13}, {95, 3.5}}, false,
				[][2]bool{{false, true}, {false, true}, {true, true}}},
			{11, 5300, 2900, []point{{75, 24.5}, {80, 19}, {95, 5}}, false,
				[][2]bool{{false, true}, {false, true}, {true, true}}},
			{4, 4450, 1050, []point{{75, 80.5}, {80, 53}, {95, 15}}, true, [][2]bool{{}, {true, false}, {false, true}}},
		} {
			what := fmt.Sprintf("aisle shut, %.1f kW", 4.17*float64(c.channels))
			for i, p := range c.times {
				spec, in := aisleOf8(supply, true, c.channels, c.tiles, celsius(p.at))
				r := lose(t, spec, in, 180, allStops, nil)
				add(fmt.Sprintf("%s, return at %v F: minutes to 35 C", what, p.at), "figure 10", p.is, r.until(35), p.is/5,
					c.misses[i])
				if way != carried || p.at != 80 {
					continue // what flows does not hang on what is stored
				}
				_, out := r.at(1)
				add(what+": flow through the tiles, m3/s", "figure 9", c.left*cfm, out.Aisles[0].Supplied, c.left*cfm/5,
					[2]bool{c.flowMisses})
				if c.channels == 11 {
					fits() // of the tiles and the unit
					add(what+": push in the aisle, Pa", "figure 8", -23, out.Aisles[0].Push, 5, [2]bool{})
				}
			}
		}
	}
	published.Compare(t, all)
}
