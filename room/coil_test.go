// SPDX-License-Identifier: Apache-2.0

package room

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
)

// Films of 1000 and 3000 W/K, 40 kJ/K, 4000 W/K of air at 32 C, water of 8 C and metal of 32 C. Over 10 s the metal goes 1 - 1/e
// of its way to 14 C, and in the mean it has 0.63212 of that way left: 25.378 C.
func TestACoilByHand(t *testing.T) {
	air := 4000.0 / edge.AirPerDegree
	coil := handling{full: follow(1000, 3000, 8, 32, air, 40e3, 10), shut: follow(1000, 0, 0, 32, air, 40e3, 10), metal: 32,
		stores: 40e3}
	cooled := exchanger.Cooled{Heat: 4000, Set: 0, Full: coil.full.line(), Shut: coil.shut.line()}
	supply := cooled.Out(32)
	metal, heat := coil.after(cooled, 32, supply, 10)
	near(t, "what leaves", supply, 30.344, 1e-3)
	near(t, "the metal", metal, 20.622, 1e-3)
	near(t, "to the water", heat, 52134, 1)
	near(t, "of which the air gave", 4000*(32-supply), 6622, 1)

	coil.full, coil.shut = follow(1000, 3000, 8, 32, air, 40e3, 1e12), follow(1000, 0, 0, 32, air, 40e3, 1e12)
	cooled.Full, cooled.Shut = coil.full.line(), coil.shut.line()
	supply = cooled.Out(32)
	metal, heat = coil.after(cooled, 32, supply, 1e12)
	near(t, "what leaves at rest", supply, 27.5, 1e-6)
	near(t, "the metal at rest", metal, 14, 1e-6)
	near(t, "to the water at rest", heat, 4000*4.5, 1e-3)
}

// handler is a unit with metal and a fan that ramps, in a hall without plenums: a rack of 12 kW in the open room.
func handler(stores, ramp float64) (Spec, Input) {
	spec := Spec{
		Volume: 200, Units: []Unit{{Flow: 2, Fan: 2000, Stores: stores, Ramp: ramp, Coil: exchanger.Exchanger{UA: 9000,
			HotFlow: 2, ColdFlow: 3e-3, HotPower: 0.5, ColdPower: 0.8, ColdPart: 0.2}}},
		Racks: []Rack{{Cold: Open, Hot: Open}}, Machines: []Machine{{Face: face(1, 100)}},
	}
	in := Input{Units: []UnitInput{{On: true, Speed: 1, Set: 20, Water: exchanger.Fluid{Temperature: 8, Flow: 3e-3}}},
		Machines: []MachineInput{{In: true, Speed: 1, Exhaust: 12000}}, Doors: make([]DoorInput, 1)}
	return spec, in
}

// stored is what the coil of handler stores: 15 s of what passes to its metal and from there, at full flows.
func stored() float64 {
	spec, in := handler(0, 0)
	u := spec.Units[0]
	water := exchanger.Of(in.Units[0].Water.Flow, exchanger.Water)
	toMetal, toWater := u.Coil.Halves(exchanger.Of(u.Flow, edge.AirPerDegree), water)
	return 15 * (toMetal + toWater)
}

func TestAtRestTheMetalIsNotFelt(t *testing.T) {
	for _, set := range []float64{20, 5} {
		spec, in := handler(stored(), 30)
		ideal, _ := handler(0, 0)
		in.Units[0].Set = set
		s, out := rest(t, spec, in)
		want, wanted := rest(t, ideal, in)
		near(t, "the room", s.Room, want.Room, 1e-9)
		near(t, "what the unit gives", out.Units[0].Supply, wanted.Units[0].Supply, 1e-9)
		near(t, "the heat to its water", out.Units[0].Heat, wanted.Units[0].Heat, 1e-6)
	}
}

func TestColdMetalCoolsWithTheValveShut(t *testing.T) {
	spec, in := handler(stored(), 0)
	m := model(t, spec)
	s := m.Start(30)
	s.Metal[0] = 8
	in.Units[0].Set = 28
	next, out := kept(t, m, s, in, 1)
	if u := out.Units[0]; !(u.Supply < 28 && u.Supply > 8 && next.Metal[0] > 8) {
		t.Errorf("it gives %v, and its metal has %v", u.Supply, next.Metal[0])
	}
}

// The metal of a coil is warm once its water has stood, so water that comes back takes its time.
func TestNoJumpWhenWaterStopsOrComesBack(t *testing.T) {
	spec, in := handler(stored(), 30)
	m := model(t, spec)
	s, out, _ := m.Rest(m.Start(22), in)
	for _, water := range []float64{0, 3e-3} {
		in.Units[0].Water.Flow = water
		before, most := out.Units[0].Supply, 0.0
		for range 1200 {
			s, out = m.Step(s, in, 0.1)
			most, before = max(most, math.Abs(out.Units[0].Supply-before)), out.Units[0].Supply
		}
		if !(most < 0.4) {
			t.Errorf("with %v m3/s of water the supply jumps by %v K", water, most)
		}
	}
}

