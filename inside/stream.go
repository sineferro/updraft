// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/internal/num"
)

// AirExponent is the Exponent to give a stream of air through fins if nobody has measured one. A cold plate has 0.
const AirExponent = 0.33

// Stream is air or coolant that passes the stages of a device one after the other.
type Stream struct {
	Full     float64 // m3/s with all its movers at full speed and no pressure from outside. Without movers, what it is made for
	Capacity float64 // J/(m3 K) of a coolant. 0 for air, which has edge.AirPerDegree
	Stages   []Stage // from the inlet to the outlet. All movers in them are side by side in the flow
	// Exponent is that of the flow in what a body passes to the stream, 0 to 1. It is not that of its whole resistance, in which
	// the warming of the stream follows the flow too.
	Exponent float64
	// Walls says how far a place lives by the movers that it is Behind: with 1 it has no flow once they are out, with 0 it loses
	// no more than all others.
	Walls float64
	// Chassis is the part of the pressure of its movers that the rest of the stream takes, 0 to 1, and Hole is what flows back
	// through the place of a mover that is out, as a part of what a mover gives, both with the whole pressure of a mover. With 0
	// for both a mover that is out takes its share of the flow.
	Chassis, Hole float64
	// Passes is what a circuit lets pass at a drop of 1 kPa when it is open, m3/s. Only a circuit that hangs on a loop has it.
	Passes float64
}

// Stage is what stands side by side in a stream. The heat of its movers warms the stream before it reaches the bodies.
type Stage struct {
	Movers   []int
	Parts    []Place
	Supplies []Place
	// Mixes says how far what has passed the bodies and what has passed beside them mix before the next stage: 0 for a duct, 1
	// for all of it.
	Mixes float64
}

// Place is where a part or a supply stands in a stage.
type Place struct {
	Index  int
	Share  float64 // of the flow of the stream. If no place of the stage has one, they share all of it evenly
	Behind []int   // the movers of the stream whose flow it gets first. None if it gets the flow of all
}

// least is the smallest flow that counts as one, in W/K. The heat of a fan would make any temperature of less.
const least = 1e-3

// layout is what New makes of the streams. Bodies are the parts, and after them the supplies.
type layout struct {
	bodies       []Body
	air, coolant []stream
	loose        []int // bodies that stand in no stream
	looseMovers  []int
	leaking      []int   // parts whose draw depends on their temperature
	full         float64 // of all air
	dies         bool    // some part has a die of its own
}

type stream struct {
	Stream
	capacity float64 // W/K at full flow
	movers   []int
	stages   []stage
}

type stage struct {
	movers []int
	places []Place // by body
	mixes  float64
	whole  bool // the places share all of the stream
}

func part(x float64) bool { return x >= 0 && x <= 1 }

func amount(x float64) bool { return x >= 0 && x <= 1e12 }

func (s Spec) layout() (layout, error) {
	var l layout
	for i, p := range s.Parts {
		if err := p.Body.check(); err != nil {
			return l, fmt.Errorf("inside: part %d: %w", i, err)
		}
		l.bodies = append(l.bodies, p.Body)
		if !dieFits(p) {
			return l, fmt.Errorf("inside: part %d: a die stores at least 0.001 J/K, on a body that stores heat, "+
				"and has 0 K/W to it or at least 1e-6", i)
		}
		l.dies = l.dies || p.split()
		if p.Leaks > 0 {
			l.leaking = append(l.leaking, i)
		}
	}
	for i, supply := range s.Supplies {
		if err := supply.Body.check(); err != nil {
			return l, fmt.Errorf("inside: supply %d: %w", i, err)
		}
		l.bodies = append(l.bodies, supply.Body)
	}
	if !(s.Line >= 0 && s.Line <= 0.95) {
		return l, errors.New("inside: Line is from 0 to 0.95")
	}
	stands, moves := make([]bool, len(l.bodies)), make([]bool, len(s.Movers))
	var err error
	if l.air, err = s.streams(s.Air, true, stands, moves); err != nil {
		return l, fmt.Errorf("inside: air %w", err)
	}
	if l.coolant, err = s.streams(s.Coolant, false, stands, moves); err != nil {
		return l, fmt.Errorf("inside: coolant %w", err)
	}
	for _, stream := range l.air {
		l.full += stream.Full
	}
	for i, b := range l.bodies {
		if !stands[i] {
			if b.Passes != 0 {
				return l, fmt.Errorf("inside: body %d passes heat to a stream, and stands in none", i)
			}
			l.loose = append(l.loose, i)
		}
	}
	for i, taken := range moves {
		if !taken {
			l.looseMovers = append(l.looseMovers, i)
		}
	}
	return l, s.runaway(l)
}

func (b Body) check() error {
	switch {
	case b == Body{}:
		return nil
	case !(b.Stores >= 1e-3 && amount(b.Stores)):
		return errors.New("a body stores heat, at least 0.001 J/K")
	case !(b.Within >= 0 && b.Within <= 1e3):
		return errors.New("a resistance within a body is from 0 to 1000 K/W")
	case !amount(b.Passes) || !amount(b.ToAir):
		return errors.New("a body passes 0 W/K or more")
	}
	return nil
}

