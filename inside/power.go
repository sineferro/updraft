// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"errors"
	"fmt"
	"math"

	"github.com/sineferro/updraft/internal/num"
	"github.com/sineferro/updraft/loss"
)

// ClockExponent is the exponent of a part that names none. It goes with the work: 1.5 to 2.5 were measured.
const ClockExponent = 2

// Part is something that draws power and warms. Its draw is
//
//	Idle + load (Busy - Idle) clock^ClockExponent + Leaks (temperature - LeaksFrom)
//
// A part whose draw is told in watts has an Idle of 0 and a Busy of 1, and the watts as its load.
type Part struct {
	Idle, Busy    float64 // W, without a load and with all of it at full clock, both at LeaksFrom
	Ready         float64 // W, in place of Idle while Input.Ready holds. 0 if it has no such state
	ClockExponent float64 // 0 for the constant of that name
	Leaks         float64 // what it draws more for each degree, W/K
	LeaksFrom     float64 // C
	Lowest        float64 // W that no cap takes it below while it works
	Body          Body
	// Die is what the chip and its package store, J/K, beside what its sink stores, which is Body. Without it, or with nothing
	// Within the body, the sensor moves at once with the watts.
	Die float64
}

// Mover is a fan or a pump. While it is on it draws Still + Turning speed^3, with the speed as a part of its highest.
type Mover struct {
	Still, Turning float64 // W
	// Curves say how fast it turns while Input.Speed has ByCurve for it. Rises and Falls are how far its speed goes up and down
	// in a second then, and only a mover with curves has them.
	Curves       []Curve
	Rises, Falls float64
}

// Supply turns what a feed gives into what parts and movers draw.
type Supply struct {
	Feed  int
	Rated float64 // W that it can give
	Loss  loss.Curve
	Body  Body // what it loses warms this
}

// PartPower is what a part draws, and at which part of its full clock.
type PartPower struct{ Watts, Clock float64 }

// SupplyPower is what a supply does. Drawn less Given is its heat.
type SupplyPower struct {
	Given, Drawn float64 // W
	Load         float64 // Given as a part of what it is rated for. Above 1 it is overloaded, and here it goes on
}

// Power is what a device draws, and where it goes. The sum of the feeds is that of parts, movers and what supplies lose.
type Power struct {
	Parts    []PartPower
	Movers   []float64 // W
	Supplies []SupplyPower
	Feeds    []float64 // W from each
}

func (s Spec) weights() ([]float64, error) {
	if len(s.Supplies) == 0 {
		if s.Feeds != 1 || s.Shares != nil {
			return nil, errors.New("inside: a device without supplies has one feed")
		}
		return nil, nil
	}
	if s.Feeds < 1 {
		return nil, errors.New("inside: a device has a feed")
	}
	rated := make([]float64, s.Feeds)
	for i, supply := range s.Supplies {
		if supply.Feed < 0 || supply.Feed >= s.Feeds {
			return nil, fmt.Errorf("inside: supply %d is on a feed that is not there", i)
		}
		if !(supply.Rated > 0 && supply.Rated < math.Inf(1)) {
			return nil, fmt.Errorf("inside: supply %d has no rating", i)
		}
		if err := supply.Loss.Check(); err != nil {
			return nil, fmt.Errorf("inside: supply %d: %w", i, err)
		}
		rated[supply.Feed] += supply.Rated
	}
	if s.Shares != nil && len(s.Shares) != s.Feeds {
		return nil, errors.New("inside: each feed has a share, or none has")
	}
	weights := make([]float64, len(s.Supplies))
	for i, supply := range s.Supplies {
		weights[i] = supply.Rated
		if s.Shares != nil {
			share := s.Shares[supply.Feed]
			if !(share > 0 && share < math.Inf(1)) {
				return nil, fmt.Errorf("inside: feed %d has supplies, so its share is above 0", supply.Feed)
			}
			weights[i] = float64(share*supply.Rated) / rated[supply.Feed]
		}
	}
	return weights, nil
}

// part returns a part as it is now: one on which work is set up idles at Ready.
func (m *Model) part(in *Input, i int) *Part {
	p := &m.spec.Parts[i]
	if in.Ready == nil || !in.Ready[i] || p.Ready == 0 {
		return p
	}
	ready := *p
	ready.Idle = p.Ready
	return &ready
}

// power works out who draws what, with the temperature of each part in C. A device with supplies of which none is on is dark.
func (m *Model) power(in Input, temperatures []float64) Power {
	movers := len(m.spec.Movers)
	watts := make([]float64, movers+m.spec.Feeds)
	out := Power{
		Parts:    make([]PartPower, len(m.spec.Parts)),
		Movers:   watts[:movers:movers],
		Supplies: make([]SupplyPower, len(m.spec.Supplies)),
		Feeds:    watts[movers:],
	}
	working := 0.0
	for i, weight := range m.weights {
		if in.SupplyOn[i] {
			working += weight
		}
	}
	if len(m.weights) > 0 && working == 0 {
		return out
	}
	needed := 0.0
	for i := range m.spec.Parts {
		if in.PartOn[i] {
			out.Parts[i] = m.part(&in, i).draw(in.Load[i], in.Cap[i], temperatures[i])
			needed += out.Parts[i].Watts
		}
	}
	for i, mover := range m.spec.Movers {
		if in.MoverOn[i] {
			out.Movers[i] = mover.draw(in.Speed[i])
			needed += out.Movers[i]
		}
	}
	if len(m.weights) == 0 {
		out.Feeds[0] = needed
		return out
	}
	for i := range m.spec.Supplies {
		supply := &m.spec.Supplies[i]
		if in.SupplyOn[i] {
			given := float64(needed * (m.weights[i] / working))
			drawn := given + supply.Loss.Watts(supply.Rated, given)
			out.Supplies[i] = SupplyPower{Given: given, Drawn: drawn, Load: given / supply.Rated}
			out.Feeds[supply.Feed] += drawn
		}
	}
	return out
}

// draw returns what a part draws under a load. A cap slows its clock, and nothing else: one that is below what the part draws
// without a load is not kept. The exponent of the clock changes the clock that is told, and never the watts.
func (p *Part) draw(load, limit, temperature float64) PartPower {
	// Far below LeaksFrom the straight line of the leakage would give power back.
	always := max(p.Idle+float64(p.Leaks*(temperature-p.LeaksFrom)), 0)
	byLoad := float64(load * (p.Busy - p.Idle))
	limit = max(limit, p.Lowest)
	if byLoad == 0 || always+byLoad <= limit {
		return PartPower{Watts: always + byLoad, Clock: 1}
	}
	if limit <= always {
		return PartPower{Watts: always, Clock: 0}
	}
	return PartPower{Watts: limit, Clock: p.clock((limit - always) / byLoad)}
}

// clock returns the clock at which only a part of what a load draws at full clock is left. No other code knows how the draw
// follows the clock.
func (p *Part) clock(left float64) float64 { return num.Pow(left, 1/p.ClockExponent) }

func (m Mover) draw(speed float64) float64 {
	return m.Still + float64(m.Turning*float64(speed*float64(speed*speed)))
}
