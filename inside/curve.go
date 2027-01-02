// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// Curve says how fast a mover turns by one temperature: straight lines between its points, and flat outside of them. A mover
// wants the fastest that any of its curves says.
type Curve struct {
	Of     int // the part whose sensor it follows, or Inlet
	Points []Point
}

// Point is one of a curve.
type Point struct{ At, Speed float64 } // C, and a speed from 0 to 1

// Inlet is what a curve follows that goes by edge.Air.Sensor, what the sensor at the inlet of the device shows.
const Inlet = -1

// ByCurve is the speed in Input that leaves a mover to its curves.
const ByCurve = -1.0

const (
	// still is how near a speed is to what its curves want for it to stay, so that the flows of a room stay with it. Invented.
	still = 0.02
	// A rest halves the speeds between 0 and 1 this often, always, so that the same device has the same bits.
	halvings = 50
	settled  = 1e-9 // by which the speed of the round before may be off and still be taken
)

// fans is what New makes of the curves.
type fans struct {
	curved []int  // the movers that have curves, which State.Speeds goes by
	warmed []bool // of each of those, whether it follows a part
}

func (s Spec) fans() (fans, error) {
	var f fans
	var group []Curve // of the movers that follow parts
	for i := range s.Movers {
		m := &s.Movers[i]
		if len(m.Curves) == 0 {
			continue
		}
		if !(m.Rises > 0 && amount(m.Rises) && m.Falls > 0 && amount(m.Falls)) {
			return f, fmt.Errorf("inside: mover %d has curves, so its speed rises and falls by more than 0 a second", i)
		}
		m.Curves = slices.Clone(m.Curves)
		warmed := false
		for j := range m.Curves {
			c := &m.Curves[j]
			c.Points = slices.Clone(c.Points)
			if c.Of != Inlet && (c.Of < 0 || c.Of >= len(s.Parts) || s.Parts[c.Of].Body == (Body{})) {
				return f, fmt.Errorf("inside: a curve of mover %d follows part %d, which is not there or has no body", i, c.Of)
			}
			if err := c.check(); err != nil {
				return f, fmt.Errorf("inside: mover %d: %w", i, err)
			}
			warmed = warmed || c.Of != Inlet
		}
		if warmed {
			same := func(a, b Curve) bool { return a.Of == b.Of && slices.Equal(a.Points, b.Points) }
			if group != nil && !slices.EqualFunc(group, m.Curves, same) {
				return f, errors.New("inside: all movers that follow parts have the same curves, as one search finds their speed")
			}
			group = m.Curves
		}
		f.curved, f.warmed = append(f.curved, i), append(f.warmed, warmed)
	}
	return f, nil
}

// The line of a part by its limit: this speed so far below the limit, and full at it. A part without one is held below
// noLimit. All of it is invented.
const (
	atRest, belowLimit = 0.2, 35.0 // of full speed, K
	noLimit            = 85.0      // C
)

// ByLimit returns the points by which a fan follows a part of a limit in C, and +Inf for one without.
func ByLimit(limit float64) []Point {
	if !(limit < math.Inf(1)) {
		limit = noLimit
	}
	return []Point{{limit - belowLimit, atRest}, {limit, 1}}
}

func (c Curve) check() error {
	if len(c.Points) == 0 {
		return errors.New("a curve has points")
	}
	for i, p := range c.Points {
		if !(math.Abs(p.At) <= 1000 && part(p.Speed) && (i == 0 || p.At > c.Points[i-1].At)) {
			return errors.New("the points of a curve rise in temperature, up to 1000 C, and have a speed from 0 to 1")
		}
	}
	return nil
}

// at returns the speed of a curve at a temperature. One that is no number, as of a part that nothing cools, is as hot as can be.
func (c Curve) at(temperature float64) float64 {
	last := c.Points[len(c.Points)-1]
	if !(temperature < last.At) {
		return last.Speed
	}
	before := c.Points[0]
	for _, p := range c.Points {
		if temperature <= p.At {
			if p.At == before.At {
				return p.Speed
			}
			return before.Speed + float64((p.Speed-before.Speed)*((temperature-before.At)/(p.At-before.At)))
		}
		before = p
	}
	return last.Speed
}

// wants returns the speed that the curves of a mover ask for, by the sensor of each part.
func (m *Model) wants(mover int, inlet float64, sensor func(int) float64) float64 {
	most := 0.0
	for _, c := range m.spec.Movers[mover].Curves {
		at := inlet
		if c.Of != Inlet {
			at = sensor(c.Of)
		}
		most = max(most, c.at(at))
	}
	return most
}

