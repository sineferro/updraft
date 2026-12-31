// SPDX-License-Identifier: Apache-2.0

package feeds

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/sineferro/updraft/loss"
)

const (
	utility = iota
	generator
	board
	load
)

// standby is a load behind a switch between a utility and a generator, with a breaker of 10 kW each.
func standby(t testing.TB, w Switch) *Tree {
	t.Helper()
	w.Other = generator
	b := rack(t)
	return tree(t, Feed{From: Mains, Breaker: b, Rating: 10000}, Feed{From: Mains, Breaker: b, Rating: 10000,
		Generator: &Generator{Starts: 12}}, Feed{From: utility, Switch: &w}, Feed{From: board})
}

// onto takes a tree on for some seconds, and returns what the feeds did last, and the instants at which the load came or went.
func onto(t testing.TB, made *Tree, s State, in Input, seconds, longest float64) (State, []Now, []float64) {
	t.Helper()
	var turns []float64
	var now []Now
	was := made.Live(s, in.On)[load]
	at := 0.0
	for steps := 0; seconds-at > 1e-9; steps++ {
		var took float64
		s, now, took = made.Step(s, in, min(longest, seconds-at))
		if now[load].Live != was {
			was, turns = !was, append(turns, at)
		}
		if at += took; steps > 1e5 {
			t.Fatal("it takes steps without an end")
		}
	}
	return s, now, turns
}

// By hand: the utility is lost, 3 s later the generator is called, 12 s later it runs, and after a gap of 0.5 s the load is on
// it.
// Once the utility is back it takes 60 s and another gap.
func TestAGeneratorTakesOver(t *testing.T) {
	for _, longest := range []float64{0.07, 1, 1000} {
		made := standby(t, Switch{Waits: 3, Gap: 0.5, Returns: 60})
		in := Input{On: []bool{true, true, true, true}, Drawn: []float64{0, 0, 0, 5000},
			Swings: []Swing{{[]float64{0, 0, 0, 2000}, 1}}}
		s, now := made.Rest(made.Start(), in)
		if now[utility].Drawn != 5000 || now[generator] != (Now{}) || s.Starts[generator] != 12 {
			t.Fatalf("at rest %+v", now)
		}
		in.On[utility] = false
		if made.Live(s, in.On)[load] {
			t.Error("the load is live without the utility")
		}
		s, now, turns := onto(t, made, s, in, 100, longest)
		if len(turns) != 1 {
			t.Fatalf("the load turned at %v", turns)
		}
		near(t, "the instant at which it is on the generator", turns[0], 15.5, 1e-5)
		near(t, "what the generator gives", now[generator].Given, 5000, 0)
		near(t, "how that warms its breaker", now[generator].MeanSquare, 0.25+0.04, 1e-12)
		if now[utility] != (Now{}) {
			t.Errorf("the utility does %+v", now[utility])
		}
		in.On[utility] = true
		s, now, turns = onto(t, made, s, in, 100, longest)
		if len(turns) != 2 || now[utility].Drawn != 5000 || now[generator] != (Now{}) || s.Starts[generator] != 12 {
			t.Fatalf("the load turned at %v, and now %+v, %+v", turns, now, s)
		}
		near(t, "the instant at which it turns back", turns[0], 60, 1e-5)
		near(t, "and is there", turns[1], 60.5, 1e-5)
	}
}

func TestAnInterruptedWaitBeginsAnew(t *testing.T) {
	made := standby(t, Switch{Waits: 3, Returns: 60})
	in := Input{On: []bool{false, true, true, true}, Drawn: make([]float64, 4)}
	s := made.Start()
	for range 3 { // too short to call, and then too short to start
		s, _, _ = onto(t, made, s, in, 2.9, 1)
		if s.Starts[generator] != 12 {
			t.Fatalf("it starts after 2.9 s: %+v", s)
		}
		in.On[utility] = true
		s, _, _ = onto(t, made, s, in, 0.1, 1)
		in.On[utility] = false
	}
	s, _, _ = onto(t, made, s, in, 14, 1)
	near(t, "until it runs", s.Starts[generator], 1, 1e-5)
	in.On[utility] = true
	s, now, turns := onto(t, made, s, in, 5, 1)
	if len(turns) != 0 || !now[load].Live || s.Starts[generator] != 12 || s.Switches[board].Other {
		t.Errorf("the utility is back, and there is %+v", s)
	}
	// Turned to the generator it goes back after 60 s in one piece.
	in.On[utility] = false
	s, _, _ = onto(t, made, s, in, 20, 1)
	in.On[utility] = true
	s, _, _ = onto(t, made, s, in, 59, 1)
	in.On[utility] = false
	s, _, _ = onto(t, made, s, in, 1, 1)
	in.On[utility] = true
	if s, _, _ = onto(t, made, s, in, 59, 1); !s.Switches[board].Other {
		t.Error("it is back before 60 s in one piece")
	}
	if s, _, turns = onto(t, made, s, in, 2, 1); s.Switches[board].Other || len(turns) != 0 {
		t.Errorf("it is not back, or let go, which it does not without a gap: %v", turns)
	}
}

