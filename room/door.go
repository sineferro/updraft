// SPDX-License-Identifier: Apache-2.0

package room

import (
	"errors"
	"math"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/internal/num"
)

// Door is a cooled door at the back of a rack. What blows from the machines passes it, and so does what leaks past them.
type Door struct {
	Coil   exchanger.Exchanger // the air is its hot side
	Stores float64             // of its metal and the water in it, J/K
	Drag   Drag                // what it costs the air
	Bypass float64             // the part of the air that passes beside the coil, 0 to 1
	Fans   DoorFans            // the zero value for a passive door
}

// Drag is what something in the way costs the air: Line V + Square V |V| at a flow V.
type Drag struct{ Line, Square float64 } // Pa/(m3/s), Pa/(m3/s)^2

// flow returns what a pressure drives through.
func (d Drag) flow(pressure float64) float64 {
	if pressure == 0 {
		return 0
	}
	root := math.Sqrt(float64(d.Line*d.Line) + float64(4*float64(d.Square*math.Abs(pressure))))
	return (pressure + pressure) / (d.Line + root)
}

// slope returns how fast the pressure rises with a flow.
func (d Drag) slope(flow float64) float64 {
	return d.Line + float64(2*float64(d.Square*math.Abs(flow)))
}

// DoorFans are the fans of a door.
type DoorFans struct {
	Push  float64 // that they add at full speed, Pa
	Watts float64 // that they draw at full speed
}

// DoorInput is what a door does.
type DoorInput struct {
	Open  bool    // it stands open, and the air passes it by
	Speed float64 // of its fans, 0 to 1
	Water exchanger.Fluid
}

func (d *Door) check() error {
	if err := d.Coil.Check(); err != nil {
		return err
	}
	if !(d.Stores > 0) || !finite(0, d.Stores, d.Drag.Line, d.Drag.Square, d.Fans.Push, d.Fans.Watts) ||
		!(d.Drag.Line+d.Drag.Square > 0) || !(d.Bypass >= 0 && d.Bypass < 1) {
		return errors.New("a door stores heat and costs pressure, both above 0, and lets by less than all of the air")
	}
	return nil
}

// helps returns the pressure that the fans of a door add.
func (d *Door) helps(in DoorInput) float64 {
	return float64(d.Fans.Push * float64(in.Speed*in.Speed))
}

// watts returns what the fans of a door draw. It ends up as heat in the air.
func (d *Door) watts(in DoorInput) float64 {
	return float64(d.Fans.Watts * float64(in.Speed*float64(in.Speed*in.Speed)))
}

// passage is a door during a step. The metal follows its two streams exactly, with both as they come in at the end of the step.
// So what leaves the door is a straight line of what comes in: keeps times that, and adds.
type passage struct {
	keeps, adds float64
	toMetal     float64 // W/K
	toWater     float64
	water       float64 // C
	still       float64 // the part of the metal's distance from its rest that it has over the step in the mean
	left        float64 // and the part at the end
	metal       float64 // at the start, C
}

// pass returns how a door treats a flow of air over some seconds.
func (d *Door) pass(in DoorInput, metal, air, seconds float64) passage {
	coil := float64(air * (1 - d.Bypass))
	if in.Open {
		coil = 0
	}
	p := passage{keeps: 1, water: in.Water.Temperature, metal: metal, still: 1, left: 1}
	p.toMetal, p.toWater = d.Coil.Halves(exchanger.Of(coil, edge.AirPerDegree), exchanger.Of(in.Water.Flow, exchanger.Water))
	both := p.toMetal + p.toWater
	if both == 0 {
		return p
	}
	times := float64(seconds*both) / d.Stores
	p.left = num.Exp(-times)
	p.still = (1 - p.left) / times
	if p.toMetal > 0 {
		takes := p.toMetal / float64(air*edge.AirPerDegree)
		p.keeps = 1 - float64(takes*(1-float64((1-p.still)*(p.toMetal/both))))
		p.adds = float64(takes * (float64(float64((1-p.still)*(p.toWater/both))*in.Water.Temperature) + float64(p.still*metal)))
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
