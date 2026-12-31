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
	"github.com/sineferro/updraft/internal/num"
	"github.com/sineferro/updraft/internal/num/numtest"
	"github.com/sineferro/updraft/loss"
)

const kilogramOfAir = edge.AirPerDegree // J/(m3 K), so that a flow of 1/1206 m3/s takes up 1 W/K

// all returns an input with everything on, at full load and speed, in air of 20 C.
func all(s Spec) Input {
	in := Input{Edge: edge.In{Air: edge.Air{Temperature: 20}}}
	for range s.Parts {
		in.PartOn, in.Load, in.Cap = append(in.PartOn, true), append(in.Load, 1), append(in.Cap, none)
	}
	for range s.Movers {
		in.MoverOn, in.Speed = append(in.MoverOn, true), append(in.Speed, 1)
	}
	for range s.Supplies {
		in.SupplyOn = append(in.SupplyOn, true)
	}
	return in
}

// chassis is a device with invented numbers: four fans, eight parts of 700 W in two rows, four small ones beside them and two
// supplies behind, and a slower stream with two fans and six parts.
func chassis() Spec {
	big := Part{Idle: 70, Busy: 700, Body: Body{Stores: 900, Within: 0.02, Passes: 40, ToAir: 0.5}}
	small := Part{Busy: 60, Body: Body{Stores: 200, Within: 0.1, Passes: 6, ToAir: 0.1}}
	s := Spec{Feeds: 1, Line: 0.6}
	upper := Stream{Full: 0.5, Exponent: AirExponent, Walls: 0.7, Chassis: 0.4, Hole: 0.5}
	lower := Stream{Full: 0.2, Exponent: AirExponent, Walls: 0.7, Chassis: 0.4, Hole: 0.5}
	add := func(p Part, n int, share float64, behind ...[]int) (places []Place) {
		for i := range n {
			place := Place{Index: len(s.Parts), Share: share}
			if behind != nil {
				place.Behind = behind[i%len(behind)]
			}
			s.Parts, places = append(s.Parts, p), append(places, place)
		}
		return places
	}
	for range 6 {
		s.Movers = append(s.Movers, Mover{Still: 2, Turning: 60})
	}
	upper.Stages = []Stage{{Movers: []int{0, 1, 2, 3}},
		{Parts: add(big, 4, 0.2, []int{0}, []int{1}, []int{2}, []int{3}), Mixes: 0.5},
		{Parts: append(add(big, 4, 0.2, []int{0}, []int{1}, []int{2}, []int{3}), add(small, 4, 0.05)...), Mixes: 1},
		{Supplies: []Place{{Index: 0}, {Index: 1}}}}
	lower.Stages = []Stage{{Movers: []int{4, 5}}, {Parts: add(big, 2, 0.3)}, {Parts: add(small, 4, 0.2)}}
	for range 2 {
		s.Supplies = append(s.Supplies, Supply{Rated: 8000, Loss: loss.Curve{Fixed: 0.01, Linear: 0.02, Square: 0.02},
			Body: Body{Stores: 2000, Passes: 30, ToAir: 0.5}})
	}
	s.Air = []Stream{upper, lower}
	return s
}

func step(t testing.TB, m *Model, state State, in Input, seconds float64) (State, Output) {
	next, out, err := m.Step(state, in, seconds)
	if err != nil {
		t.Helper()
		t.Fatal(err)
	}
	return next, out
}

// The smallest device is one body, and it does as the equation says that every book has.
func TestOneBody(t *testing.T) {
	s := Spec{Feeds: 1, Parts: []Part{{Busy: 700, Body: Body{Stores: 7000, ToAir: 50}}}}
	m, in := model(t, s), all(s)
	rest, out, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "at rest", rest.Parts[0], 20+14, 1e-12)
	near(t, "what leaves", out.Edge.Shed, 700, 1e-9)
	near(t, "what it draws", out.Edge.Feeds[0], 700, 0)
	for _, seconds := range []float64{0.01, 1, 140, 1e5} {
		state, _ := step(t, m, m.Start(20), in, seconds)
		near(t, "on its way", state.Parts[0], 20+14*(1-math.Exp(-seconds/140)), 1e-12)
	}
}