// What is wrong with the generator leaves the load dark, and one that fails under a load sends it back at once.
func TestAGeneratorThatFails(t *testing.T) {
	made := standby(t, Switch{Waits: 3, Returns: 60})
	in := Input{On: []bool{false, false, true, true}, Drawn: []float64{0, 0, 0, 5000}}
	s, now, _ := onto(t, made, made.Start(), in, 1000, 10)
	if now[load].Live || s.Starts[generator] != 12 || s.Switches[board].Other {
		t.Errorf("it is off: %+v", s)
	}
	in.On[generator] = true
	s, now, turns := onto(t, made, s, in, 30, 10)
	if !now[load].Live || math.Abs(turns[0]-12) > 1e-5 {
		t.Errorf("it is on again, and the load turned at %v", turns)
	}
	in.Drawn[load] = 15500 // which opens its breaker after 60 s if cold
	s, now, _ = onto(t, made, s, in, 200, 10)
	if now[load].Live || !s.Breakers[generator].Open || !s.Switches[board].Other {
		t.Errorf("over its rating %+v", s)
	}
	in.On[utility] = true
	if _, now, turns = onto(t, made, s, in, 1, 1); !now[load].Live || len(turns) != 0 {
		t.Errorf("the utility is back, and the load turned at %v", turns)
	}
}

func TestSwitchesAtRest(t *testing.T) {
	made := standby(t, Switch{Waits: 3, Gap: 1, Returns: 60})
	in := Input{On: []bool{false, true, true, true}, Drawn: []float64{0, 0, 0, 5000}}
	s, now := made.Rest(made.Start(), in)
	if now[generator].Given != 5000 || !s.Switches[board].Other || !now[load].Live || !made.Fits(s) {
		t.Errorf("without the utility %+v, %+v", now, s)
	}
	if next, _, _ := made.Step(s, in, 100); next.Switches[board] != s.Switches[board] || next.Starts[generator] != 0 {
		t.Errorf("a rest does not stay: %+v", next)
	}
	in.On[utility] = true
	if s, now = made.Rest(s, in); now[utility].Given != 5000 || s.Switches[board].Other || s.Starts[generator] != 12 {
		t.Errorf("with the utility %+v, %+v", now, s)
	}
	in.On[utility], in.On[generator] = false, false
	if s, now = made.Rest(s, in); now[load].Live || s.Starts[generator] != 12 {
		t.Errorf("with neither %+v, %+v", now, s)
	}
	in.On[generator] = true // from here it only has to start
	if _, _, turns := onto(t, made, s, in, 30, 100); len(turns) != 1 || math.Abs(turns[0]-13) > 1e-5 {
		t.Errorf("the load turned at %v", turns)
	}
}

