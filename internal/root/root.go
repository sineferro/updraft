// SPDX-License-Identifier: Apache-2.0

// Package root finds where a function crosses 0.
package root

import "math"

// Rising returns where f crosses 0 between low and high, to about within. f gives its value and its slope, never falls, is at
// most 0 at low and at least 0 at high. The search begins at start. It is Newton's method inside a bracket: where that would
// leave the bracket or does not halve its steps, the bracket is halved. So it ends for any such f, also for one that is as steep
// as a square root where it crosses, or flat, or has a wrong slope.
func Rising(f func(float64) (value, slope float64), low, high, start, within float64) float64 {
	x := min(max(start, low), high)
	last, before := high-low, high-low // the last two steps
	for {
		value, slope := f(x)
		if value == 0 {
			return x
		}
		if value < 0 {
			low = x
		} else {
			high = x
		}
		close := within + float64(0x1p-50*math.Abs(x))
		next := x - value/slope
		if !(next >= low && next <= high) || !(math.Abs(next-x) <= before/2) {
			next = low + (high-low)/2
		}
		before, last = last, math.Abs(next-x)
		if last <= close || high-low <= close {
			return next
		}
		x = next
	}
}