// By hand: 1 W/K passes. A body with 2 W/K to it has 1 - e^-2 = 0.864665 W/K. At rest the first of two bodies in a row gives
// 100 W, so the second breathes 100 K more.
func TestARowOfTwo(t *testing.T) {
	body := Body{Stores: 100, Within: 0.1, Passes: 2}
	s := Spec{Feeds: 1, Parts: []Part{{Busy: 100, Body: body}, {Busy: 50, Body: body}},
		Air: []Stream{{Full: 1. / kilogramOfAir, Stages: []Stage{{Parts: []Place{{Index: 0}}}, {Parts: []Place{{Index: 1}}}}}}}
	m, in := model(t, s), all(s)
	in.Edge.Air.Stream = edge.Stream{Told: true, Flow: 1. / kilogramOfAir}
	rest, out, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the first", rest.Parts[0], 20+100/0.864665, 1e-3)
	near(t, "its sensor", out.Parts[0].Temperature, rest.Parts[0]+10, 1e-9)
	near(t, "what the second breathes", out.Parts[1].Inlet, 120, 1e-9)
	near(t, "the second", rest.Parts[1], 120+50/0.864665, 1e-3)
	near(t, "the outlet", out.Air[0].Outlet, 170, 1e-9)
	near(t, "the exhaust", out.Edge.Exhaust, 150, 1e-9)
	near(t, "what goes around it", out.Edge.Shed, 0, 0)

	in.Edge.Air.Flow = -in.Edge.Air.Flow
	_, back, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "backwards the second is first", back.Parts[1].Inlet, 20, 0)
	near(t, "and the first breathes its air", back.Parts[0].Inlet, 70, 1e-9)

	in.Foul = []float64{2, 1}
	_, foul, _ := m.Rest(in) // 1 W/K to it: 1 - e^-1 = 0.632121
	near(t, "a foul part", foul.Parts[0].Temperature, 70+100/0.632121+20, 1e-3)
}

// By hand, with 1 W/K: four tenths pass the first body, which gives 40 W to them, so they come out 100 K warmer.
func TestWhatPassesBesideMixes(t *testing.T) {
	body := Body{Stores: 100, Passes: 2}
	for _, c := range []struct{ mixes, second, third float64 }{
		{0, 120, 220},  // a duct: each finds what the one before has left
		{1, 60, 100},   // all mixes: 40 K, and 40 K more
		{0.5, 90, 153}, // 120 + 0.5 x 0.6 x (20 - 120), and beside 20 + 0.5 x 0.4 x 100 = 40; then 190 + 0.3 (40 - 190) - 8 + 16
	} {
		s := Spec{Feeds: 1}
		stream := Stream{Full: 1. / kilogramOfAir}
		for i := range 3 {
			s.Parts = append(s.Parts, Part{Busy: 40, Body: body})
			stream.Stages = append(stream.Stages, Stage{Parts: []Place{{Index: i, Share: 0.4}}, Mixes: c.mixes})
		}
		s.Air = []Stream{stream}
		in := all(s)
		in.Edge.Air.Stream = edge.Stream{Told: true, Flow: 1. / kilogramOfAir}
		_, out, err := model(t, s).Rest(in)
		if err != nil {
			t.Fatal(err)
		}
		near(t, "what the second breathes", out.Parts[1].Inlet, c.second, 1e-9)
		if c.mixes != 0.5 {
			near(t, "what the third breathes", out.Parts[2].Inlet, c.third, 1e-9)
		}
		near(t, "the outlet of all", out.Air[0].Outlet, 140, 1e-9)
	}
}

// A stage that takes more of the stream than the one before gets some of what passed beside: 0.4 at 120 C and 0.4 at 20 C.
func TestAWiderStage(t *testing.T) {
	body := Body{Stores: 100, Passes: 2}
	s := Spec{Feeds: 1, Parts: []Part{{Busy: 40, Body: body}, {Body: body}, {Body: body}},
		Air: []Stream{{Full: 1. / kilogramOfAir, Stages: []Stage{{Parts: []Place{{Index: 0, Share: 0.4}}},
			{Parts: []Place{{Index: 1, Share: 0.8}}}, {Parts: []Place{{Index: 2, Share: 0.2}}}}}}}
	in := all(s)
	in.Edge.Air.Stream = edge.Stream{Told: true, Flow: 1. / kilogramOfAir}
	_, out, err := model(t, s).Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the wider one breathes", out.Parts[1].Inlet, 70, 1e-9)
	near(t, "the narrow one behind it", out.Parts[2].Inlet, 70, 1e-9)
	near(t, "the outlet", out.Air[0].Outlet, 60, 1e-9)
}

