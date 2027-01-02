// SPDX-License-Identifier: Apache-2.0

// Package exchanger says what heat passes from a hot stream to a cold one: in the coil of an air handler, in the door of a rack
// and between a loop and its facility. docs/math/loop.md has the equations, and docs/math/room.md those of a door.
package exchanger

import (
	"errors"
	"math"

	"github.com/sineferro/updraft/internal/num"
)

// What a cubic metre of a coolant takes to warm by a degree, J/(m3 K).
const (
	Water = 4.17e6
	PG25  = 4.053e6 // with a quarter of propylene glycol, at 25 C
)

// Fluid is a coolant as it comes in.
type Fluid struct{ Temperature, Flow float64 } // C, m3/s

// Stream is what passes on one side: its flow, and Heat, what it carries for each degree.
type Stream struct{ Flow, Heat float64 } // m3/s, W/K

// Of returns the stream of a flow whose fluid stores some J/(m3 K).
func Of(flow, stores float64) Stream { return Stream{Flow: flow, Heat: float64(flow * stores)} }

// Exchanger is an exchanger in counterflow. Its conductance follows both flows, as that of two films in series:
//
//	UA = UA0 / ((1 - ColdPart) (hot / HotFlow)^-HotPower + ColdPart (cold / ColdFlow)^-ColdPower)
type Exchanger struct {
	UA                  float64 // UA0, W/K, at the two flows
	HotFlow, ColdFlow   float64 // m3/s
	HotPower, ColdPower float64
	ColdPart            float64 // of the resistance at the two flows, 0 to 1
}

// Check returns an error if the numbers make no sense.
func (e Exchanger) Check() error {
	above := func(x float64) bool { return x > 0 && x < math.Inf(1) }
	power := func(x float64) bool { return x >= 0 && x <= 1 }
	if !above(e.UA) || !above(e.HotFlow) || !above(e.ColdFlow) || !power(e.HotPower) || !power(e.ColdPower) ||
		!(e.ColdPart >= 0 && e.ColdPart < 1) {
		return errors.New("exchanger: it has a conductance at two flows above 0, powers from 0 to 1, and a cold part below 1")
	}
	return nil
}

// Rate returns the UA with which an exchanger passes some watts at a difference between the two streams as they come in, which is
// how a data sheet has it.
func Rate(watts, difference float64, hot, cold Stream) (float64, error) {
	least, ratio := streams(hot, cold)
	part := watts / float64(least*difference)
	if !(part > 0 && part < 1) {
		return 0, errors.New("exchanger: no exchanger passes that much between these streams")
	}
	if 1-ratio < 1e-7 {
		return float64(least * (part / (1 - part))), nil
	}
	return float64(least * (num.Log((1-float64(part*ratio))/(1-part)) / (1 - ratio))), nil
}

func streams(hot, cold Stream) (least, ratio float64) {
	least = min(hot.Heat, cold.Heat)
	return least, least / max(hot.Heat, cold.Heat)
}

// films returns the resistance of either side at two flows above 0, K/W.
func (e Exchanger) films(hot, cold Stream) (ofHot, ofCold float64) {
	return (1 - e.ColdPart) / float64(e.UA*num.Pow(hot.Flow/e.HotFlow, e.HotPower)),
		e.ColdPart / float64(e.UA*num.Pow(cold.Flow/e.ColdFlow, e.ColdPower))
}

// Passes returns the heat that goes from the hot to the cold stream for each degree between them as they come in, W/K. It is 0 if
// one of them stands.
func (e Exchanger) Passes(hot, cold Stream) float64 {
	if !(hot.Flow > 0 && cold.Flow > 0) {
		return 0
	}
	ofHot, ofCold := e.films(hot, cold)
	least, ratio := streams(hot, cold)
	units := 1 / float64(least*(ofHot+ofCold))
	if 1-ratio < 1e-7 {
		return float64(least * (units / (1 + units)))
	}
	left := num.Exp(-float64(units * (1 - ratio)))
	return float64(least * ((1 - left) / (1 - float64(ratio*left))))
}

