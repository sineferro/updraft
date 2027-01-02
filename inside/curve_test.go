// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
)

var (
	byInlet = Curve{Of: Inlet, Points: []Point{{23, 0.2}, {41, 0.7}}}
	byPart  = Curve{Of: 0, Points: []Point{{50, 0.2}, {85, 1}}}
)

// gpu is a part in air with a die, and a fan with these curves. Load is the watts that it draws, and the air has 22 C.
func gpu(curves ...Curve) (Spec, Input) {
	s := Spec{Feeds: 1, Movers: []Mover{{Curves: curves, Rises: 0.02, Falls: 0.005}},
		Parts: []Part{{Busy: 1, Die: 25, Body: Body{Stores: 700, Within: 0.04, Passes: 13, ToAir: 0.3}}},
		Air: []Stream{{Full: 0.0375, Exponent: AirExponent,
			Stages: []Stage{{Movers: []int{0}}, {Parts: []Place{{}}}}}}}
	in := all(s)
	in.Speed[0], in.Edge.Air = ByCurve, edge.Air{Temperature: 22, Sensor: 22}
	return s, in
}

func rested(t *testing.T, m *Model, in Input, watts float64) (State, Output, int) {
	t.Helper()
	in.Load = []float64{watts}
	state, out, evaluations, err := m.rest(in)
	if err != nil {
		t.Fatal(err)
	}
	return state, out, evaluations
}

// At rest the speed is the one that the curves want at the temperature that the part has at that speed.
func TestRestFindsSpeedAndHeat(t *testing.T) {
	s, in := gpu(byInlet, byPart)
	m := model(t, s)
	for _, c := range []struct{ watts, speed, sensor float64 }{{45, 0.2, 32.04}, {210, 0.384, 58.03}, {300, 0.580, 66.63}} {
		state, out, evaluations := rested(t, m, in, c.watts)
		near(t, "the speed", state.Speeds[0], c.speed, 1e-3)
		near(t, "what is told of it", out.Speeds[0], c.speed, 1e-3)
		near(t, "the speed of the edge", out.Edge.Speed, c.speed, 1e-3)
		near(t, "the sensor", out.Parts[0].Temperature, c.sensor, 1e-2)
		if evaluations > 52 {
			t.Errorf("a rest takes %d evaluations", evaluations)
		}
		again := in
		again.Before = state.Speeds
		same, _, evaluations := rested(t, m, again, c.watts)
		if evaluations != 1 || same.Speeds[0] != state.Speeds[0] {
			t.Errorf("a settled device takes %d evaluations, and turns at %v for %v", evaluations, same.Speeds, state.Speeds)
		}
		now := state
		in.Load = []float64{c.watts}
		for range 100 {
			now, _ = step(t, m, now, in, 1)
		}
		if now.Speeds[0] != state.Speeds[0] {
			t.Errorf("a fan at rest goes from %v to %v", state.Speeds[0], now.Speeds[0])
		}
	}
}

// Steps of any length come to the same, by the rates of the fan, and it stays there.
func TestAFanThatFollows(t *testing.T) {
	s, in := gpu(byInlet, byPart)
	m := model(t, s)
	for _, seconds := range []float64{0.1, 1, 10, 60} {
		state, _, _ := rested(t, m, in, 45)
		in.Load = []float64{300}
		peak, late, changes := 0.0, 0.0, 0
		for i := range int(math.Round(1800 / seconds)) {
			next, out := step(t, m, state, in, seconds)
			up := next.Speeds[0] - state.Speeds[0]
			if up > 0.02*seconds+1e-12 || up < -0.005*seconds-1e-12 {
				t.Fatalf("in %v s the speed goes by %v", seconds, up)
			}
			peak = max(peak, out.Parts[0].Temperature)
			if float64(i+1)*seconds > 1200 {
				if late != 0 && late != next.Speeds[0] {
					changes++
				}
				late = next.Speeds[0]
			}
			state = next
		}
		near(t, "the speed in the end", late, 0.580, 0.03)
		if peak >= 67.2 || changes != 0 {
			t.Errorf("steps of %v s peak at %v C, and the speed still changes %d times", seconds, peak, changes)
		}
	}
}

