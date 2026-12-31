// SPDX-License-Identifier: Apache-2.0

package feeds

import (
	"errors"
	"fmt"
	"math"
)

// Switch turns a feed from the one that it hangs on, its first, to another, and back. All times are in seconds.
type Switch struct {
	Other   int     // the feed that it turns to, by its number
	Waits   float64 // how long the first has to be dark until the switch calls for a generator, and turns once the other is live
	Gap     float64 // for how long it gives nothing when it turns. 0 for one that never lets go of both
	Returns float64 // how long the first has to be live again until it turns back. At once if the other is dark
}

// Generator gives power once it has run for Starts seconds. It runs while a switch calls for it: one that has it, or what hangs
// on it, as its other, and whose first is dark or that has turned to it. It stops as soon as none does.
type Generator struct{ Starts float64 }

// SwitchState is what a switch remembers.
type SwitchState struct {
	Other bool `json:"other,omitempty"` // it has turned to the other
	// Seconds that are left: until it turns if the one that it does not hang on stays as it is, and in which it gives nothing.
	Wait float64 `json:"wait,omitempty"`
	Gap  float64 `json:"gap,omitempty"`
}

func (w *Switch) check() error {
	for _, seconds := range []float64{w.Waits, w.Gap, w.Returns} {
		if !(seconds >= 0 && seconds < math.Inf(1)) {
			return errors.New("its switch has a time below 0, or without an end")
		}
	}
	return nil
}

// turned returns the state as a step begins with it, where a switch turns.
func (w *Switch) turned(s SwitchState, first, other bool) SwitchState {
	switch {
	case s.Gap > 0:
	case !s.Other && !first && other && s.Wait == 0:
		return SwitchState{true, w.Returns, w.Gap}
	case s.Other && first && (!other || s.Wait == 0):
		return SwitchState{false, w.Waits, w.Gap}
	}
	return s
}

// calls tells whether a switch wants its other to have power.
func (s SwitchState) calls(first bool) bool { return s.Other || !first && s.Wait == 0 }

// waits tells whether the time that a switch waits is running.
func (s SwitchState) waits(first bool) bool { return s.Other == first && s.Wait > 0 }

func (w *Switch) step(s SwitchState, first bool, seconds float64) SwitchState {
	s.Gap = less(s.Gap, seconds)
	switch {
	case s.Other == first:
		s.Wait = less(s.Wait, seconds)
	case s.Other:
		s.Wait = w.Returns
	default:
		s.Wait = w.Waits
	}
	return s
}

// Fits tells whether a state could be one of this tree: it has the lists, and the times of switches and generators are such as
// they get.
func (t *Tree) Fits(s State) bool {
	is := t.Start()
	if len(s.Breakers) != len(is.Breakers) || len(s.UPS) != len(is.UPS) || len(s.Poles) != len(is.Poles) ||
		len(s.Switches) != len(is.Switches) ||
		len(s.Starts) != len(is.Starts) {
		return false
	}
	for _, three := range s.Poles {
		for _, heat := range three {
			if !within(heat[0], math.MaxFloat64) || !within(heat[1], math.MaxFloat64) {
				return false
			}
		}
	}
	for i, had := range s.Switches {
		most, gap := 0.0, 0.0
		if w := t.feeds[i].Switch; w != nil {
			if gap, most = w.Gap, w.Waits; had.Other {
				most = w.Returns
			}
		} else if had.Other {
			return false
		}
		if !within(had.Wait, most) || !within(had.Gap, gap) || !within(s.Starts[i], is.Starts[i]) {
			return false
		}
	}
	return true
}

func within(seconds, most float64) bool { return seconds >= 0 && seconds <= most }

func less(left, seconds float64) float64 {
	if left -= seconds; left < instant {
		return 0
	}
	return left
}

// view is how the feeds stand as a step begins.
type view struct {
	live     []bool
	switches []SwitchState // turned already
}

// from returns the feed that one hangs on now.
func (t *Tree) from(i int, switches []SwitchState) int {
	if w := t.feeds[i].Switch; w != nil && switches[i].Other {
		return w.Other
	}
	return t.feeds[i].From
}

