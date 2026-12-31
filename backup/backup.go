// SPDX-License-Identifier: Apache-2.0

// Package backup has what goes on once the mains fail: a supply for some milliseconds by itself, and a UPS or a shelf of
// batteries until its battery is empty. It also has what they draw when the mains are back, as charging a battery is a load.
// docs/math/limits.md has the equations, and where they come from.
package backup

import (
	"errors"
	"math"

	"github.com/sineferro/updraft/internal/num"
	"github.com/sineferro/updraft/loss"
	"github.com/sineferro/updraft/overload"
)

// HoldUp returns for how many seconds a supply goes on without its feed at a load, by the energy that it stores. It has full
// seconds at its rating. What is off for longer than that, until another feed or a battery takes over, is dark in between.
func HoldUp(full, load float64) float64 { return full / load }

// Battery is how long a battery lasts: Full seconds at the rating, and Full / load^Exponent at another load.
type Battery struct{ Full, Exponent float64 }

// Point is one of a table of runtimes: at the part Load of the rating a full battery lasts for Seconds.
type Point struct{ Load, Seconds float64 }

// Fit returns the battery that is nearest to a table of runtimes, by the least sum of the squares of the logarithms of what it
// misses.
func Fit(points []Point) (Battery, error) {
	n, meanX, meanY := float64(len(points)), 0.0, 0.0
	for _, p := range points {
		if !(p.Load > 0 && p.Load < math.Inf(1) && p.Seconds > 0 && p.Seconds < math.Inf(1)) {
			return Battery{}, errors.New("backup: a runtime is a load and a time, both above 0")
		}
		meanX += num.Log(p.Load) / n
		meanY += num.Log(p.Seconds) / n
	}
	xx, xy := 0.0, 0.0
	for _, p := range points {
		x := num.Log(p.Load) - meanX
		xx += float64(x * x)
		xy += float64(x * (num.Log(p.Seconds) - meanY))
	}
	if !(xx > 1e-6) {
		return Battery{}, errors.New("backup: a fit needs runtimes at two loads that are well apart")
	}
	b := Battery{Full: num.Exp(meanY - float64(xy/xx*meanX)), Exponent: -xy / xx}
	return b, b.check()
}

func (b Battery) check() error {
	if !(b.Full > 0 && b.Full < math.Inf(1) && b.Exponent >= 1 && b.Exponent <= 2) {
		return errors.New("backup: a battery lasts for some time, and no longer the faster it goes: its exponent is 1 to 2")
	}
	return nil
}

// Charger is how a battery is filled. It draws Watts until only the part Knee is missing, and then less and less, by e every
// Knee x Seconds. Seconds is what it would take to fill all of an empty battery at Watts.
type Charger struct {
	Watts   float64 // more than what the load draws, with what charging loses
	Seconds float64
	Knee    float64 // 0 to 1
}

// Spec says what a UPS is.
type Spec struct {
	Rated   float64    // W that it can give
	Loss    loss.Curve // while the load draws from the mains
	Battery Battery
	Charger Charger
	// Transfer is how long it gives nothing when it goes to its battery, and when it goes back, s.
	Transfer float64
	// Online and OnBattery are its limits, by where the power comes from. Nil for none. What goes off here is dark.
	Online, OnBattery *overload.Limit
}

// UPS is a UPS, or a shelf of batteries beside supplies. It does not change, and may be used by many at once.
type UPS struct{ spec Spec }

// New returns a UPS, or an error if its numbers make no sense.
func New(spec Spec) (*UPS, error) {
	c := spec.Charger
	switch {
	case !(spec.Rated > 0 && spec.Rated < math.Inf(1)):
		return nil, errors.New("backup: a UPS has a rating above 0 W")
	case !(spec.Transfer >= 0 && spec.Transfer < math.Inf(1)):
		return nil, errors.New("backup: a transfer takes 0 s or more")
	case !(c.Watts >= 0 && c.Watts < math.Inf(1) && c.Seconds > 0 && c.Seconds < math.Inf(1) && c.Knee > 0 && c.Knee <= 1):
		return nil, errors.New("backup: a charger has watts, a time above 0, and a knee above 0 and at most 1")
	}
	if err := spec.Battery.check(); err != nil {
		return nil, err
	}
	never, err := overload.New(overload.Spec{})
	if err != nil {
		return nil, err
	}
	if spec.Online == nil {
		spec.Online = never
	}
	if spec.OnBattery == nil {
		spec.OnBattery = never
	}
	return &UPS{spec: spec}, spec.Loss.Check()
}

// State is what a UPS remembers. Save it and hand it back.
type State struct {
	Used      float64        `json:"used,omitzero"` // of its battery, 0 for full and 1 for empty
	Knee      float64        `json:"knee,omitzero"` // of Used, below which it is charged ever slower
	Limit     overload.State `json:"limit,omitzero"`
	OnBattery bool           `json:"onBattery,omitzero"` // its feed had no power
	Gap       float64        `json:"gap,omitzero"`       // s that it still gives nothing, as it goes from one to the other
}