// Halves returns what passes from the hot stream to the metal between the streams, and from the metal to the cold one, for each
// degree. In series they are what Passes has. A side that stands passes nothing. If only the hot side stands, the metal goes to
// the temperature of the cold stream by the film of that side. A hot side that hardly flows comes to that without a jump.
func (e Exchanger) Halves(hot, cold Stream) (toMetal, toCold float64) {
	if hot.Flow > 0 {
		film := (1 - e.ColdPart) / float64(e.UA*num.Pow(hot.Flow/e.HotFlow, e.HotPower))
		toMetal = through(hot.Heat, film)
	}
	if !(cold.Flow > 0) {
		return toMetal, 0
	}
	moves, alone := hot.Flow/float64(still*e.HotFlow), 0.0
	if moves < 1 {
		if alone = cold.Heat; e.ColdPart > 0 {
			alone = through(cold.Heat, e.ColdPart/float64(e.UA*num.Pow(cold.Flow/e.ColdFlow, e.ColdPower)))
		}
		if !(hot.Flow > 0) {
			return 0, alone
		}
	}
	// Where the hot stream is thin the two resistances are alike but for rounding: the metal then has the cold one's temperature.
	rest := 1/e.Passes(hot, cold) - 1/toMetal
	least := 1e-9 / toMetal
	if moves < 1 { // and then no more passes from the metal than with none
		square := float64(moves * moves)
		least = float64(square*least) + (1-square)/alone
	}
	return toMetal, 1 / max(rest, least)
}

// still is the part of HotFlow below which the hot side hardly flows.
const still = 0.001

// through is what a stream gives a wall of one temperature behind a film, for each degree.
func through(heat, film float64) float64 {
	return float64(heat * (1 - num.Exp(-1/float64(film*heat))))
}

// Line is how a stream leaves a coil, as a straight line of what comes in: it goes Part of the way from there to To. The zero
// value leaves it as it is.
type Line struct {
	Part float64 // 0 to 1
	To   float64 // C
}

// Of returns the temperature of what leaves, for that of what comes in.
func (l Line) Of(in float64) float64 { return in - float64(l.Part*(in-l.To)) }

// Cooled is one of the streams that a coolant is cooled in: the coil of an air handler, or the exchanger of a loop. A valve holds
// what leaves it at Set as long as it can: between Shut, what metal does to it without coolant, and Full, with the valve open.
// It never warms the stream.
type Cooled struct {
	Heat   float64 // of the stream, W/K
	Warmer float64 // the stream comes in by this much warmer than the place it is drawn from, K
	Set    float64 // C
	Full   Line
	Shut   Line // the zero value where nothing stores heat
	// Still and Follows are read by SettleApart alone: the place that the stream is drawn from has Still + Follows m, where m
	// is the mean of what leaves all of the streams. 0 <= Follows < 1.
	Still, Follows float64
}

// Out returns the temperature of the stream as it leaves, for that of the place it is drawn from.
func (c Cooled) Out(from float64) float64 {
	in := from + c.Warmer
	return min(c.Shut.Of(in), max(c.Set, c.Full.Of(in)))
}

// at returns the line that Out goes by around a temperature of the place.
func (c Cooled) at(from float64) Line {
	in := from + c.Warmer
	switch full := c.Full.Of(in); {
	case c.Shut.Of(in) <= max(c.Set, full):
		return c.Shut
	case full >= c.Set:
		return c.Full
	}
	return Line{Part: 1, To: c.Set}
}