// A plate gives its heat to the coolant, and by its second path to the air. By hand: 2 W/K pass, 10 W/K to it: 1.986524 W/K. At
// 40 C coolant and 20 C air 100 W are T = (100 + 1.986524 x 40 + 0.5 x 20) / 2.486524 = 76.195 C.
func TestAColdPlate(t *testing.T) {
	const coolant = 4e6
	s := Spec{Feeds: 1, Parts: []Part{{Busy: 100, Body: Body{Stores: 80, Passes: 10, ToAir: 0.5}}},
		Coolant: []Stream{{Full: 2 / coolant, Capacity: coolant, Passes: 1e-5, Stages: []Stage{{Parts: []Place{{Index: 0}}}}}}}
	m, in := model(t, s), all(s)
	in.Edge.Coolant = []edge.Coolant{{Temperature: 40, Stream: edge.Stream{Told: true, Flow: 2 / coolant}}}
	rest, out, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the plate", rest.Parts[0], 76.195, 1e-3)
	near(t, "into the air", out.Edge.Shed, 28.0976, 1e-3)
	near(t, "into the coolant", out.Edge.Coolant[0].Heat, 71.9024, 1e-3)
	near(t, "the coolant leaves with", out.Coolant[0].Outlet, 40+71.9024/2, 1e-3)
	near(t, "the exhaust", out.Edge.Exhaust, 0, 0)
	near(t, "what it lets pass", out.Edge.Coolant[0].Passes, 1e-5, 0)

	in.Edge.Coolant[0].Temperature = 60
	_, warmer, _ := m.Rest(in)
	if !(warmer.Edge.Coolant[0].Heat < out.Edge.Coolant[0].Heat) {
		t.Errorf("warmer coolant takes %v W, not less than %v W", warmer.Edge.Coolant[0].Heat, out.Edge.Coolant[0].Heat)
	}
	in.Edge.Coolant[0].Flow = 0
	stopped, still, _ := m.Rest(in)
	near(t, "with no flow the air alone holds it", stopped.Parts[0], 20+100/0.5, 1e-9)
	near(t, "and all goes there", still.Edge.Shed, 100, 1e-9)
	in.Open = []float64{0}
	_, shut := step(t, m, rest, in, 1)
	near(t, "a shut circuit lets pass", shut.Edge.Coolant[0].Passes, 0, 0)
}

// With a mover, a circuit has a flow of its own: a pump that is out leaves some of it, and a valve that is shut none.
func TestACircuitWithPumps(t *testing.T) {
	const coolant = 4e6
	s := Spec{Feeds: 1, Movers: []Mover{{}, {}}, Coolant: []Stream{{Full: 1e-4, Capacity: coolant, Chassis: 0.5,
		Stages: []Stage{{Movers: []int{0, 1}}}}}}
	m, in := model(t, s), all(s)
	in.Edge.Coolant = make([]edge.Coolant, 1)
	in.MoverOn[0] = false
	_, out := step(t, m, m.Start(20), in, 1)
	near(t, "one of two", out.Coolant[0].Flow, 0.632456e-4, 1e-9)
	in.Open = []float64{0.5} // twice as narrow: 1 / sqrt(4 x 0.5 + 0.5 x 4)
	_, out = step(t, m, m.Start(20), in, 1)
	near(t, "half open", out.Coolant[0].Flow, 0.5e-4, 1e-9)
	in.Open = []float64{0}
	_, out = step(t, m, m.Start(20), in, 1)
	near(t, "shut", out.Coolant[0].Flow, 0, 0)
}