// called returns for each generator whether it is called for.
func (t *Tree) called(v view) []bool {
	called := make([]bool, len(t.feeds))
	for i, f := range t.feeds {
		if f.Switch != nil && v.switches[i].calls(on(f.From, v.live)) {
			called[t.root(f.Switch.Other)] = true
		}
	}
	return called
}

// root follows a feed to the one of the mains that it hangs on first. Behind a switch that is no generator, by standsBy.
func (t *Tree) root(i int) int {
	for t.feeds[i].From != Mains {
		i = t.feeds[i].From
	}
	return i
}

// standsBy refuses generators that would start and stop for ever, or never start.
func (t *Tree) standsBy() error {
	called := make([]bool, len(t.feeds))
	for i, f := range t.feeds {
		if f.Switch == nil {
			continue
		}
		if t.feeds[t.root(f.From)].Generator != nil {
			return fmt.Errorf("feeds: the first of the switch feed %d hangs on a generator, which runs only while one is dark",
				i)
		}
		called[t.root(f.Switch.Other)] = true
	}
	for i, f := range t.feeds {
		if f.Generator != nil && !called[i] {
			return fmt.Errorf("feeds: feed %d is a generator that no switch calls for", i)
		}
	}
	return nil
}

// settle lets some seconds pass for the switches and generators.
func (t *Tree) settle(s *State, v view, in Input, seconds float64) {
	if !t.standby {
		return
	}
	called := t.called(v)
	for i, f := range t.feeds {
		switch {
		case f.Switch != nil:
			s.Switches[i] = f.Switch.step(v.switches[i], on(f.From, v.live), seconds)
		case f.Generator != nil && called[i] && in.On[i]:
			s.Starts[i] = less(s.Starts[i], seconds)
		case f.Generator != nil:
			s.Starts[i] = f.Generator.Starts
		}
	}
}

// turnsIn returns after how many seconds a switch or a generator does something by itself, or +Inf.
func (t *Tree) turnsIn(s State, v view, in Input) float64 {
	first := math.Inf(1)
	if !t.standby {
		return first
	}
	called := t.called(v)
	for i, f := range t.feeds {
		if f.Switch != nil {
			w := v.switches[i]
			if w.Gap > 0 {
				first = min(first, w.Gap)
			}
			if w.waits(on(f.From, v.live)) {
				first = min(first, w.Wait)
			}
		}
		if f.Generator != nil && called[i] && in.On[i] && s.Starts[i] > 0 {
			first = min(first, s.Starts[i])
		}
		if f.Generator != nil && !called[i] && s.Starts[i] == 0 { // it stops now, and what hangs on it is dark
			first = 0
		}
	}
	return max(first, soonest)
}

// restSwitches turns each switch to where it is after a long time, and starts the generators that are called for then.
func (t *Tree) restSwitches(s *State, in Input) {
	if !t.standby {
		return
	}
	for i, f := range t.feeds { // as if all ran: a switch that turns to one calls for it
		if f.Generator != nil {
			s.Starts[i] = 0
		}
	}
	live := make([]bool, len(t.feeds))
	for _, i := range t.order {
		f := t.feeds[i]
		if f.Switch != nil {
			switch first := on(f.From, live); {
			case first:
				s.Switches[i] = SwitchState{Wait: f.Switch.Waits}
			case on(f.Switch.Other, live), s.Switches[i].Other:
				s.Switches[i] = SwitchState{Other: true, Wait: f.Switch.Returns}
			default:
				s.Switches[i] = SwitchState{}
			}
		}
		fed := on(t.from(i, s.Switches), live)
		if f.UPS != nil {
			s.UPS[i] = f.UPS.Rest(s.UPS[i], fed, 0)
		}
		live[i] = t.gives(i, *s, in.On, fed)
	}
	called := t.called(view{live, s.Switches})
	for i, f := range t.feeds {
		if f.Generator != nil && (!called[i] || !in.On[i]) {
			s.Starts[i] = f.Generator.Starts
		}
	}
}