// dieFits tells whether a die makes sense on the body of its part. So close to it that 1/Within has no bound, it would not.
func dieFits(p Part) bool {
	within := p.Body.Within
	return p.Die == 0 || p.Die >= 1e-3 && amount(p.Die) && p.Body.Stores > 0 && (within == 0 || within >= 1e-6)
}

func (s Spec) streams(from []Stream, air bool, stands, moves []bool) ([]stream, error) {
	var all []stream
	for i, stream := range from {
		made, err := s.stream(stream, air, stands, moves)
		if err != nil {
			return nil, fmt.Errorf("%d: %w", i, err)
		}
		all = append(all, made)
	}
	return all, nil
}

func (s Spec) stream(from Stream, air bool, stands, moves []bool) (stream, error) {
	made := stream{Stream: from}
	perDegree := from.Capacity
	if air {
		perDegree = edge.AirPerDegree
	}
	switch {
	case air && (from.Capacity != 0 || from.Passes != 0):
		return made, errors.New("only coolant has Capacity and Passes")
	case !(perDegree >= 1 && amount(perDegree)):
		return made, errors.New("a coolant takes up heat, at least 1 J/(m3 K)")
	case !(from.Full > 0 && from.Full <= 1e6):
		return made, errors.New("a full flow is above 0 and up to 1e6 m3/s")
	case !part(from.Exponent) || !part(from.Walls) || !part(from.Chassis):
		return made, errors.New("each of Exponent, Walls and Chassis is from 0 to 1")
	case !amount(from.Hole) || !amount(from.Passes):
		return made, errors.New("each of Hole and Passes is 0 or more")
	}
	if made.capacity = float64(perDegree * from.Full); made.capacity < 1 {
		return made, errors.New("a full flow takes up at least 1 W/K")
	}
	for _, given := range from.Stages {
		for _, m := range given.Movers {
			if m < 0 || m >= len(moves) || moves[m] {
				return made, fmt.Errorf("mover %d is not there, or stands in two places", m)
			}
			moves[m] = true
			made.movers = append(made.movers, m)
		}
	}
	for i, given := range from.Stages {
		st := stage{movers: append([]int(nil), given.Movers...), mixes: given.Mixes}
		if !part(given.Mixes) {
			return made, fmt.Errorf("stage %d: Mixes is from 0 to 1", i)
		}
		for _, p := range given.Parts {
			if p.Index < 0 || p.Index >= len(s.Parts) {
				return made, fmt.Errorf("stage %d has part %d, which is not there", i, p.Index)
			}
			st.places = append(st.places, p)
		}
		for _, p := range given.Supplies {
			if p.Index < 0 || p.Index >= len(s.Supplies) {
				return made, fmt.Errorf("stage %d has supply %d, which is not there", i, p.Index)
			}
			p.Index += len(s.Parts)
			st.places = append(st.places, p)
		}
		sum, err := s.share(st.places, made.movers, stands)
		if err != nil {
			return made, fmt.Errorf("stage %d: %w", i, err)
		}
		st.whole = math.Abs(sum-1) <= 1e-9
		made.stages = append(made.stages, st)
	}
	return made, nil
}

// share gives each place its share, and takes the bodies that stand there. It returns the sum of the shares.
func (s Spec) share(places []Place, movers []int, stands []bool) (float64, error) {
	sum := 0.0
	for i := range places {
		p := &places[i]
		if stands[p.Index] {
			return 0, fmt.Errorf("body %d stands in two places", p.Index)
		}
		stands[p.Index] = true
		body := Body{}
		if p.Index < len(s.Parts) {
			body = s.Parts[p.Index].Body
		} else {
			body = s.Supplies[p.Index-len(s.Parts)].Body
		}
		if !(body.Passes >= 1e-6) {
			return 0, fmt.Errorf("body %d passes no heat to the stream", p.Index)
		}
		if !part(p.Share) {
			return 0, errors.New("a share is from 0 to 1")
		}
		p.Behind = append([]int(nil), p.Behind...)
		for _, m := range p.Behind {
			if !slices.Contains(movers, m) {
				return 0, fmt.Errorf("a place is behind mover %d, which is not in the stream", m)
			}
		}
		sum += p.Share
	}
	if sum > 1+1e-9 {
		return 0, errors.New("the shares of a stage are more than the stream")
	}
	even := sum == 0
	for i := range places {
		if even {
			places[i].Share = 1 / float64(len(places))
			sum = 1
		} else if places[i].Share == 0 {
			return 0, errors.New("each place has a share, or none has")
		}
	}
	return sum, nil
}

// runaway refuses a part whose leakage would add half of the heat or more that warms it, at full flow.
func (s Spec) runaway(l layout) error {
	out := make([]float64, len(l.bodies))
	for _, all := range [][]stream{l.air, l.coolant} {
		for _, stream := range all {
			for _, st := range stream.stages {
				for _, p := range st.places {
					out[p.Index] = grip(l.bodies[p.Index].Passes, float64(stream.capacity*p.Share))
				}
			}
		}
	}
	for i, p := range s.Parts {
		b := p.Body
		if through := out[i] + b.ToAir; p.Leaks > 0 && b != (Body{}) && !(float64(p.Leaks*(b.Within+1/through)) < 0.5) {
			return fmt.Errorf("inside: part %d leaks so much more as it warms that nothing holds it", i)
		}
	}
	return nil
}

