// SPDX-License-Identifier: Apache-2.0

package room

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/internal/published"
)

// Sources go by their numbers in docs/math/room.md.
const (
	cfm  = 4.719e-4 // m3/s
	hour = 3600.0
)

// What others measured or computed of a room and its racks, and what the model has.
func TestAgainstWhatOthersPublished(t *testing.T) {
	var all []published.Check
	for _, some := range [][]published.Check{leaks(), shortAisle(t), bypass(t), starved(t), firstRise(t)} {
		all = append(all, some...)
	}
	published.Compare(t, all)
}

// The same for doors.
func TestDoorsAgainstWhatOthersPublished(t *testing.T) {
	var all []published.Check
	for _, some := range [][]published.Check{coils(), drops(), waterStops(), withDoors(t), slowed(t)} {
		all = append(all, some...)
	}
	published.Compare(t, all)
}

type point struct{ at, is float64 }

func leaks() (all []published.Check) {
	for _, c := range []struct {
		what   string
		c      float64
		misses []float64 // Pa
		points []point   // Pa, m3/s of a rack
	}{
		{"racks as delivered", 0.043, nil, []point{{10, 0.1328}, {18, 0.1778}, {23, 0.2093}}},
		{"racks with foam strips", 0.016, []float64{20.6}, []point{{2.6, 0.0248}, {4.7, 0.0338}, {6.8, 0.0383}, {9.9, 0.0495},
			{14.9, 0.0675},
			{20.6, 0.09}}},
		{"racks sealed with care", 0.0047, nil, []point{{3, 0.00788}, {6.5, 0.01238}, {11.5, 0.01575}, {19, 0.02025}}},
		{"four racks and their aisle", 0.02, []float64{1.1, 3.1, 13, 19.7}, []point{{1.1, 0.0136}, {3.1, 0.0403}, {7.2, 0.0567},
			{13, 0.0825}, {19.7, 0.1063}}},
	} {
		for _, p := range c.points {
			passes, _ := gap(c.c, p.at)
			all = append(all, published.Check{What: fmt.Sprintf("leak of %s at %v Pa, m3/s", c.what, p.at),
				Source: "[1], measured",
				Kind:   published.Fit, Published: p.is, Computed: passes, Within: 0.1 * p.is, Misses: slices.Contains(c.misses,
					p.at)})
		}
	}
	off, _ := gap(0.0105/math.Sqrt(30), 6)
	dark := edge.Passage{Full: 92 * cfm, Stops: 172, Line: 0.6}
	return append(all,
		published.Check{What: "leak of an enclosed rack at 6 Pa, from that at 30 Pa, m3/s", Source: "[8], figure 6a, measured",
			Kind: published.Test, Published: 0.0046, Computed: off, Within: 0.0005},
		published.Check{What: "a 2U server switched off, m3/s at 1 Pa, from the curve of another that runs",
			Source: "[1], measured",
			Kind:   published.Test, Published: 0.005, Computed: dark.Flow(0, 1), Within: 0.0009})
}

