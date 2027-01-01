// SPDX-License-Identifier: Apache-2.0

package room

import (
	"math"
	"testing"
)

// The curve of a pod goes through what the pod has worked out, rises everywhere, and ends at the flow that its machines move
// alone.
func TestTheCurveOfAPod(t *testing.T) {
	for _, c := range []struct{ flow, push, rises, alone float64 }{
		{9, 14, 1.5, 6}, {0.03, -83, 9, 9}, {-7.7, -32, 5, 1}, {6, 0, 2, 6}, {5, 12, 4.8, 0}, {2, 5, 0.1, 1},
	} {
		inner, square := bent(c.flow, c.push, c.rises, c.alone)
		p := Port{Supplied: c.flow, Opening: 3, Push: c.push, Inner: inner, Square: square}
		under := c.push + c.flow*math.Abs(c.flow)/9 // at which the tiles pass just that
		if got, _ := p.takes(under); math.Abs(got-c.flow) > 1e-9 || inner < 0 || square < 0 {
			t.Errorf("%+v: %v m3/s at %v Pa, by %v and %v", c, got, under, inner, square)
		}
		was := math.Inf(-1)
		for push := -100.; push <= 100; push += 0.5 {
			got, slope := p.takes(push)
			more, _ := p.takes(push + 1e-6)
			if !(got > was) || math.Abs((more-got)/1e-6-slope) > 1e-3*slope+1e-6 && math.Abs(got) > 0.1 {
				t.Errorf("%+v: at %v Pa it takes %v, rising by %v", c, push, got, slope)
			}
			was = got
		}
	}
	// A box with nothing but gaps is a square, and is met as one: Q = 2 sqrt(push).
	if inner, square := bent(6, 9, 3, 0); math.Abs(inner) > 1e-12 || math.Abs(square-0.25) > 1e-12 {
		t.Errorf("gaps alone have %v and %v", inner, square)
	}
}

func TestAPodIsAColdAisle(t *testing.T) {
	cold, hot := Aisle{Contained: true, Volume: 20, Opening: 3}, Aisle{Hot: true, Volume: 20}
	if _, err := NewPod(Spec{Volume: 100, Aisles: []Aisle{cold, hot}}, nil); err != nil {
		t.Fatal(err)
	}
	closed := hot
	closed.Contained = true
	for name, aisles := range map[string][]Aisle{"none": nil, "a hot one": {hot}, "two cold ones": {cold, cold},
		"a closed hot one": {cold, closed}} {
		if _, err := NewPod(Spec{Volume: 100, Aisles: aisles}, nil); err == nil {
			t.Errorf("a pod has %s", name)
		}
	}
}