func TestASpeedThatIsPinnedOrLost(t *testing.T) {
	s, in := gpu(byInlet, byPart)
	m := model(t, s)
	state, _, _ := rested(t, m, in, 300)
	// The die is what the curve goes by, so it has to cool before the fan slows.
	in.Load = []float64{45}
	cooled, _ := step(t, m, state, in, 60)
	down, _ := step(t, m, cooled, in, 2)
	near(t, "a fan on the way down", down.Speeds[0], cooled.Speeds[0]-0.01, 1e-15)
	in.Load = []float64{300}
	in.Speed[0] = 1
	pinned, out := step(t, m, state, in, 0.1)
	if pinned.Speeds[0] != 1 || out.Speeds[0] != 1 {
		t.Errorf("a speed of 1 is told, and it turns at %v", pinned.Speeds)
	}
	in.MoverOn[0] = false
	lost, out := step(t, m, pinned, in, 0.1)
	if lost.Speeds[0] != 0 || out.Speeds[0] != 0 || out.Edge.Speed != 0 {
		t.Errorf("a fan without power turns at %v", lost.Speeds)
	}
	in.MoverOn[0], in.Speed[0] = true, ByCurve
	back, _ := step(t, m, lost, in, 1)
	near(t, "a fan with its power back", back.Speeds[0], 0.02, 1e-15)
	rest, _, evaluations := rested(t, m, func() Input { in.MoverOn = []bool{false}; return in }(), 0)
	if rest.Speeds[0] != 0 || evaluations != 1 {
		t.Errorf("a fan without power rests at %v, after %d evaluations", rest.Speeds, evaluations)
	}
}

// A fan in a device whose supplies all fail has no power, whatever it is told.
func TestAFanOfADarkDevice(t *testing.T) {
	s, in := gpu(byInlet, byPart)
	s.Supplies = []Supply{{Rated: 1000}}
	m := model(t, s)
	in.SupplyOn = []bool{true}
	state, _, _ := rested(t, m, in, 300)
	in.SupplyOn, in.Load = []bool{false}, []float64{300}
	next, _ := step(t, m, state, in, 1)
	rest, _, _ := rested(t, m, in, 0)
	if state.Speeds[0] == 0 || next.Speeds[0] != 0 || rest.Speeds[0] != 0 {
		t.Errorf("the fan turns at %v, dark at %v, and rests at %v", state.Speeds, next.Speeds, rest.Speeds)
	}
}

// A fan that goes by the inlet alone is set by what the sensor shows, beside one that follows a part.
func TestAFanThatGoesByTheInlet(t *testing.T) {
	s, in := gpu(byInlet, byPart)
	s.Movers = append(s.Movers, Mover{Curves: []Curve{byInlet}, Rises: 0.02, Falls: 0.005}, Mover{})
	s.Air = append(s.Air, Stream{Full: 0.01, Stages: []Stage{{Movers: []int{1, 2}}}})
	m := model(t, s)
	in.MoverOn, in.Speed = []bool{true, true, true}, []float64{ByCurve, ByCurve, 0.5}
	in.Edge.Air.Sensor = 32
	state, out, _ := rested(t, m, in, 45)
	near(t, "by the inlet", state.Speeds[1], 0.45, 1e-15)
	near(t, "with a part too", state.Speeds[0], 0.45, 1e-9)
	if !slices.Equal(out.Speeds, []float64{state.Speeds[0], state.Speeds[1], 0.5}) || len(state.Speeds) != 2 {
		t.Errorf("the speeds are %v, and those of the state %v", out.Speeds, state.Speeds)
	}
	in.Edge.Air.Sensor, in.Load = 41, []float64{45}
	next, _ := step(t, m, state, in, 5)
	near(t, "on the way up", next.Speeds[1], 0.55, 1e-15)
	// A speed that is near enough stays.
	in.Edge.Air.Sensor = 32.5
	if next, _ = step(t, m, state, in, 5); !slices.Equal(next.Speeds, state.Speeds) {
		t.Errorf("for 0.014 more the speeds go from %v to %v", state.Speeds, next.Speeds)
	}
}

// A room tells the flow that belongs to the speed of the round before. The device takes it to go with its speed, so that both
// come to one answer.
func TestRestAgainstAPressure(t *testing.T) {
	s, in := gpu(byInlet, byPart)
	m := model(t, s)
	free, _, _ := rested(t, m, in, 300)
	in.Edge.Air.Stream = edge.Stream{Told: true, Flow: 0.8 * 0.0375 * 0.2}
	in.Before = []float64{0.2}
	state, out, _ := rested(t, m, in, 300)
	u := state.Speeds[0]
	near(t, "the flow with the speed", out.Air[0].Flow, 0.8*0.0375*u, 1e-12)
	if u <= free.Speeds[0]+0.01 {
		t.Errorf("against a pressure it turns at %v, and %v without", u, free.Speeds[0])
	}
	in.Edge.Air.Flow, in.Before = 0.8*0.0375*u, state.Speeds
	same, _, evaluations := rested(t, m, in, 300)
	near(t, "the round after", same.Speeds[0], u, 1e-9)
	if evaluations != 1 {
		t.Errorf("rounds that agree take %d evaluations", evaluations)
	}
}

