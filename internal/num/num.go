// SPDX-License-Identifier: Apache-2.0

// Package num has the exponential, the logarithm and the power with the same bits on every processor, so that a run of the model
// can be repeated anywhere. Those of package math differ from one architecture to another.
//
// Go rounds + - * / and math.Sqrt alike everywhere, but it may compute x*y + z with one rounding instead of two, also across
// statements, and it does so on some processors only. A product inside a conversion, float64(x*y), is always rounded by itself.
// So every product of floats in this module is written like that, and a test at the root of the module fails for one that is not.
// Whoever hands a product to the model has to round it in the same way, as Go may put a function into its caller.
package num

import "math"

// ln2 in two parts. ln2High has 32 bits, so that its product with an exponent is exact.
const (
	ln2High = 0xb17217f7p-32
	ln2Low  = math.Ln2 - ln2High
)

// Exp returns e to the x. Its result is off by at most 2^-52 of it where that is a normal number. It never
// falls as x rises, by any step that a test has tried, and is at most 1 for x of at most 0.
func Exp(x float64) float64 {
	switch {
	case math.IsNaN(x):
		return x
	case x > 710: // the largest float64 is e to the 709.78
		return math.Inf(1)
	case x < -746: // and half of the smallest e to the -745.13
		return 0
	}
	// x = k ln 2 + r, with r in half of ln 2 around 0, where Taylor's series needs 13 terms.
	k := math.Floor(float64(x*(1/math.Ln2)) + 0.5)
	high := x - float64(k*ln2High)
	low := float64(k * ln2Low)
	r := high - low
	sum := 0.0
	for n := 13; n >= 2; n-- {
		sum = float64((sum + inverse[n]) * r)
	}
	// The terms are added from the smallest, with what the rounding of r has lost.
	sum = float64(sum*r) + ((high - r) - low)
	return math.Ldexp(1+(r+sum), int(k))
}

// inverse has 1/n!.
var inverse = [14]float64{1, 1, 1. / 2, 1. / 6, 1. / 24, 1. / 120, 1. / 720, 1. / 5040, 1. / 40320, 1. / 362880, 1. / 3628800,
	1. / 39916800, 1. / 479001600, 1. / 6227020800}

// Log returns the natural logarithm of x: -Inf at 0, and NaN below. Its result is off by at most 2^-51 of it.
func Log(x float64) float64 {
	switch {
	case math.IsNaN(x) || math.IsInf(x, 1):
		return x
	case x < 0:
		return math.NaN()
	case x == 0:
		return math.Inf(-1)
	}
	// x = m 2^k with m between the root of a half and that of 2, and ln m = 2 artanh s.
	m, exponent := math.Frexp(x)
	if m < math.Sqrt2/2 {
		m, exponent = m+m, exponent-1
	}
	f, k := m-1, float64(exponent)
	s := f / (2 + f)
	s2 := float64(s * s)
	sum := 0.0
	for n := 23; n >= 3; n -= 2 {
		sum = float64((sum + 2/float64(n)) * s2)
	}
	// 2s is f - s f, and f is exact. So only small terms have been rounded before the last sums.
	return float64(k*ln2High) + (f - (float64(s*(f-sum)) - float64(k*ln2Low)))
}

// Pow returns x to the y for an x of at least 0, and NaN for one below. As with math.Pow, 0 to the 0 is 1. The relative error is
// about 2e-16 times 1 + |y ln x|.
func Pow(x, y float64) float64 {
	if y == 0 || x == 1 {
		return 1
	}
	return Exp(float64(y * Log(x)))
}
