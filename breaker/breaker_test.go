// SPDX-License-Identifier: Apache-2.0

package breaker

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
)

// rack is the curve of a rack's breaker, read off figure 3 of Wu et al., 2016 (docs/math/power.md), which does not say from what
// load its tests began.
var rack = Curve{Points: []Point{{1.11, 1100}, {1.2, 310}, {1.395, 100}, {1.55, 60}, {1.8, 33}}, Coldest: 0, Warmest: 1}

func fitTo(t *testing.T, c Curve, runsOn Reading) *Breaker {
	t.Helper()
	b, err := New(c, runsOn)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func square(load float64) float64 { return float64(load * load) }

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

func TestTheReadingsKeepToTheirSideOfEachPoint(t *testing.T) {
	b := fitTo(t, rack, Early)
	early, late := math.Inf(1), math.Inf(1)
	for _, p := range rack.Points {
		cold, _ := b.OpensIn(b.Rest(square(rack.Coldest)), square(p.Load))
		_, warm := b.OpensIn(b.Rest(square(rack.Warmest)), square(p.Load))
		if cold > p.Seconds*(1+1e-9) {
			t.Errorf("at %v early opens after %v s, and the curve after %v", p.Load, cold, p.Seconds)
		}
		if warm < p.Seconds*(1-1e-9) {
			t.Errorf("at %v late opens after %v s, and the curve after %v", p.Load, warm, p.Seconds)
		}
		early, late = min(early, p.Seconds/cold-1), min(late, warm/p.Seconds-1)
	}
	near(t, "what early has to its nearest point", early, 0, 1e-9)
	near(t, "what late has to its nearest point", late, 0, 1e-9)
}

// docs/design.md, 4.4, has these from another program that was written before this one.
func TestTheFitOfTheRacksCurve(t *testing.T) {
	b := fitTo(t, rack, Early)
	for _, c := range []struct{ before, early, late float64 }{{0.655, 69, 424}, {0.95, 37, 223}} {
		early, late := b.OpensIn(b.Rest(square(c.before)), square(1.305))
		near(t, "early", early, c.early, 0.5)
		near(t, "late", late, c.late, 0.5)
	}
}

// Four devices take 7442 W each behind their supplies, and hang on two feeds with breakers rated 25 kW. Each has six supplies of
// 2700 W, three on a feed, with efficiencies of 0.90, 0.94, 0.96 and 0.94 at 0.1, 0.2, 0.5 and 1 of the rating, straight between.
//
// Both feeds: a supply is at 7442 / 16200 = 0.4594, so at 0.94 + 0.02 x 0.2594 / 0.3 = 0.95729. A device draws 7774.0 W, and a
// feed half of four: 15548 W, which is 0.62192 of the rating.
// One feed: at 0.91877, so at 0.96 - 0.02 x 0.41877 / 0.5 = 0.94325. A device draws 7889.8 W, the feed 31559 W: 1.26236.
//
// The heat goes from 0.62192^2 = 0.38678 to 1.26236^2 = 1.59355. With early's numbers in the design, k = 1.232 and tau = 69 s,
// that takes 69 ln(1.20677 / 0.36155) = 69 x 1.2053 = 83 s; with late's, 1.225 and 432 s, 432 ln(1.20677 / 0.36855) = 512 s.
//
// With their load capped the devices take 20.8 kW, 0.83 of the rating: 0.83^2 is below k, so it never opens.
func TestALostFeedOpensTheBreakerOfTheOther(t *testing.T) {
	const both, one, capped = 0.62192, 1.26236, 0.83
	for _, c := range []struct {
		runsOn Reading
		want   float64
	}{{Early, 83}, {Late, 512}} {
		b := fitTo(t, rack, c.runsOn)
		s, seconds := b.Rest(square(both)), 0.0
		for ; !s.Open && seconds < 1000; seconds++ {
			s = b.Step(s, square(one), 1)
		}
		near(t, "the time to open", seconds, c.want, 1)

		s = b.Rest(square(both))
		for range 20 {
			s = b.Step(s, square(one), 1)
		}
		if early, late := b.OpensIn(s, square(capped)); !math.IsInf(early, 1) || !math.IsInf(late, 1) {
			t.Errorf("capped, it opens after %v and %v s", early, late)
		}
		if s = b.Step(s, square(capped), 1e6); s.Open {
			t.Error("it opened, though the load was capped after 20 s")
		}
	}
}

// The same instant, however the time before it is cut: rounding counts for more as the load comes near to what holds.
func TestStepsOfAnyLengthAgree(t *testing.T) {
	b := fitTo(t, rack, Early)
	random := rand.New(rand.NewPCG(1, 1))
	for range 300 {
		before, load := random.Float64(), 1.12+random.Float64()*0.6
		s := b.Rest(square(before))
		early, late := b.OpensIn(s, square(load))
		passed := 0.0
		for {
			h := random.Float64() * 5
			if passed+h > early*0.999 {
				break
			}
			s, passed = b.Step(s, square(load), h), passed+h
		}
		left, leftLate := b.OpensIn(s, square(load))
		k := b.bodies[Early].opensAt
		within := 1e-9 * load * load / (load*load - k) * max(1, passed)
		near(t, "early after steps", passed+left, early, within)
		near(t, "late after steps", passed+leftLate, late, within*10)
	}
}

func TestATenthOfASecondAndASecondAgree(t *testing.T) {
	b := fitTo(t, rack, Early)
	coarse, fine := b.Rest(square(0.6)), b.Rest(square(0.6))
	for second := range 300 {
		load := []float64{0.6, 1.3, 0.9}[second/20%3]
		coarse = b.Step(coarse, square(load), 1)
		for range 10 {
			fine = b.Step(fine, square(load), 0.1)
		}
		near(t, "the heat", fine.Heat[Early], coarse.Heat[Early], 1e-12)
		near(t, "the heat", fine.Heat[Late], coarse.Heat[Late], 1e-12)
	}
	if coarse.Open || fine.Open {
		t.Error("it opened, so the heat was not followed to the end")
	}
}

// Half of each second at one load, and half at another, from cold. By hand, with early's k = 1.232 and tau = 69 s: 1.5 and 0.9
// have the mean square 1.53, which opens it after 69 ln(1.53 / 0.298) = 113 s. The square of their mean, 1.44, would take 134 s.
// 1.6 and 0.32 have 1.3312, so 179 s, and the square of their mean never opens it. 1.5 and 0.3 have 1.17, which holds.
// By tenths it opens at the top of a swing, up to 3 s before that.
func TestALoadThatSwingsInsideASecondCountsByItsMeanSquare(t *testing.T) {
	b := fitTo(t, rack, Early)
	for _, c := range []struct{ high, low, want float64 }{{1.5, 0.9, 113}, {1.6, 0.32, 179}, {1.5, 0.3, 1000}} {
		fine, coarse := b.Rest(0), b.Rest(0)
		opened := [2]float64{1000, 1000}
		for second := range 1000 {
			for tenth := range 10 {
				load := c.high
				if tenth >= 5 {
					load = c.low
				}
				if fine = b.Step(fine, square(load), 0.1); fine.Open {
					opened[0] = min(opened[0], float64(second)+float64(tenth+1)/10)
				}
			}
			if coarse = b.Step(coarse, (square(c.high)+square(c.low))/2, 1); coarse.Open {
				opened[1] = min(opened[1], float64(second+1))
			}
		}
		near(t, "the time by tenths of a second", opened[0], c.want-1.5, 2)
		near(t, "the time by seconds and the mean square", opened[1], c.want, 1.5)
	}
	for load, want := range map[float64]float64{1.2: 134, 0.96: math.Inf(1)} {
		if got, _ := b.OpensIn(b.Rest(0), square(load)); got != want {
			near(t, "the time at the mean", got, want, 1)
		}
	}
}

// A breaker of 1 A that others measured (docs/math/power.md, Shao). We take it to have been cold.
func TestAMeasuredBreakerIsNearToOneHeatedBody(t *testing.T) {
	measured := []Point{{1.4, 65}, {1.95, 35}, {2.4, 22}, {3.7, 10}}
	b := fitTo(t, Curve{Points: measured}, Early)
	for _, p := range measured {
		early, late := b.OpensIn(b.Rest(0), square(p.Load))
		if middle := math.Sqrt(early * late); !(middle < p.Seconds*1.25 && middle > p.Seconds/1.25) {
			t.Errorf("at %v it opens after %v s, and the measured one after %v", p.Load, middle, p.Seconds)
		}
	}
}

// A step that is cut at the instant ends with the breaker open, and one that is a little shorter does not.
func TestItOpensAtTheInstantThatItSays(t *testing.T) {
	b := fitTo(t, rack, Late)
	random := rand.New(rand.NewPCG(5, 5))
	for range 1000 {
		s, load := b.Rest(square(random.Float64())), square(1.12+random.Float64())
		at := b.TripsIn(s, load)
		if _, late := b.OpensIn(s, load); at != late {
			t.Fatalf("it runs on late, which has %v s, and trips in %v", late, at)
		}
		if b.Step(s, load, at*(1-1e-9)).Open || !b.Step(s, load, at).Open {
			t.Fatalf("it does not open at %v s", at)
		}
	}
}

func TestItRemembersAndCools(t *testing.T) {
	b := fitTo(t, rack, Early)
	last, lastLate := math.Inf(1), math.Inf(1)
	for _, before := range []float64{0, 0.3, 0.6, 0.9, 1} {
		early, late := b.OpensIn(b.Rest(square(before)), square(1.4))
		if early >= last || late >= lastLate {
			t.Errorf("after a long %v it opens after %v and %v s, no sooner than after less", before, early, late)
		}
		last, lastLate = early, late
	}
	hot := b.Step(b.Rest(square(0.5)), square(1.3), 60)
	cooled := b.Step(hot, square(0.5), 60)
	if !(cooled.Heat[Early] < hot.Heat[Early] && cooled.Heat[Early] > 0.25) {
		t.Errorf("the heat went from %v to %v", hot.Heat[Early], cooled.Heat[Early])
	}
	if b.Rest(square(5)) != b.Rest(1) {
		t.Error("a long time above the rating is not taken for one at the rating")
	}
}

// Of two loads, and of two states, the one that is never the smaller never opens later.
func TestMoreNeverOpensLater(t *testing.T) {
	b := fitTo(t, rack, Late)
	random := rand.New(rand.NewPCG(2, 2))
	for range 200 {
		less := b.Rest(square(random.Float64()))
		more := State{Heat: [2]float64{less.Heat[0] + 0.1*random.Float64(), less.Heat[1] + 0.1*random.Float64()}}
		for range 400 {
			load, h := random.Float64()*1.8, random.Float64()*10
			less, more = b.Step(less, square(load), h), b.Step(more, square(load+random.Float64()*0.1), h)
			if less.Open && !more.Open {
				t.Fatal("the smaller load opened it, and the larger did not")
			}
			if more.Open {
				break
			}
		}
	}
}

func TestAnOpenBreakerCoolsAndMayBeClosed(t *testing.T) {
	b := fitTo(t, rack, Early)
	s := b.Step(b.Rest(square(0.6)), square(1.6), 200)
	if !s.Open {
		t.Fatal("it did not open")
	}
	now := s
	now.Open = false
	if early, _ := b.OpensIn(now, square(0.5)); early != 0 {
		t.Errorf("while it is hot enough it opens after %v s, want 0", early)
	}
	for _, seconds := range []float64{1, 1000} { // by the end of the second it has cooled
		if !b.Step(now, square(0.5), seconds).Open {
			t.Errorf("closed at once for %v s, it holds", seconds)
		}
	}
	later := b.Step(s, square(1.6), 600)
	if !later.Open {
		t.Error("it closed by itself")
	}
	if warmth, _ := b.Warmth(later); !(warmth < 0.01) {
		t.Errorf("an open breaker still has %v of its heat", warmth)
	}
	later.Open = false
	if later = b.Step(later, square(1), 1); later.Open {
		t.Error("closed when it was cold, it opened under its rating")
	}
}

func TestWarmth(t *testing.T) {
	b := fitTo(t, rack, Early)
	early, late := b.Warmth(b.Rest(square(0.655))) // 0.429 of 1.2321 and of 1.2253
	near(t, "early", early, 0.348, 0.001)
	near(t, "late", late, 0.350, 0.001)
}

func TestCovers(t *testing.T) {
	b := fitTo(t, rack, Early)
	for load, want := range map[float64]bool{0: true, 1: true, 1.01: false, 1.1: false, 1.11: true, 1.8: true, 1.81: false} {
		if got := b.Covers(load); got != want {
			t.Errorf("Covers(%v) = %v", load, got)
		}
	}
}

func TestCurvesThatAreRefused(t *testing.T) {
	good := []Point{{1.2, 300}, {1.5, 60}}
	for name, c := range map[string]Curve{
		"one point":                  {Points: good[:1], Warmest: 1},
		"too many points":            {Points: make([]Point, 65), Warmest: 1},
		"a point at the rating":      {Points: []Point{{1, 3000}, {1.5, 60}}, Warmest: 1},
		"loads that fall":            {Points: []Point{{1.5, 300}, {1.2, 60}}, Warmest: 1},
		"times that rise":            {Points: []Point{{1.2, 60}, {1.5, 300}}, Warmest: 1},
		"a time of 0":                {Points: []Point{{1.2, 60}, {1.5, 0}}, Warmest: 1},
		"a load that is no number":   {Points: []Point{{1.2, 60}, {math.NaN(), 30}}, Warmest: 1},
		"a time without end":         {Points: []Point{{1.2, math.Inf(1)}, {1.5, 60}}, Warmest: 1},
		"tests from above 1":         {Points: good, Warmest: 1.1},
		"the coldest is the warmer":  {Points: good, Coldest: 0.5, Warmest: 0.2},
		"a curve that is not a body": {Points: []Point{{1.2, 1e6}, {1.5, 1e5}, {5, 9e4}}, Warmest: 1},
	} {
		if _, err := New(c, Early); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
	if _, err := New(Curve{Points: good, Warmest: 1}, 2); err == nil {
		t.Error("a third reading is taken")
	}
	fitTo(t, Curve{Points: good, Warmest: 1}, Late)
}

func FuzzNew(f *testing.F) {
	f.Add(1.11, 1100.0, 1.2, 310.0, 1.8, 33.0, 0.0, 1.0)
	f.Add(1.0001, 1e9, 2.0, 1.0, 1000.0, 1e-9, 1.0, 1.0)
	f.Fuzz(func(t *testing.T, l1, s1, l2, s2, l3, s3, coldest, warmest float64) {
		b, err := New(Curve{[]Point{{l1, s1}, {l2, s2}, {l3, s3}}, coldest, warmest}, Early)
		if err != nil {
			return
		}
		for _, one := range b.bodies {
			if !(one.opensAt > 1 && one.opensAt < l1*l1 && one.tau > 0 && !math.IsInf(one.tau, 1)) {
				t.Fatalf("a body of %+v", one)
			}
		}
		if s := b.Step(b.Rest(1), square(1), 1e6); s.Open {
			t.Fatal("it does not hold its rating")
		}
	})
}

func TestTheSameBitsEverywhere(t *testing.T) {
	const want = "623e0be3fbe2430a"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(3, 3))
	for _, runsOn := range []Reading{Early, Late} {
		b := fitTo(t, rack, runsOn)
		s := b.Rest(square(0.5))
		for range 5000 {
			load := random.Float64() * 1.4
			s = b.Step(s, square(load), 1)
			early, late := b.OpensIn(s, square(load))
			bits.Add(s.Heat[Early], s.Heat[Late], early, late)
			s.Open = false
		}
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