// bends returns the temperatures of the place at which Out may go over from one line to another, and NaN for the rest.
func (c Cooled) bends() [3]float64 {
	bends := [3]float64{math.NaN(), math.NaN(), math.NaN()}
	for n, l := range []Line{c.Shut, c.Full} {
		if left := 1 - l.Part; left > 0 {
			bends[n] = (c.Set-float64((1-left)*l.To))/left - c.Warmer
		}
	}
	if apart := c.Full.Part - c.Shut.Part; apart != 0 {
		bends[2] = (float64(c.Full.Part*c.Full.To)-float64(c.Shut.Part*c.Shut.To))/apart - c.Warmer
	}
	return bends
}

// Settle returns the temperature t of the place that streams are drawn from, where t = still + follows m, and m is the mean of
// what leaves them. It needs 0 <= follows < 1, and then there is one t.
func Settle(still, follows float64, cooled []Cooled) float64 {
	if len(cooled) == 0 {
		return still
	}
	heat := 0.0
	for _, c := range cooled {
		heat += c.Heat
	}
	// Between two bends the mean is a straight line, so the right piece has the answer in closed form.
	from, to := math.Inf(-1), math.Inf(1)
	for _, c := range cooled {
		for _, bend := range c.bends() {
			if bend > from && !math.IsInf(bend, 1) && bend-still-float64(follows*Mean(cooled, bend)) <= 0 {
				from = bend
			}
		}
	}
	for _, c := range cooled {
		for _, bend := range c.bends() {
			if bend > from && bend < to {
				to = bend
			}
		}
	}
	within := between(from, to)
	slope, at0 := 0.0, 0.0
	for _, c := range cooled {
		part := c.Heat / heat
		line := c.at(within)
		left := 1 - line.Part
		slope += float64(part * left)
		at0 += float64(part * (float64(left*c.Warmer) + float64((1-left)*line.To)))
	}
	return (still + float64(follows*at0)) / (1 - float64(follows*slope))
}

// between returns a number inside of a piece, which may be open at either end.
func between(from, to float64) float64 {
	switch low, high := !math.IsInf(from, -1), !math.IsInf(to, 1); {
	case low && high:
		return from/2 + to/2
	case low:
		return from + 1
	case high:
		return to - 1
	}
	return 0
}

// SettleApart is Settle for streams that are drawn from places of their own, by their Still and Follows. It returns the mean of
// what leaves them, and there is one.
func SettleApart(cooled []Cooled) float64 {
	heat := 0.0
	for _, c := range cooled {
		heat += c.Heat
	}
	mean := func(m float64) float64 {
		sum := 0.0
		for _, c := range cooled {
			sum += float64(c.Heat * c.Out(c.Still+float64(c.Follows*m)))
		}
		return sum / heat
	}
	// The bends of all streams as values of the mean. One whose place does not follow it has none.
	var bends []float64
	for _, c := range cooled {
		for _, bend := range c.bends() {
			if at := (bend - c.Still) / c.Follows; c.Follows > 0 && !math.IsNaN(at) && !math.IsInf(at, 0) {
				bends = append(bends, at)
			}
		}
	}
	from, to := math.Inf(-1), math.Inf(1)
	for _, bend := range bends {
		if bend > from && bend-mean(bend) <= 0 {
			from = bend
		}
	}
	for _, bend := range bends {
		if bend > from && bend < to {
			to = bend
		}
	}
	within := between(from, to)
	slope, at0 := 0.0, 0.0
	for _, c := range cooled {
		part := c.Heat / heat
		line := c.at(c.Still + float64(c.Follows*within))
		left := 1 - line.Part
		slope += float64(part * float64(left*c.Follows))
		at0 += float64(part * (float64(left*(c.Still+c.Warmer)) + float64((1-left)*line.To)))
	}
	return at0 / (1 - slope)
}

// Mean returns the mean temperature of what leaves some streams that are drawn from one place.
func Mean(cooled []Cooled, from float64) float64 {
	sum, heat := 0.0, 0.0
	for _, c := range cooled {
		sum += float64(c.Heat * c.Out(from))
		heat += c.Heat
	}
	return sum / heat
}
