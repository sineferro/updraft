// SPDX-License-Identifier: Apache-2.0

// Package capping holds a group of devices under a limit, as the programs do that watch a rack, a row or a feed: it takes the
// mean of the draw, caps the devices once that is too high, waits until it sees what came of it, and lets them go in small
// steps once the draw is low again. docs/math/limits.md has the equations, and where they come from.
//
// It knows devices by their numbers alone, and has no clock. Watts are drawn from what the limit is of.
package capping

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/internal/window"
)

// Member is one of the devices that a loop may cap.
type Member struct {
	Weight float64 // its part of a cut, in any unit. 0 for one that is never capped
	Floor  float64 // W, below which it is never capped
	Most   float64 // W that it ever draws. A cap that high is none
}

// Spec says what a loop holds, and how. Cut, Target and Release are parts of the limit, each below the one before.
type Spec struct {
	Limit   float64 // W
	Cut     float64 // the members are capped once the mean draw is above this
	Target  float64 // to here
	Release float64 // and are let go while it is below this
	Window  float64 // s that a mean is taken over
	Delay   float64 // s from a decision until the devices draw less
	Hold    float64 // s that the mean has to be below Release for one step up
	Raise   float64 // that step, as a part of the limit
	Members []Member
}

// Loop is a loop that holds a limit. It does not change, and may be used by many at once.
type Loop struct{ spec Spec }

// New returns a loop, or an error if its numbers make no sense or would make it swing.
func New(spec Spec) (*Loop, error) {
	switch {
	case !(spec.Limit > 0 && spec.Limit < math.Inf(1)):
		return nil, errors.New("capping: the limit is a number of watts above 0")
	case !(0 < spec.Release && spec.Release < spec.Target && spec.Target < spec.Cut && spec.Cut < math.Inf(1)):
		return nil, errors.New("capping: a loop lets go below its target, which is below where it cuts, or it swings")
	case !(spec.Window > 0 && spec.Window < math.Inf(1)):
		return nil, errors.New("capping: a mean is taken over more than 0 s")
	case !(spec.Delay >= 0 && spec.Delay < math.Inf(1) && spec.Hold >= 0 && spec.Hold < math.Inf(1)):
		return nil, errors.New("capping: a delay and a hold are numbers of seconds")
	case !(spec.Raise > 0 && spec.Raise < spec.Cut-spec.Release):
		return nil, errors.New("capping: a step up is above 0 and less than Cut - Release, or it swings")
	}
	weights := 0.0
	for i, m := range spec.Members {
		if !(m.Weight >= 0 && m.Floor >= 0 && m.Floor <= m.Most && m.Most < math.Inf(1)) {
			return nil, fmt.Errorf("capping: member %d has a weight, and a floor that is not above the most it draws", i)
		}
		weights += m.Weight
	}
	if !(weights > 0 && weights < math.Inf(1)) {
		return nil, errors.New("capping: a loop has a member with a weight")
	}
	spec.Members = slices.Clone(spec.Members)
	return &Loop{spec: spec}, nil
}

// State is what a loop remembers. Save it and hand it back.
type State struct {
	Caps []float64 `json:"caps"`           // in force, W by member. One that has none has its Most here
	Next []float64 `json:"next,omitempty"` // decided, and in force after Left
	Left float64   `json:"left"`           // s until Next is in force, or if there is none until the loop decides again
	Low  float64   `json:"low"`            // s for which the mean has been below Release
	// Short is what the last cut did not find, as every member was at its floor, W. The limit is not held then.
	Short float64       `json:"short"`
	Drawn window.Window `json:"drawn"` // the whole, and then each member
}

// Rest returns the state after a long time with these draws and without a cap.
func (l *Loop) Rest(total float64, drawn []float64) State {
	s := State{Caps: make([]float64, len(l.spec.Members))}
	for i, m := range l.spec.Members {
		s.Caps[i] = m.Most
	}
	s.Drawn = s.Drawn.Add(values(total, drawn), l.spec.Window, l.spec.Window)
	return s
}

func values(total float64, drawn []float64) []float64 { return append([]float64{total}, drawn...) }

// Caps returns the caps that are in force from now on, W by member, with +Inf for none. Ask for them before a step, for the
// devices whose draw the step is given.
func (l *Loop) Caps(s State) []float64 {
	caps := slices.Clone(s.Caps)
	for i, m := range l.spec.Members {
		if caps[i] >= m.Most {
			caps[i] = math.Inf(1)
		}
	}
	return caps
}

type event int

const (
	arrives event = iota // the caps that were decided are in force
	looks                // the loop has waited long enough to decide again
	cuts
	raises
)

