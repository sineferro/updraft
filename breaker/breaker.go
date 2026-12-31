// SPDX-License-Identifier: Apache-2.0

// Package breaker says when a breaker opens under a load that changes. It takes the points of a trip curve and keeps the heat of
// the breaker, so that a load before counts too.
//
// A trip curve seldom says from what load its tests began, and the answer depends much on that. So there are two readings of
// every curve, Early and Late, and both are always worked out. They are two assumptions and no bounds: a real breaker may open
// before the one or after the other, and near the lowest load that opens it either may be off by a factor of 2 or more.
// docs/math/power.md has the equation, and where it comes from.
//
// Loads are parts of the breaker's rating, and times are seconds.
package breaker

import (
	"errors"
	"fmt"
	"math"
)

// Point is one of a trip curve: under a steady Load the breaker opens after Seconds.
type Point struct{ Load, Seconds float64 }

// Curve is what a data sheet says of a breaker.
type Curve struct {
	Points []Point // by rising load, each of at least 1.01 and sooner than the one before
	// The steady load before the maker's tests is between Coldest and Warmest, which are alike if the sheet says it. 0 is cold.
	Coldest, Warmest float64
}

// Reading is one way to read a curve.
type Reading int

const (
	// Early takes the tests to have begun at Coldest, and opens at no point of the curve later than the curve does.
	Early Reading = iota
	// Late takes them to have begun at Warmest, and opens at no point sooner.
	Late
)

// Breaker is a trip curve in both readings. It does not change, and may be used by many at once.
type Breaker struct {
	bodies      [2]body
	first, last float64
	runsOn      Reading
}

// State is what a breaker remembers. Save it and hand it back: only this package knows what Heat is.
type State struct {
	Open bool       `json:"open"`
	Heat [2]float64 `json:"heat"` // by reading
}

const maxPoints = 64

// worstMiss is by what factor the best fit of a curve may miss one of its times. The number is invented.
const worstMiss = 2

// New fits a breaker to a curve, and refuses a curve that the equation cannot follow. The reading runsOn is the one that opens
// it.
func New(c Curve, runsOn Reading) (*Breaker, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	if runsOn != Early && runsOn != Late {
		return nil, errors.New("breaker: there is no such reading")
	}
	early, err := fit(c.Points, float64(c.Coldest*c.Coldest))
	if err != nil {
		return nil, err
	}
	late, err := fit(c.Points, float64(c.Warmest*c.Warmest))
	if err != nil {
		return nil, err
	}
	return &Breaker{
		bodies: [2]body{Early: {opensAt: early.opensAt, tau: early.soonest}, Late: {opensAt: late.opensAt, tau: late.latest}},
		first:  c.Points[0].Load, last: c.Points[len(c.Points)-1].Load, runsOn: runsOn,
	}, nil
}

func (c Curve) check() error {
	if n := len(c.Points); n < 2 || n > maxPoints {
		return fmt.Errorf("breaker: a curve has 2 to %d points", maxPoints)
	}
	if !(c.Coldest >= 0 && c.Coldest <= c.Warmest && c.Warmest <= 1) {
		return errors.New("breaker: the load before the tests is from 0 to 1, and the coldest is not above the warmest")
	}
	if !(c.Points[0].Load >= 1.01) {
		return errors.New("breaker: the first point of a curve is at 1.01 or more, as a breaker holds its rating")
	}
	before := Point{Seconds: math.MaxFloat64}
	for _, p := range c.Points {
		if !(p.Load > before.Load && p.Load <= 1000 && p.Seconds > 0 && p.Seconds < before.Seconds) {
			return errors.New("breaker: the points of a curve have rising loads and falling times above 0")
		}
		before = p
	}
	return nil
}

// Rest returns the state after a long time at the mean square of a load. A load above the rating counts as the rating, as none
// lasts there.
func (b *Breaker) Rest(meanSquare float64) State {
	heat := min(meanSquare, 1)
	return State{Heat: [2]float64{heat, heat}}
}

// Step returns the state after some seconds. It is given the mean of the square of the load in them, which is what heats a
// breaker: load * load for a steady one, and more than the square of the mean for one that swings. A swing may so be shorter than
// a step. For a steady load the length of the steps changes nothing.
//
// An open breaker cools, whatever it is given. To close it again, set Open to false: it goes on from the heat that is left, and
// may open at once.
func (b *Breaker) Step(s State, meanSquare, seconds float64) State {
	if s.Open {
		meanSquare = 0
	}
	// By the time and not by the heat at the end, so that a step which TripsIn has cut opens it, whatever is rounded.
	s.Open = s.Open || b.TripsIn(s, meanSquare) <= seconds
	for i, one := range b.bodies {
		s.Heat[i] = one.after(s.Heat[i], meanSquare, seconds)
	}
	return s
}

// TripsIn returns after how many seconds at the mean square of a load a closed breaker opens, by the reading that it runs on: 0
// if it is hot enough now, and +Inf for never. End a step there, and it opens at that very instant. Without that it is late by a
// step at most.
func (b *Breaker) TripsIn(s State, meanSquare float64) float64 {
	return b.bodies[b.runsOn].opensIn(s.Heat[b.runsOn], meanSquare)
}

// OpensIn is TripsIn for both readings. The answer means nothing for a load that the curve does not cover.
func (b *Breaker) OpensIn(s State, meanSquare float64) (early, late float64) {
	return b.bodies[Early].opensIn(s.Heat[Early], meanSquare), b.bodies[Late].opensIn(s.Heat[Late], meanSquare)
}

// Covers tells whether the curve has something to say of a load: it is at most the rating, or between the first point and the
// last. Between the rating and the first point a breaker may hold or take hours. Above the last one it may open at once.
func (b *Breaker) Covers(load float64) bool {
	return load <= 1 || load >= b.first && load <= b.last
}

// Warmth returns the heat of each reading as a part of what opens the breaker.
func (b *Breaker) Warmth(s State) (early, late float64) {
	return s.Heat[Early] / b.bodies[Early].opensAt, s.Heat[Late] / b.bodies[Late].opensAt
}