func TestSwitchesThatAreRefused(t *testing.T) {
	gen := &Generator{Starts: 12}
	to := func(other int) *Switch { return &Switch{Other: other} }
	if _, err := New([]Feed{{From: Mains}, {From: Mains, Generator: gen}, {From: 1}, {From: 0, Switch: to(2)}}); err != nil {
		t.Fatal(err) // a generator behind a board of its own
	}
	for name, feeds := range map[string][]Feed{
		"one on the mains":         {{From: Mains}, {From: Mains, Switch: to(0)}},
		"to the mains":             {{From: Mains}, {From: 0, Switch: to(Mains)}},
		"to none that there is":    {{From: Mains}, {From: 0, Switch: to(2)}},
		"between one":              {{From: Mains}, {From: 0, Switch: to(0)}},
		"a ring by its other":      {{From: Mains}, {From: 0, Switch: to(2)}, {From: 1}},
		"a time below 0":           {{From: Mains}, {From: Mains}, {From: 0, Switch: &Switch{Other: 1, Gap: -1}}},
		"a time without an end":    {{From: Mains}, {From: Mains}, {From: 0, Switch: &Switch{Other: 1, Waits: math.Inf(1)}}},
		"no time":                  {{From: Mains}, {From: Mains}, {From: 0, Switch: &Switch{Other: 1, Returns: math.NaN()}}},
		"a UPS":                    {{From: Mains}, {From: Mains}, {From: 0, Switch: to(1), UPS: box(t, 0)}},
		"a generator on a feed":    {{From: Mains}, {From: 0, Generator: gen}, {From: 0, Switch: to(1)}},
		"a generator and a UPS":    {{From: Mains}, {From: Mains, Generator: gen, UPS: box(t, 0)}, {From: 0, Switch: to(1)}},
		"at once":                  {{From: Mains}, {From: Mains, Generator: &Generator{}}, {From: 0, Switch: to(1)}},
		"never":                    {{From: Mains}, {From: Mains, Generator: &Generator{math.Inf(1)}}, {From: 0, Switch: to(1)}},
		"a generator nobody calls": {{From: Mains}, {From: Mains, Generator: gen}},
		"a generator as the first": {{From: Mains}, {From: Mains, Generator: gen}, {From: 1}, {From: 2, Switch: to(0)},
			{From: 0, Switch: to(1)}},
	} {
		if _, err := New(feeds); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
	made := standby(t, Switch{Waits: 3, Gap: 1, Returns: 60})
	for name, spoil := range map[string]func(*State){
		"no switches":        func(s *State) { s.Switches = nil },
		"no generators":      func(s *State) { s.Starts = nil },
		"no breakers":        func(s *State) { s.Breakers = nil },
		"a wait too long":    func(s *State) { s.Switches[board].Wait = 4 },
		"a wait below 0":     func(s *State) { s.Switches[board].Wait = -1 },
		"no wait":            func(s *State) { s.Switches[board].Wait = math.NaN() },
		"a gap too long":     func(s *State) { s.Switches[board].Gap = 2 },
		"a start too long":   func(s *State) { s.Starts[generator] = 13 },
		"a start below 0":    func(s *State) { s.Starts[generator] = -1 },
		"one without switch": func(s *State) { s.Switches[load].Other = true },
	} {
		s := made.Start()
		if spoil(&s); made.Fits(s) {
			t.Errorf("%s: it fits", name)
		}
	}
}

// Over many networks, with feeds that go and come: what the sources give is what is drawn, lost and charged, no state is one
// that would be refused, the end of time is reached, and a rest is one.
func TestNothingIsLostBehindSwitches(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 9))
	b, turned, ran, tried := rack(t), 0, 0, 0
	for tried < 1500 {
		feeds := []Feed{{From: Mains, Rated: 1}, {From: Mains, Rated: 1, Generator: &Generator{Starts: 1 + 9*random.Float64()}}}
		for i := 2; i < 3+random.IntN(9); i++ {
			f := Feed{From: random.IntN(i), Rated: 50000, Loss: loss.Curve{Fixed: 0.01 * random.Float64()}}
			switch random.IntN(5) {
			case 0, 1:
				f.Switch = &Switch{Other: random.IntN(i), Waits: float64(random.IntN(4)), Gap: float64(random.IntN(2)),
					Returns: float64(random.IntN(20))}
			case 2:
				f.Breaker, f.Rating = b, 5000+20000*random.Float64()
			case 3:
				f = Feed{From: f.From, UPS: box(t, float64(random.IntN(2)))}
			}
			feeds = append(feeds, f)
		}
		made, err := New(feeds)
		if err != nil {
			continue
		}
		tried++
		in := Input{On: slices.Repeat([]bool{true}, len(feeds)), Drawn: make([]float64, len(feeds))}
		for i := range in.Drawn {
			in.Drawn[i] = 5000 * random.Float64()
		}
		s := made.Start()
		for range 12 {
			i := random.IntN(len(feeds))
			in.On[i] = !in.On[i]
			at := 0.0
			for steps := 0; 30-at > 1e-9; steps++ {
				if steps > 1000 {
					t.Fatalf("1000 steps in %v s: %+v", at, s)
				}
				next, now, took := made.Step(s, in, 30-at)
				sources, sinks := 0.0, 0.0
				for i, one := range now {
					if feeds[i].From == Mains {
						sources += one.Drawn
					}
					if one.Live {
						sinks += in.Drawn[i]
					}
					switch {
					case feeds[i].UPS != nil: // what it loses, and what charges it, less what its battery gives
						sinks += one.Drawn - one.Given
					case one.Live:
						sinks += feeds[i].Loss.Watts(feeds[i].Rated, one.Given)
					}
				}
				near(t, "what the sources give", sources, sinks, 1e-9*(1+sources))
				if !made.Fits(next) {
					t.Fatalf("%+v does not fit", next)
				}
				for i := range next.Switches {
					if next.Switches[i].Other != s.Switches[i].Other {
						turned++
					}
				}
				if now[1].Given > 0 {
					ran++
				}
				s, at = next, at+took
			}
			rest, _ := made.Rest(s, in)
			live := made.Live(rest, in.On)
			after := rest
			for range 5 {
				if after, _, _ = made.Step(after, Input{On: in.On, Drawn: make([]float64, len(feeds))}, 50); !slices.Equal(live,
					made.Live(after, in.On)) || !slices.Equal(rest.Starts, after.Starts) {
					t.Fatalf("a rest does not stay: %+v, %+v", rest, after)
				}
			}
		}
	}
	if turned < 1000 || ran < 1000 {
		t.Errorf("switches turned %d times, and a generator gave in %d steps", turned, ran)
	}
}

