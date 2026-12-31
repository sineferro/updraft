// SPDX-License-Identifier: Apache-2.0

package breaker

import (
	"fmt"
	"math"

	"github.com/sineferro/updraft/internal/num"
)

// body is a heated body with one time constant. Its heat is the square of the load that would hold it there, and it follows
//
//	d heat / dt = (load^2 - heat) / tau
//
// The breaker opens when the heat reaches opensAt.
type body struct{ opensAt, tau float64 }

// after returns the heat after some seconds in which the square of the load has some mean.
func (b body) after(heat, meanSquare, seconds float64) float64 {
	return meanSquare + float64((heat-meanSquare)*num.Exp(-seconds/b.tau))
}

// opensIn returns how long the body takes to reach opensAt.
func (b body) opensIn(heat, meanSquare float64) float64 {
	switch {
	case heat >= b.opensAt:
		return 0
	case meanSquare <= b.opensAt:
		return math.Inf(1)
	}
	return float64(b.tau * num.Log((meanSquare-heat)/(meanSquare-b.opensAt)))
}

// fitted is what a curve says of a body: with the time constant soonest it opens at no point later than the curve, and with
// latest at none sooner. miss is the factor by which the best one between them misses the worst point.
type fitted struct{ opensAt, soonest, latest, miss float64 }

// fit finds the heat at which a body opens that was at the heat start when the tests began. For any such heat the best time
// constant is known, so there is one number to search: how far opensAt is below the square of the first load, as a part of what
// lies between that and start. Its logarithm is tried on a grid, and then between the neighbours of the best.
func fit(points []Point, start float64) (fitted, error) {
	square := float64(points[0].Load * points[0].Load)
	try := func(logGap float64) fitted {
		b := body{opensAt: square - float64((square-start)*num.Exp(logGap)), tau: 1}
		f := fitted{opensAt: b.opensAt, soonest: math.Inf(1)}
		for _, p := range points {
			tau := p.Seconds / b.opensIn(start, float64(p.Load*p.Load))
			f.soonest, f.latest = min(f.soonest, tau), max(f.latest, tau)
		}
		f.miss = math.Sqrt(f.latest / f.soonest)
		return f
	}
	// The breaker holds its rating, so opensAt is above 1 by more than rounding. A smaller gap than e^-20 would drown in that of
	// opensAt.
	const lowest, step, holds = -20, 0.01, 1.001
	highest := num.Log((square - holds) / (square - start))
	best, at := fitted{miss: math.Inf(1)}, highest
	look := func(logGap float64) {
		if logGap < lowest || logGap >= highest {
			return
		}
		if f := try(logGap); f.miss < best.miss {
			best, at = f, logGap
		}
	}
	for i := 1.0; highest-float64(i*step) > lowest; i++ {
		look(highest - float64(i*step))
	}
	for width := step; width > 1e-9; width /= 2 {
		look(at - width)
		look(at + width)
	}
	if !(best.miss <= worstMiss) {
		return fitted{}, fmt.Errorf("breaker: one heated body misses a time of this curve by a factor of %.3g", best.miss)
	}
	return best, nil
}