// shortAisle is a quarter of a simulated hall with 120 servers of 387 W and 100 CFM.
func shortAisle(t *testing.T) (all []published.Check) {
	hall := func(contained bool) (Spec, Input) {
		return Spec{
			Volume: 1000, Units: []Unit{{Flow: 10000 * cfm, Coil: coil}},
			UnitsPush: 500, Floor: &Plenum{Volume: 10},
			Aisles:   []Aisle{{Volume: 10, Opening: 10, Contained: contained}, {Hot: true, Volume: 10}},
			Racks:    []Rack{{Cold: 0, Hot: 1}},
			Machines: []Machine{{Face: face(12000*cfm, 172)}},
		}, Input{
			Units:    []UnitInput{{On: true, Speed: 1, Set: 20, Water: exchanger.Fluid{Temperature: 7, Flow: 1}}},
			Opened:   make([]bool, 2),
			Machines: []MachineInput{{In: true, Speed: 1, Exhaust: 120 * 387}}, Doors: make([]DoorInput, 1),
		}
	}
	spec, in := hall(true)
	_, sealed := rest(t, spec, in)
	spec, in = hall(false)
	_, gaps := rest(t, spec, in)
	all = append(all, published.Check{What: "sealed aisle with 10,000 of 12,000 CFM: inlets over the supply, K",
		Source: "[2], case 6, simulated: within 1 K", Kind: published.Test, Published: 0,
		Computed: sealed.Machines[0].Inlet - 20, Within: 1})
	for i, mean := range []float64{1.6, 1.4, 1.5} {
		all = append(all, published.Check{What: fmt.Sprintf("the same with gaps, as an open aisle: mean with tile %c, K", 'A'+i),
			Source: "[2], case 5, simulated", Kind: published.Test, Published: mean, Computed: gaps.Machines[0].Inlet - 20,
			Within: 0.3})
	}

	// Of the same work: a contained aisle with servers and switches. The part and the pressure of the switches meet the first
	// two.
	short := func(supply float64) (servers, switches float64) {
		spec, in := hall(true)
		spec.Units[0].Flow = supply
		spec.Machines = []Machine{{Face: face(0.977, 100)}, {Face: face(0.023, 13.9)}}
		in.Machines = []MachineInput{{In: true, Speed: 1}, {In: true, Speed: 1}}
		_, out := rest(t, spec, in)
		return 100 * out.Machines[0].Intake / 0.977, 100 * out.Machines[1].Intake / 0.023
	}
	servers, switches := short(0.88)
	_, less := short(0.92)
	return append(all,
		published.Check{What: "12 % short: flow of servers, %", Source: "[2], simulated", Kind: published.Fit, Published: 90,
			Computed: servers, Within: 1},
		published.Check{What: "12 % short: flow of switches, %", Source: "[2], simulated", Kind: published.Fit, Published: 4,
			Computed: switches, Within: 3},
		published.Check{What: "8 % short: flow of switches, %", Source: "[2], simulated", Kind: published.Test, Published: 50,
			Computed: less, Within: 5, Misses: true})
}

// bypass is one site before and after it was put in order: its share of hot air says how much of the supply passes machines by.
func bypass(t *testing.T) (all []published.Check) {
	for _, c := range []struct{ share, supply, passes float64 }{{0.61, 0.50, 0.21}, {0.34, 0.82, 0.18}} {
		spec, in := row(openRow, 0, c.supply, nil)
		for i := range spec.Racks {
			spec.Racks[i].HotShare = c.share
		}
		_, out := rest(t, spec, in)
		all = append(all, published.Check{What: fmt.Sprintf("part of the supply that passes by, with a share of hot air of %v",
			c.share),
			Source: "[3], measured, trade journal", Kind: published.Test, Published: c.passes,
			Computed: -out.Aisles[0].FromRoom / out.Aisles[0].Supplied, Within: 0.03})
	}
	return all
}

// starved is a row of 20 racks of 12 kW in a contained cold aisle that gets less than it needs, computed before by others for the
// same equations, but for another form of the machines' curve.
func starved(t *testing.T) (all []published.Check) {
	for _, c := range []struct{ supply, leak, push, flow, inlet, outlet float64 }{
		{0.90, sealed, -10, 0.92, 0.3, 13.9}, {0.90, delivered, -2, 0.98, 1.2, 13.9}, {0.67, sealed, -35, 0.71, 0.9, 18.7},
		{0.67, delivered, -15, 0.88, 4.4, 18.7}, {0.50, sealed, -53, 0.54, 2.0, 25.0},
	} {
		spec, in := row(coldContained, c.leak, c.supply, nil)
		_, out := rest(t, spec, in)
		what := func(of string) string {
			return fmt.Sprintf("starved aisle, supply %v, leak %v: %s", c.supply, c.leak, of)
		}
		add := func(of string, theirs, ours, within float64) {
			all = append(all, published.Check{What: what(of), Source: "ours, computed apart from this code",
				Kind:      published.Program,
				Published: theirs, Computed: ours, Within: within})
		}
		add("push, Pa", c.push, out.Machines[0].Push, 3)
		add("flow of a machine", c.flow, out.Machines[0].Intake/need, 0.015)
		add("rise at the inlets, K", c.inlet, out.Machines[0].Inlet-22, 0.3)
		add("rise behind the machines, K", c.outlet, out.Racks[0].Behind-22, 0.3)
	}
	return all
}

