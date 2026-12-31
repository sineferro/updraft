// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
)

// By hand, from the equation: 3 / sqrt((4 sqrt 0.8)^2 + 9 x 0.2) and the like.
func TestMoversThatAreOut(t *testing.T) {
	for _, c := range []struct {
		name          string
		chassis, hole float64
		count, all    int
		want          float64
	}{
		{"all turn", 0.4, 0.5, 4, 4, 1},
		{"one of four, nothing in their way", 0, 0.5, 3, 4, 0.75},
		{"one of four, a shutter", 0.2, 0, 3, 4, 0.78514},
		{"one of two, a shutter", 0.5, 0, 1, 2, 0.6325},
		{"one of two, an open hole: 1 / sqrt((1.41421 + 0.70711)^2 + 0.5)", 0.5, 1, 1, 2, 0.4472},
		{"nothing but the chassis in their way", 1, 0, 1, 4, 1},
		{"none", 0.4, 0, 0, 4, 0},
	} {
		s := Stream{Chassis: c.chassis, Hole: c.hole}
		near(t, c.name, s.free(1, c.count, c.all, 1), c.want, 1e-4)
		near(t, c.name+", at a third of the speed", s.free(1./3, c.count, c.all, 1), c.want/3, 1e-4)
	}
}

// Streams at different speeds share a flow that is told by the pressure that acts on all of them, which is not by their speeds.
// By hand: at line 0 the flows are sqrt(1 + p) and sqrt(0.25 + p), and with p = -0.19 they are 0.9 and 0.244949.
func TestStreamsShareAPressure(t *testing.T) {
	s := Spec{Feeds: 1, Movers: make([]Mover, 2), Air: []Stream{{Full: 1, Stages: []Stage{{Movers: []int{0}}}},
		{Full: 2, Stages: []Stage{{Movers: []int{1}}}}}}
	m, in := model(t, s), all(s)
	in.Speed[1] = 0.5
	flows := func(told float64) []Passing {
		in.Edge.Air.Stream = edge.Stream{Told: true, Flow: told}
		_, out := step(t, m, m.Start(20), in, 1)
		return out.Air
	}
	some := flows(0.9 + 2*0.244949)
	near(t, "the faster", some[0].Flow, 0.9, 1e-6)
	near(t, "the slower", some[1].Flow, 2*0.244949, 1e-6)
	few := flows(0.5) // at p = -0.75 the slower would flow backwards, and stands
	near(t, "the faster, alone", few[0].Flow, 0.5, 1e-9)
	near(t, "the slower stands", few[1].Flow, 0, 0)
	back := flows(-0.6 - 2*math.Sqrt(0.36+0.75)) // p = -1.36
	near(t, "the faster, backwards", back[0].Flow, -0.6, 1e-6)
	near(t, "the slower, backwards", back[1].Flow, -2*math.Sqrt(1.11), 1e-6)
}

// The free flows, told, are the free flows, whatever the line is.
func TestStreamsShareTheirFreeFlow(t *testing.T) {
	r := rand.New(rand.NewPCG(31, 37))
	for range 1000 {
		n := 2 + r.IntN(3)
		l, free, out, sum := layout{}, make([]float64, n), make([]float64, n), 0.0
		for i := range n {
			l.air = append(l.air, stream{Stream: Stream{Full: 0.1 + r.Float64()}})
			l.full += l.air[i].Full
			free[i] = r.Float64() * float64(r.IntN(4)) / 3
			sum += l.air[i].Full * free[i]
		}
		if sum == 0 {
			continue
		}
		l.spread(r.Float64()*0.95, sum, free, out)
		for i := range n {
			near(t, "a stream", out[i], free[i], 1e-4)
		}
	}
}

func TestStreamsThatAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		says   string
		change func(*Spec)
	}{
		"a body that stores nothing and passes heat": {"part 0: a body stores heat",
			func(s *Spec) { s.Parts[0].Body.Stores = 0 }},
		"a body that makes cold": {"passes 0 W/K or more",
			func(s *Spec) { s.Parts[0].Body.ToAir = -1 }},
		"a resistance that is no number": {"a resistance within",
			func(s *Spec) { s.Parts[0].Body.Within = math.NaN() }},
		"a supply with no heat to store": {"supply 0: a body stores heat",
			func(s *Spec) { s.Supplies[0].Body.Stores = -1 }},
		"a part of a stream that passes no heat": {"passes no heat to the stream",
			func(s *Spec) { s.Parts[0].Body.Passes = 0 }},
		"a part that passes heat to no stream": {"stands in none",
			func(s *Spec) { s.Air[0].Stages = s.Air[0].Stages[:2] }},
		"a part in two places": {"stands in two places",
			func(s *Spec) { s.Air[1].Stages[1].Parts[0].Index = 0 }},
		"a part that is not there": {"part 99, which is not there",
			func(s *Spec) { s.Air[1].Stages[1].Parts[0].Index = 99 }},
		"a supply that is not there": {"supply 2, which is not there",
			func(s *Spec) { s.Air[0].Stages[3].Supplies[0].Index = 2 }},
		"a mover in two places": {"mover 0 is not there, or",
			func(s *Spec) { s.Air[1].Stages[0].Movers[0] = 0 }},
		"a mover that is not there": {"mover 6 is not there",
			func(s *Spec) { s.Air[1].Stages[0].Movers[0] = 6 }},
		"a place behind a mover of another stream": {"behind mover 4",
			func(s *Spec) { s.Air[0].Stages[1].Parts[0].Behind = []int{4} }},
		"more shares than the stream": {"more than the stream",
			func(s *Spec) { s.Air[0].Stages[1].Parts[0].Share = 0.9 }},
		"a place without a share among others": {"or none has",
			func(s *Spec) { s.Air[0].Stages[1].Parts[0].Share = 0 }},
		"a share below 0": {"a share is from 0 to 1",
			func(s *Spec) { s.Air[0].Stages[1].Parts[0].Share = -0.1 }},
		"a stream of nothing": {"above 0 and up to 1e6",
			func(s *Spec) { s.Air[0].Full = 0 }},
		"a stream too small to count": {"at least 1 W/K",
			func(s *Spec) { s.Air[0].Full = 1e-6 }},
		"air with a capacity of its own": {"only coolant has",
			func(s *Spec) { s.Air[0].Capacity = 1206 }},
		"a coolant without one": {"a coolant takes up heat",
			func(s *Spec) { s.Coolant = []Stream{{Full: 1}} }},
		"an exponent above 1": {"Exponent, Walls",
			func(s *Spec) { s.Air[0].Exponent = 1.1 }},
		"walls above 1": {"Exponent, Walls",
			func(s *Spec) { s.Air[0].Walls = 1.1 }},
		"a chassis above 1": {"Exponent, Walls",
			func(s *Spec) { s.Air[0].Chassis = 1.1 }},
		"a stream without end": {"above 0 and up to 1e6",
			func(s *Spec) { s.Air[0].Full = math.Inf(1) }},
		"a hole that gives air": {"Hole and Passes",
			func(s *Spec) { s.Air[0].Hole = -1 }},
		"more than all that mixes": {"Mixes is from 0 to 1",
			func(s *Spec) { s.Air[0].Stages[1].Mixes = 2 }},
		"a line of 1": {"Line is from 0",
			func(s *Spec) { s.Line = 1 }},
	} {
		s := chassis()
		c.change(&s)
		if _, err := New(s); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: New says %v, want %q", name, err, c.says)
		}
	}
}

// What a device is told has a number for each of its parts, and each makes sense. Else it says so, and does no step.
func TestInputsThatAreRefused(t *testing.T) {
	s := chassis()
	s.Coolant = []Stream{{Full: 1e-4, Capacity: 4e6}}
	m := model(t, s)
	for name, change := range map[string]func(*Input){
		"a part too few in PartOn":      func(in *Input) { in.PartOn = in.PartOn[1:] },
		"no MoverOn":                    func(in *Input) { in.MoverOn = nil },
		"a supply too many":             func(in *Input) { in.SupplyOn = append(in.SupplyOn, true) },
		"Ready for one part":            func(in *Input) { in.Ready = []bool{true} },
		"no Load":                       func(in *Input) { in.Load = nil },
		"a load below 0":                func(in *Input) { in.Load[1] = -1 },
		"a load that is no number":      func(in *Input) { in.Load[1] = math.NaN() },
		"no Cap":                        func(in *Input) { in.Cap = nil },
		"a cap that is no number":       func(in *Input) { in.Cap[1] = math.NaN() },
		"no Speed":                      func(in *Input) { in.Speed = nil },
		"a speed above 1":               func(in *Input) { in.Speed[0] = 1.5 },
		"Foul for one part":             func(in *Input) { in.Foul = []float64{1} },
		"a part cleaner than clean":     func(in *Input) { in.Foul = make([]float64, len(s.Parts)) },
		"Open for two circuits":         func(in *Input) { in.Open = []float64{1, 1} },
		"a circuit more than open":      func(in *Input) { in.Open = []float64{2} },
		"air of no temperature":         func(in *Input) { in.Edge.Air.Temperature = math.NaN() },
		"air that flows endlessly":      func(in *Input) { in.Edge.Air.Stream = edge.Stream{Told: true, Flow: math.Inf(1)} },
		"no coolant for its circuit":    func(in *Input) { in.Edge.Coolant = nil },
		"coolant below the lowest cold": func(in *Input) { in.Edge.Coolant[0].Temperature = -300 },
	} {
		in := all(s)
		in.Edge.Coolant = []edge.Coolant{{Temperature: 40}}
		if _, _, err := m.Step(m.Start(20), in, 1); err != nil {
			t.Fatal(err)
		}
		change(&in)
		if _, _, err := m.Step(m.Start(20), in, 1); err == nil {
			t.Errorf("%s: Step takes it", name)
		}
		if _, _, err := m.Rest(in); err == nil {
			t.Errorf("%s: Rest takes it", name)
		}
	}
	in := all(s)
	in.Edge.Coolant = []edge.Coolant{{Temperature: 40}}
	for _, seconds := range []float64{0, -1, 1e10, math.NaN(), math.Inf(1)} {
		if _, _, err := m.Step(m.Start(20), in, seconds); err == nil {
			t.Errorf("a step of %v s is taken", seconds)
		}
	}
	for name, state := range map[string]State{"of nothing": {}, "without supplies": {Parts: m.Start(20).Parts},
		"that is no number": m.Start(math.NaN())} {
		if _, _, err := m.Step(state, in, 1); err == nil {
			t.Errorf("a state %s is taken", name)
		}
	}
}

