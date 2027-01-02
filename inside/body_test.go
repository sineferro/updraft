// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"

	"github.com/sineferro/updraft/internal/num/numtest"
)

// A device without a die and with pinned speeds has the bits that it had before there were dies and curves.
func TestTheBitsOfOneBody(t *testing.T) {
	const want = "480c7c0ecdcdd175"
	var bits numtest.Bits
	add := func(s State, out Output) {
		bits.Add(s.Parts...)
		bits.Add(s.Supplies...)
		for _, w := range out.Parts {
			bits.Add(w.Temperature)
		}
		bits.Add(out.Edge.Exhaust, out.Edge.Shed, out.Edge.Speed)
	}
	r := rand.New(rand.NewPCG(31, 37))
	rests := 0
	for range 500 {
		s, in, _ := furnish(r)
		m := calm(t, s)
		state, out, err := m.Rest(in)
		if err != nil {
			continue
		}
		rests++
		add(state, out)
		for i := range in.Load {
			in.Load[i] = r.Float64()
		}
		for _, seconds := range []float64{0.1, 7, 1e4} {
			state, out = step(t, m, state, in, seconds)
			add(state, out)
		}
	}
	hot := chassis()
	for i := range hot.Parts {
		hot.Parts[i].Leaks, hot.Parts[i].LeaksFrom = 0.5, 20
	}
	m, in := model(t, hot), all(hot)
	in.Foul = make([]float64, len(hot.Parts))
	for i := range in.Foul {
		in.Foul[i] = 1.5
	}
	state, out, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	add(state, out)
	in.MoverOn[1], in.Speed[2] = false, 0.4
	for range 100 {
		state, out = step(t, m, state, in, 2)
		add(state, out)
	}
	if rests < 100 {
		t.Errorf("only %d devices come to rest", rests)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}

// warmed returns the sensor of the first part, some seconds after a device was at rest at one load and was given another.
func warmed(t *testing.T, m *Model, in Input, from, to, seconds float64) float64 {
	t.Helper()
	in.Load = []float64{from}
	state, _, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Load = []float64{to}
	_, out := step(t, m, state, in, seconds)
	return out.Parts[0].Temperature
}

// A die warms in its own time, and the sink behind it in another. The numbers are those of both equations solved together.
func TestADieAndItsSink(t *testing.T) {
	alone := Spec{Feeds: 1, Parts: []Part{{Busy: 100, Die: 10, Body: Body{Stores: 100, Within: 0.1, ToAir: 10}}}}
	air := Spec{Feeds: 1, Movers: []Mover{{}}, Parts: []Part{{Idle: 45, Busy: 300,
		Die: 25, Body: Body{Stores: 700, Within: 0.04, Passes: 13, ToAir: 0.3}}},
		Air: []Stream{{Full: 0.0375, Exponent: AirExponent, Stages: []Stage{{Movers: []int{0}}, {Parts: []Place{{}}}}}}}
	plate := Spec{Feeds: 1, Parts: []Part{{Idle: 100, Busy: 1100,
		Die: 60, Body: Body{Stores: 300, Within: 0.005, Passes: 50, ToAir: 0.7}}},
		Coolant: []Stream{{Full: 1, Capacity: 101.3, Stages: []Stage{{Parts: []Place{{}}}}}}}
	wet := all(plate)
	wet.Edge = edge.In{Air: edge.Air{Temperature: 32},
		Coolant: []edge.Coolant{{Temperature: 32, Stream: edge.Stream{Flow: 1, Told: true}}}}
	warm := all(air)
	warm.Edge.Air.Temperature = 22
	for _, c := range []struct {
		name     string
		spec     Spec
		in       Input
		from, to float64 // load
		// the sensor at rest before, some seconds after, and at rest after
		before, after float64
		at            map[float64]float64
	}{
		{"alone", alone, all(alone), 0, 1, 20, 40,
			map[float64]float64{0.1: 20.952, 1: 26.420, 5: 32.346, 10: 35.142, 30: 39.199}},
		{"in air", air, warm, 0, 1, 27.680, 59.866, map[float64]float64{1: 34.165, 10: 40.525, 60: 51.171}},
		{"on a plate", plate, wet, 0, 1, 34.990, 64.889, map[float64]float64{1: 41.122, 10: 56.153}},
	} {
		m := model(t, c.spec)
		near(t, c.name+" before", warmed(t, m, c.in, c.from, c.from, 1), c.before, 1e-3)
		for seconds, want := range c.at {
			near(t, c.name, warmed(t, m, c.in, c.from, c.to, seconds), want, 1e-3)
		}
		near(t, c.name+" at rest", warmed(t, m, c.in, c.from, c.to, 1e9), c.after, 1e-3)
		c.in.Load = []float64{c.to}
		_, out, err := m.Rest(c.in)
		if err != nil {
			t.Fatal(err)
		}
		near(t, c.name+" after Rest", out.Parts[0].Temperature, c.after, 1e-3)
	}
	m, in := model(t, alone), all(alone)
	many := m.Start(20)
	var out, one Output
	for range 600 {
		many, out = step(t, m, many, in, 0.1)
	}
	whole, one := step(t, m, m.Start(20), in, 60)
	near(t, "the die in 600 steps", out.Parts[0].Temperature, one.Parts[0].Temperature, 1e-9)
	near(t, "the sink in 600 steps", many.Parts[0], whole.Parts[0], 1e-9)
}

// dies gives most bodies of parts that have one a die.
func dies(r *rand.Rand, s Spec) Spec {
	s.Parts = append([]Part(nil), s.Parts...)
	for i := range s.Parts {
		if p := &s.Parts[i]; p.Body != (Body{}) && r.IntN(4) > 0 {
			p.Die, p.Body.Within = 1+float64(r.Float64()*100), 0.001+float64(r.Float64()*0.1)
		}
	}
	return s
}

// The die and the sink together store what the device is given and does not give away, also with nothing that takes it.
func TestHeatOfDies(t *testing.T) {
	r := rand.New(rand.NewPCG(41, 43))
	tried, shut := 0, 0
	for n := range 2000 {
		s, in, at := furnish(r)
		s = dies(r, s)
		if n%4 == 0 { // nothing takes the heat of a part in no flow
			for i := range s.Parts {
				s.Parts[i].Body.ToAir, s.Parts[i].Leaks = 0, 0
			}
			clear(in.MoverOn)
			in.Edge.Air.Stream = edge.Stream{Told: true}
			for i := range in.Edge.Coolant {
				in.Edge.Coolant[i].Stream = edge.Stream{Told: true}
			}
			shut++
		}
		m := calm(t, s)
		if !m.dies {
			continue
		}
		tried++
		state := m.Start(0)
		copy(state.Parts, at)
		copy(state.Supplies, at[len(s.Parts):])
		for i := range state.Dies {
			state.Dies[i] = state.Parts[i] + float64(r.Float64()*10)
		}
		for _, seconds := range []float64{1e-9, 0.3, 40, 1e4, 1e9} {
			next, out := step(t, m, state, in, seconds)
			stored, drawn, floor := 0.0, 0.0, 0.0
			tell := func(capacity, before, after float64) {
				stored += capacity * (after - before)
				drawn += capacity * math.Abs(after-before)
				floor += capacity * (math.Abs(before) + math.Abs(after)) * 0x1p-44
			}
			for i, b := range m.bodies {
				// In a long step the heat is a long time times a difference of temperatures, which has their bits alone.
				floor += (b.ToAir + b.Passes) * seconds * 0x1p-46
				if i >= len(s.Parts) {
					tell(b.Stores, state.Supplies[i-len(s.Parts)], next.Supplies[i-len(s.Parts)])
					continue
				}
				tell(b.Stores, state.Parts[i], next.Parts[i])
				if die := s.Parts[i].Die; die > 0 {
					tell(die, state.Dies[i], next.Dies[i])
				}
			}
			fed := 0.0
			for _, watts := range out.Edge.Feeds {
				fed += watts * seconds
			}
			given := (out.Edge.Exhaust + out.Edge.Shed) * seconds
			for _, c := range out.Edge.Coolant {
				given += c.Heat * seconds
			}
			moved := fed + drawn + (math.Abs(out.Edge.Exhaust)+math.Abs(out.Edge.Shed))*seconds
			if off := math.Abs(fed-given-stored) - floor; off > 1e-9*moved {
				t.Fatalf("device %d: in %v s it draws %v J, gives %v J and stores %v J", n, seconds, fed, given, stored)
			}
			state = next
		}
	}
	if tried < 1000 || shut < 400 {
		t.Errorf("only %d devices with a die, and %d with nothing that takes its heat", tried, shut)
	}
}

// A die changes the way to rest and not where that is.
func TestRestWithADie(t *testing.T) {
	r := rand.New(rand.NewPCG(47, 53))
	rests, leaking := 0, 0
	for range 1000 {
		s, in, _ := furnish(r)
		with := dies(r, s)
		without := with
		without.Parts = append([]Part(nil), with.Parts...)
		for i := range without.Parts {
			without.Parts[i].Die = 0
		}
		m, plain := calm(t, with), calm(t, without)
		state, out, err := m.Rest(in)
		other, told, fails := plain.Rest(in)
		if (err == nil) != (fails == nil) {
			t.Fatalf("with a die %v, without %v", err, fails)
		}
		if err != nil || !m.dies {
			continue
		}
		rests++
		for i, p := range m.spec.Parts {
			near(t, "a sink at rest", state.Parts[i], other.Parts[i], 1e-9)
			near(t, "a sensor at rest", out.Parts[i].Temperature, told.Parts[i].Temperature, 1e-9)
			if p.Leaks > 0 && p.Die > 0 {
				leaking++
			}
		}
		next, then := step(t, m, state, in, 1)
		for i := range m.spec.Parts {
			near(t, "a die that stays", next.Dies[i], state.Dies[i], 1e-6)
			near(t, "its sensor", then.Parts[i].Temperature, out.Parts[i].Temperature, 1e-6)
		}
	}
	if rests < 200 || leaking < 20 {
		t.Errorf("only %d rests, and %d parts that leak", rests, leaking)
	}
}

// Leakage goes by the die, which is a state, and not by the sink and the watts that are on their way.
func TestLeakageOfADie(t *testing.T) {
	s := Spec{Feeds: 1, Parts: []Part{{Busy: 40, Leaks: 0.25, LeaksFrom: 20,
		Die: 10, Body: Body{Stores: 100, Within: 0.2, ToAir: 1}}}}
	m, in := model(t, s), all(s)
	state := m.Start(20)
	state.Dies[0] = 60
	_, out := step(t, m, state, in, 1)
	near(t, "what it draws", out.Edge.Feeds[0], 40+0.25*40, 1e-12)
}

func TestADieIsSaved(t *testing.T) {
	s := chassis()
	for i := range s.Parts {
		s.Parts[i].Die = 30
	}
	m, in := model(t, s), all(s)
	state, _ := step(t, m, m.Start(20), in, 3)
	saved, _ := json.Marshal(state)
	var again State
	if err := json.Unmarshal(saved, &again); err != nil || !strings.Contains(string(saved), `"dies":[`) {
		t.Fatal(err, string(saved))
	}
	a, _ := step(t, m, state, in, 3)
	b, _ := step(t, m, again, in, 3)
	if !slices.Equal(a.Parts, b.Parts) || !slices.Equal(a.Dies, b.Dies) {
		t.Errorf("it goes on with %v, and with %v if it was saved", a, b)
	}
	again.Dies = nil
	if _, _, err := m.Step(again, in, 1); err == nil {
		t.Error("a state without its dies is taken")
	}
	plain := model(t, chassis())
	if saved, _ := json.Marshal(plain.Start(20)); strings.Contains(string(saved), "dies") {
		t.Error("a device without dies saves them")
	}
	if _, _, err := plain.Step(state, in, 1); err == nil {
		t.Error("a device without dies takes a state that has some")
	}
}

func TestADieThatIsRefused(t *testing.T) {
	part := func(die, stores, within float64) Spec {
		return Spec{Feeds: 1, Parts: []Part{{Die: die, Body: Body{Stores: stores, Within: within, ToAir: 1}}}}
	}
	for name, s := range map[string]Spec{"below 0": part(-1, 100, 0.1), "tiny": part(1e-9, 100, 0.1),
		"without end": part(math.Inf(1), 100, 0.1), "too close to its sink": part(10, 100, 1e-12),
		"of a part that stores nothing": {Feeds: 1, Parts: []Part{{Die: 10}}}} {
		if _, err := New(s); err == nil {
			t.Errorf("a die %s is taken", name)
		}
	}
	// With nothing between them a die and its sink are one body.
	if m := model(t, part(10, 100, 0)); len(m.Start(20).Dies) != 0 {
		t.Error("a die with nothing within is a body of its own")
	}
}