// firstRise is a test cell that lost its cooling, as one body.
func firstRise(t *testing.T) (all []published.Check) {
	// A test cell, by the mass that warms, as a part of that of its air: of the sums that were made, the one that comes nearest.
	for _, c := range []struct {
		what       string
		is, summed float64 // K/s
	}{{"fans off: air and servers", 0.0112, 0.0130}, {"valve shut: racks and coil too", 0.0058, 0.0049},
		{"chiller off: the water of the pipes, no racks", 0.0023, 0.0019}} {
		const air = 0.420 // K/s with that of the air alone
		m := model(t, Spec{Volume: 100 * air / c.summed})
		s, _ := m.Step(m.Start(20), Input{Heat: air * 100 * edge.AirPerDegree}, 1)
		all = append(all, published.Check{What: "first rise with " + c.what + ", K/s", Source: "[4], table 4.6-1, measured",
			Kind: published.Fit, Published: c.is, Computed: s.Room - 20, Within: 0.2 * c.is})
	}
	return all
}

func coils() (all []published.Check) {
	// A passive door on a rack of 2U servers. Its UA meets the first number.
	measured := exchanger.Exchanger{UA: 1055, HotFlow: 1868 * cfm, ColdFlow: 6 * 3.785 * litre, HotPower: 0.5, ColdPower: 0.8,
		ColdPart: 0.2}
	for i, p := range []point{{1868, 0.54}, {800, 0.72}} {
		air := exchanger.Of(p.at*cfm, edge.AirPerDegree)
		passes := measured.Passes(air, exchanger.Of(measured.ColdFlow, exchanger.Water))
		kind := []published.Kind{published.Fit, published.Test}[i]
		all = append(all, published.Check{What: fmt.Sprintf("effectiveness of a door at %v CFM", p.at), Source: "[13], measured",
			Kind:      kind,
			Published: p.is, Computed: passes / air.Heat, Within: 0.05})
	}
	for _, c := range []struct {
		water float64 // l/min
		is    []float64
	}{{20, []float64{523, 645, 745, 820, 873, 907}}, {40, []float64{570, 758, 908, 1030, 1127, 1212}},
		{80, []float64{600, 815, 1005, 1170, 1310, 1430}}} {
		for i, is := range c.is {
			air := float64(2000 + 1000*i)
			passes := passive.Coil.Passes(exchanger.Of(air/hour, edge.AirPerDegree), exchanger.Of(c.water*litre, exchanger.Water))
			all = append(all, published.Check{What: fmt.Sprintf("a door at %v m3/h and %v l/min, W/K", air, c.water),
				Source: "[14], curves of the maker", Kind: published.Fit, Published: is, Computed: passes, Within: 0.03 * is})
		}
	}
	other := exchanger.Exchanger{UA: 1540, HotFlow: 4000 / hour, ColdFlow: 3.2 / hour, HotPower: 0.5, ColdPower: 0.8,
		ColdPart: 0.2}
	for i, is := range []float64{7, 13, 17, 22, 25, 29} {
		air, water := float64(1000+1000*i), []float64{1, 1.9, 2.6, 3.2, 3.7, 4.2}[i]
		passes := other.Passes(exchanger.Of(air/hour, edge.AirPerDegree), exchanger.Of(water/hour, exchanger.Water))
		kind := published.Test
		if air == 4000 {
			kind = published.Fit
		}
		all = append(all, published.Check{What: fmt.Sprintf("another door at %v m3/h, air of 40 and water of 14 C, kW", air),
			Source: "[15], table of the maker", Kind: kind, Published: is, Computed: passes * (40 - 14) / 1000, Within: 1})
	}
	return all
}

var heavier = Drag{Line: 7.4, Square: 16.6} // of the door of [15]