func TestShorterStepsOfACoilAgree(t *testing.T) {
	spec, in := handler(stored(), 30)
	m := model(t, spec)
	after := func(seconds float64, water float64) float64 {
		s, _, _ := m.Rest(m.Start(22), in)
		other := in
		other.Units = []UnitInput{in.Units[0]}
		other.Units[0].Water.Flow = water
		var out Output
		for range int(math.Round(60 / seconds)) {
			s, out = m.Step(s, other, seconds)
		}
		return out.Units[0].Supply
	}
	near(t, "the supply 60 s after the water stopped", after(5, 0), after(0.1, 0), 0.3)
}

// A fan of 30 s to full speed has half of its flow after 15, and draws nothing while it runs out.
func TestAFanThatRuns(t *testing.T) {
	spec, in := handler(0, 30)
	m := model(t, spec)
	s, out := kept(t, m, m.Start(22), in, 15)
	near(t, "the flow as it starts", out.Units[0].Flow, 1, 1e-12)
	near(t, "its speed", s.Speeds[0], 0.5, 1e-12)
	s, out = kept(t, m, s, in, 60)
	near(t, "the flow once it runs", out.Units[0].Flow, 2, 1e-12)
	in.Units[0].On = false
	s, out = kept(t, m, s, in, 15) // kept counts no fan of a unit that is off
	near(t, "the flow as it runs out", out.Units[0].Flow, 1, 1e-12)
	if !(out.Units[0].Supply < out.Units[0].Return) {
		t.Errorf("its coil stopped: %+v", out.Units[0])
	}
	_, out = kept(t, m, s, in, 15)
	near(t, "the flow after 30 s", out.Units[0].Flow, 0, 0)
	in.Units[0].On, in.Units[0].Speed = true, 0.25
	s.Speeds[0] = 1
	_, out = m.Step(s, in, 15)
	near(t, "on its way down to a lower speed", out.Units[0].Flow, 1, 1e-12)

	last := new(Flows)
	s, out = m.StepOn(m.Start(22), in, last, 3)
	near(t, "the first of steps that share flows", out.Units[0].Flow, 0.2, 1e-12)
	_, out = m.StepOn(s, in, last, 3)
	near(t, "the second, with its fan faster", out.Units[0].Flow, 0.4, 1e-12)
}

// No air meets the coil of a unit that stands, and its metal stays as it is.
func TestTheMetalOfAStandingUnitStays(t *testing.T) {
	spec, in := handler(stored(), 0)
	m := model(t, spec)
	s := m.Start(30)
	s.Metal[0] = 11
	in.Units[0].On = false
	next, _ := m.Step(s, in, 60)
	near(t, "its metal", next.Metal[0], 11, 0)
}

// Heat is kept with the valve full open, part open and shut.
func TestAnyCoilKeepsHeat(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 1))
	lines := [3]int{}
	for range 300 {
		spec, in := combination(sealed)
		for i := range spec.Units {
			spec.Units[i].Stores, spec.Units[i].Ramp = 1+random.Float64()*2e5, float64(random.IntN(2))*60
		}
		m := model(t, spec)
		s := m.Start(15 + random.Float64()*20)
		for range 12 {
			for i := range in.Units {
				in.Units[i].On, in.Units[i].Speed = random.IntN(6) > 0, float64(random.IntN(4))/3
				in.Units[i].Set = 10 + random.Float64()*25
				in.Units[i].Water = exchanger.Fluid{Temperature: 5 + random.Float64()*30, Flow: 5e-3 * float64(random.IntN(2))}
			}
			var out Output
			s, out = kept(t, m, s, in, []float64{0.01, 1, 30, 3600}[random.IntN(4)])
			for i, u := range out.Units {
				switch set := in.Units[i].Set; {
				case u.Flow <= 0:
				case u.Supply == set:
					lines[0]++
				case u.Supply < set:
					lines[1]++
				default:
					lines[2]++
				}
			}
		}
	}
	for n, seen := range lines {
		if seen < 100 {
			t.Errorf("line %d came only %d times", n, seen)
		}
	}
}

func TestAUnitRefused(t *testing.T) {
	for name, wrong := range map[string]func(*Unit){
		"heat below 0": func(u *Unit) { u.Stores = -1 }, "endless heat": func(u *Unit) { u.Stores = math.Inf(1) },
		"a ramp below 0": func(u *Unit) { u.Ramp = -1 }, "a ramp that is no number": func(u *Unit) { u.Ramp = math.NaN() },
	} {
		spec, _ := handler(1, 1)
		if wrong(&spec.Units[0]); func() error { _, err := New(spec); return err }() == nil {
			t.Errorf("%s was taken", name)
		}
	}
}
