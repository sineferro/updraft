// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"math"

	"github.com/sineferro/updraft/internal/num"
)

// Body is what warms and cools: a chip with its heat sink or cold plate, or a whole small device. It has one temperature, and its
// sensor sits Within away from that, where the heat comes in. A part with a Die is two: the die, which the sensor reads, and the
// sink, which is this body, Within apart. The zero value stores nothing: the heat of such a part goes into
// the air around the device at once, and it is as warm as that air.
type Body struct {
	Stores float64 // J/K
	Within float64 // K/W from the sensor to the body. No flow changes it
	// Passes is what the body passes to the stream that it stands in at the full flow of its place, W/K. The heat that the stream
	// can take limits it further. It is 0 for a body in no stream.
	Passes float64
	// ToAir is what the body gives to the air around the device at any flow, W/K. For a part in air that is what is left when
	// nothing moves, and for one on a cold plate its second path.
	ToAir float64
}

// hottest is the highest temperature by which leakage goes. A straight line for it means nothing there, and without an end a
// part that nothing cools would warm to infinity. Invented.
const hottest = 150 // C

// decay is for a step of z time constants, in which a difference fades. It returns the mean of what is left of it, (1 - e^-z) /
// z, and by how much that is less than all of it, as a part of z.
func decay(z float64) (first, second float64) {
	if z < 1./64 { // the differences below would lose digits
		second = 0.5 - float64(z*(1./6-float64(z*(1./24-float64(z*(1./120-float64(z*(1./720-z/5040))))))))
		return 1 - float64(z*second), second
	}
	first = (1 - num.Exp(-z)) / z
	return first, (1 - first) / z
}

// grip returns what a wall at one temperature passes to a stream for each degree between it and the stream as that comes in, W/K.
// The stream takes at most its own capacity, also in W/K.
func grip(passes, capacity float64) float64 {
	if capacity == 0 || passes == 0 {
		return 0
	}
	mean, _ := decay(passes / capacity)
	return float64(passes * mean)
}

// cooling is what takes heat from a body in a step.
type cooling struct {
	grip, toAir   float64 // W/K
	degrees       float64 // K that a watt warms the body by in the step, if nothing took heat
	first, second float64 // of decay
}

func (b *Body) cooling(grip, seconds float64) cooling {
	c := cooling{grip: grip, toAir: b.ToAir, degrees: seconds / b.Stores}
	if seconds < math.Inf(1) {
		c.first, c.second = decay(float64((grip + b.ToAir) * c.degrees))
	}
	return c
}

// split tells whether a die and a sink each have a temperature of their own.
func (p *Part) split() bool { return p.Die > 0 && p.Body.Within > 0 }

// pair is a step of a die and the sink that it is on. The heat goes in at the die, and leaves from the sink.
type pair struct {
	between, die, sink float64 // W/K, and the J/K of both
	// end and mean are by which the rates of die and sink at the start give what they have changed by at the end, and on the
	// mean over the step.
	end, mean [2][2]float64
}

// twoBodies solves both bodies together, which is exact at any length. The two rates at which they come to rest are never the
// same, so each is taken on its own.
func twoBodies(die, sink, within, out, seconds float64) pair {
	p := pair{between: 1 / within, die: die, sink: sink}
	up, down, away := p.between/die, p.between/sink, (p.between+out)/sink
	apart := (up - away) / 2
	both := float64(up * down)
	half := math.Sqrt(float64(apart*apart) + both)
	fast := (up+away)/2 + half
	slow := float64(up*(out/sink)) / fast // by the product, as a difference would lose its digits
	// half is more than apart, by this much and that. The smaller one is found by a product too.
	far := half + math.Abs(apart)
	less, more := both/far, far
	if apart < 0 {
		less, more = far, both/far
	}
	slowFirst, slowSecond := decay(float64(slow * seconds))
	fastFirst, fastSecond := decay(float64(fast * seconds))
	per := seconds / float64(2*half)
	of := func(slow, fast float64) [2][2]float64 {
		cross := float64((slow - fast) * per)
		return [2][2]float64{
			{float64((float64(slow*less) + float64(fast*more)) * per), float64(cross * up)},
			{float64(cross * down), float64((float64(slow*more) + float64(fast*less)) * per)},
		}
	}
	p.end, p.mean = of(slowFirst, fastFirst), of(slowSecond, fastSecond)
	return p
}

// pairStep is step for a die and its sink. An endless one ends where one body would, with the die above it by its watts.
func (c *cooling) pairStep(p *pair, within, die, sink, watts, stream, air float64) (toDie, toSink, intoStream,
	intoAir float64) {
	if !(c.degrees < math.Inf(1)) {
		if c.grip+c.toAir == 0 && watts == 0 { // what the two hold stays, and they even out
			at := (float64(p.die*die) + float64(p.sink*sink)) / (p.die + p.sink)
			return at, at, 0, 0
		}
		toSink, intoStream, intoAir = c.step(sink, watts, stream, air)
		return toSink + float64(within*watts), toSink, intoStream, intoAir
	}
	down := float64(p.between * (die - sink))
	first := (watts - down) / p.die
	second := (down - float64(c.grip*(sink-stream)) - float64(c.toAir*(sink-air))) / p.sink
	toDie = die + float64(p.end[0][0]*first) + float64(p.end[0][1]*second)
	toSink = sink + float64(p.end[1][0]*first) + float64(p.end[1][1]*second)
	mean := sink + float64(p.mean[1][0]*first) + float64(p.mean[1][1]*second)
	return toDie, toSink, float64(c.grip * (mean - stream)), float64(c.toAir * (mean - air))
}

// step returns the temperature of a body after the step, and the means of the watts that went into its stream and into the air
// around. The watts put into it and the temperatures of both stand still during the step. After an endless step it is at rest:
// what it is given goes out, and it is NaN if it has no way out. One that is given nothing and has none keeps its temperature.
func (c *cooling) step(from, watts, stream, air float64) (to, intoStream, intoAir float64) {
	net := watts - float64(c.grip*(from-stream)) - float64(c.toAir*(from-air))
	var mean float64
	switch out := c.grip + c.toAir; {
	case c.degrees < math.Inf(1):
		by := float64(net * c.degrees)
		to, mean = from+float64(by*c.first), from+float64(by*c.second)
	case out > 0:
		to = from + net/out
		mean = to
	case watts == 0:
		return from, 0, 0
	default:
		return math.NaN(), 0, 0
	}
	return to, float64(c.grip * (mean - stream)), float64(c.toAir * (mean - air))
}

// leaking returns the temperature of the sensor of a part in the instant in which the step begins, from that of its body. The
// watts depend on it by the leakage, and it on them by what is Within.
func (p *Part) leaking(load, limit, body, within float64) float64 {
	if within == 0 {
		return min(body, hottest)
	}
	watts := 0.0
	for range 4 { // the draw is made of four straight pieces, so this ends on the right one
		now := p.draw(load, limit, body+float64(within*watts))
		slope := 0.0
		if now.Watts > 0 && (now.Clock == 1 || now.Clock == 0) {
			slope = float64(p.Leaks * within)
		}
		watts += (now.Watts - watts) / (1 - slope)
	}
	return min(body+float64(within*watts), hottest)
}