func drops() (all []published.Check) {
	for _, c := range []struct {
		source string
		first  float64 // m3/h
		drag   Drag
		is     []float64 // Pa, at each 1000 m3/h more
	}{{"[14], curve of the maker", 2000, passive.Drag, []float64{3.5, 6.8, 11.2, 16.6, 23, 30.5}},
		{"[15], table of the maker", 1000, heavier, []float64{3.2, 9.6, 18.4, 29.2, 41.7, 55.7}}} {
		for i, is := range c.is {
			air := c.first + 1000*float64(i)
			// What passes is solved for, so the check is of that: which pressure makes the flow.
			passes := c.drag.flow(is) * hour
			all = append(all, published.Check{What: fmt.Sprintf("flow through a door at %v Pa, m3/h", is), Source: c.source,
				Kind: published.Fit, Published: air, Computed: passes, Within: 0.04 * air})
		}
	}
	return all
}

// waterStops is the air behind a door whose water stopped. The door stores 50 kJ/K, which was chosen for both.
func waterStops() (all []published.Check) {
	door := Door{Coil: exchanger.Exchanger{UA: 1055, HotFlow: 1868 * cfm, ColdFlow: 6 * 3.785 * litre, HotPower: 0.5,
		ColdPower: 0.8,
		ColdPart:  0.2}, Stores: 50e3}
	for _, c := range []struct {
		what         string
		air          float64 // CFM
		before, into float64 // C, of what leaves as the water stops, and of what comes
		points       []point
	}{
		{"full power", 1868, 23.7, 34.2, []point{{55, 29.2}, {105, 32.3}, {155, 33.3}}},
		{"half power", 800, 18.5, 32.7, []point{{85, 25.2}, {135, 28.2}, {185, 29.8}, {285, 31.5}}},
	} {
		// Which metal makes the air leave as it did.
		air := c.air * cfm
		toMetal, _ := door.Coil.Halves(exchanger.Of(air, edge.AirPerDegree), exchanger.Stream{})
		metal := c.into - (c.into-c.before)*air*edge.AirPerDegree/toMetal
		leaves := func(seconds float64) float64 {
			then, _ := door.pass(DoorInput{}, metal, air, seconds).after(c.into)
			return c.into - (c.into-then)*toMetal/(air*edge.AirPerDegree)
		}
		for _, p := range c.points {
			all = append(all, published.Check{What: fmt.Sprintf("water stopped at %s: air behind the door after %v s, C", c.what,
				p.at),
				Source: "[13], figures 16 and 19, measured", Kind: published.Fit, Published: p.is, Computed: leaves(p.at),
				Within: 1})
		}
		if c.air == 1868 {
			gone := 0.0
			for ; c.into-leaves(gone) > 0.05*(c.into-c.before); gone++ {
			}
			all = append(all, published.Check{What: "seconds until it cools no more, by us until a twentieth is left",
				Source: "[13], measured", Kind: published.Fit, Published: 205, Computed: gone, Within: 30})
		}
	}
	return all
}

