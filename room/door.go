// SPDX-License-Identifier: Apache-2.0

package room

import (
	"errors"
	"math"

	"github.com/sineferro/updraft/exchanger"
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

// pass returns how a door treats a flow of air over some seconds.
func (d *Door) pass(in DoorInput, metal, air, seconds float64) passage {
	through := float64(air * (1 - d.Bypass))
	if in.Open {
		through = 0
	}
	return core{d.Coil, d.Stores}.pass(air, through, in.Water, metal, seconds)
}
