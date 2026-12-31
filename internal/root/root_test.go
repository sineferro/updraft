// SPDX-License-Identifier: Apache-2.0

package root

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestRising(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 1))
	most := 0
	for range 20000 {
		at, slope := (random.Float64()-0.5)*100, math.Pow(10, random.Float64()*8-4)
		power := []float64{0.5, 1, 2, 3}[random.IntN(4)] // of these a half has no slope at the root, and 2 and 3 are flat there
		calls := 0
		wrong := []float64{1, 1, 0.1, 10, 0}[random.IntN(5)] // its slope may be off
		f := func(x float64) (float64, float64) {
			calls++
			off := math.Abs(x - at)
			return math.Copysign(slope*math.Pow(off, power), x-at), wrong * slope * power * math.Pow(off, power-1)
		}
		low, high := at-random.Float64()*200, at+random.Float64()*200
		got := Rising(f, low, high, low-10+random.Float64()*(high-low+20), 1e-11)
		if off := math.Abs(got - at); off > 1e-9 { // with a wrong slope it stops a few steps early
			t.Fatalf("the root at %v of power %v is off by %v", at, power, off)
		}
		most = max(most, calls)
	}
	if most > 150 {
		t.Errorf("a root took %d calls", most)
	}
}

func TestRisingAtAnEndOrWhereItIsFlat(t *testing.T) {
	line := func(x float64) (float64, float64) { return x, 1 }
	flat := func(x float64) (float64, float64) { return max(x-1, 0) + min(x+1, 0), 1 }
	for _, c := range []struct {
		name      string
		f         func(float64) (float64, float64)
		low, high float64
		least     float64
		most      float64
	}{
		{"at the lower end", line, 0, 1, 0, 0},
		{"at the upper end", line, -1, 0, 0, 0},
		{"no width", line, 0, 0, 0, 0},
		{"anywhere between -1 and 1", flat, -5, 7, -1, 1},
	} {
		if got := Rising(c.f, c.low, c.high, c.high, 1e-11); !(got >= c.least && got <= c.most) {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}
