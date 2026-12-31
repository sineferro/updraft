// SPDX-License-Identifier: Apache-2.0

package capping

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
)

// four are the devices of a rack with a limit of 25 kW, all alike.
func four() Spec {
	s := Spec{Limit: 25000, Cut: 0.97, Target: 0.95, Release: 0.90, Window: 7, Delay: 1, Hold: 30, Raise: 0.05}
	for range 4 {
		s.Members = append(s.Members, Member{Weight: 1, Floor: 2000, Most: 9000})
	}
	return s
}

func loop(t testing.TB, s Spec) *Loop {
	t.Helper()
	l, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

// trial runs a loop on devices that want some watts and draw no more than their caps.
type trial struct {
	loop  *Loop
	state State
	wants func(member int, at float64) float64
	above float64 // by what factor a capped device draws more than its cap
	step  float64
	exact bool // each step is cut at what happens in it
	at    float64
}

type seen struct{ at, total float64 } // what is drawn from an instant on

func alike(watts float64) func(int, float64) float64 {
	return func(int, float64) float64 { return watts }
}

func total(drawn []float64) float64 {
	sum := 0.0
	for _, one := range drawn {
		sum += one
	}
	return sum
}

// run goes on until a time, and returns what was drawn, by when it changed.
func (r *trial) run(until float64) []seen {
	var out []seen
	for r.at < until {
		caps := r.loop.Caps(r.state)
		drawn := make([]float64, len(caps))
		for i := range drawn {
			drawn[i] = min(r.wants(i, r.at), caps[i]*max(r.above, 1))
		}
		sum := total(drawn)
		if len(out) == 0 || math.Abs(out[len(out)-1].total-sum) > 1e-6 {
			out = append(out, seen{r.at, sum})
		}
		h := r.step
		if in := r.loop.ChangesIn(r.state, sum); r.exact && in > 0 {
			h = min(h, in)
		}
		r.state = r.loop.Step(r.state, sum, drawn, h)
		r.at += h
	}
	return out
}

// A feed is lost, and the draw goes from 0.622 of the limit to 1.262. By hand: the mean over w seconds is above 0.97 after
// w x (0.97 - 0.622) / (1.262 - 0.622) = 0.54375 w, and d later the caps are in force: with 7 and 1 s after 4.81 s. The caps add
// up to 0.95, and there the draw stays. A loop that cuts again before it can see its first cut goes on down from there: with a
// window of 7 s and a delay of 1 s to 0.75, with 40 s of delay to the floor.
func TestItSettlesAtItsTargetWithOneCut(t *testing.T) {
	const before, after = 0.622, 1.262
	for _, times := range []struct{ window, delay float64 }{{7, 1}, {7, 16}, {1, 2}, {1, 40}, {7, 0}} {
		spec := four()
		spec.Window, spec.Delay = times.window, times.delay
		l := loop(t, spec)
		want := times.window*(0.97-before)/(after-before) + times.delay
		for _, step := range []float64{0.1, 0.3, 0.5, 1, 2, 5} {
			for _, exact := range []bool{true, false} {
				start := alike(before * 25000 / 4)
				r := trial{loop: l, wants: alike(after * 25000 / 4), step: step, exact: exact,
					state: l.Rest(before*25000, []float64{start(0, 0), start(1, 0), start(2, 0), start(3, 0)})}
				out := r.run(1000)
				if len(out) != 2 {
					t.Fatalf("%v, steps of %v s: the draw goes %v", times, step, out)
				}
				near(t, "what is drawn at first", out[0].total, after*25000, 1e-6)
				near(t, "what is drawn in the end", out[1].total, 0.95*25000, 1e-6)
				late := step
				if exact {
					late = 0
				}
				if at := out[1].at; at < want-1e-6 || at > want+late+1e-6 {
					t.Errorf("%v, steps of %v s: it holds after %v s, want %v", times, step, at, want)
				}
			}
		}
	}
}

// A load that goes up and down by the second, at 1.3 and 0.7 of the limit, has a mean of 1. Capped to 0.95 in all it draws 0.825
// in the mean. That is let go by 0.05 at a time, which is half as much in the mean. A window of 7 s sees 3.5 swings, so at 0.875
// the mean that the loop has goes up to 0.90 with every swing, and there it ends.
func TestALoadThatSwingsIsNotMadeToSwingMore(t *testing.T) {
	l := loop(t, four())
	r := trial{loop: l, step: 0.25, state: l.Rest(25000, []float64{6250, 6250, 6250, 6250}),
		wants: func(_ int, at float64) float64 {
			if math.Mod(at, 2) < 1 {
				return 1.3 * 6250
			}
			return 0.7 * 6250
		}}
	r.run(1)
	r.run(10)
	near(t, "the cap", r.loop.Caps(r.state)[0], 0.95*6250, 0.02*6250)
	before := r.loop.Caps(r.state)[0]
	for range 600 {
		r.run(r.at + 1)
		now := r.loop.Caps(r.state)[0]
		if now < before {
			t.Fatalf("after %v s it cut again, from %v to %v", r.at, before, now)
		}
		before = now
	}
	near(t, "the mean in the end", r.state.Drawn.Mean(0, 6), 0.875*25000, 1e-6)
}

// By hand: 1200 W are drawn for a limit of 1000, so 250 are to go. By the weights 2, 1, 1 that is 125, 62.5 and 62.5, but the
// first has only 100 above its floor and the third 10. The second gives the other 140.
func TestWhatOneHasNotTheOthersGive(t *testing.T) {
	spec := four()
	spec.Limit = 1000
	spec.Members = []Member{{Weight: 2, Floor: 300, Most: 500}, {Weight: 1, Most: 500}, {Weight: 1, Floor: 290, Most: 500},
		{Weight: 0, Most: 500}}
	draws := []float64{400, 400, 300, 50}
	l := loop(t, spec)
	s := l.Rest(1200, draws)
	if in := l.ChangesIn(s, 1200); in != 0 {
		t.Errorf("it decides after %v s", in)
	}
	s = l.Step(s, 1200, draws, 0.5)
	if caps := l.Caps(s); !math.IsInf(slices.Min(caps), 1) {
		t.Errorf("before the delay is over the caps are %v", caps)
	}
	near(t, "the time until they are in force", l.ChangesIn(s, 1200), 0.5, 1e-12)
	s = l.Step(s, 1200, draws, 0.5)
	if caps := l.Caps(s); caps[0] != 300 || math.Abs(caps[1]-260) > 1e-9 || caps[2] != 290 || !math.IsInf(caps[3], 1) {
		t.Errorf("the caps are %v", caps)
	}
	if s.Short != 0 {
		t.Errorf("it is short of %v W", s.Short)
	}

	// With floors of 380, 380 and 290 they have 50 W of the 250.
	spec.Members[0].Floor, spec.Members[1].Floor = 380, 380
	l = loop(t, spec)
	s = l.Step(l.Rest(1200, draws), 1200, draws, 1)
	near(t, "what it is short of", s.Short, 200, 1e-9)
	if caps := l.Caps(s); caps[0] != 380 || caps[1] != 380 || caps[2] != 290 {
		t.Errorf("the caps are %v", caps)
	}
	// There it stays, however long it goes on, and looks again after each window.
	draws = []float64{380, 380, 290, 50}
	near(t, "the time until it looks again", l.ChangesIn(l.Step(s, 1150, draws, 7), 1150), 7, 1e-9)
	held := l.Step(s, 1150, draws, 1000)
	if !slices.Equal(held.Caps, s.Caps) || held.Next != nil {
		t.Errorf("it has %+v", held)
	}
	near(t, "what it is short of", held.Short, 200, 1e-9)
	// Once the draw is low the caps go up, and nothing is short.
	if up := l.Step(held, 500, []float64{150, 150, 150, 50}, 100); up.Short != 0 || !(up.Caps[0] > 380) {
		t.Errorf("it has %+v", up)
	}
}

// Devices that draw a tenth more than their caps are at 1.045 of the limit after the first cut. The second takes 0.095 / 4 off
// each cap, which are then 0.855 in all, and 0.9405 are drawn.
func TestDevicesThatDrawMoreThanTheirCaps(t *testing.T) {
	l := loop(t, four())
	r := trial{loop: l, step: 1, above: 1.1, wants: alike(7900), state: l.Rest(15000, []float64{3750, 3750, 3750, 3750})}
	out := r.run(500)
	if len(out) != 3 {
		t.Fatalf("the draw goes %v", out)
	}
	near(t, "the draw after one cut", out[1].total, 1.045*25000, 1e-6)
	near(t, "the draw after two", out[2].total, 0.9405*25000, 1e-6)
}

// Three of four want 7900 W for good, and the fourth goes down to 2500 W. By hand, in parts of the limit: capped, they draw
// 3 x 0.2375 + 0.1 = 0.8125, and each step up of 0.05 gives a quarter to the fourth, which does not take it: 0.85, 0.8875,
// 0.925. That is not below 0.90, so there it ends, and never comes to where it would cut again.
func TestItLetsGoInSteps(t *testing.T) {
	l := loop(t, four())
	fourth := 7900.0
	r := trial{loop: l, step: 1, exact: true, state: l.Rest(31600, []float64{7900, 7900, 7900, 7900}),
		wants: func(i int, _ float64) float64 {
			if i == 3 {
				return fourth
			}
			return 7900
		}}
	r.run(100)
	fourth = 2500
	out := r.run(2000)
	want := []float64{0.8125, 0.85, 0.8875, 0.925}
	if len(out) != len(want) {
		t.Fatalf("the draw goes %v", out)
	}
	for i, one := range out {
		near(t, "the draw", one.total, want[i]*25000, 1e-6)
		// Each step waits until the last one is in force, seen, and has lasted.
		if apart := 30. + 1 + 7; i > 1 && math.Abs(one.at-out[i-1].at-apart) > 1.01 {
			t.Errorf("the steps are %v s apart, want %v", one.at-out[i-1].at, apart)
		}
	}

	// All of them go down, and in the end none has a cap.
	r.wants = alike(2500)
	r.run(5000)
	if caps := l.Caps(r.state); !math.IsInf(slices.Min(caps), 1) {
		t.Errorf("the caps are %v", caps)
	}
	if in := l.ChangesIn(r.state, 10000); !math.IsInf(in, 1) {
		t.Errorf("without a cap it still does something in %v s", in)
	}
}

func TestNewRefuses(t *testing.T) {
	for name, change := range map[string]func(*Spec){
		"no limit":                       func(s *Spec) { s.Limit = 0 },
		"a target where it cuts":         func(s *Spec) { s.Target = s.Cut },
		"a release at the target":        func(s *Spec) { s.Release = s.Target },
		"no release":                     func(s *Spec) { s.Release = 0 },
		"no window":                      func(s *Spec) { s.Window = 0 },
		"a delay without an end":         func(s *Spec) { s.Delay = math.Inf(1) },
		"a hold that is no number":       func(s *Spec) { s.Hold = math.NaN() },
		"no step up":                     func(s *Spec) { s.Raise = 0 },
		"a step from release to the cut": func(s *Spec) { s.Raise = 0.08 },
		"a floor above the most":         func(s *Spec) { s.Members[1].Floor = 9001 },
		"no member with a weight":        func(s *Spec) { s.Members = []Member{{Most: 1}} },
	} {
		s := four()
		change(&s)
		if _, err := New(s); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
}

// Over random loops, loads and steps: a state is only changed by its own step, goes to JSON and back, and no cap is below a
// floor. The hash shows that the results have the same bits on every processor.
func TestTheSameBitsEverywhere(t *testing.T) {
	const want = "83233223ee24ce85"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(5, 5))
	part := func(from, to float64) float64 { return from + float64(random.Float64()*(to-from)) }
	cuts, ups := 0, 0
	for range 300 {
		spec := Spec{Limit: 1000, Cut: 0.97, Target: part(0.92, 0.96), Release: 0.9, Window: part(0.5, 9), Delay: part(0, 9),
			Hold: part(0, 20), Raise: part(0.01, 0.06)}
		n := 1 + random.IntN(5)
		for range n {
			spec.Members = append(spec.Members, Member{Weight: part(0.1, 2), Floor: part(0, 50), Most: 1000})
		}
		l := loop(t, spec)
		drawn := make([]float64, n)
		s := l.Rest(0, drawn)
		level := 1.0
		for range 100 {
			if random.IntN(20) == 0 {
				level = part(0.2, 1.6)
			}
			caps := l.Caps(s)
			for i := range drawn {
				drawn[i] = min(float64(level*part(900, 1100))/float64(n), caps[i])
			}
			saved, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			seconds := part(0.1, 5)
			next := l.Step(s, total(drawn), drawn, seconds)
			var back State
			if err := json.Unmarshal(saved, &back); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(l.Step(back, total(drawn), drawn, seconds), next) {
				t.Fatal("a state that was given has changed, or JSON has changed it")
			}
			for i, m := range spec.Members {
				if next.Caps[i] < m.Floor || next.Caps[i] > m.Most {
					t.Fatalf("a cap of %v for %+v", next.Caps[i], m)
				}
				if next.Caps[i] < s.Caps[i] {
					cuts++
				} else if next.Caps[i] > s.Caps[i] {
					ups++
				}
			}
			s = next
			bits.Add(s.Caps...)
			bits.Add(s.Left, s.Low, s.Short)
		}
	}
	if cuts < 100 || ups < 100 {
		t.Errorf("only %d cuts and %d steps up were tried", cuts, ups)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