// Between two utilities it waits too, ends a gap that it has begun, and stays where it is without either.
func TestASecondUtility(t *testing.T) {
	made := tree(t, Feed{From: Mains}, Feed{From: Mains},
		Feed{From: utility, Switch: &Switch{Other: 1, Waits: 3, Gap: 2, Returns: 60}}, Feed{From: board})
	in := Input{On: []bool{false, true, true, true}, Drawn: make([]float64, 4)}
	s, now, turns := onto(t, made, made.Start(), in, 4, 1)
	if len(turns) != 0 || now[load].Live || !s.Switches[board].Other {
		t.Errorf("in the gap %+v", s)
	}
	near(t, "what is left of the gap", s.Switches[board].Gap, 1, 1e-5)
	in.On[utility], in.On[1] = true, false
	s, _, turns = onto(t, made, s, in, 10, 1)
	if len(turns) != 1 || s.Switches[board].Other {
		t.Fatalf("the load turned at %v: %+v", turns, s)
	}
	near(t, "the rest of the gap, and another", turns[0], 3, 1e-5)
	in.On[utility], in.On[1] = false, true
	s, _ = made.Rest(s, in)
	in.On[1] = false
	if s, now = made.Rest(s, in); now[load].Live || !s.Switches[board].Other || !made.Fits(s) {
		t.Errorf("without either %+v", s)
	}
}

// What hangs on the generator itself is live as long as that runs, in steps of any length.
func TestAGeneratorStopsAtOnce(t *testing.T) {
	for _, longest := range []float64{1, 1000} {
		made := tree(t, Feed{From: Mains}, Feed{From: Mains, Generator: &Generator{Starts: 12}},
			Feed{From: utility, Switch: &Switch{Other: generator, Waits: 3, Returns: 60}}, Feed{From: generator})
		in := Input{On: []bool{false, true, true, true}, Drawn: []float64{0, 0, 0, 5000}}
		s, _, turns := onto(t, made, made.Start(), in, 100, longest)
		if len(turns) != 1 || math.Abs(turns[0]-15) > 1e-5 {
			t.Errorf("it came at %v", turns)
		}
		in.On[utility] = true
		if _, _, turns = onto(t, made, s, in, 1500, longest); len(turns) != 1 || math.Abs(turns[0]-60) > 1e-5 {
			t.Errorf("it went at %v", turns)
		}
	}
}

// A switch behind a switch calls for what is behind its own other, and leaves it to the first to call for the first's.
func TestASwitchCallsNoFurtherThanTheNext(t *testing.T) {
	const (
		mains = iota
		far
		near1
		inner
		outer
	)
	at := func(other int) *Switch { return &Switch{Other: other, Waits: 1, Gap: 0, Returns: 1} }
	made := tree(t, Feed{From: Mains}, Feed{From: Mains, Generator: &Generator{Starts: 10}},
		Feed{From: Mains}, Feed{From: near1, Switch: at(far)}, Feed{From: mains, Switch: at(inner)})
	in := Input{On: []bool{false, true, true, true, true}, Drawn: make([]float64, 5)}
	s := made.Start()
	for range 100 {
		s, _, _ = made.Step(s, in, 1)
	}
	if s.Starts[far] == 0 || !made.Live(s, in.On)[outer] {
		t.Errorf("the outer one is on the inner one, which has power, and yet the generator runs: %+v", s)
	}
	in.On[near1] = false
	for range 100 {
		s, _, _ = made.Step(s, in, 1)
	}
	if s.Starts[far] != 0 || !made.Live(s, in.On)[outer] {
		t.Errorf("the inner one is dark too, and no generator runs: %+v", s)
	}
}
