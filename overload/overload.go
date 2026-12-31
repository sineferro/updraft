// SPDX-License-Identifier: Apache-2.0

// Package overload has the limits of a supply, a power shelf or a UPS: it goes off when its mean load over some time exceeds a
// level, and may come back by itself. It counts the mean of the load, and not of its square as a breaker does.
// docs/math/limits.md has where such limits are stated.
//
// Loads are parts of the rating, and times are seconds.
package overload

import (
	"errors"
	"math"
	"slices"

	"github.com/sineferro/updraft/internal/window"
)

// Rule is one limit: it goes off when the mean load over the last Seconds exceeds Load.
type Rule struct{ Load, Seconds float64 }

// Always is the number of Times of one that never gives up.
const Always = -1

// Spec says when something goes off, and whether it comes back.
type Spec struct {
	Rules []Rule  // none for what never goes off
	Times int     // how often it comes on again by itself. 0 for one that stays off
	After float64 // s that it is off before that
	// Forgets is after how many seconds without a break the times are counted anew. 0 for never.
	Forgets float64
}

// Limit is a set of rules. It does not change, and may be used by many at once.
type Limit struct {
	spec    Spec
	longest float64 // of the rules, s
}

// New returns a limit, or an error if its numbers make no sense.
func New(spec Spec) (*Limit, error) {
	good := func(x float64) bool { return x > 0 && x < math.Inf(1) }
	l := &Limit{spec: spec}
	l.spec.Rules = slices.Clone(spec.Rules)
	for _, r := range spec.Rules {
		if !good(r.Load) || !good(r.Seconds) {
			return nil, errors.New("overload: a rule has a load and a time, both above 0")
		}
		l.longest = max(l.longest, r.Seconds)
	}
	switch {
	case spec.Times < Always || spec.Times != 0 && !good(spec.After):
		return nil, errors.New("overload: what comes on again does so a number of times or Always, and after some time")
	case spec.Forgets != 0 && !good(spec.Forgets):
		return nil, errors.New("overload: the times are counted anew after a time above 0, or never")
	}
	return l, nil
}

// State is what a limit remembers. Save it and hand it back. To switch it on by hand begin with Rest(0).
type State struct {
	Off   bool          `json:"off"`
	Loads window.Window `json:"loads"`
	Since float64       `json:"since"` // s that it has been off, or on
	Tried int           `json:"tried"` // how often it has come on again by itself
}

// Rest returns the state after a long time at a load. One that is above a rule goes off at once.
func (l *Limit) Rest(load float64) State {
	return State{Loads: window.Window{}.Add([]float64{load}, l.longest, l.longest)}
}

// ChangesIn returns after how many seconds at a load it goes off, or if it is off, after how many it comes on again. It is 0 for
// now, and +Inf for never. End a step there, and it is so at that very instant. Without that it is late by a step at most.
func (l *Limit) ChangesIn(s State, load float64) float64 {
	first := math.Inf(1)
	if s.Off {
		if l.spec.Times == Always || s.Tried < l.spec.Times {
			first = max(l.spec.After-s.Since, 0)
		}
		return first
	}
	for _, r := range l.spec.Rules {
		first = min(first, s.Loads.PassesIn(0, load, r.Seconds, r.Load))
	}
	return first
}

// Step returns the state after some seconds, more than 0, with this mean load, which counts as 0 for one that is off. It goes off
// or on once in a step at most, with the end of it: cut the step at ChangesIn, and that is the very instant. A load that swings
// faster than the shortest rule needs steps that are as short as its halves, or only its mean is seen. Nothing that is given is
// changed.
func (l *Limit) Step(s State, load, seconds float64) State {
	in := l.ChangesIn(s, load)
	if s.Off {
		load = 0
	}
	s.Loads = s.Loads.Add([]float64{load}, seconds, l.longest)
	s.Since += seconds
	if in <= seconds {
		s.Off, s.Since = !s.Off, 0
		if !s.Off {
			// What it did before is forgotten: it comes on as after a long time without a load.
			s.Loads, s.Tried = l.Rest(0).Loads, s.Tried+1
		}
	}
	if !s.Off && l.spec.Forgets > 0 && s.Since >= l.spec.Forgets {
		s.Tried = 0
	}
	return s
}
