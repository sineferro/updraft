// SPDX-License-Identifier: Apache-2.0

// Package edge has what crosses the edge of a device in a step, and the one curve by which its flow of air follows the pressure
// around it. Whoever works out the inside of a device needs nothing of the room or the loop that it stands in but In, and they
// need nothing of its inside but Out. docs/math/inside.md has the equations and where they come from.
package edge

import "math"

// AirPerDegree is what a cubic metre of air takes to warm by a degree, J/(m3 K), at 20 C or so. It falls by 1 % for each 3 K.
const AirPerDegree = 1206

// Still is the part of its full flow below which the air of a device hardly moves. No pressure is known so well that it would say
// which way.
const Still = 0.01

// Air is the air that a device is given.
type Air struct {
	Temperature float64 // C, of what its parts breathe
	Sensor      float64 // C, what a sensor at its inlet sees. The heat inside does not go by it
	Stream
	// Layers is what of the device breathes at each height, from the bottom up, for one with several inlets. Nil if it lies in
	// one layer of air, or nobody knows where it is.
	Layers []Layer `json:",omitempty"`
}

// Layer is the part of a device that lies in one layer of air.
type Layer struct {
	Temperature float64 // C, of what its parts breathe there
	Share       float64 // of the device, 0 to 1. The shares make all of it
}

// Coolant is what one circuit of a device is given.
type Coolant struct {
	Temperature float64 // C
	Stream
}

// Stream is a flow that somebody outside has worked out, or none.
type Stream struct {
	// Told says that Flow is what passes, also if that is 0. Without it nobody outside works out a flow, and what the movers of
	// the device make at no pressure is what passes.
	Told bool
	Flow float64 // m3/s. Below 0 it passes backwards, and Temperature is that of what comes in at the outlet
}

// In is what a device is given for a step. It holds for all of the step.
type In struct {
	Air     Air
	Coolant []Coolant // by circuit
}

// Out is what a device gives in a step. All watts are means over the step, so watts times its length are the joules that crossed.
type Out struct {
	Feeds []float64 // W, what it draws from each
	// Exhaust is the heat that leaves with the air that passes, W. That air leaves warmer than it came by Exhaust / (AirPerDegree
	// flow).
	Exhaust float64
	Shed    float64 // W, the heat that goes into the air around by any other way. With no flow it is all that there is
	// Speed is the free flow of air as a part of the full one. It is the speed for Passage.Flow.
	Speed   float64
	Coolant []Branch // by circuit
}

// Branch is what a circuit does to the loop that it hangs on.
type Branch struct {
	Heat   float64 // W, into the coolant
	Passes float64 // m3/s, what passes at a drop of 1 kPa. 0 if it is shut
}

// Passage says how the flow of air through a device follows the pressure around it. The numbers belong to a kind of device, and
// do not change with its speed. The three products of them with the speed would not do: at a speed of 0 they say nothing, and a
// dark device leaks air.
type Passage struct {
	Full  float64 // m3/s at full speed with no pressure
	Stops float64 // Pa against it that stops it at full speed. That is less than what stops one of its fans
	Line  float64 // from 0 to 0.95, how straight it falls: 0 is a square root
}

// Flow returns what passes, m3/s, at a speed and at a pressure in Pa, that of the cold side less that of the hot side. It never
// falls as the pressure rises, and is below 0 where air is pushed back through the device. As the speed rises it may fall, by at
// most a tenth with a Line of 0.6, where the pressure aids fans that hardly turn: the curve is a fit, and no fan was measured
// there.
func (p Passage) Flow(speed, pressure float64) float64 {
	return float64(p.Full * Part(p.Line, speed, pressure/p.Stops))
}

// Part returns the flow of a passage as a part of its full one, with the pressure as a part of what stops it at full speed. It
// solves (1 - line) u |u| + line speed u = speed^2 + pressure.
func Part(line, speed, pressure float64) float64 {
	b := float64(speed*speed) + pressure
	if b == 0 {
		return 0
	}
	straight := float64(line * speed)
	root := math.Sqrt(float64(straight*straight) + float64(4*float64((1-line)*math.Abs(b))))
	return (b + b) / (straight + root)
}

// Face is how a device takes in air. Total is what its parts get, and Intake is the share of it that comes from the cold side.
// The rest comes from the hot side, through its lid. A device of which only one passage is known has it twice.
type Face struct {
	Intake, Total Passage
	// Misreads is by how much the sensor at the inlet is wrong once the pressure stops the intake, as a part of the way from the
	// temperature of the cold side to that of the hot one, 0 to 1. Up to there it grows with the pressure.
	Misreads float64
}

// Air returns what the device breathes between a cold and a hot side, in C, and the flow that it takes from the cold side, m3/s.
func (f Face) Air(speed, pressure, cold, hot float64) (air Air, intake float64) {
	intake, total := f.Intake.Flow(speed, pressure), f.Total.Flow(speed, pressure)
	own := 0.0 // of what the parts breathe, the part that is from the cold side
	if total > 0 {
		own = min(max(intake/total, 0), 1)
	}
	// What hardly moves stands in the air of its cold side, whichever way it goes. Without this the sign of next to nothing would
	// put a device that stands into other air.
	if moves := max(math.Abs(intake)/f.Intake.Full, math.Abs(total)/f.Total.Full) / Still; moves < 1 {
		own += float64((1 - own) * (1 - moves))
	}
	wrong := 0.0
	if stops := float64(f.Intake.Stops * float64(speed*speed)); pressure < 0 {
		wrong = f.Misreads
		if stops > 0 {
			wrong = float64(f.Misreads * min(-pressure/stops, 1))
		}
	}
	return Air{
		Temperature: hot + float64(own*(cold-hot)),
		Sensor:      cold + float64(wrong*(hot-cold)),
		Stream:      Stream{Told: true, Flow: total},
	}, intake
}