// With leakage the temperatures take rounds of their own, and the end is one that a step keeps.
func TestRestOfALeakingPart(t *testing.T) {
	for _, die := range []float64{0, 25} {
		s, in := gpu(byInlet, byPart)
		s.Parts[0].Leaks, s.Parts[0].LeaksFrom, s.Parts[0].Die = 1, 40, die
		m := model(t, s)
		state, out, _ := rested(t, m, in, 250)
		sensor := out.Parts[0].Temperature
		near(t, "what the curve wants there", state.Speeds[0], byPart.at(sensor), 1e-8)
		near(t, "what it draws there", out.Edge.Feeds[0], 250+sensor-40, 1e-8)
		in.Load = []float64{250}
		next, _ := step(t, m, state, in, 10)
		near(t, "a part at rest", next.Parts[0], state.Parts[0], 1e-8)
	}
}

// A part that only its fan cools is as hot as can be while that stands, so the search never settles there.
func TestRestOfAPartThatOnlyItsFanCools(t *testing.T) {
	s, in := gpu(byPart)
	s.Parts[0].Body.ToAir, s.Parts[0].Die = 0, 0
	state, _, _ := rested(t, model(t, s), in, 100)
	if !(state.Speeds[0] > 0.2) {
		t.Errorf("it rests at %v", state.Speeds)
	}
}

func TestASpeedIsSaved(t *testing.T) {
	s, in := gpu(byInlet, byPart)
	m := model(t, s)
	in.Load = []float64{300}
	state, _ := step(t, m, m.Start(22), in, 7)
	saved, _ := json.Marshal(state)
	var again State
	if err := json.Unmarshal(saved, &again); err != nil || !strings.Contains(string(saved), `"speeds":[`) {
		t.Fatal(err, string(saved))
	}
	a, _ := step(t, m, state, in, 7)
	b, _ := step(t, m, again, in, 7)
	if !slices.Equal(a.Parts, b.Parts) || !slices.Equal(a.Dies, b.Dies) || !slices.Equal(a.Speeds, b.Speeds) {
		t.Errorf("it goes on with %v, and with %v if it was saved", a, b)
	}
	for _, speeds := range [][]float64{nil, {1.5}, {math.NaN()}} {
		again.Speeds = speeds
		if _, _, err := m.Step(again, in, 1); err == nil {
			t.Errorf("a state with the speeds %v is taken", speeds)
		}
	}
	for _, before := range [][]float64{{}, {2}} {
		in.Before = before
		if _, _, err := m.Rest(in); err == nil {
			t.Errorf("the speeds %v before are taken", before)
		}
	}
}

func TestACurve(t *testing.T) {
	c := Curve{Of: Inlet, Points: []Point{{20, 0.2}, {30, 0.4}, {50, 1}}}
	for at, want := range map[float64]float64{-40: 0.2, 20: 0.2, 25: 0.3, 30: 0.4, 40: 0.7, 50: 1, 200: 1} {
		near(t, "the curve", c.at(at), want, 1e-15)
	}
}

func TestACurveThatIsRefused(t *testing.T) {
	spec := func(change func(*Spec)) Spec {
		s, _ := gpu(byInlet, byPart)
		change(&s)
		return s
	}
	points := func(p ...Point) func(*Spec) {
		return func(s *Spec) { s.Movers[0].Curves = []Curve{{Of: Inlet, Points: p}} }
	}
	other := Curve{Of: 0, Points: []Point{{60, 0.2}}}
	for name, change := range map[string]func(*Spec){
		"no rise":               func(s *Spec) { s.Movers[0].Rises = 0 },
		"no fall":               func(s *Spec) { s.Movers[0].Falls = 0 },
		"of a part that is not": func(s *Spec) { s.Movers[0].Curves = []Curve{{Of: 1, Points: byPart.Points}} },
		"of a part without a body": func(s *Spec) {
			s.Parts = append(s.Parts, Part{})
			s.Movers[0].Curves = []Curve{{Of: 1, Points: byPart.Points}}
		},
		"of nothing":                func(s *Spec) { s.Movers[0].Curves = []Curve{{Of: -2, Points: byPart.Points}} },
		"without points":            points(),
		"points that do not rise":   points(Point{20, 0.2}, Point{20, 0.3}),
		"a speed above 1":           points(Point{20, 1.2}),
		"a point that is no number": points(Point{math.NaN(), 0.2}),
		"two groups that follow parts": func(s *Spec) {
			s.Movers = append(s.Movers, Mover{Curves: []Curve{other}, Rises: 1, Falls: 1})
		},
	} {
		if _, err := New(spec(change)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
	s, in := gpu()
	m := model(t, s)
	if _, _, err := m.Rest(in); err == nil {
		t.Error("a mover without curves is left to them")
	}
	if state := m.Start(20); state.Speeds != nil {
		t.Error("a device without curves keeps speeds")
	}
}