func TestTheLimits(t *testing.T) {
	s := chassis()
	m := model(t, s)
	idle := all(s)
	clear(idle.PartOn)
	clear(idle.MoverOn)
	idle.SupplyOn = []bool{false, false}
	rest, out, err := m.Rest(idle)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range slices.Concat(rest.Parts, rest.Supplies) {
		near(t, "with nothing on all is as warm as the air", at, 20, 0)
	}
	near(t, "and nothing leaves", out.Edge.Exhaust+out.Edge.Shed+out.Edge.Speed, 0, 0)

	in := all(s)
	clear(in.MoverOn)
	stopped, out, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "with all movers out a part has its floor alone", stopped.Parts[0], 20+700/0.5, 1e-9)
	near(t, "and all heat goes into the air around", out.Edge.Shed, out.Edge.Feeds[0], 1e-6)
	near(t, "none leaves with a flow", out.Edge.Exhaust, 0, 0)
	if !out.OutOfRange {
		t.Error("1420 C are in range")
	}

	in.Edge.Air.Stream = edge.Stream{Told: true, Flow: 0.7}
	_, aided, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "a flow from outside passes a device that is out, by its full flows", aided.Air[0].Flow, 0.5, 1e-9)
	if !(aided.Parts[0].Temperature < 80) || aided.OutOfRange {
		t.Errorf("the flow leaves the first part at %v C", aided.Parts[0].Temperature)
	}

	in = all(s)
	in.Edge.Air.Stream = edge.Stream{Told: true}
	_, blocked, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "movers that turn against a wall heat the air around", blocked.Edge.Shed, blocked.Edge.Feeds[0], 1e-6)

	hopeless := Spec{Feeds: 1, Parts: []Part{{Busy: 1, Body: Body{Stores: 1}}}}
	if _, _, err := model(t, hopeless).Rest(all(hopeless)); err == nil || !strings.Contains(err.Error(), "nothing takes it") {
		t.Errorf("heat that nothing takes: %v", err)
	}
	bare := Spec{Feeds: 1, Parts: []Part{{Busy: 5}}}
	_, out, err = model(t, bare).Rest(all(bare))
	if err != nil {
		t.Fatal(err)
	}
	near(t, "a part without a body warms the air", out.Edge.Shed, 5, 0)
	near(t, "and is as warm as that", out.Parts[0].Temperature, 20, 0)
}

// The part behind a fan that is out warms most. Its neighbours warm by the total flow alone, and the other stream does not.
func TestAFanThatIsOut(t *testing.T) {
	s := chassis()
	m, in := model(t, s), all(s)
	_, before, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	in.MoverOn[1] = false
	_, after, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	own, other := after.Parts[1].Temperature-before.Parts[1].Temperature, after.Parts[0].Temperature-before.Parts[0].Temperature
	if !(other > 1 && own > 3*other) {
		t.Errorf("the part behind it warms by %v K, and one beside that by %v K", own, other)
	}
	near(t, "the other stream", after.Air[1].Flow, before.Air[1].Flow, 0)
	near(t, "a part in it", after.Parts[12].Temperature, before.Parts[12].Temperature, 0.0)
	near(t, "this stream", after.Air[0].Flow, 0.5*3/math.Sqrt(math.Pow(4*math.Sqrt(0.6)+0.5*math.Sqrt(0.4), 2)+9*0.4), 1e-12)

	in.Speed[0], in.Speed[2], in.Speed[3] = 0.5, 0.5, 0.5
	_, half, _ := m.Rest(in)
	near(t, "at half speed half the flow", half.Air[0].Flow, after.Air[0].Flow/2, 1e-12)
}

// The rows warm in their order, and the first within the time constant of the body: 900 J/K over 40 W/K and less.
func TestALoadThatComes(t *testing.T) {
	s := chassis()
	m, in := model(t, s), all(s)
	in.Load = make([]float64, len(s.Parts))
	state, _, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	for i := range in.Load {
		in.Load[i] = 1
	}
	want, _, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	last := state
	for range 600 {
		state, _ = step(t, m, state, in, 1)
		for i, now := range state.Parts {
			if now < last.Parts[i]-1e-9 {
				t.Fatalf("part %d cools from %v to %v", i, last.Parts[i], now)
			}
		}
		last = state
	}
	for i, now := range state.Parts {
		near(t, "after ten minutes", now, want.Parts[i], 0.05)
	}
	if !(state.Parts[4] > state.Parts[0]+2) {
		t.Errorf("the rear row has %v C, and the front row %v C", state.Parts[4], state.Parts[0])
	}
}