// next returns what happens next while the draw stays, and after how many seconds.
func (l *Loop) next(s State, total float64) (event, float64) {
	switch {
	case s.Next != nil:
		return arrives, s.Left
	case s.Left > 0:
		return looks, s.Left
	}
	cut := s.Drawn.PassesIn(0, total, l.spec.Window, float64(l.spec.Cut*l.spec.Limit))
	if raise := l.spec.Hold - s.Low; l.low(s) && raise < cut {
		return raises, max(raise, 0)
	}
	return cuts, cut
}

// low tells whether there is a cap, and the draw is so low that it could be higher.
func (l *Loop) low(s State) bool {
	capped := false
	for i, m := range l.spec.Members {
		capped = capped || s.Caps[i] < m.Most
	}
	return capped && s.Drawn.Mean(0, l.spec.Window) < float64(l.spec.Release*l.spec.Limit)
}

// ChangesIn returns after how many seconds of these draws the loop decides something, or its caps come in force, and +Inf for
// never. End a step there, and all of that is at its very instant. Without that it is late by a step at most.
func (l *Loop) ChangesIn(s State, total float64) float64 {
	_, in := l.next(s, total)
	return in
}

// Step returns the state after some seconds, more than 0, in which the draws have these means, in W: the total that the limit is
// of, with all that is no member, and the part of it that each member draws. It checks neither, and changes nothing that it is
// given. Caps that come in force within a step are for the next one.
func (l *Loop) Step(s State, total float64, drawn []float64, seconds float64) State {
	now := values(total, drawn)
	for {
		what, in := l.next(s, total)
		h := min(in, seconds)
		if h > 0 {
			s.Drawn = s.Drawn.Add(now, h, l.spec.Window)
		}
		s.Left = max(s.Left-h, 0)
		low := (what == cuts || what == raises) && l.low(s)
		if s.Low += h; !low {
			s.Low = 0
		}
		if in > seconds {
			return s
		}
		seconds -= h
		switch {
		case what == arrives:
			// The devices hear of it with the next step, so the wait begins there and not at this instant.
			s.Caps, s.Next, s.Left = s.Next, nil, l.spec.Window
			return s
		case what == cuts:
			s = l.cut(s)
		case what == raises && low:
			s = l.raise(s)
		}
	}
}

// cut decides on caps that bring the draw to the target. What is above it is taken from the mean draws of the members, by their
// weights, and what one has not got above its floor the others give. The mean of each member is over the same time as that of the
// whole: a draw that has just risen is far above its mean, and a cut from the draw of this instant would come out too small. It
// is taken from the cap of a member that draws more than that, or a device that is always a bit above its cap would stay there.
func (l *Loop) cut(s State) State {
	over := s.Drawn.Mean(0, l.spec.Window) - float64(l.spec.Target*l.spec.Limit)
	members, caps := l.spec.Members, slices.Clone(s.Caps)
	open := make([]bool, len(members)) // it can give its share
	for i, m := range members {
		open[i] = m.Weight > 0
	}
	for more := true; more; {
		more = false
		weights := 0.0
		for i, m := range members {
			if open[i] {
				weights += m.Weight
			}
		}
		rest := over
		for i, m := range members {
			if !open[i] {
				continue
			}
			from := min(s.Drawn.Mean(1+i, l.spec.Window), s.Caps[i])
			if caps[i] = from - float64(over*(m.Weight/weights)); caps[i] <= m.Floor {
				open[i], more = false, true
				caps[i] = m.Floor
				rest -= max(from-m.Floor, 0)
			}
		}
		over = rest
	}
	s.Short = 0
	if !slices.Contains(open, true) {
		s.Short = max(over, 0)
	}
	if slices.Equal(caps, s.Caps) {
		s.Left = l.spec.Window // there is nothing to wait for but another draw
		return s
	}
	return l.decide(s, caps)
}

// raise lets the capped members have one step more between them, by their weights.
func (l *Loop) raise(s State) State {
	weights, caps := 0.0, slices.Clone(s.Caps)
	for i, m := range l.spec.Members {
		if caps[i] < m.Most {
			weights += m.Weight
		}
	}
	for i, m := range l.spec.Members {
		if caps[i] < m.Most {
			caps[i] = min(caps[i]+float64(float64(l.spec.Raise*l.spec.Limit)*(m.Weight/weights)), m.Most)
		}
	}
	s.Short = 0
	return l.decide(s, caps)
}

func (l *Loop) decide(s State, caps []float64) State {
	s.Next, s.Left, s.Low = caps, l.spec.Delay, 0
	return s
}
