// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
	"github.com/sineferro/updraft/loss"
)

var none = math.Inf(1)

func model(t testing.TB, s Spec) *Model {
	t.Helper()
	m, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

// device has one part of 100 W idle and 700 W busy, a mover, and six supplies of 1000 W on two feeds, three on each.
func device() (Spec, Input) {
	s := Spec{Parts: []Part{{Idle: 100, Busy: 700}}, Movers: []Mover{{Still: 5, Turning: 80}}, Feeds: 2}
	lost := loss.Curve{Fixed: 0.01, Linear: 0.02, Square: 0.03}
	for i := range 6 {
		s.Supplies = append(s.Supplies, Supply{Feed: i / 3, Rated: 1000, Loss: lost})
	}
	return s, Input{PartOn: []bool{true}, MoverOn: []bool{true}, SupplyOn: []bool{true, true, true, true, true, true},
		Load: []float64{1}, Cap: []float64{none}, Speed: []float64{1}}
}

// The numbers of the wants are worked out by hand from the equation in the comment of Part.
func TestWhatAPartDraws(t *testing.T) {
	p := Part{Idle: 100, Busy: 700, Leaks: 2, LeaksFrom: 50}
	for _, c := range []struct {
		name                 string
		load, limit, at      float64
		wantWatts, wantClock float64
	}{
		{"idle", 0, none, 50, 100, 1},
		{"busy", 1, none, 50, 700, 1},
		{"half busy", 0.5, none, 50, 400, 1},
		{"hotter", 1, none, 60, 720, 1},
		{"colder", 1, none, 40, 680, 1},
		{"so cold that the leakage would give power back", 0, none, -40, 0, 1},
		{"a cap above the draw", 1, 701, 50, 700, 1},
		{"a cap: (400 - 100) / 600 = 0.5, and its root", 1, 400, 50, 400, 0.707107},
		{"a cap on half a load: 200 / 300", 0.5, 300, 50, 300, 0.816497},
		{"a cap when it is hotter: 280 / 600", 1, 400, 60, 400, 0.683130},
		{"a cap below idle", 1, 80, 50, 100, 0},
		{"a cap below idle, and no load", 0, 80, 50, 100, 1},
	} {
		s := Spec{Parts: []Part{p}, Feeds: 1}
		got := model(t, s).power(Input{PartOn: []bool{true}, Load: []float64{c.load}, Cap: []float64{c.limit}}, []float64{c.at})
		near(t, c.name+": the draw", got.Parts[0].Watts, c.wantWatts, 1e-9)
		near(t, c.name+": the clock", got.Parts[0].Clock, c.wantClock, 1e-6)
		near(t, c.name+": the feed", got.Feeds[0], c.wantWatts, 1e-9)
	}
	s := Spec{Parts: []Part{{Idle: 100, Ready: 150, Busy: 700}, {Idle: 100, Busy: 700}}, Feeds: 1}
	ready := model(t, s).power(Input{PartOn: []bool{true, true}, Ready: []bool{true, true}, Load: []float64{0.5, 0.5},
		Cap: []float64{none, none}}, []float64{0, 0})
	near(t, "a part that is ready", ready.Parts[0].Watts, 425, 1e-12)
	near(t, "one without such a state", ready.Parts[1].Watts, 400, 1e-12)

	s = Spec{Parts: []Part{{Idle: 100, Busy: 700, ClockExponent: 1}}, Feeds: 1}
	got := model(t, s).power(Input{PartOn: []bool{true}, Load: []float64{1}, Cap: []float64{400}}, []float64{0})
	near(t, "the clock of a part that follows it straight", got.Parts[0].Clock, 0.5, 1e-12)

	s = Spec{Parts: []Part{{Idle: 100, Busy: 700, Lowest: 250}}, Feeds: 1}
	got = model(t, s).power(Input{PartOn: []bool{true}, Load: []float64{1}, Cap: []float64{200}}, []float64{0})
	near(t, "a part that no cap takes below 250 W", got.Parts[0].Watts, 250, 0)
}

func TestWhatAMoverDraws(t *testing.T) {
	s := Spec{Movers: []Mover{{Still: 7, Turning: 70}}, Feeds: 1}
	for speed, want := range map[float64]float64{0: 7, 0.5: 15.75, 1: 77} {
		got := model(t, s).power(Input{MoverOn: []bool{true}, Speed: []float64{speed}}, nil)
		near(t, "the draw", got.Movers[0], want, 1e-12)
	}
}

// By hand: 700 + 85 = 785 W. Six supplies give 130.8 W each, five 157 W. On one feed three give 261.7 W, and lose
// 1000 x (0.01 + 0.02 x 0.26167 + 0.03 x 0.068469) = 17.287 W each, so that feed gives 836.9 W.
func TestSuppliesShare(t *testing.T) {
	s, in := device()
	m := model(t, s)
	all := m.power(in, []float64{0})
	near(t, "each of six", all.Supplies[0].Load, 0.130833, 1e-6)
	near(t, "feed 1 against feed 0", all.Feeds[1], all.Feeds[0], 1e-12)

	in.SupplyOn[4] = false
	five := m.power(in, []float64{0})
	near(t, "each of five", five.Supplies[0].Given, 157, 1e-9)
	near(t, "the one that is out", five.Supplies[4].Drawn, 0, 0)
	if !(five.Feeds[0] > five.Feeds[1]*1.4) {
		t.Errorf("three supplies draw %v W and two %v W", five.Feeds[0], five.Feeds[1])
	}

	in.SupplyOn = []bool{true, true, true, false, false, false}
	lost := m.power(in, []float64{0})
	near(t, "a dead feed", lost.Feeds[1], 0, 0)
	near(t, "what a supply loses", lost.Supplies[0].Drawn-lost.Supplies[0].Given, 17.287, 1e-3)
	near(t, "the feed that is left", lost.Feeds[0], 836.8623, 1e-3)
}

func TestSuppliesOfTwoSizesShareByTheirRatings(t *testing.T) {
	s, in := device()
	s.Supplies = []Supply{{Feed: 0, Rated: 3000}, {Feed: 1, Rated: 1000}}
	in.SupplyOn = []bool{true, true}
	got := model(t, s).power(in, []float64{0})
	near(t, "feed 0", got.Feeds[0], 785*0.75, 1e-9)
	near(t, "the loads", got.Supplies[0].Load, got.Supplies[1].Load, 1e-12)
}

// Cords that share 65 to 35 do so at any load. With a supply of the first out, the 0.65 falls to two thirds.
func TestFeedsShareUnevenly(t *testing.T) {
	s, in := device()
	for i := range s.Supplies {
		s.Supplies[i].Loss = loss.Curve{}
	}
	s.Shares = []float64{65, 35}
	m := model(t, s)
	for _, load := range []float64{0, 1} {
		in.Load[0] = load
		got := m.power(in, []float64{0})
		near(t, "the share of feed 0", got.Feeds[0]/(got.Feeds[0]+got.Feeds[1]), 0.65, 1e-12)
	}
	in.SupplyOn[0] = false
	got := m.power(in, []float64{0})
	near(t, "the share with one out", got.Feeds[0]/(got.Feeds[0]+got.Feeds[1]), 0.65*2/3/(0.65*2/3+0.35), 1e-12)
	in.SupplyOn = []bool{true, true, true, false, false, false}
	got = m.power(in, []float64{0})
	near(t, "the feed that is left", got.Feeds[0], 785, 1e-9)
}

func TestWithoutASupplyADeviceIsDark(t *testing.T) {
	s, in := device()
	in.SupplyOn = make([]bool, 6)
	got := model(t, s).power(in, []float64{0})
	if got.Parts[0] != (PartPower{}) || got.Movers[0] != 0 || got.Feeds[0] != 0 || got.Supplies[0] != (SupplyPower{}) {
		t.Errorf("it does %+v", got)
	}
}

func TestDevicesThatAreRefused(t *testing.T) {
	for name, change := range map[string]func(*Spec){
		"a part that gives power":     func(s *Spec) { s.Parts[0].Idle = -1 },
		"less when busy":              func(s *Spec) { s.Parts[0].Busy = 50 },
		"a draw that is no number":    func(s *Spec) { s.Parts[0].Busy = math.NaN() },
		"ready with less than idle":   func(s *Spec) { s.Parts[0].Ready = 50 },
		"a clock exponent below 1":    func(s *Spec) { s.Parts[0].ClockExponent = 0.5 },
		"a leakage that falls":        func(s *Spec) { s.Parts[0].Leaks = -1 },
		"no cap below above busy":     func(s *Spec) { s.Parts[0].Lowest = 800 },
		"a leakage from nowhere":      func(s *Spec) { s.Parts[0].LeaksFrom = math.NaN() },
		"a mover that gives power":    func(s *Spec) { s.Movers[0].Turning = -1 },
		"a supply without a rating":   func(s *Spec) { s.Supplies[0].Rated = 0 },
		"a supply that makes power":   func(s *Spec) { s.Supplies[0].Loss.Fixed = -1 },
		"a supply on no feed":         func(s *Spec) { s.Supplies[0].Feed = 2 },
		"no feeds":                    func(s *Spec) { s.Feeds = 0 },
		"two feeds and no supplies":   func(s *Spec) { s.Supplies = nil },
		"a share for one feed of two": func(s *Spec) { s.Shares = []float64{1} },
		"supplies that have no share": func(s *Spec) { s.Shares = []float64{1, 0} },
	} {
		s, _ := device()
		change(&s)
		if _, err := New(s); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
}

func TestADeviceKeepsItsNumbers(t *testing.T) {
	s, in := device()
	m := model(t, s)
	before := m.power(in, []float64{0})
	if s.Parts[0].ClockExponent != 0 {
		t.Error("New has changed what it was given")
	}
	s.Parts[0].Busy, s.Movers[0].Still, s.Supplies[0].Rated = 1, 1, 1
	if after := m.power(in, []float64{0}); after.Feeds[0] != before.Feeds[0] {
		t.Errorf("a change after New made %v W of %v W", after.Feeds[0], before.Feeds[0])
	}
}

// random returns some device and some input, with the odd ones among them: no part, nothing on, a cap of 0, one feed of four.
func random(r *rand.Rand) (Spec, Input, []float64) {
	s := Spec{Feeds: 1 + r.IntN(4)}
	var in Input
	var at []float64
	on := func() bool { return r.IntN(6) > 0 }
	// A product that is rounded, so that the inputs have the same bits everywhere too.
	upTo := func(most float64) float64 { return float64(r.Float64() * most) }
	for range r.IntN(20) {
		idle := upTo(float64(200 * r.IntN(2)))
		s.Parts = append(s.Parts, Part{Idle: idle, Busy: idle + upTo(float64(1000*r.IntN(3))),
			ClockExponent: 1 + upTo(2), Leaks: upTo(float64(r.IntN(3))), LeaksFrom: upTo(80)})
		limit := none
		if r.IntN(2) == 0 {
			limit = upTo(float64(1000 * r.IntN(3)))
		}
		in.PartOn, in.Load, in.Cap = append(in.PartOn, on()), append(in.Load, min(upTo(1.3), 1)), append(in.Cap, limit)
		at = append(at, upTo(140)-40)
	}
	for range r.IntN(8) {
		s.Movers = append(s.Movers, Mover{Still: upTo(10), Turning: upTo(200)})
		in.MoverOn, in.Speed = append(in.MoverOn, on()), append(in.Speed, r.Float64())
	}
	if s.Feeds > 1 || r.IntN(2) == 0 {
		for range 1 + r.IntN(8) {
			s.Supplies = append(s.Supplies, Supply{Feed: r.IntN(s.Feeds), Rated: 100 + upTo(4000),
				Loss: loss.Curve{Fixed: upTo(0.02), Linear: upTo(0.02), Square: upTo(0.05)}})
			in.SupplyOn = append(in.SupplyOn, on())
		}
		if r.IntN(2) == 0 {
			for range s.Feeds {
				s.Shares = append(s.Shares, 0.1+r.Float64())
			}
		}
	}
	return s, in, at
}

// Over many devices: the feeds give what parts, movers and losses take, nothing is below 0, a cap is kept, and a feed that is
// lost leaves the parts as they were, as long as another has a supply that works.
func TestPowerOfManyDevices(t *testing.T) {
	const want = "f06cd64ae849ec98"
	var bits numtest.Bits
	r := rand.New(rand.NewPCG(11, 13))
	moved, dark, capped := 0, 0, 0
	for range 20000 {
		s, in, at := random(r)
		m := model(t, s)
		out := m.power(in, at)
		used, fed := 0.0, 0.0
		for i, p := range out.Parts {
			if !(p.Watts >= 0 && p.Clock >= 0 && p.Clock <= 1) {
				t.Fatalf("part %d does %+v", i, p)
			}
			if p.Clock > 0 && p.Clock < 1 && p.Watts > in.Cap[i]*(1+1e-12) {
				t.Fatalf("part %d draws %v W with a cap of %v W", i, p.Watts, in.Cap[i])
			}
			if p.Clock > 0 && p.Clock < 1 {
				capped++
			}
			used += p.Watts
			bits.Add(p.Watts, p.Clock)
		}
		for i, watts := range out.Movers {
			if !(watts >= 0) {
				t.Fatalf("mover %d draws %v W", i, watts)
			}
			used += watts
		}
		needed := used
		byFeed, working := make([]float64, s.Feeds), 0
		for i, one := range out.Supplies {
			if !(one.Given >= 0 && one.Drawn >= one.Given && one.Load >= 0) || !in.SupplyOn[i] && one != (SupplyPower{}) {
				t.Fatalf("supply %d does %+v", i, one)
			}
			if in.SupplyOn[i] {
				working++
				used += s.Supplies[i].Loss.Watts(s.Supplies[i].Rated, one.Given)
			}
			byFeed[s.Supplies[i].Feed] += one.Drawn
			bits.Add(one.Drawn)
		}
		for i, watts := range out.Feeds {
			if len(s.Supplies) > 0 && math.Abs(watts-byFeed[i]) > 1e-9*watts {
				t.Fatalf("feed %d gives %v W, and its supplies draw %v W", i, watts, byFeed[i])
			}
			fed += watts
		}
		if !(math.Abs(fed-used) <= 1e-12*used) {
			t.Fatalf("the feeds give %v W, and %v W are used", fed, used)
		}
		if len(s.Supplies) > 0 && working == 0 {
			dark++
			if fed != 0 {
				t.Fatalf("without a supply it draws %v W", fed)
			}
			continue
		}

		// One feed is lost.
		lost, left := r.IntN(s.Feeds), 0
		for i, one := range s.Supplies {
			if one.Feed == lost {
				in.SupplyOn[i] = false
			} else if in.SupplyOn[i] {
				left++
			}
		}
		if left == 0 {
			continue
		}
		moved++
		after, given := m.power(in, at), 0.0
		for i, p := range after.Parts {
			if p != out.Parts[i] {
				t.Fatalf("part %d did %+v, and %+v without feed %d", i, out.Parts[i], p, lost)
			}
		}
		for i, one := range after.Supplies {
			if given += one.Given; in.SupplyOn[i] && one.Given < out.Supplies[i].Given {
				t.Fatalf("supply %d gives less without feed %d", i, lost)
			}
		}
		if after.Feeds[lost] != 0 || math.Abs(given-needed) > 1e-12*needed {
			t.Fatalf("without feed %d the others give %v W of %v W", lost, given, needed)
		}
	}
	if moved < 1000 || dark < 100 || capped < 1000 {
		t.Errorf("only %d lost feeds, %d dark devices and %d capped parts were tried", moved, dark, capped)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