// What the length of a step costs. The bodies are exact, and what they give to those behind them is told as a mean, so only the
// parts of the later stages differ. The limits are what was found, rounded up.
func TestTheLengthOfAStep(t *testing.T) {
	s := chassis()
	s.Parts[4].Leaks, s.Parts[4].LeaksFrom = 1, 50
	m := model(t, s)
	run := func(seconds float64) (all [][]float64) {
		in := all2(s)
		state, _, err := m.Rest(in)
		if err != nil {
			t.Fatal(err)
		}
		for i := range in.Load {
			in.Load[i] = 1
		}
		each := int(math.Round(10 / seconds))
		for i := range 30 * each {
			if i == 15*each {
				in.MoverOn[1] = false
			}
			state, _ = step(t, m, state, in, seconds)
			if (i+1)%each == 0 {
				all = append(all, slices.Concat(state.Parts, state.Supplies))
			}
		}
		return all
	}
	fine := run(0.1)
	for _, c := range []struct {
		seconds, front, any float64
	}{{1, 1e-9, 0.005}, {10, 1e-9, 0.07}} {
		front, any := 0.0, 0.0
		for i, one := range run(c.seconds) {
			for j, now := range one {
				off := math.Abs(now - fine[i][j])
				if any = max(any, off); j < 4 {
					front = max(front, off)
				}
			}
		}
		t.Logf("steps of %v s are off by %v K in the first stage and %v K anywhere", c.seconds, front, any)
		if front > c.front || any > c.any || any < c.any/10 {
			t.Errorf("steps of %v s: want at most %v and %v K", c.seconds, c.front, c.any)
		}
	}
}

// all2 is all without a load.
func all2(s Spec) Input {
	in := all(s)
	clear(in.Load)
	return in
}

// Leakage comes with the temperature of the sensor, and that with the watts. By hand, with 1 W/K out and 0.2 K/W within, 0.25 W
// for each degree above 20 and 40 W of load: T = 20 + P and P = 40 + 0.25 (P + 0.2 P) gives P = 40 / 0.7.
// The sensor stands above the body by what the part draws as it is, so with what the work that is set up on it adds.
func TestLeakageOfAPartThatIsReady(t *testing.T) {
	s := Spec{Feeds: 1, Parts: []Part{{Idle: 100, Ready: 150, Busy: 700, Leaks: 2, LeaksFrom: 40,
		Body: Body{Stores: 1000, Within: 0.01, ToAir: 10}}}}
	m, in := model(t, s), all(s)
	in.Load[0], in.Ready = 0, []bool{true}
	_, out := step(t, m, m.Start(38.5), in, 1e-6) // 150 W put the sensor at 40, from where it leaks
	near(t, "the draw", out.Power.Parts[0].Watts, 150, 1e-9)
	in.Ready[0] = false
	_, out = step(t, m, m.Start(39), in, 1e-6)
	near(t, "the draw of one that is not", out.Power.Parts[0].Watts, 100, 1e-9)
}

func TestLeakage(t *testing.T) {
	s := Spec{Feeds: 1, Parts: []Part{{Busy: 40, Leaks: 0.25, LeaksFrom: 20, Body: Body{Stores: 10, Within: 0.2, ToAir: 1}}}}
	m, in := model(t, s), all(s)
	rest, out, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the draw", out.Power.Parts[0].Watts, 40/0.7, 1e-9)
	near(t, "the body", rest.Parts[0], 20+40/0.7, 1e-9)
	now, first := step(t, m, m.Start(20), in, 1e-6)
	near(t, "the draw at the start: 40 / (1 - 0.05)", first.Power.Parts[0].Watts, 40/0.95, 1e-9)
	near(t, "the body then", now.Parts[0], 20, 1e-4)
	in.Cap[0] = 50
	_, out, _ = m.Rest(in)
	near(t, "a cap holds it", out.Power.Parts[0].Watts, 50, 1e-9)

	s.Parts[0].Leaks = 0.45
	if _, err := New(s); err == nil {
		t.Error("leakage that adds 0.54 of the heat is taken")
	}
	// With the flow gone nothing holds it. It warms on, but not to infinity.
	s = Spec{Feeds: 1, Parts: []Part{{Busy: 40, Leaks: 0.25, LeaksFrom: 20, Body: Body{Stores: 10, Passes: 5, ToAir: 0.1}}},
		Air: []Stream{{Full: 0.01, Stages: []Stage{{Parts: []Place{{Index: 0}}}}}}}
	m, in = model(t, s), all(s)
	state, out := m.Start(20), Output{}
	for range 1000 {
		state, out = step(t, m, state, in, 1e5)
	}
	near(t, "the draw at 150 C and above", out.Power.Parts[0].Watts, 40+0.25*130, 1e-9)
	near(t, "the body", state.Parts[0], 20+(40+0.25*130)/0.1, 1e-6)
}

