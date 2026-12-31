// SPDX-License-Identifier: Apache-2.0

// Package loss says what is lost where power passes: in a supply, a transformer or a UPS. docs/math/power.md has the equation,
// and what is known of its numbers.
package loss

import (
	"errors"
	"math"
)

// Curve is a loss as a part of the rating of what loses it. At the part x of its rating that is
//
//	Fixed + Linear x + Square x^2
//
// The zero value loses nothing.
type Curve struct{ Fixed, Linear, Square float64 }

// Watts returns what is lost by something of a rating while it gives some watts. It has an answer above the rating too.
func (c Curve) Watts(rated, given float64) float64 {
	x := given / rated
	return float64(rated * (c.Fixed + float64(x*(c.Linear+float64(c.Square*x)))))
}

// Check returns an error if the curve ever gives back power, at a load of any size.
func (c Curve) Check() error {
	finite := math.Abs(c.Fixed)+math.Abs(c.Linear)+math.Abs(c.Square) < math.Inf(1)
	crosses := c.Linear < 0 && float64(c.Linear*c.Linear) > float64(4*float64(c.Fixed*c.Square)) // it has a root above 0
	if !finite || c.Fixed < 0 || c.Square < 0 || crosses {
		return errors.New("loss: a loss is a finite number, and never below 0")
	}
	return nil
}

// Point is one of an efficiency curve: at the part Load of its rating, Efficiency of what is drawn is given.
type Point struct{ Load, Efficiency float64 }

// Fit returns the curve that is nearest to the points of an efficiency curve, of which it needs three or more. It has the least
// sum of the squares of what it misses, each as a part of the watts given there, as an efficiency is stated.
func Fit(points []Point) (Curve, error) {
	if len(points) < 3 {
		return Curve{}, errors.New("loss: a fit needs three points")
	}
	// Of a point, loss / x = 1/efficiency - 1 is to be Fixed / x + Linear + Square x. The three columns are made orthogonal one
	// after the other, the straight parts first.
	n := len(points)
	one, x, inverse, rest := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	for i, p := range points {
		if !(p.Load > 0 && p.Load <= 10 && p.Efficiency > 0 && p.Efficiency <= 1) {
			return Curve{}, errors.New("loss: a point has a load above 0 and an efficiency above 0 and at most 1")
		}
		one[i], x[i], inverse[i], rest[i] = 1, p.Load, 1/p.Load, 1/p.Efficiency-1
	}
	xOne := takeOut(x, one)
	inverseOne := takeOut(inverse, one)
	inverseX := takeOut(inverse, x)
	restOne := takeOut(rest, one)
	restX := takeOut(rest, x)
	if !(dot(x, x) > 1e-12) || !(dot(inverse, inverse) > 1e-12) {
		return Curve{}, errors.New("loss: a fit needs points at three loads that are well apart")
	}
	var c Curve
	c.Fixed = takeOut(rest, inverse)
	c.Square = restX - float64(c.Fixed*inverseX)
	c.Linear = restOne - float64(c.Fixed*inverseOne) - float64(c.Square*xOne)
	return c, c.Check()
}

// takeOut makes v orthogonal to base, and returns how much of base was in it.
func takeOut(v, base []float64) float64 {
	part := dot(v, base) / dot(base, base)
	for i := range v {
		v[i] -= float64(part * base[i])
	}
	return part
}

func dot(a, b []float64) float64 {
	sum := 0.0
	for i := range a {
		sum += float64(a[i] * b[i])
	}
	return sum
}