// dark tells whether a device has supplies and none of them works.
func (m *Model) dark(in *Input) bool {
	for i := range m.weights {
		if in.SupplyOn[i] {
			return false
		}
	}
	return len(m.weights) > 0
}

// follow takes the speeds of the movers that have curves through a step, by the temperatures as the step begins. Leaking has the
// sensors of the parts that leak.
func (m *Model) follow(in *Input, bodies, dies, leaking, speeds []float64, seconds float64) {
	dark := m.dark(in)
	sensor := func(i int) float64 {
		p := m.part(in, i)
		if p.split() {
			return dies[i]
		}
		watts, within := 0.0, p.Body.Within
		if in.PartOn[i] && !dark {
			watts = p.draw(in.Load[i], in.Cap[i], leaking[i]).Watts
		}
		if in.Foul != nil {
			within = float64(within * in.Foul[i])
		}
		return bodies[i] + float64(within*watts)
	}
	for k, i := range m.curved {
		mover := &m.spec.Movers[i]
		switch {
		case dark || !in.MoverOn[i]:
			speeds[k] = 0
		case in.Speed[i] != ByCurve:
			speeds[k] = in.Speed[i]
		default:
			if off := m.wants(i, in.Edge.Air.Sensor, sensor) - speeds[k]; math.Abs(off) > still {
				speeds[k] += max(-float64(mover.Falls*seconds), min(off, float64(mover.Rises*seconds)))
			}
		}
	}
}

// turned returns the speed of each mover, with those of the movers that have curves in the place of what they were told.
func (m *Model) turned(told, speeds []float64) []float64 {
	all := slices.Clone(told)
	for k, i := range m.curved {
		all[i] = speeds[k]
	}
	return all
}

// freeAir returns the flow that the air has with nothing in its way, if the movers that have curves turn at some speeds.
func (m *Model) freeAir(in Input, speeds []float64) float64 {
	in.Speed = m.turned(in.Speed, speeds)
	free := 0.0
	for i := range m.air {
		s := &m.air[i]
		speed, count := turning(&in, s.movers)
		free += float64(s.free(speed, count, len(s.movers), 1) * s.Full)
	}
	return free
}

// resting is the search for the speeds at which a device is at rest.
type resting struct {
	m  *Model
	in Input
	// free is freeAir at the speeds to which a told flow belongs, 0 to take it as it is.
	free        float64
	trial       []float64
	evaluations int
}

// settle takes the temperatures of all to rest, with each mover at the speed that its curves want there. It tries first the
// speed given for those that follow parts, and returns the one that they have.
func (r *resting) settle(all []float64, first float64) (Output, float64) {
	m, in, dark := r.m, &r.in, r.m.dark(&r.in)
	search := false
	for k, i := range m.curved {
		search = search || m.warmed[k] && !dark && in.MoverOn[i] && in.Speed[i] == ByCurve
	}
	var out Output
	// at takes the device to rest with those that follow parts at u, and returns what they then want.
	at := func(u float64) float64 {
		r.evaluations++
		copy(r.trial, all)
		speeds := r.trial[len(r.trial)-len(m.curved):]
		sensor := func(i int) float64 { return out.Parts[i].Temperature }
		for k, i := range m.curved {
			switch {
			case dark || !in.MoverOn[i]:
				speeds[k] = 0
			case in.Speed[i] != ByCurve:
				speeds[k] = in.Speed[i]
			case m.warmed[k]:
				speeds[k] = u
			default:
				speeds[k] = m.wants(i, in.Edge.Air.Sensor, sensor)
			}
		}
		given := *in
		if r.free > 0 {
			// A room tells the flow that belongs to the speeds of the round before. Taken as it is, speed and flow would chase
			// each other.
			given.Edge.Air.Flow = float64(given.Edge.Air.Flow * (m.freeAir(given, speeds) / r.free))
		}
		out = m.advance(r.trial, given, math.Inf(1))
		for k, i := range m.curved {
			if m.warmed[k] && !dark && in.MoverOn[i] && in.Speed[i] == ByCurve {
				return m.wants(i, in.Edge.Air.Sensor, sensor)
			}
		}
		return u
	}
	u := first
	if off := at(u) - u; search && math.Abs(off) > settled {
		// What is wanted less the speed is not below 0 at 0, nor above it at 1, so a rest lies between.
		low, high := 0.0, 1.0
		for range halvings {
			if middle := (low + high) / 2; at(middle) > middle {
				low = middle
			} else {
				high = middle
			}
		}
		u = high
		at(u)
	}
	copy(all, r.trial)
	return out, u
}
