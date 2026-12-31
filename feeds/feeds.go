// SPDX-License-Identifier: Apache-2.0

// Package feeds carries power from the mains to what draws it, along a tree of feeds: a board, a panel, a busway, a cord. It says
// what each feed draws, how far that heats its breaker, and what goes dark once one opens. A feed may be a UPS, and goes on for a
// while once the one that it hangs on is dark. It may be a switch, which turns to another feed then, and calls for the generator
// behind that.
//
// It knows feeds by their numbers alone. Who hangs on which, and what a device draws from each of its cords, it is told.
package feeds

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/backup"
	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/loss"
)

// Mains is what the first feeds hang on. It has no limit and never fails.
const Mains = -1

// Feed is one feed, behind its breaker.
type Feed struct {
	From    int              // the feed that it hangs on, by its number, or Mains
	Breaker *breaker.Breaker // nil for one that never opens
	// Of the breaker, W: the load at which its curve has 1. For a feed of three lines that is the sum of three that are alike, so
	// that each pole may carry the current of a third. For one on a line or between two it is the load itself.
	Rating float64
	Line   Line        // of the feed that it hangs on. What is behind one that names a line is on that line too
	Loss   loss.Curve  // of what stands behind the breaker, as a transformer
	Rated  float64     // what Loss is a part of, W. Only without a Loss it may be 0
	UPS    *backup.UPS // that it is, nil for none. One that is has neither a breaker nor a loss beside that of the UPS
	// Switch is how it turns to another feed once the one that it hangs on is dark, nil if it never does. No UPS has one.
	Switch    *Switch
	Generator *Generator // that it is, nil for none. One that is hangs on Mains, and is no UPS
}

// Tree is a number of feeds. It does not change, and may be used by many at once.
type Tree struct {
	feeds []Feed
	order []int // each feed after those that it may hang on
	ups   bool  // one of them is a UPS
	// One of them has a switch. None has a generator without one.
	standby bool
	three   []bool // by feed, whether it has all three lines. Nil if none names a line, as all are alike then
}

// New returns the tree of some feeds, in any order.
func New(feeds []Feed) (*Tree, error) {
	t := &Tree{feeds: append([]Feed(nil), feeds...)}
	children, before := make([][]int, len(feeds)), make([]int, len(feeds)) // how many it may hang on
	for i, f := range feeds {
		switch {
		case f.From < Mains || f.From >= len(feeds):
			return nil, fmt.Errorf("feeds: feed %d hangs on none that there is", i)
		case f.Breaker != nil && !(f.Rating > 0 && f.Rating < math.Inf(1)):
			return nil, fmt.Errorf("feeds: the breaker of feed %d has no rating", i)
		case f.Loss != loss.Curve{} && !(f.Rated > 0 && f.Rated < math.Inf(1)):
			return nil, fmt.Errorf("feeds: feed %d loses a part of no rating", i)
		case f.UPS != nil && (f.Breaker != nil || f.Loss != loss.Curve{}):
			return nil, fmt.Errorf("feeds: feed %d is a UPS, and so has neither a breaker nor a loss", i)
		case f.Switch != nil && (f.From == Mains || f.Switch.Other < 0 || f.Switch.Other >= len(feeds) ||
			f.Switch.Other == f.From):
			return nil, fmt.Errorf("feeds: the switch of feed %d is not between two feeds", i)
		case f.Switch != nil && f.UPS != nil:
			return nil, fmt.Errorf("feeds: feed %d is a UPS, and so has no switch", i)
		case f.Generator != nil && (f.From != Mains || f.UPS != nil):
			return nil, fmt.Errorf("feeds: feed %d is a generator, and so hangs on none and is no UPS", i)
		case f.Generator != nil && !(f.Generator.Starts >= 1 && f.Generator.Starts < math.Inf(1)):
			return nil, fmt.Errorf("feeds: feed %d is a generator that starts in less than 1 s, or never", i)
		}
		t.ups, t.standby = t.ups || f.UPS != nil, t.standby || f.Switch != nil || f.Generator != nil
		if err := f.Loss.Check(); err != nil {
			return nil, fmt.Errorf("feeds: feed %d: %w", i, err)
		}
		if f.From == Mains {
			t.order = append(t.order, i)
		} else {
			children[f.From], before[i] = append(children[f.From], i), 1
		}
		if f.Switch != nil {
			if err := f.Switch.check(); err != nil {
				return nil, fmt.Errorf("feeds: feed %d: %w", i, err)
			}
			children[f.Switch.Other], before[i] = append(children[f.Switch.Other], i), 2
		}
	}
	for i := 0; i < len(t.order); i++ {
		for _, child := range children[t.order[i]] {
			if before[child]--; before[child] == 0 {
				t.order = append(t.order, child)
			}
		}
	}
	if len(t.order) != len(feeds) {
		return nil, errors.New("feeds: some hang on each other in a ring")
	}
	if err := t.standsBy(); err != nil {
		return nil, err
	}
	if err := t.threeLines(); err != nil {
		return nil, err
	}
	return t, nil
}

