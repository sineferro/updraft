// SPDX-License-Identifier: Apache-2.0

package loss

import (
	"math"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
)

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

// By hand, of 1000 W: at rest 10 W; at 500 W 10 + 10 + 7.5; at full 10 + 20 + 30; at 2000 W 10 + 40 + 120.
func TestWatts(t *testing.T) {
	c := Curve{Fixed: 0.01, Linear: 0.02, Square: 0.03}
	for given, want := range map[float64]float64{0: 10, 500: 27.5, 1000: 60, 2000: 170} {
		near(t, "the loss", c.Watts(1000, given), want, 1e-12*want)
	}
	if lost := (Curve{}).Watts(1000, 700); lost != 0 {
		t.Errorf("no curve loses %v W", lost)
	}
}

// A curve that gives back what it was made of, at loads that are not its own.
func TestFitFindsTheCurve(t *testing.T) {
	want := Curve{Fixed: 0.008, Linear: 0.011, Square: 0.0245}
	var points []Point
	for _, x := range []float64{0.05, 0.1, 0.3, 0.7, 1} {
		points = append(points, Point{x, x / (x + want.Watts(1, x))})
	}
	got, err := Fit(points)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "Fixed", got.Fixed, want.Fixed, 1e-13)
	near(t, "Linear", got.Linear, want.Linear, 1e-12)
	near(t, "Square", got.Square, want.Square, 1e-12)
}

// A supply of 3 kW and 54 V, as measured in the 80 PLUS report SO-2011, to a hundredth.
func TestFitOfAMeasuredSupply(t *testing.T) {
	points := []Point{{0.1, 0.92}, {0.2, 0.95}, {0.5, 0.96}, {1, 0.96}}
	c, err := Fit(points)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range points {
		near(t, "the efficiency", p.Load/(p.Load+c.Watts(1, p.Load)), p.Efficiency, 0.005)
	}
}

func TestWhatIsRefused(t *testing.T) {
	inf := math.Inf(1)
	for name, points := range map[string][]Point{
		"two points":               {{0.1, 0.9}, {1, 0.95}},
		"two loads":                {{0.1, 0.9}, {1, 0.95}, {1, 0.94}},
		"a load of 0":              {{0, 0.9}, {0.5, 0.95}, {1, 0.94}},
		"more given than drawn":    {{0.1, 0.9}, {0.5, 1.01}, {1, 0.94}},
		"no number":                {{0.1, 0.9}, {0.5, math.NaN()}, {1, 0.94}},
		"a loss that falls":        {{0.1, 0.9}, {0.5, 0.96}, {1, 0.999}},
		"a loss below 0 somewhere": {{0.1, 0.90}, {0.5, 0.999}, {1, 0.90}},
	} {
		if c, err := Fit(points); err == nil {
			t.Errorf("%s: it gives %+v", name, c)
		}
	}
	for name, c := range map[string]Curve{
		"a gain at rest":      {Fixed: -0.01, Linear: 0.1},
		"a gain at any load":  {Fixed: 0.01, Linear: -0.03, Square: 0.01},
		"a gain at high load": {Fixed: 0.01, Square: -0.01},
		"no end":              {Fixed: inf},
		"no number":           {Square: math.NaN()},
	} {
		if c.Check() == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
	if err := (Curve{Fixed: 0.01, Linear: -0.01, Square: 0.01}).Check(); err != nil {
		t.Errorf("a curve that never falls to 0: %v", err)
	}
}

func FuzzFit(f *testing.F) {
	f.Add(0.1, 0.92, 0.2, 0.95, 0.5, 0.96)
	f.Add(0.1, 0.9, 0.1000001, 0.9, 1.0, 0.9)
	f.Fuzz(func(t *testing.T, x1, e1, x2, e2, x3, e3 float64) {
		c, err := Fit([]Point{{x1, e1}, {x2, e2}, {x3, e3}})
		if err != nil {
			return
		}
		for x := 0.0; x <= 2; x += 0.01 {
			if lost := c.Watts(1, x); !(lost >= -1e-15 && lost < math.Inf(1)) {
				t.Fatalf("%+v loses %v at %v", c, lost, x)
			}
		}
	})
}

func TestTheSameBitsEverywhere(t *testing.T) {
	const want = "c16f2dcdef0807c0"
	var bits numtest.Bits
	for i := range 200 {
		c, err := Fit([]Point{{0.1, 0.8 + float64(i)/2000}, {0.2, 0.91}, {0.5, 0.94}, {1, 0.93}})
		if err != nil {
			t.Fatal(i, err)
		}
		bits.Add(c.Fixed, c.Linear, c.Square, c.Watts(2700, float64(i)*10))
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
