// SPDX-License-Identifier: Apache-2.0

package feeds

import (
	"math"
	"math/cmplx"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/loss"
)

// Loads on the lines of a breaker of 3000 W, by hand: each pole may carry 1000 VA.
func TestLoadsOnLines(t *testing.T) {
	root := math.Sqrt(3)
	for _, c := range []struct {
		name  string
		lines []Line
		watts []float64
		load  [3]float64
	}{
		{"one on L1", []Line{L1}, []float64{500}, [3]float64{0.5, 0, 0}},
		{"one between two", []Line{L2L3}, []float64{500}, [3]float64{0, 0.5 / root, 0.5 / root}},
		{"alike to neutral", []Line{L1, L2, L3}, []float64{900, 900, 900}, [3]float64{0.9, 0.9, 0.9}},
		{"alike between lines", []Line{L1L2, L2L3, L3L1}, []float64{900, 900, 900}, [3]float64{0.9, 0.9, 0.9}},
		{"not alike", []Line{L1, L2, L3}, []float64{1200, 900, 900}, [3]float64{1.2, 0.9, 0.9}},
		// L1: 500 in step and 1000 between two, which is 500 more in step and 500/sqrt(3) across.
		{"both sorts", []Line{L1, L1L2}, []float64{500, 1000}, [3]float64{math.Hypot(1, 0.5/root), 1 / root, 0}},
		{"three lines", []Line{AllLines, L2}, []float64{600, 300}, [3]float64{0.2, 0.5, 0.2}},
	} {
		feeds, in := []Feed{{From: Mains, Breaker: rack(t), Rating: 3000}}, Input{On: []bool{true}, Drawn: []float64{0}}
		for i, on := range c.lines {
			feeds = append(feeds, Feed{From: 0, Line: on})
			in.On, in.Drawn = append(in.On, true), append(in.Drawn, c.watts[i])
		}
		made := tree(t, feeds...)
		_, now := made.Rest(made.Start(), in)
		for p, want := range c.load {
			near(t, c.name+": a pole", now[0].Lines[p].Apparent()/1000, want, 1e-12)
			near(t, c.name+": its heat", now[0].Lines[p].MeanSquare, want*want, 1e-12)
		}
		near(t, c.name+": the load", now[0].Load, slices.Max(c.load[:]), 1e-12)
	}
}

// The first pole that is too hot opens all three, at the instant that its own load gives, however the steps are cut.
func TestTheWorstPoleOpensABreaker(t *testing.T) {
	b := rack(t)
	made := tree(t, Feed{From: Mains, Breaker: b, Rating: 3000}, Feed{From: 0, Line: L1}, Feed{From: 0, Line: L2},
		Feed{From: 0, Line: L3})
	in := Input{On: []bool{true, true, true, true}, Drawn: []float64{0, 400, 400, 400}}
	start, _ := made.Rest(made.Start(), in)
	want := b.TripsIn(b.Rest(0.16), 1.5*1.5)
	for _, longest := range []float64{1, 7, 1e5} {
		s, at, last := start, 0.0, 0.0
		in.Drawn = []float64{0, 400, 1500, 400} // 2300 W of 3000
		for !s.Breakers[0].Open && at < 1e4 {
			next, now, took := made.Step(s, in, longest)
			early, late := made.OpensIn(0, s, now[0])
			if math.Abs(at+early-want) > 1e-6 {
				t.Fatalf("after %v s it says %v more, want %v in all", at, early, want)
			}
			if _, alone := b.OpensIn(breaker.State{Heat: s.Poles[0][1]}, now[0].Lines[1].MeanSquare); late != alone {
				t.Fatalf("after %v s it opens late in %v s, want %v as the pole that is worst", at, late, alone)
			}
			s, at, last = next, at+took, took
		}
		near(t, "when it opens", at, want, 1e-6)
		if last == 0 {
			t.Error("the step that ended there left it closed")
		}
		if s.Poles[0][1] != s.Breakers[0].Heat || !(s.Poles[0][0][0] < s.Poles[0][1][0]) || s.Poles[0][0] != s.Poles[0][2] {
			t.Errorf("the poles have %v, and the breaker %v", s.Poles[0], s.Breakers[0])
		}
		if start.Poles[0][1] == s.Poles[0][1] || made.Live(s, in.On)[1] {
			t.Error("the state that was given has changed, or something is live behind an open breaker")
		}
	}
}

// A swing heats the poles that it is on. That of two jobs on two lines adds up nowhere.
func TestSwingsOnLines(t *testing.T) {
	made := tree(t, Feed{From: Mains, Breaker: rack(t), Rating: 3000}, Feed{From: 0, Line: L1}, Feed{From: 0, Line: L1L2})
	in := Input{On: []bool{true, true, true}, Drawn: []float64{0, 500, 0},
		Swings: []Swing{{[]float64{0, 200, 0}, 1}, {[]float64{0, 0, 300}, 0.5}, {[]float64{300, 0, 0}, 1}}}
	_, now := made.Rest(made.Start(), in)
	for p, want := range []float64{0.25 + 0.04 + 0.03*0.5 + 0.01, 0.03*0.5 + 0.01, 0.01} {
		near(t, "the mean square of a pole", now[0].Lines[p].MeanSquare, want, 1e-12)
	}
	near(t, "that of the breaker", now[0].MeanSquare, 0.315, 1e-12)
	near(t, "its load", now[0].Load, 0.5, 1e-12)
}

