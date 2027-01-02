// SPDX-License-Identifier: Apache-2.0

package room

import (
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/internal/num"
)

// core is the metal of a coil, and the water in it, between air and a coolant: that of a door or of a unit.
type core struct {
	films  exchanger.Exchanger
	stores float64 // J/K
}

// pass returns how it treats a flow of air over some seconds, of which a part goes through it.
func (c core) pass(air, through float64, water exchanger.Fluid, metal, seconds float64) passage {
	toMetal, toWater := c.films.Halves(exchanger.Of(through, edge.AirPerDegree), exchanger.Of(water.Flow, exchanger.Water))
	return follow(toMetal, toWater, water.Temperature, metal, air, c.stores, seconds)
}

// passage is a coil during a step. The metal follows its two streams exactly, with both as they come in at the end of the step.
// So what leaves is a straight line of what comes in: keeps times that, and adds.
type passage struct {
	keeps, adds float64
	toMetal     float64 // W/K
	toWater     float64
	water       float64 // C
	still       float64 // the part of the metal's distance from its rest that it has over the step in the mean
	left        float64 // and the part at the end
	metal       float64 // at the start, C
}

// follow is pass by what passes from the air to the metal and from there to the water, W/K.
func follow(toMetal, toWater, water, metal, air, stores, seconds float64) passage {
	p := passage{keeps: 1, toMetal: toMetal, toWater: toWater, water: water, metal: metal, still: 1, left: 1}
	both := toMetal + toWater
	if both == 0 {
		return p
	}
	times := float64(seconds*both) / stores
	p.left = num.Exp(-times)
	p.still = (1 - p.left) / times
	if toMetal > 0 {
		takes := toMetal / float64(air*edge.AirPerDegree)
		p.keeps = 1 - float64(takes*(1-float64((1-p.still)*(toMetal/both))))
		p.adds = float64(takes * (float64(float64((1-p.still)*(toWater/both))*water) + float64(p.still*metal)))
	}
	return p
}

// after returns the metal at the end of the step, and the heat that went into the water, for the air that came in, W.
func (p passage) after(air float64) (metal, heat float64) {
	both := p.toMetal + p.toWater
	if both == 0 {
		return p.metal, 0
	}
	rest := (float64(p.toMetal*air) + float64(p.toWater*p.water)) / both
	mean := rest + float64((p.metal-rest)*p.still)
	return rest + float64((p.metal-rest)*p.left), float64(p.toWater * (mean - p.water))
}

// line is a passage as what a valve goes between.
func (p passage) line() exchanger.Line {
	part := 1 - p.keeps
	if part == 0 {
		return exchanger.Line{}
	}
	return exchanger.Line{Part: part, To: p.adds / part}
}

// handling is the coil of a unit during a step, with its valve full open and shut.
type handling struct {
	full, shut passage
	metal      float64 // at the start, C
	stores     float64 // 0 for a coil that stores nothing
}

// after returns the metal at the end of a step and the heat that went to the water, W, for air that came in at a temperature and
// left at supply. With the valve part open the metal is what gives that.
func (h handling) after(c exchanger.Cooled, from, supply, seconds float64) (metal, heat float64) {
	in := from + c.Warmer
	heat = float64(c.Heat * (in - supply))
	if h.stores == 0 {
		return h.metal, heat
	}
	switch supply {
	case c.Shut.Of(in):
		metal, _ = h.shut.after(in)
	case c.Set:
		metal = in - float64(float64(c.Heat*(in-supply))/h.full.toMetal)
	default:
		metal, _ = h.full.after(in)
	}
	return metal, heat - float64(h.stores*(metal-h.metal))/seconds
}