// A device keeps its numbers when those that New was given change.
func TestADeviceKeepsItsStreams(t *testing.T) {
	s := chassis()
	m, in := model(t, s), all(s)
	in.MoverOn[0] = false
	_, before := step(t, m, m.Start(20), in, 10)
	s.Air[0].Stages[0].Movers[0], s.Air[0].Stages[1].Parts[0] = 5, Place{}
	s.Air[0].Stages[1].Mixes, s.Air[0].Full = 0, 9
	s.Air[0].Stages[2].Parts[0].Behind[0] = 3
	_, after := step(t, m, m.Start(20), in, 10)
	for i := range before.Parts {
		if before.Parts[i] != after.Parts[i] {
			t.Fatalf("part %d has %v, and had %v", i, after.Parts[i], before.Parts[i])
		}
	}
}

// Any device is refused, or gives finite numbers in any flow and for any time, and gets no colder than the air.
func FuzzNew(f *testing.F) {
	f.Add(900., 0.02, 40., 0.5, 0.5, 0.33, 0.7, 0.4, 0.5, 0.2, 0.5, 0.6, 700., 1., 0.4, 1.)
	f.Add(1e-3, 0., 1e-6, 0., 1e-3, 1., 1., 1., 0., 1., 1., 0.95, 1e9, 0., -0.1, 1e5)
	f.Add(1e12, 1e3, 1e12, 1e12, 1e6, 0., 0., 0., 1e12, 0.5, 0., 0., 0., 1., 1e6, 1e-2)
	f.Add(math.NaN(), math.Inf(1), -1., 0., 0., 2., -1., 3., 0., 0.7, 9., 1., 1., 1., 0., 1.)
	f.Fuzz(func(t *testing.T, stores, within, passes, toAir, full, exponent, walls, chassis, hole, share, mixes, line, watts,
		speed, told, seconds float64) {
		body := Body{Stores: stores, Within: within, Passes: passes, ToAir: toAir}
		s := Spec{Feeds: 1, Line: line, Movers: make([]Mover, 3),
			Parts: []Part{{Busy: watts, Leaks: 0.01, Body: body}, {Body: body}}}
		s.Air = []Stream{{Full: full, Exponent: exponent, Walls: walls, Chassis: chassis, Hole: hole, Stages: []Stage{
			{Movers: []int{0, 1}}, {Parts: []Place{{Index: 0, Share: share, Behind: []int{0}}}, Mixes: mixes},
			{Parts: []Place{{Index: 1}}}}}, {Full: full, Stages: []Stage{{Movers: []int{2}}}}}
		m, err := New(s)
		if err != nil || watts > 1e9 {
			return
		}
		in := all(s)
		in.MoverOn[0], in.Speed[1] = false, speed
		in.Edge.Air.Stream = edge.Stream{Told: told != 0, Flow: told}
		if rest, _, err := m.Rest(in); err == nil && !(rest.Parts[0] >= 20-1e-6 && rest.Parts[1] >= 20-1e-6) {
			t.Fatalf("%+v rests at %v", s, rest.Parts)
		}
		state := m.Start(20)
		for range 3 {
			next, out, err := m.Step(state, in, seconds)
			if err != nil {
				return
			}
			state = next
			for _, x := range append(state.Parts, out.Edge.Exhaust, out.Edge.Shed, out.Edge.Speed, out.Air[0].Flow,
				out.Air[1].Flow, out.Air[0].Outlet, out.Air[1].Outlet, out.Parts[0].Temperature, out.Parts[1].Inlet) {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					t.Fatalf("%+v does %+v and is %+v", s, out, state)
				}
			}
			if state.Parts[0] < 20-1e-6 || state.Parts[1] < 20-1e-6 {
				t.Fatalf("a part falls below 20 C: %v", state.Parts)
			}
		}
	})
}