// A UPS draws from its three lines alike, whatever is on those that it makes.
func TestAUPSDrawsFromLinesAlike(t *testing.T) {
	b := rack(t)
	made := tree(t, Feed{From: Mains, Breaker: b, Rating: 30000}, Feed{From: 0, UPS: box(t, 0)},
		Feed{From: 1, Breaker: b, Rating: 30000}, Feed{From: 2, Line: L3})
	in := Input{On: []bool{true, true, true, true}, Drawn: []float64{0, 0, 0, 3000},
		Swings: []Swing{{[]float64{0, 0, 0, 3000}, 1}}}
	_, now := made.Rest(made.Start(), in)
	near(t, "behind it", now[2].Lines[2].MeanSquare, 0.18, 1e-12)
	near(t, "behind it, a line without a load", now[2].Lines[0].MeanSquare, 0, 0)
	for _, pole := range now[0].Lines {
		near(t, "before it", pole.Watts, now[1].Drawn/3, 1e-9)
		near(t, "the heat before it", pole.MeanSquare, now[0].Load*now[0].Load+0.01, 1e-12)
	}
}

func TestLinesThatAreRefused(t *testing.T) {
	for name, feeds := range map[string][]Feed{
		"no such line":       {{From: Mains, Line: L3L1 + 1}},
		"a line of a line":   {{From: Mains, Line: L1}, {From: 0, Line: L1}},
		"further behind it":  {{From: Mains, Line: L1L2}, {From: 0}, {From: 1, Line: L1}},
		"a switch to one":    {{From: Mains}, {From: Mains, Line: L1}, {From: 0, Switch: &Switch{Other: 1}}},
		"a switch from one":  {{From: Mains}, {From: Mains, Line: L1}, {From: 1, Switch: &Switch{Other: 0}}},
		"a line of a switch": {{From: Mains, Line: L2}, {From: Mains, Line: L1}, {From: 1, Line: L1, Switch: &Switch{Other: 0}}},
	} {
		if _, err := New(feeds); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
	made := tree(t, Feed{From: Mains, Line: L1})
	for name, how := range map[string]func(*State){
		"no poles":  func(s *State) { s.Poles = nil },
		"cold ones": func(s *State) { s.Poles[0][2][1] = -1 },
		"no number": func(s *State) { s.Poles[0][0][0] = math.NaN() },
	} {
		s := made.Start()
		if how(&s); made.Fits(s) {
			t.Errorf("%s: it was taken", name)
		}
	}
}

// Against currents that are added as vectors: a load between two lines draws P / (V sqrt(3)) in step with the voltage between
// them.
func TestLinesAgainstVectors(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 3))
	volts := [3]complex128{1, cmplx.Rect(1, -2*math.Pi/3), cmplx.Rect(1, 2*math.Pi/3)}
	between := 0
	for range 2000 {
		feeds := make([]Feed, 1+random.IntN(12))
		in := Input{On: make([]bool, len(feeds)), Drawn: make([]float64, len(feeds))}
		three := make([]bool, len(feeds))
		for i := range feeds {
			feeds[i] = Feed{From: random.IntN(i+1) - 1, Rated: 1e5}
			if random.IntN(3) == 0 {
				feeds[i].Loss = loss.Curve{Fixed: 0.01, Linear: 0.01, Square: 0.02}
			}
			if all := feeds[i].From == Mains || three[feeds[i].From]; all {
				feeds[i].Line = Line(max(random.IntN(10)-3, 0))
				three[i] = feeds[i].Line == AllLines
			}
			in.On[i], in.Drawn[i] = random.IntN(8) > 0, random.Float64()*2e4
		}
		made := tree(t, feeds...)
		_, now := made.Rest(made.Start(), in)
		currents := make([][3]complex128, len(feeds))
		for i := len(feeds) - 1; i >= 0; i-- {
			if !now[i].Live {
				if now[i] != (Now{}) {
					t.Fatalf("dark, it does %+v", now[i])
				}
				continue
			}
			if made.ThreeLines(i) != (three[i] && slices.ContainsFunc(feeds, func(f Feed) bool { return f.Line != AllLines })) {
				t.Fatal("it does not know which feeds have three lines")
			}
			if three[i] {
				of := in.Drawn[i] + now[i].Drawn - now[i].Given
				for p, v := range volts {
					currents[i][p] += v * complex(of/3, 0)
					if made.ThreeLines(i) {
						near(t, "the current of a line", now[i].Lines[p].Apparent(), cmplx.Abs(currents[i][p]),
							1e-9*(1+now[i].Drawn))
					}
				}
			}
			from := feeds[i].From
			if from == Mains || !three[from] {
				continue
			}
			switch on := feeds[i].Line; {
			case on == AllLines:
				for p := range volts {
					currents[from][p] += currents[i][p]
				}
			case on <= L3:
				currents[from][on-L1] += volts[on-L1] * complex(now[i].Drawn, 0)
			default:
				a := int(on - L1L2)
				z := (a + 1) % 3
				current := (volts[a] - volts[z]) / 3 * complex(now[i].Drawn, 0)
				currents[from][a] += current
				currents[from][z] -= current
				between++
			}
		}
	}
	if between < 400 {
		t.Errorf("only %d were between two lines", between)
	}
}