// State is what the feeds remember, by the number of the feed. That of a feed without a breaker, or that is no UPS, stays empty.
type State struct {
	Breakers []breaker.State `json:"breakers"`
	UPS      []backup.State  `json:"ups,omitempty"` // nil if none of the feeds is one
	// Heat of the three poles of a breaker by reading, for feeds with three lines. Nil if none names a line. What Breakers has of
	// such a feed is the most of each.
	Poles [][3][2]float64 `json:"poles,omitempty"`
	// Both are nil if no feed has a switch.
	Switches []SwitchState `json:"switches,omitempty"`
	Starts   []float64     `json:"starts,omitempty"` // seconds until a generator gives power, if it is called for
}

// Input is what the feeds are told, by the number of the feed. Neither slice is kept.
type Input struct {
	On    []bool    // it is not switched off, and has not failed
	Drawn []float64 // by the devices that hang on it directly, W, as a mean over the step
	// Swings are the loads that change within a step. None if each is steady.
	Swings []Swing
}

// Swing is a load that goes up and down in step on many devices, as those do that work on one job. On a feed the amplitudes of a
// swing add up, and different swings are taken not to know of each other, so that their variances do.
type Swing struct {
	Amplitude []float64 // by feed, of the devices that hang on it directly: how far their draw departs where the wave is 1, W
	Variance  float64   // of the wave within the step: 1 for one that is +1 and -1 for half of the time each
}

// Now is what a feed does during a step.
type Now struct {
	Live  bool    // it has power, and gives it
	Given float64 // to devices and further feeds, W
	Drawn float64 // from the feed that it hangs on: Given and what it loses, W
	// Drawn as a part of its breaker's rating, and the mean of the square of that, which heats the breaker. 0 if it has none.
	// Of three lines, if some feed names one, it is that with the most.
	Load, MeanSquare float64
	Lines            [3]Pole // of a feed for which Tree.ThreeLines is true
}

// Start returns the state with no breaker warm or open, and every battery full.
func (t *Tree) Start() State {
	s := State{Breakers: make([]breaker.State, len(t.feeds))}
	if t.ups {
		s.UPS = make([]backup.State, len(t.feeds))
	}
	if t.three != nil {
		s.Poles = make([][3][2]float64, len(t.feeds))
	}
	if t.standby {
		s.Switches, s.Starts = make([]SwitchState, len(t.feeds)), make([]float64, len(t.feeds))
	}
	for i, f := range t.feeds {
		if f.UPS != nil {
			s.UPS[i] = f.UPS.Rest(backup.State{}, true, 0)
		}
		if f.Switch != nil {
			s.Switches[i].Wait = f.Switch.Waits
		}
		if f.Generator != nil {
			s.Starts[i] = f.Generator.Starts
		}
	}
	return s
}

// Copied returns a state that shares nothing with this one.
func (s State) Copied() State {
	return State{slices.Clone(s.Breakers), slices.Clone(s.UPS),
		slices.Clone(s.Poles), slices.Clone(s.Switches), slices.Clone(s.Starts)}
}

// Rest returns the state after a long time with these draws, and what each feed does then. A breaker that is open stays so, and a
// battery is full, or empty if its feed is dark. A switch is at its first if that is live, and a generator runs if it is called
// for.
func (t *Tree) Rest(s State, in Input) (State, []Now) {
	rest := s.Copied()
	t.restSwitches(&rest, in)
	live := make([]bool, len(t.feeds))
	for _, i := range t.order {
		f, fed := t.feeds[i], on(t.from(i, rest.Switches), live)
		if f.UPS != nil {
			rest.UPS[i] = f.UPS.Rest(s.UPS[i], fed, 0)
		}
		live[i] = t.gives(i, rest, in.On, fed)
	}
	_, now := t.carry(rest, t.look(rest, in.On), in, 1) // which is the same for any time, as no battery is charged any more
	for i, f := range t.feeds {
		if f.Breaker != nil {
			t.heat(i, &rest, &now[i], func(_ breaker.State, square float64) breaker.State { return f.Breaker.Rest(square) })
			rest.Breakers[i].Open = s.Breakers[i].Open
		}
		if f.UPS != nil {
			rest.UPS[i] = f.UPS.Rest(rest.UPS[i], !rest.UPS[i].OnBattery, now[i].Given)
		}
	}
	return rest, now
}

// Live tells which feeds have power and give it: those that the devices draw from in the next step.
func (t *Tree) Live(s State, on []bool) []bool { return t.look(s, on).live }

// look turns the switches that turn now, and tells which feeds are live then.
func (t *Tree) look(s State, switchedOn []bool) view {
	v := view{make([]bool, len(t.feeds)), slices.Clone(s.Switches)}
	s.Switches = v.switches
	for _, i := range t.order {
		if w := t.feeds[i].Switch; w != nil {
			v.switches[i] = w.turned(v.switches[i], on(t.feeds[i].From, v.live), on(w.Other, v.live))
		}
		v.live[i] = t.gives(i, s, switchedOn, on(t.from(i, v.switches), v.live))
	}
	return v
}

// on tells whether a feed gives power to what hangs on it.
func on(feed int, live []bool) bool { return feed == Mains || live[feed] }

