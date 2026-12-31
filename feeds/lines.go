// SPDX-License-Identifier: Apache-2.0

package feeds

import (
	"fmt"
	"math"

	"github.com/sineferro/updraft/breaker"
)

// Line is where a feed is on the three lines of the one that it hangs on.
type Line uint8

// A feed has all three lines of its source, or one of them and neutral, or is between two.
const (
	AllLines Line = iota
	L1
	L2
	L3
	L1L2
	L2L3
	L3L1
)

// Pole is what one of three lines carries.
type Pole struct {
	Watts float64
	// What loads between two lines put on this one out of step with its voltage: the sum of their watts, with a sign by which of
	// the two it is. The current goes with the root of Watts^2 + Across^2 / 12.
	Across float64
	// Of the current as a part of what its pole of the breaker may carry. 0 without a breaker.
	MeanSquare float64
	Load       float64 // the same of a steady load: that current without its swings
}

func (p Pole) square() float64 { return float64(p.Watts*p.Watts) + float64(p.Across*p.Across)/12 }

// Apparent returns the current times the voltage to neutral, VA.
func (p Pole) Apparent() float64 { return math.Sqrt(p.square()) }

type poles [3]Pole

func (p *poles) evenly(watts float64) {
	for i := range p {
		p[i].Watts += watts / 3
	}
}

func (p *poles) add(q *poles) {
	for i := range p {
		p[i].Watts += q[i].Watts
		p[i].Across += q[i].Across
	}
}

// put adds a load that is on a line or between two.
func (p *poles) put(on Line, watts float64) {
	if on <= L3 {
		p[on-L1].Watts += watts
		return
	}
	a := on - L1L2
	b := (a + 1) % 3
	p[a].Watts += watts / 2
	p[b].Watts += watts / 2
	p[a].Across += watts
	p[b].Across -= watts
}

// threeLines finds the feeds that have all three lines, if any feed names a line. Else all lines are alike, and nobody asks.
func (t *Tree) threeLines() error {
	named := false
	for _, f := range t.feeds {
		if f.Line > L3L1 {
			return fmt.Errorf("feeds: there is no line %d", f.Line)
		}
		named = named || f.Line != AllLines
	}
	if !named {
		return nil
	}
	t.three = make([]bool, len(t.feeds))
	for _, i := range t.order {
		f := t.feeds[i]
		all := f.From == Mains || t.three[f.From]
		if f.Switch != nil && t.three[f.Switch.Other] != all {
			return fmt.Errorf("feeds: the switch of feed %d is between three lines and one", i)
		}
		if !all && f.Line != AllLines {
			return fmt.Errorf("feeds: feed %d names a line, and what it hangs on is on one already", i)
		}
		t.three[i] = all && f.Line == AllLines
	}
	return nil
}

// ThreeLines tells whether a feed has all three lines, in a tree in which some feed names one. Now.Lines is then what they carry.
func (t *Tree) ThreeLines(feed int) bool { return t.three != nil && t.three[feed] }

// LineOf returns the line that a feed is on as the switches stand, by its own or the first before it that names one.
func (t *Tree) LineOf(feed int, s State) Line {
	for ; feed != Mains; feed = t.from(feed, s.Switches) {
		if on := t.feeds[feed].Line; on != AllLines {
			return on
		}
	}
	return AllLines
}

// share works out what each line of a feed carries, once those of what hangs on it are summed in it, and tells its source.
func (t *Tree) share(i, from int, direct float64, now []Now) {
	f, its := t.feeds[i], &now[i]
	if t.three[i] {
		lines := (*poles)(&its.Lines)
		switch {
		case f.UPS != nil: // it makes new lines of its own, and draws from its source alike
			*lines = poles{}
			lines.evenly(its.Drawn)
		case !its.Live:
			*lines = poles{}
		default: // what hangs on it without a line has all three, and so has what is lost
			lines.evenly(direct + (its.Drawn - its.Given))
		}
		if its.Live && f.Breaker != nil {
			its.Load, its.MeanSquare = 0, 0
			for p := range lines {
				pole := &lines[p]
				pole.MeanSquare = pole.square() / float64(f.Rating/3*(f.Rating/3))
				pole.Load = math.Sqrt(pole.MeanSquare)
				its.MeanSquare = max(its.MeanSquare, pole.MeanSquare)
			}
			its.Load = math.Sqrt(its.MeanSquare)
		}
	}
	if from == Mains || !t.three[from] {
		return
	}
	to := (*poles)(&now[from].Lines)
	if f.Line != AllLines {
		to.put(f.Line, its.Drawn)
	} else {
		to.add((*poles)(&its.Lines))
	}
}

// swingLines is share for one swing: what hangs on a feed swings in step, and heats each pole by its own part.
func (t *Tree) swingLines(i, from int, direct, variance float64, amplitudes []float64, lines []poles, now []Now) {
	f := t.feeds[i]
	if t.three[i] {
		if f.UPS != nil {
			lines[i], direct = poles{}, amplitudes[i]
		}
		lines[i].evenly(direct)
		if f.Breaker != nil {
			now[i].MeanSquare = 0
			for p := range lines[i] {
				pole := &now[i].Lines[p]
				pole.MeanSquare += float64(lines[i][p].square() / float64(f.Rating/3*(f.Rating/3)) * variance)
				now[i].MeanSquare = max(now[i].MeanSquare, pole.MeanSquare)
			}
		}
	}
	switch {
	case from == Mains || !t.three[from]:
	case f.Line != AllLines:
		lines[from].put(f.Line, amplitudes[i])
	default:
		lines[from].add(&lines[i])
	}
}

// tripsIn is Breaker.TripsIn for the pole that opens first.
func (t *Tree) tripsIn(i int, s State, now *Now) float64 {
	b := t.feeds[i].Breaker
	if !t.ThreeLines(i) {
		return b.TripsIn(s.Breakers[i], now.MeanSquare)
	}
	first := math.Inf(1)
	for p, heat := range s.Poles[i] {
		first = min(first, b.TripsIn(breaker.State{Heat: heat}, now.Lines[p].MeanSquare))
	}
	return first
}

// OpensIn returns after how many seconds each reading opens the breaker of a feed if its load stays, by the pole that is first.
func (t *Tree) OpensIn(feed int, s State, now Now) (early, late float64) {
	b := t.feeds[feed].Breaker
	if !t.ThreeLines(feed) {
		return b.OpensIn(s.Breakers[feed], now.MeanSquare)
	}
	early, late = math.Inf(1), math.Inf(1)
	for p, heat := range s.Poles[feed] {
		e, l := b.OpensIn(breaker.State{Heat: heat}, now.Lines[p].MeanSquare)
		early, late = min(early, e), min(late, l)
	}
	return early, late
}

// heat takes a breaker to a new state by what each of its poles gets. One that opens takes the others with it, and what is
// told of the breaker is the most of each reading.
func (t *Tree) heat(i int, s *State, now *Now, one func(breaker.State, float64) breaker.State) {
	was := s.Breakers[i]
	if !t.ThreeLines(i) {
		s.Breakers[i] = one(was, now.MeanSquare)
		return
	}
	is := breaker.State{Open: was.Open}
	for p := range s.Poles[i] {
		pole := one(breaker.State{Open: was.Open, Heat: s.Poles[i][p]}, now.Lines[p].MeanSquare)
		s.Poles[i][p] = pole.Heat
		is.Open = is.Open || pole.Open
		for reading, heat := range pole.Heat {
			is.Heat[reading] = max(is.Heat[reading], heat)
		}
	}
	s.Breakers[i] = is
}
