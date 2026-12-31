// SPDX-License-Identifier: Apache-2.0

package feeds

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/updraft/backup"
	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/internal/num/numtest"
	"github.com/sineferro/updraft/loss"
)

func rack(t testing.TB) *breaker.Breaker {
	t.Helper()
	b, err := breaker.New(breaker.Curve{Points: []breaker.Point{{Load: 1.11, Seconds: 1100}, {Load: 1.2, Seconds: 310},
		{Load: 1.395, Seconds: 100}, {Load: 1.55, Seconds: 60}, {Load: 1.8, Seconds: 33}}, Warmest: 1}, breaker.Early)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func tree(t testing.TB, feeds ...Feed) *Tree {
	t.Helper()
	made, err := New(feeds)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

// A transformer of 100 kW has two panels, and one of them a whip. By hand: the whip gives 20 kW, its panel 20 + 10, the other 5.
// The transformer gives 35 kW and loses 100 kW x (0.004 + 0.01 x 0.35 + 0.02 x 0.1225) = 995 W.
func TestDrawsAreSummedFromTheLeaves(t *testing.T) {
	b := rack(t)
	made := tree(t, // the leaf first, as any order will do
		Feed{From: 1, Breaker: b, Rating: 25000},
		Feed{From: 3, Breaker: b, Rating: 40000},
		Feed{From: 3},
		Feed{From: Mains, Breaker: b, Rating: 90000, Loss: loss.Curve{Fixed: 0.004, Linear: 0.01, Square: 0.02}, Rated: 100000})
	in := Input{On: []bool{true, true, true, true}, Drawn: []float64{20000, 10000, 5000, 0}}
	_, now := made.Rest(made.Start(), in)
	near(t, "the load of the whip", now[0].Load, 0.8, 1e-12)
	near(t, "the load of its panel", now[1].Load, 0.75, 1e-12)
	near(t, "what the other panel draws", now[2].Drawn, 5000, 0)
	near(t, "what the transformer gives", now[3].Given, 35000, 0)
	near(t, "what it draws", now[3].Drawn, 35995, 1e-9)
	near(t, "the load of its breaker", now[3].Load, 35995./90000, 1e-12)

	// Without its panel the whip is dark, whatever is said to be drawn.
	in.On[1] = false
	_, now = made.Rest(made.Start(), in)
	if now[0] != (Now{}) || now[1] != (Now{}) || !now[2].Live {
		t.Errorf("behind a panel that is off: %+v", now)
	}
	near(t, "what the transformer gives", now[3].Given, 5000, 0)
}

// Two feeds carry 15 kW each, and take over from each other. 30 kW is 1.2 of a rating.
func TestALostFeedTakesTheOtherWithIt(t *testing.T) {
	b := rack(t)
	made := tree(t, Feed{From: Mains, Breaker: b, Rating: 25000}, Feed{From: Mains, Breaker: b, Rating: 25000})
	for _, h := range []float64{0.1, 1} {
		on := []bool{true, true}
		drawn := func(s State) []float64 {
			live := made.Live(s, on)
			switch {
			case live[0] && live[1]:
				return []float64{15000, 15000}
			case live[1]:
				return []float64{0, 30000}
			}
			return []float64{0, 0}
		}
		s, _ := made.Rest(made.Start(), Input{On: on, Drawn: []float64{15000, 15000}})
		on[0] = false
		want, _ := b.OpensIn(s.Breakers[1], 1.44)
		passed, took := 0.0, 0.0
		for !s.Breakers[1].Open && passed < 2000 {
			s, _, took = made.Step(s, Input{On: on, Drawn: drawn(s)}, h)
			passed += took
		}
		near(t, "the time until it opens", passed, want, 1e-6)
		if live := made.Live(s, on); live[0] || live[1] {
			t.Errorf("then %v are live", live)
		}
	}
}

// Breakers that open one after the other do so each at its instant, at any length of step.
func TestACascadeGoesByInstants(t *testing.T) {
	b := rack(t)
	// Two whips on one panel share 24 kW. Once the first is dark the second has all of it, and opens too.
	made := tree(t, Feed{From: Mains, Breaker: b, Rating: 40000},
		Feed{From: 0, Breaker: b, Rating: 10000}, Feed{From: 0, Breaker: b, Rating: 11000})
	on := []bool{true, true, true}
	run := func(h float64) (instants []float64) {
		input := func(s State) Input {
			live, drawn := made.Live(s, on), []float64{0, 12000, 12000}
			if !live[1] {
				drawn = []float64{0, 0, 14000}
			}
			return Input{On: on, Drawn: drawn}
		}
		s := made.Start()
		for now, end := 0.0, h; now < 1000; end += h {
			for now < end {
				before := made.Live(s, on)
				next, _, took := made.Step(s, input(s), end-now)
				s = next
				if now += took; !slices.Equal(made.Live(s, on), before) {
					instants = append(instants, now)
				}
			}
		}
		return instants
	}
	// By hand, from cold: 1.2 opens the first after u = tau ln(1.44 / (1.44 - k)). The second is then at
	// 1.190083 (1 - e^(-u/tau)), and goes on at 1.619835.
	fine, coarse := run(0.1), run(7)
	if len(fine) != 2 || len(coarse) != 2 {
		t.Fatalf("breakers open at %v and at %v", fine, coarse)
	}
	first, _ := b.OpensIn(b.Rest(0), 1.44)
	near(t, "the first", coarse[0], first, 1e-6)
	for i := range fine {
		near(t, "by tenths of a second", fine[i], coarse[i], 1e-6)
	}
	const k, tau = 1.2321, 68.968
	warm := 1.190083 * (1 - math.Exp(-first/tau))
	near(t, "the second", coarse[1]-coarse[0], tau*math.Log((1.619835-warm)/(1.619835-k)), 0.05)
}

// Two whips of 10 kW on a panel of 20 kW, with 8 kW each that swings by 4 kW, half of the time up and half down. Of one job the
// panel swings by 8 kW, so its mean square is 0.8^2 + 0.4^2 = 0.8. Of two jobs that is 0.8^2 + 2 x 0.2^2 = 0.72. A whip has
// 0.8^2 + 0.4^2 either way.
func TestSwingsOfOneJobAddAndOfTwoDoNot(t *testing.T) {
	b := rack(t)
	made := tree(t, Feed{From: Mains, Breaker: b, Rating: 20000},
		Feed{From: 0, Breaker: b, Rating: 10000}, Feed{From: 0, Breaker: b, Rating: 10000})
	in := Input{On: []bool{true, true, true}, Drawn: []float64{0, 8000, 8000}}
	for _, c := range []struct {
		name   string
		swings []Swing
		panel  float64
	}{
		{"steady", nil, 0.64},
		{"one job", []Swing{{[]float64{0, 4000, 4000}, 1}}, 0.8},
		{"one job, not in step", []Swing{{[]float64{0, 4000, -4000}, 1}}, 0.64},
		{"two jobs", []Swing{{[]float64{0, 4000, 0}, 1}, {[]float64{0, 0, 4000}, 1}}, 0.72},
	} {
		in.Swings = c.swings
		_, now := made.Rest(made.Start(), in)
		near(t, c.name+": the load", now[0].Load, 0.8, 1e-12)
		near(t, c.name+": the mean square", now[0].MeanSquare, c.panel, 1e-12)
		if c.swings != nil {
			near(t, c.name+": that of a whip", now[1].MeanSquare, 0.8, 1e-12)
		}
	}
	in.On[1] = false
	_, now := made.Rest(made.Start(), in)
	near(t, "with a whip off", now[0].MeanSquare, 0.4*0.4+0.2*0.2, 1e-12)
}

func TestStepChangesNothingThatItWasGiven(t *testing.T) {
	made := tree(t, Feed{From: Mains, Breaker: rack(t), Rating: 1000})
	in := Input{On: []bool{true}, Drawn: []float64{500}}
	s, _ := made.Rest(made.Start(), in)
	before := slices.Clone(s.Breakers)
	next, _, _ := made.Step(s, Input{On: in.On, Drawn: []float64{3000}}, 1000)
	if !next.Breakers[0].Open || !slices.Equal(s.Breakers, before) {
		t.Errorf("from %+v to %+v, and the state before is now %+v", before, next.Breakers, s.Breakers)
	}
}

func TestTreesThatAreRefused(t *testing.T) {
	b := rack(t)
	for name, feeds := range map[string][]Feed{
		"a ring":               {{From: 1}, {From: 0}, {From: Mains}},
		"itself":               {{From: 0}},
		"a feed that is not":   {{From: 1}},
		"below the mains":      {{From: -2}},
		"a breaker, no rating": {{From: Mains, Breaker: b}},
		"a loss, no rating":    {{From: Mains, Loss: loss.Curve{Fixed: 0.01}}},
		"a UPS with a breaker": {{From: Mains, Breaker: b, Rating: 1000, UPS: box(t, 0)}},
		"a UPS with a loss":    {{From: Mains, Loss: loss.Curve{Fixed: 0.01}, Rated: 1000, UPS: box(t, 0)}},
		"a loss that is none":  {{From: Mains, Loss: loss.Curve{Fixed: -0.01}, Rated: 1000}},
	} {
		if _, err := New(feeds); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
}

// Over many trees: what comes from the mains is what the live devices draw and what is lost, and nothing is below 0.
func TestNothingIsLostInATree(t *testing.T) {
	const want = "d66c4451042e1c92"
	var bits numtest.Bits
	b := rack(t)
	random := rand.New(rand.NewPCG(7, 7))
	// A product that is rounded, so that the inputs have the same bits everywhere too.
	upTo := func(most float64) float64 { return float64(random.Float64() * most) }
	opened := 0
	for range 2000 {
		feeds := make([]Feed, 1+random.IntN(12))
		in := Input{On: make([]bool, len(feeds)), Drawn: make([]float64, len(feeds))}
		for i := range feeds {
			feeds[i] = Feed{From: random.IntN(i+1) - 1, Rated: 1000 + upTo(1e5)}
			if random.IntN(3) > 0 {
				feeds[i].Loss = loss.Curve{Fixed: upTo(0.01), Linear: upTo(0.01), Square: 0.02}
			}
			if random.IntN(3) > 0 {
				feeds[i].Breaker, feeds[i].Rating = b, 1000+upTo(1e5)
			}
			in.On[i], in.Drawn[i] = random.IntN(8) > 0, upTo(2e4)
		}
		made := tree(t, feeds...)
		s, _ := made.Rest(made.Start(), in)
		for range 5 {
			live := made.Live(s, in.On)
			next, now, took := made.Step(s, in, 60)
			if took < 0 || took > 60 || took < 60 && slices.Equal(next.Breakers, s.Breakers) {
				t.Fatalf("a step of 60 s took %v, and changed nothing", took)
			}
			taken, given := 0.0, 0.0
			for i, one := range now {
				if one.Live != live[i] || !(one.Given >= 0 && one.Drawn >= one.Given && one.Load >= 0) {
					t.Fatalf("feed %d does %+v", i, one)
				}
				if one.Live {
					given += in.Drawn[i] + feeds[i].Loss.Watts(feeds[i].Rated, one.Given)
				} else if one != (Now{}) {
					t.Fatalf("dark, feed %d does %+v", i, one)
				}
				if feeds[i].From == Mains {
					taken += one.Drawn
				}
				if next.Breakers[i].Open {
					opened++
				}
				bits.Add(one.Given, one.Drawn, one.Load, next.Breakers[i].Heat[0], took)
			}
			near(t, "what the mains give", taken, given, 1e-12*given)
			s = next
		}
	}
	if opened == 0 {
		t.Error("no breaker opened, so nothing was tried behind one")
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}

// box is a UPS of 10 kW that lasts for 100 s at that and for 200 s at half of it, loses 100 W, and is charged at 1 kW in 1000 s.
func box(t testing.TB, transfer float64) *backup.UPS {
	t.Helper()
	made, err := backup.New(backup.Spec{Rated: 10000, Loss: loss.Curve{Fixed: 0.01},
		Battery: backup.Battery{Full: 100, Exponent: 1},
		Charger: backup.Charger{Watts: 1000, Seconds: 1000, Knee: 0.2}, Transfer: transfer})
	if err != nil {
		t.Fatal(err)
	}
	return made
}

// One UPS behind another: by hand, 5 kW behind the inner one are 5.1 before it, and 5.2 before the outer one, which lasts for
// 10 / 5.1 x 100 s. The inner one then goes on for 200.
func TestAStepEndsWhereSomethingHappensToAUPS(t *testing.T) {
	made := tree(t, Feed{From: 1, UPS: box(t, 0)}, Feed{From: 2, UPS: box(t, 0)},
		Feed{From: Mains, Breaker: rack(t), Rating: 10000})
	in := Input{On: []bool{true, true, true}, Drawn: []float64{5000, 0, 0}, Swings: []Swing{{[]float64{2000, 0, 0}, 1}}}
	s, now := made.Rest(made.Start(), in)
	near(t, "the feed of both", now[2].Drawn, 5200, 1e-9)
	near(t, "its swing goes through both", now[2].MeanSquare, 0.52*0.52+0.2*0.2, 1e-12)

	in.On[2] = false
	if dark, now := made.Rest(s, in); now[0].Live || now[1].Live || dark.UPS[0].Used != 1 || dark.UPS[1].Used != 1 ||
		!dark.UPS[0].OnBattery {
		t.Errorf("after a long time without the mains there is %+v, and %+v", now, dark.UPS)
	}
	var took float64
	s, now, took = made.Step(s, in, 1e4)
	near(t, "the outer one", took, 100*10/5.1, 1e-9)
	if now[2] != (Now{}) || now[1].Drawn != 0 || !s.UPS[1].OnBattery || s.UPS[0].OnBattery ||
		s.UPS[1].Used != 1 || s.UPS[0].Used != 0 {
		t.Errorf("without the mains %+v, and %+v", now, s.UPS)
	}
	s, _, took = made.Step(s, in, 1e4)
	near(t, "the inner one", took, 200, 1e-9)
	if live := made.Live(s, in.On); live[0] || live[1] {
		t.Errorf("both are empty, and %v are live", live)
	}
	if s, now = made.Rest(s, in); now[0].Live || s.UPS[0].Used != 1 || s.UPS[1].Used != 1 {
		t.Errorf("after a long time without the mains there is %+v, and %+v", now, s.UPS)
	}

	// Both are charged: 1 kW each on top. The outer one is asked for what charges the inner one.
	in.On[2] = true
	_, now, _ = made.Step(s, in, 1)
	near(t, "what the outer one gives", now[1].Given, 6100, 1e-6)
	near(t, "the feed of both, charging", now[2].Drawn, 7200, 1e-6)
	// One that is switched off gives nothing, and is charged all the same: its loss and that of the outer one are left.
	in.On[0] = false
	_, now, _ = made.Step(s, in, 1)
	near(t, "with the inner one off", now[2].Drawn, 1000+100+1000+100, 1e-6)
}

// Over a gap a step ends too, with the state at its end, and what was given is not changed.
func TestATransferEndsAStep(t *testing.T) {
	made := tree(t, Feed{From: 1, UPS: box(t, 0.008)}, Feed{From: Mains})
	in := Input{On: []bool{true, true}, Drawn: []float64{5000, 0}}
	s, _ := made.Rest(made.Start(), in)
	in.On[1] = false
	if live := made.Live(s, in.On); live[0] {
		t.Error("it gives power as it turns")
	}
	next, now, took := made.Step(s, in, 1)
	near(t, "the gap", took, 0.008, 1e-12)
	if now[0].Given != 0 || !made.Live(next, in.On)[0] {
		t.Errorf("in its gap it does %+v, and has %+v after it", now[0], next.UPS[0])
	}
	if s.UPS[0].OnBattery {
		t.Error("the state that was given has changed")
	}
}

// A breaker that is hot enough opens at once, in no time.
func TestABreakerOpensInNoTime(t *testing.T) {
	made := tree(t, Feed{From: Mains, Breaker: rack(t), Rating: 1000}, Feed{From: Mains, UPS: box(t, 0)})
	in := Input{On: []bool{true, true}, Drawn: []float64{2000, 100}}
	s := made.Start()
	s.Breakers[0].Heat = [2]float64{10, 10}
	next, _, took := made.Step(s, in, 1)
	if took != 0 || !next.Breakers[0].Open || s.Breakers[0].Open {
		t.Errorf("it took %v, and has %+v", took, next)
	}
	if _, now, took := made.Step(next, in, 1); took != 1 || now[0].Live || !now[1].Live {
		t.Errorf("the next step took %v: %+v", took, now)
	}
}

// Over many trees with batteries: what comes from the mains is what the live devices draw, what is lost and what charges, and
// what a battery gives it has less of.
func TestBatteriesKeepTheirEnergy(t *testing.T) {
	const want = "81b15e000a9730c8"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(9, 9))
	upTo := func(most float64) float64 { return float64(random.Float64() * most) }
	turned, empty := 0, 0
	for range 500 {
		feeds := make([]Feed, 1+random.IntN(10))
		in := Input{On: make([]bool, len(feeds)), Drawn: make([]float64, len(feeds))}
		for i := range feeds {
			if feeds[i].From = random.IntN(i+1) - 1; random.IntN(2) == 0 {
				feeds[i].UPS = box(t, []float64{0, 0.01}[random.IntN(2)])
			}
			in.On[i], in.Drawn[i] = true, upTo(6000)
		}
		made := tree(t, feeds...)
		s, _ := made.Rest(made.Start(), in)
		for range 20 {
			for i := range in.On {
				in.On[i] = random.IntN(6) > 0
			}
			live := made.Live(s, in.On)
			next, now, took := made.Step(s, in, 1+upTo(400))
			if !(took > 0) {
				t.Fatal("no time passes, and there is no breaker")
			}
			balance := 0.0 // W that come in less those that go out
			for i, one := range now {
				if one.Live != live[i] {
					t.Fatalf("feed %d is live %v in the step, and %v before it", i, one.Live, live[i])
				}
				if feeds[i].From == Mains {
					balance += one.Drawn
				}
				if one.Live {
					balance -= in.Drawn[i]
				}
				bits.Add(one.Given, one.Drawn, took)
				if feeds[i].UPS == nil {
					continue
				}
				was, is := s.UPS[i], next.UPS[i]
				if is.OnBattery != was.OnBattery {
					turned++
				}
				if is.Used == 1 && was.Used < 1 {
					empty++
				}
				if is.OnBattery {
					given := (is.Used - was.Used) * 100 * 10000 / took // with an exponent of 1 it has the same energy at any load
					near(t, "what a battery gives", given, one.Given, 1e-3)
					balance += one.Given
				} else {
					balance -= (was.Used - is.Used) * 1000 * 1000 / took
					if fed := feeds[i].From == Mains || live[feeds[i].From]; !fed {
						t.Fatalf("feed %d has no power, and is not on its battery", i)
					}
					balance -= 100 // that it loses, also while it gives nothing
				}
			}
			near(t, "the balance", balance, 0, 1e-5)
			s = next
		}
	}
	if turned < 100 || empty < 100 {
		t.Errorf("only %d turned and %d ran empty", turned, empty)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}

// A breaker that opens at once ends a step before it has begun: a battery beside it is as full as it was.
func TestNoTimeChargesNoBattery(t *testing.T) {
	made := tree(t, Feed{From: Mains, Breaker: rack(t), Rating: 1000}, Feed{From: Mains, UPS: box(t, 0)})
	in := Input{On: []bool{true, true}, Drawn: []float64{100000, 5000}}
	s := made.Start()
	s.UPS[1].Used = 0.5
	s.Breakers[0].Heat = [2]float64{1e6, 1e6}
	next, _, took := made.Step(s, in, 10)
	if took != 0 || !next.Breakers[0].Open || next.UPS[1].Used != s.UPS[1].Used {
		t.Errorf("in %v s it went from %+v to %+v", took, s.UPS[1], next.UPS[1])
	}
}

// A draw whose square is no number has no answer, but a step with it ends.
func TestAStepEndsWithAnyDraw(t *testing.T) {
	made := tree(t, Feed{From: Mains, Breaker: rack(t), Rating: 5000})
	for _, watts := range []float64{1e160, math.Inf(1), math.NaN()} {
		done := make(chan struct{})
		go func() {
			made.Step(made.Start(), Input{On: []bool{true}, Drawn: []float64{watts}}, 1)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("it goes on for ever with %v W", watts)
		}
	}
}