// furnish returns some device: parts and movers in streams or in none, with the odd ones among them.
func furnish(r *rand.Rand) (Spec, Input, []float64) {
	s, in, _ := random(r)
	between := func(low, high float64) float64 { return low + float64(r.Float64()*(high-low)) }
	body := func() Body {
		return Body{Stores: between(5, 3000), Within: between(0, 0.1), ToAir: float64(between(0, 2) * float64(r.IntN(3)))}
	}
	left := []*Body{}
	for i := range s.Parts {
		p := &s.Parts[i]
		if r.IntN(8) > 0 {
			p.Body = body()
			p.Leaks = min(p.Leaks, 0.01)
			left = append(left, &p.Body)
		}
	}
	for i := range s.Supplies {
		if r.IntN(8) > 0 {
			s.Supplies[i].Body = body()
			left = append(left, &s.Supplies[i].Body)
		}
	}
	s.Line = between(0, 0.95)
	mover := 0
	streams := func(n int, coolant bool) (all []Stream) {
		for range n {
			one := Stream{Full: 0.001 + r.Float64(), Exponent: float64(r.Float64() * float64(r.IntN(2))), Walls: r.Float64(),
				Chassis: r.Float64(), Hole: r.Float64()}
			if coolant {
				one.Full /= 1000
				one.Capacity, one.Passes = between(3e6, 4.2e6), between(0, 1e-3)
			}
			var own []int
			for range r.IntN(5) {
				stage := Stage{Mixes: r.Float64()}
				if r.IntN(5) == 0 {
					stage.Mixes = float64(r.IntN(2))
				}
				for ; mover < len(s.Movers) && r.IntN(2) == 0; mover++ {
					stage.Movers, own = append(stage.Movers, mover), append(own, mover)
				}
				one.Stages = append(one.Stages, stage)
			}
			for i := range one.Stages {
				stage := &one.Stages[i]
				room, even := 1.0, r.IntN(2) == 0
				for range r.IntN(4) {
					if len(left) == 0 {
						break
					}
					b := left[0]
					left = left[1:]
					b.Passes = between(0.1, 60)
					place := Place{}
					if !even {
						place.Share = float64(room * between(0.05, 0.95))
						room -= place.Share
					}
					if len(own) > 0 && r.IntN(2) == 0 {
						place.Behind = []int{own[r.IntN(len(own))]}
					}
					for j := range s.Parts {
						if b == &s.Parts[j].Body {
							place.Index = j
							stage.Parts = append(stage.Parts, place)
						}
					}
					for j := range s.Supplies {
						if b == &s.Supplies[j].Body {
							place.Index = j
							stage.Supplies = append(stage.Supplies, place)
						}
					}
				}
			}
			all = append(all, one)
		}
		return all
	}
	s.Air, s.Coolant = streams(r.IntN(4), false), streams(r.IntN(3), true)
	flow := func(full float64) edge.Stream {
		switch r.IntN(5) {
		case 0:
			return edge.Stream{}
		case 1:
			return edge.Stream{Told: true}
		case 2:
			return edge.Stream{Told: true, Flow: -float64(full * r.Float64())}
		}
		return edge.Stream{Told: true, Flow: float64(full * between(0, 1.5))}
	}
	full := 0.0
	for _, one := range s.Air {
		full += one.Full
	}
	in.Edge.Air = edge.Air{Temperature: between(0, 45), Stream: flow(full)}
	for _, one := range s.Coolant {
		in.Edge.Coolant = append(in.Edge.Coolant, edge.Coolant{Temperature: between(5, 55), Stream: flow(one.Full)})
		in.Open = append(in.Open, min(float64(r.Float64()*float64(r.IntN(4))), 1))
	}
	for range s.Parts {
		in.Foul = append(in.Foul, 1+float64(r.Float64()*float64(r.IntN(3))))
	}
	var at []float64
	for range len(s.Parts) + len(s.Supplies) {
		at = append(at, between(5, 95))
	}
	return s, in, at
}