func (t *Tree) gives(i int, s State, on []bool, fed bool) bool {
	switch f := t.feeds[i]; {
	case f.UPS != nil:
		return on[i] && f.UPS.Live(s.UPS[i], fed)
	case f.Switch != nil:
		fed = fed && s.Switches[i].Gap == 0
	case f.Generator != nil:
		fed = s.Starts[i] == 0
	}
	return on[i] && fed && !s.Breakers[i].Open
}

const (
	instant = 1e-9 // the shortest time in seconds that counts as one
	soonest = 1e-6 // how short a step may be that ends where a UPS, a switch or a generator does something, s
)

// Step takes the feeds on for some seconds, more than 0, in which the input stays as it is. It returns the state after them and
// what each feed did in them, and ends early where a breaker opens or a UPS, a switch or a generator does something, as what is
// drawn may change with that. took is how long it went on: 0 if a breaker opens at once. What hangs on it is then dark from this
// instant.
//
// What is drawn from a feed that is not live counts as 0. Nothing that is given is changed.
func (t *Tree) Step(s State, in Input, seconds float64) (next State, now []Now, took float64) {
	next, v := s.Copied(), t.look(s, in.On)
	turns := t.turnsIn(s, v, in)
	for ends := seconds; ; seconds = ends {
		next.UPS, now = t.carry(s, v, in, seconds)
		if ends = min(turns, t.changesIn(s, v, now)); ends < instant {
			next.UPS = s.UPS
			return t.openNow(next, now), now, 0
		}
		if !(ends <= seconds-instant) { // nor if it is no number
			break
		}
		// In a shorter step a battery is charged with another mean, so something may happen sooner still.
	}
	for i, f := range t.feeds {
		if f.Breaker != nil {
			t.heat(i, &next, &now[i], func(s breaker.State, square float64) breaker.State {
				return f.Breaker.Step(s, square, seconds)
			})
		}
	}
	t.settle(&next, v, in, seconds)
	return next, now, seconds
}

// openNow opens the breakers that open in no time, in the list of a state.
func (t *Tree) openNow(s State, now []Now) State {
	for i, f := range t.feeds {
		if f.Breaker != nil && t.tripsIn(i, s, &now[i]) < instant {
			s.Breakers[i].Open = true
		}
	}
	return s
}

// changesIn returns after how many seconds a breaker opens or something happens to a UPS, or +Inf if nothing does.
func (t *Tree) changesIn(s State, v view, now []Now) float64 {
	first := math.Inf(1)
	for i, f := range t.feeds {
		if f.Breaker != nil && !s.Breakers[i].Open {
			first = min(first, t.tripsIn(i, s, &now[i]))
		}
		if f.UPS != nil {
			first = min(first, max(f.UPS.ChangesIn(s.UPS[i], on(f.From, v.live), now[i].Given), soonest))
		}
	}
	return first
}

// carry sums the draws and their swings from the leaves to the mains, and takes each UPS on for some seconds. What a UPS that has
// a feed is asked for it asks of that, swings too, as it stores none of them. How a swing changes the losses is left out.
func (t *Tree) carry(s State, v view, in Input, seconds float64) (ups []backup.State, now []Now) {
	now, ups = make([]Now, len(t.feeds)), slices.Clone(s.UPS)
	live := v.live
	for i := range now {
		now[i].Live = live[i]
	}
	for _, i := range slices.Backward(t.order) {
		f, its := t.feeds[i], &now[i]
		if its.Live {
			its.Given += in.Drawn[i]
			its.Drawn = its.Given
		} else {
			its.Given = 0
		}
		switch {
		case f.UPS != nil: // it is charged even if it gives nothing
			ups[i], its.Drawn = f.UPS.Step(s.UPS[i], on(f.From, live), its.Given, seconds)
		case its.Live && f.Rated > 0:
			its.Drawn += f.Loss.Watts(f.Rated, its.Given)
		}
		if its.Live && f.Breaker != nil {
			its.Load = its.Drawn / f.Rating
			its.MeanSquare = float64(its.Load * its.Load)
		}
		from := t.from(i, v.switches)
		if from != Mains {
			now[from].Given += its.Drawn
		}
		if t.three != nil {
			t.share(i, from, in.Drawn[i], now)
		}
	}
	for _, swing := range in.Swings {
		amplitudes := make([]float64, len(t.feeds))
		var lines []poles
		if t.three != nil {
			lines = make([]poles, len(t.feeds))
		}
		for _, i := range slices.Backward(t.order) {
			f := t.feeds[i]
			if !live[i] {
				continue
			}
			amplitudes[i] += swing.Amplitude[i]
			from := t.from(i, v.switches)
			if t.three != nil {
				t.swingLines(i, from, swing.Amplitude[i], swing.Variance, amplitudes, lines, now)
			}
			if f.Breaker != nil && !t.ThreeLines(i) {
				part := amplitudes[i] / f.Rating
				now[i].MeanSquare += float64(float64(part*part) * swing.Variance)
			}
			if from != Mains {
				amplitudes[from] += amplitudes[i]
			}
		}
	}
	return ups, now
}