// withDoors is the row of starved, with and without doors.
func withDoors(t *testing.T) (all []published.Check) {
	misses := false
	add := func(what string, theirs, ours, within float64) {
		all = append(all, published.Check{What: what, Source: "ours, computed apart from this code", Kind: published.Program,
			Published: theirs, Computed: ours, Within: within, Misses: misses})
	}
	doors := []*Door{nil, &passive, active()}
	for _, c := range []struct {
		aisle                       int
		leak, supply                float64
		flow, push, against         [3]float64
		inlet, behind, throughDoors [3]float64
	}{
		{openRow, delivered, 1, [3]float64{1, 0.96, 1}, [3]float64{}, [3]float64{0, 5, 0}, [3]float64{22, 23.8, 22},
			[3]float64{34.5, 36.8, 34.5}, [3]float64{0, 21.5, 21.8}},
		{openRow, delivered, 0.67, [3]float64{1, 0.96, 1}, [3]float64{}, [3]float64{0, 5, 0}, [3]float64{28.2, 23.7, 21.9},
			[3]float64{40.7, 36.7, 34.4}, [3]float64{0, 21.5, 21.8}},
		{coldContained, delivered, 0.67, [3]float64{0.88, 0.88, 0.88}, [3]float64{-15, -12, -18}, [3]float64{0, 3, -3},
			[3]float64{26.5, 26.5, 26.5}, [3]float64{40.7, 40.7, 40.7}, [3]float64{0, 21.1, 21.1}},
		{coldContained, sealed, 0.67, [3]float64{0.71, 0.71, 0.71}, [3]float64{-36, -33, -39}, [3]float64{0, 3, -3},
			[3]float64{22.9, 22.9, 22.9}, [3]float64{40.7, 40.7, 40.7}, [3]float64{0, 21.1, 21.1}},
	} {
		for i, door := range doors {
			spec, in := row(c.aisle, c.leak, c.supply, door)
			spec.Units[0].Fan = 40e3 // they held the supply, also where the return is colder than that
			_, out := rest(t, spec, in)
			what := func(of string) string {
				return fmt.Sprintf("%s aisle, supply %v, leak %v, %s: %s", []string{"open", "contained"}[c.aisle], c.supply,
					c.leak,
					[]string{"no door", "passive door", "active door"}[i], of)
			}
			add(what("flow of a machine"), c.flow[i], out.Machines[0].Intake/need, 0.015)
			add(what("push in the aisle, Pa"), c.push[i], out.Aisles[0].Push, 1)
			add(what("against the machines, Pa"), c.against[i], out.Racks[0].Against, 0.7)
			// Where more comes than machines take, they let the rest pass before it mixes with what leaks, and we mix it first.
			misses = c.supply == 1 && door == &passive
			add(what("inlets, C"), c.inlet[i], out.Machines[0].Inlet, 0.2)
			add(what("behind the machines, C"), c.behind[i], out.Racks[0].Behind, 0.2)
			misses = false
			if door != nil {
				add(what("behind the door, C"), c.throughDoors[i], out.Racks[0].Out, 0.2)
			}
		}
	}
	spec, in := row(openRow, 0, 0, &passive)
	in.Units[0].On = false
	spec.Racks[0].HotShare = 0
	_, out := rest(t, spec, in)
	return append(all, published.Check{What: "no air handler at all, doors alone: inlets over the water, K",
		Source: "ours, computed apart from this code", Kind: published.Program, Published: 4.5,
		Computed: out.Machines[0].Inlet - 18,
		Within:   0.4, Misses: true})
}

// slowed is what a passive door takes from the flow of machines whose fans do not follow.
func slowed(t *testing.T) (all []published.Check) {
	flow := func(drag Drag, full, stops, speed float64) float64 {
		door := passive
		door.Drag = drag
		m := model(t, Spec{Volume: 100, Racks: []Rack{{Cold: Open, Hot: Open, Door: &door}},
			Machines: []Machine{{Face: face(full, stops)}}})
		_, out := m.Step(m.Start(20), Input{Machines: []MachineInput{{In: true, Speed: speed}}, Doors: make([]DoorInput, 1)}, 1)
		return out.Machines[0].Intake / full
	}
	for i, drag := range []Drag{heavier, passive.Drag} {
		source := []string{"with the drag of [15]", "with the drag of [14]"}[i]
		add := func(what string, theirs, ours float64) {
			all = append(all, published.Check{What: what, Source: "ours, computed apart from this code, " + source,
				Kind:      published.Program,
				Published: theirs, Computed: ours, Within: 1.5})
		}
		for _, c := range []struct {
			what               string
			full, stops, speed float64
			less               [2]float64
		}{
			{"20 servers of 2U", 0.874, 172, 1, [2]float64{-7, -3}},
			{"the same at 0.49 of their speed", 0.874, 172, 0.49, [2]float64{-10, -4}},
			{"30 open servers", 30 * 126 * cfm, 97, 1, [2]float64{-29, -15}},
			{"a rack of 40 kW", 40 * 108 * cfm, 172, 1, [2]float64{-23, -11}},
			{"a rack of 80 kW", 80 * 108 * cfm, 172, 1, [2]float64{-46, -29}},
		} {
			add(c.what+" behind a passive door: flow, %", c.less[i], 100*(flow(drag, c.full, c.stops, c.speed)/c.speed-1))
		}
		speed := 1.0
		for flow(drag, 30*126*cfm, 97, speed) < 1 {
			speed += 0.001
		}
		add("30 open servers: more speed for the same flow, %", []float64{38, 17}[i], 100*(speed-1))
	}
	return all
}