// Rest returns the state after a long time with its feed live or not: the battery is full or empty. A UPS that its limit took off
// stays off.
func (u *UPS) Rest(s State, fed bool, given float64) State {
	rest := State{Knee: u.spec.Charger.Knee, Limit: u.spec.Online.Rest(given / u.spec.Rated), OnBattery: !fed}
	if s.Limit.Off {
		rest.Limit = s.Limit
	}
	if !fed {
		rest.Used = 1
	}
	return rest
}

// Reset returns the state with a UPS on again that its limit took off.
func (u *UPS) Reset(s State) State {
	if s.Limit.Off {
		s.Limit = u.spec.Online.Rest(0)
	}
	return s
}

func (u *UPS) limit(fed bool) *overload.Limit {
	if fed {
		return u.spec.Online
	}
	return u.spec.OnBattery
}

// turned returns the state as a step begins with it, where a UPS goes to its battery or back.
func (u *UPS) turned(s State, fed bool) State {
	if fed == s.OnBattery {
		s.OnBattery, s.Gap = !fed, u.spec.Transfer
	}
	return s
}

// able tells whether a UPS has something to give, and is not off.
func (u *UPS) able(s State, fed bool) bool { return !s.Limit.Off && (fed || s.Used < 1) }

// Live tells whether a UPS gives power, with its feed live or not.
func (u *UPS) Live(s State, fed bool) bool {
	s = u.turned(s, fed)
	return s.Gap == 0 && u.able(s, fed)
}

// ChangesIn returns after how many seconds of an input a UPS goes dark, or comes on again by itself: +Inf for never. End a step
// there, and it is so at that very instant. Without that it is late by a step at most.
func (u *UPS) ChangesIn(s State, fed bool, given float64) float64 {
	s = u.turned(s, fed)
	if !u.Live(s, fed) {
		given = 0
	}
	in := u.limit(fed).ChangesIn(s.Limit, given/u.spec.Rated)
	if !fed && u.able(s, fed) {
		in = min(in, u.lasts(s, given))
	}
	if s.Gap > 0 {
		in = min(in, s.Gap)
	}
	return in
}

// Bridges returns for how many seconds a UPS would give some watts from now on without its feed, but for its transfer: +Inf for
// ever.
func (u *UPS) Bridges(s State, given float64) float64 {
	s.OnBattery, s.Gap = true, 0
	if !u.Live(s, false) {
		return 0
	}
	return u.ChangesIn(s, false, given)
}

// lasts returns for how many seconds the battery gives some watts.
func (u *UPS) lasts(s State, given float64) float64 {
	b := u.spec.Battery
	return float64((1 - s.Used) * (b.Full / num.Pow(given/u.spec.Rated, b.Exponent)))
}

// Step returns the state after some seconds, more than 0, in which the feed is live or not and the load draws given watts, and
// what the UPS drew from its feed in them, W as a mean: what it gives, what it loses, and what charges its battery. What is given
// while it is not Live counts as 0. If it goes dark, its load does with the next step. Its battery is charged whenever the feed
// is live. Nothing that it is given is changed.
func (u *UPS) Step(s State, fed bool, given, seconds float64) (next State, drawn float64) {
	s = u.turned(s, fed)
	if !u.Live(s, fed) {
		given = 0
	}
	able, used := u.able(s, fed), s.Used
	switch {
	case fed:
		s.Used = u.spec.Charger.after(used, s.Knee, seconds)
		drawn = float64(float64(u.spec.Charger.Watts*(used-s.Used)) * (u.spec.Charger.Seconds / seconds))
		if able {
			drawn += given + u.spec.Loss.Watts(u.spec.Rated, given)
		}
	case able:
		if lasts := u.lasts(s, given); lasts <= seconds {
			s.Used = 1
		} else {
			s.Used += float64((1 - s.Used) * (seconds / lasts))
		}
		s.Knee = min(s.Used, u.spec.Charger.Knee)
	}
	s.Limit = u.limit(fed).Step(s.Limit, given/u.spec.Rated, seconds)
	if s.Gap -= seconds; s.Gap < instant {
		s.Gap = 0
	}
	return s, drawn
}

// instant is the shortest time in seconds that counts as one. What is left of a gap by rounding is less.
const instant = 1e-9

// after returns what is still missing in a battery after some seconds.
func (c Charger) after(used, knee, seconds float64) float64 {
	if used > knee {
		steady := float64((used - knee) * c.Seconds)
		if seconds <= steady {
			return used - seconds/c.Seconds
		}
		used, seconds = knee, seconds-steady
	}
	return float64(used * num.Exp(-seconds/float64(knee*c.Seconds)))
}