// calm returns the model of a device, without its leakage if that is more than New takes.
func calm(t *testing.T, s Spec) *Model {
	m, err := New(s)
	if err != nil {
		for i := range s.Parts {
			s.Parts[i].Leaks = 0
		}
		m = model(t, s)
	}
	return m
}

// Over many devices and steps of 0.01 to 1e5 s: what they draw is what they store and give, nothing gets colder than the coldest
// that it started from or that comes in, and what leaves in each stream is what warms it. The same bits come out on every
// processor.
func TestHeatOfManyDevices(t *testing.T) {
	const want = "cde68811ab504916"
	var bits numtest.Bits
	r := rand.New(rand.NewPCG(17, 19))
	worst, backwards, split := 0.0, 0, 0
	for range 5000 {
		s, in, at := furnish(r)
		m := calm(t, s)
		state := m.state(at)
		coldest := in.Edge.Air.Temperature
		for _, c := range in.Edge.Coolant {
			coldest = min(coldest, c.Temperature)
		}
		coldest = min(coldest, slices.Min(append(at, 1000)))
		for range 8 {
			seconds := num.Pow(10, float64(r.Float64()*7)-2)
			next, out := step(t, m, state, in, seconds)
			stored, floor, drawn := 0.0, 0.0, 0.0
			for i, b := range m.bodies {
				before, after := 0.0, 0.0
				if i < len(s.Parts) {
					before, after = state.Parts[i], next.Parts[i]
				} else {
					before, after = state.Supplies[i-len(s.Parts)], next.Supplies[i-len(s.Parts)]
				}
				if !(after >= coldest-1e-9) || math.IsInf(after, 0) {
					t.Fatalf("body %d goes from %v C to %v C in %v s, and nothing is colder than %v C", i, before, after, seconds,
						coldest)
				}
				stored += b.Stores * (after - before)
				drawn += b.Stores * math.Abs(after-before)
				floor += b.Stores * (math.Abs(before) + math.Abs(after)) * 0x1p-48
				bits.Add(after)
			}
			fed := 0.0
			for _, watts := range out.Edge.Feeds {
				fed += watts * seconds
			}
			given := (out.Edge.Exhaust + out.Edge.Shed) * seconds
			for i, one := range out.Edge.Coolant {
				given += one.Heat * seconds
				warms(t, out.Coolant[i], one.Heat, s.Coolant[i].Capacity, in.Edge.Coolant[i].Temperature)
			}
			moved := fed + drawn + (math.Abs(out.Edge.Exhaust)+math.Abs(out.Edge.Shed))*seconds
			// A temperature has 53 bits, and what those cannot hold is no fault of the step.
			if off := math.Abs(fed-given-stored) - floor; off > 1e-9*moved {
				t.Fatalf("in %v s it draws %v J, gives %v J and stores %v J", seconds, fed, given, stored)
			} else if moved > 0 {
				worst = max(worst, off/moved)
			}
			total, exhaust := 0.0, 0.0
			for _, one := range out.Air {
				total += one.Flow
				if one.Flow != 0 {
					exhaust += float64(one.Flow*(one.Outlet-in.Edge.Air.Temperature)) * edge.AirPerDegree
				}
				bits.Add(one.Flow, one.Outlet)
			}
			near(t, "the heat in the air that leaves", math.Abs(exhaust), math.Abs(out.Edge.Exhaust), 1e-7*(1+math.Abs(exhaust)))
			if told := in.Edge.Air; told.Told && len(s.Air) > 0 {
				near(t, "the flow of all streams", total, told.Flow, 1e-12)
				if told.Flow < 0 {
					backwards++
				}
				if len(s.Air) > 1 && told.Flow != 0 {
					split++
				}
			}
			bits.Add(out.Edge.Exhaust, out.Edge.Shed, out.Edge.Speed)
			state = next
		}
	}
	t.Logf("the worst balance is off by %v of the heat moved", worst)
	if backwards < 1000 || split < 1000 {
		t.Errorf("only %d steps backwards and %d with streams that share were tried", backwards, split)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}

// warms checks that what passes leaves warmer by the heat that it is said to take.
func warms(t *testing.T, p Passing, heat, capacity, inlet float64) {
	t.Helper()
	if p.Flow != 0 {
		near(t, "the heat in the coolant", math.Abs(p.Flow)*capacity*(p.Outlet-inlet), heat, 1e-7*(1+math.Abs(heat)))
	}
}

// A device at rest stays there, in a step of any length.
func TestRestOfManyDevices(t *testing.T) {
	r := rand.New(rand.NewPCG(23, 29))
	rests := 0
	for range 3000 {
		s, in, _ := furnish(r)
		m := calm(t, s)
		state, out, err := m.Rest(in)
		if err != nil {
			continue
		}
		rests++
		given := out.Edge.Exhaust + out.Edge.Shed
		for _, one := range out.Edge.Coolant {
			given += one.Heat
		}
		fed := 0.0
		for _, watts := range out.Edge.Feeds {
			fed += watts
		}
		near(t, "what it gives of what it draws", given, fed, 1e-7*(1+fed))
		for _, seconds := range []float64{0.01, 1, 1e5} {
			next, _ := step(t, m, state, in, seconds)
			for i, now := range next.Parts {
				near(t, "a part at rest", now, state.Parts[i], 1e-8*(1+math.Abs(now)))
			}
		}
	}
	if rests < 500 {
		t.Errorf("only %d devices come to rest", rests)
	}
}

// A run that is saved to JSON and goes on from there has the bits of one that is not, and no step changes what it is given.
func TestARunThatIsSaved(t *testing.T) {
	s := chassis()
	m, in := model(t, s), all(s)
	state := m.Start(20)
	var saved []byte
	for i := range 1000 {
		if i == 500 {
			saved, _ = json.Marshal(state)
		}
		before := slices.Clone(state.Parts)
		next, _ := step(t, m, state, in, 0.3)
		if !slices.Equal(before, state.Parts) {
			t.Fatal("a step has changed the state that it was given")
		}
		state = next
	}
	var again State
	if err := json.Unmarshal(saved, &again); err != nil {
		t.Fatal(err)
	}
	for range 500 {
		again, _ = step(t, m, again, in, 0.3)
	}
	if !slices.Equal(again.Parts, state.Parts) || !slices.Equal(again.Supplies, state.Supplies) {
		t.Errorf("it ends with %v, and with %v if it was saved", state, again)
	}
}

func BenchmarkStep(b *testing.B) {
	s := chassis()
	m, in := model(b, s), all(s)
	state := m.Start(20)
	b.ReportAllocs()
	for b.Loop() {
		state, _ = step(b, m, state, in, 1)
	}
}

// Twenty parts in five rows of a stream with four fans, and no two rows alike.
func BenchmarkTwentyParts(b *testing.B) {
	s := Spec{Feeds: 1, Movers: make([]Mover, 4)}
	stream := Stream{Full: 0.5, Exponent: AirExponent, Stages: []Stage{{Movers: []int{0, 1, 2, 3}}}}
	for row := range 5 {
		var places []Place
		for range 4 {
			places = append(places, Place{Index: len(s.Parts)})
			s.Parts = append(s.Parts, Part{Idle: 50, Busy: 300, Body: Body{Stores: 500, Within: 0.02, Passes: 20 + float64(row)}})
		}
		stream.Stages = append(stream.Stages, Stage{Parts: places, Mixes: 1})
	}
	s.Air = []Stream{stream}
	m, in := model(b, s), all(s)
	state := m.Start(20)
	b.ReportAllocs()
	for b.Loop() {
		state, _ = step(b, m, state, in, 1)
	}
}

func BenchmarkPowerAlone(b *testing.B) {
	s := chassis()
	m, in := model(b, s), all(s)
	state := m.Start(20)
	for b.Loop() {
		m.power(in, state.Parts)
	}
}