// turning returns the mean speed of those of some movers that turn, and how many do.
func turning(in *Input, movers []int) (speed float64, count int) {
	for _, m := range movers {
		if in.MoverOn[m] && in.Speed[m] > 0 {
			speed += in.Speed[m]
			count++
		}
	}
	if count > 0 {
		speed /= float64(count)
	}
	return speed, count
}

// free returns the flow that some of all movers, side by side at one speed, give with no pressure from outside, as a part of the
// full one. The stream is open by a part, 0 to 1.
func (s *Stream) free(speed float64, count, all int, open float64) float64 {
	if count == 0 || open == 0 {
		return 0
	}
	some, n := float64(count), float64(all)
	narrow := math.Sqrt(s.Chassis) / open
	still := float64(n*math.Sqrt(1-s.Chassis)) + float64(float64((n-some)*s.Hole)*narrow)
	through := float64(some * narrow)
	return float64(speed*some) / math.Sqrt(float64(still*still)+float64(through*through))
}

// even tells whether all movers of the stream turn at one speed, so that no place has less than another.
func (s *stream) even(in *Input) bool {
	for _, m := range s.movers {
		if !in.MoverOn[m] || in.Speed[m] != in.Speed[s.movers[0]] {
			return false
		}
	}
	return true
}

// lane returns what is left to a place of its share, by the movers that it is behind. Speed is the mean of all that turn in the
// stream.
func (s *stream) lane(in *Input, behind []int, speed float64, even bool) float64 {
	if even || len(behind) == 0 || s.Walls == 0 || speed == 0 {
		return 1
	}
	own, count := turning(in, behind)
	runs := min(float64(own*float64(count))/float64(speed*float64(len(behind))), 1)
	return 1 - float64(s.Walls*(1-runs))
}

// spread writes the flow of each stream of air, as a part of its full one, if they are to let a flow in m3/s pass together. Free
// has the flow that each has with no pressure. One pressure acts on all of them, and none flows against the others.
func (l layout) spread(line, flow float64, free, out []float64) {
	fastest := 0.0
	for _, f := range free {
		fastest = max(fastest, f)
	}
	sign, want := 1.0, math.Abs(flow)
	mean := want / l.full
	// At one of these pressures no stream lets anything pass in the direction of the flow, and at the other each lets pass at
	// least the mean, by the equation of edge.Part with the speed that is worst for that.
	nothing := -float64(fastest * fastest)
	enough := float64(float64(mean*mean) * (1 - line + float64(line*line)/4))
	if flow < 0 {
		sign, nothing = -1, 0
		enough = -float64(fastest*(fastest+float64(line*mean))) - float64((1-line)*float64(mean*mean))
	}
	try := func(pressure float64) (over float64) {
		for i, f := range free {
			out[i] = max(float64(sign*edge.Part(line, f, pressure)), 0)
			over += float64(out[i] * l.air[i].Full)
		}
		return over - want
	}
	// Regula falsi, which halves the weight of an end that stays (Illinois).
	below, above := -want, try(enough)
	over, side := above, 0
	for i := 0; i < 100 && math.Abs(over) > float64(1e-9*want); i++ {
		pressure := nothing + float64((enough-nothing)*(-below/(above-below)))
		if over = try(pressure); over > 0 {
			enough, above = pressure, over
			if side > 0 {
				below /= 2
			}
			side = 1
		} else {
			nothing, below = pressure, over
			if side < 0 {
				above /= 2
			}
			side = -1
		}
	}
	if over <= -want { // a trickle against fast movers: no number lies between the two pressures
		over = try(enough)
	}
	for i := range out {
		out[i] = float64(float64(sign*out[i]) * (want / (over + want)))
	}
}

// airflows returns the flow of each stream of air as a part of its full one, below 0 backwards, and the free flow of all.
func (m *Model) airflows(in *Input, speeds, out []float64) (free float64) {
	var some [8]float64
	alone := some[:0]
	for i := range m.air {
		s := &m.air[i]
		speed, count := turning(in, s.movers)
		speeds[i] = speed
		f := s.free(speed, count, len(s.movers), 1)
		alone = append(alone, f)
		free += float64(f * s.Full)
	}
	told := in.Edge.Air.Stream
	switch {
	case !told.Told || told.Flow == free:
		copy(out, alone)
	case float64(math.Abs(told.Flow)*edge.AirPerDegree) < least:
		clear(out)
	case len(m.air) == 1:
		out[0] = told.Flow / m.full
	case len(m.air) > 1:
		m.spread(m.spec.Line, told.Flow, alone, out)
	}
	return free
}

// byFlow returns what a flow, as a part of the full one, leaves of what a body passes to the stream.
func (s *stream) byFlow(flow float64) float64 {
	if s.Exponent == 0 {
		return 1
	}
	return num.Pow(flow, s.Exponent)
}
