// SPDX-License-Identifier: Apache-2.0

// Package inside works out what goes on inside one device: what its parts and movers draw, how its supplies and feeds share that,
// what air and coolant pass, and how warm all of it gets. docs/math/power.md and docs/math/inside.md have the equations and where
// they come from.
//
// It has no clock, and knows parts by their numbers alone. The smallest device is one body in the air of a room:
//
//	New(Spec{Feeds: 1, Parts: []Part{{Busy: 700, Body: Body{Stores: 7000, ToAir: 50}}}})
package inside

import (
	"fmt"
	"math"

	"github.com/sineferro/updraft/edge"
)

// Spec says what a device is made of. Input and output go by the same numbers.
type Spec struct {
	Parts    []Part
	Movers   []Mover
	Supplies []Supply // none if the device draws from one feed without loss
	Feeds    int      // how many it hangs on, 1 if it has no supplies
	// Shares has what each feed gives while all supplies work, in any unit. Nil shares evenly, by the ratings of the supplies.
	Shares []float64

	Air     []Stream // side by side between the same two sides of the device
	Coolant []Stream // circuits, each on its own
	// Line is that of edge.Passage. By it streams of air at different speeds share a flow that is told.
	Line float64
}

// Input is what a device is told for a step. It has a number for each part, mover, supply and circuit. Only what may be nil may
// be left out.
type Input struct {
	// On tells of each part, mover and supply whether it is in, whole and wanted, and of a supply also that its feed has power.
	PartOn, MoverOn, SupplyOn []bool
	Ready                     []bool    // of each part: work is set up on it, which draws power also without a load. Nil for none
	Load                      []float64 // of each part, 0 to 1. Of one whose Busy is 1 W it is the watts
	Cap                       []float64 // the most that a part may draw, W. +Inf for no cap
	Speed                     []float64 // of each mover, 0 to 1, obeyed at once, or ByCurve
	// Before has, for Rest alone, the speeds of the movers with curves to which a flow that is told belongs: State.Speeds of the
	// rest before, or nil if there was none.
	Before []float64
	// Foul has by how much dust or a loose plate multiplies the resistances of each part, at least 1. Nil for 1.
	Foul []float64
	Open []float64 // of each circuit of coolant, how far it is open, 0 to 1. Nil for all open
	Edge edge.In   // with one Coolant for each circuit
}

// Model is a device. It does not change, and may be used by many at once.
type Model struct {
	spec    Spec
	weights []float64 // of each supply, by which those that work share
	fans
	layout
}

// New returns the model of a device, or an error if its numbers make no sense.
func New(spec Spec) (*Model, error) {
	good := func(watts float64) bool { return watts >= 0 && watts < math.Inf(1) }
	spec.Parts = append([]Part(nil), spec.Parts...)
	for i := range spec.Parts {
		p := &spec.Parts[i]
		if p.ClockExponent == 0 {
			p.ClockExponent = ClockExponent
		}
		switch {
		case !good(p.Idle) || !good(p.Busy) || p.Busy < p.Idle:
			return nil, fmt.Errorf("inside: part %d has to draw 0 or more idle, and no less when busy", i)
		case !(p.ClockExponent >= 1 && p.ClockExponent <= 3):
			return nil, fmt.Errorf("inside: the clock exponent of part %d is from 1 to 3", i)
		case !good(p.Leaks) || !(math.Abs(p.LeaksFrom) <= 1000):
			return nil, fmt.Errorf("inside: part %d leaks a number of watts for each degree, from a temperature", i)
		case p.Ready != 0 && !(p.Ready >= p.Idle && p.Ready <= p.Busy):
			return nil, fmt.Errorf("inside: part %d draws no less when it is ready than idle, and no more than busy", i)
		case !(p.Lowest >= 0 && p.Lowest <= p.Busy):
			return nil, fmt.Errorf("inside: a cap takes part %d down to between 0 and what it draws when busy", i)
		}
	}
	for i, m := range spec.Movers {
		if !good(m.Still) || !good(m.Turning) {
			return nil, fmt.Errorf("inside: mover %d has to draw 0 or more", i)
		}
	}
	weights, err := spec.weights()
	if err != nil {
		return nil, err
	}
	spec.Movers = append([]Mover(nil), spec.Movers...)
	spec.Supplies = append([]Supply(nil), spec.Supplies...)
	layout, err := spec.layout()
	if err != nil {
		return nil, err
	}
	fans, err := spec.fans()
	if err != nil {
		return nil, err
	}
	return &Model{spec: spec, weights: weights, fans: fans, layout: layout}, nil
}
