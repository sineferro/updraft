// SPDX-License-Identifier: Apache-2.0

package capping_test

import (
	"math"
	"testing"

	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/capping"
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/loss"
	"github.com/sineferro/updraft/overload"
)

// rack is four devices on two feeds, each behind a breaker of 25 kW. A device has a part of 7442 W and three supplies on each
// feed. A loop watches the second feed.
type rack struct {
	t       *testing.T
	device  *inside.Model
	state   inside.State // all four are alike
	supply  *overload.Limit
	loads   overload.State // of a supply on the second feed
	rated   float64        // of a supply, W
	tree    *feeds.Tree
	heat    feeds.State
	loop    *capping.Loop // nil for none
	caps    capping.State
	first   bool    // the first feed is on
	partCap float64 // W
	at      float64
}

const breakers = 25000

func newRack(t *testing.T, runsOn breaker.Reading, rated float64, spec *capping.Spec) *rack {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	r := &rack{t: t, rated: rated, first: true, partCap: math.Inf(1)}
	lost, err := loss.Fit([]loss.Point{{Load: 0.1, Efficiency: 0.90}, {Load: 0.2, Efficiency: 0.94},
		{Load: 0.5, Efficiency: 0.96}, {Load: 1, Efficiency: 0.94}})
	must(err)
	device := inside.Spec{Feeds: 2,
		Parts: []inside.Part{{Idle: 1500, Busy: 7442, Body: inside.Body{Stores: 1e4, ToAir: 1000}}}}
	for i := range 6 {
		device.Supplies = append(device.Supplies, inside.Supply{Feed: i / 3, Rated: rated, Loss: lost,
			Body: inside.Body{Stores: 1000, ToAir: 100}})
	}
	r.device, err = inside.New(device)
	must(err)
	r.state = r.device.Start(25)
	r.supply, err = overload.New(overload.Spec{Rules: []overload.Rule{{Load: 1.15, Seconds: 10}, {Load: 1.20, Seconds: 0.1}}})
	must(err)
	one, err := breaker.New(breaker.Curve{Points: []breaker.Point{{Load: 1.11, Seconds: 1100}, {Load: 1.2, Seconds: 310},
		{Load: 1.395, Seconds: 100}, {Load: 1.55, Seconds: 60}, {Load: 1.8, Seconds: 33}}, Warmest: 1}, runsOn)
	must(err)
	r.tree, err = feeds.New([]feeds.Feed{{From: feeds.Mains, Breaker: one, Rating: breakers},
		{From: feeds.Mains, Breaker: one, Rating: breakers}})
	must(err)

	r.heat = r.tree.Start()
	power := r.draws(1)
	r.heat, _ = r.tree.Rest(r.heat, r.input(power))
	r.loads = r.supply.Rest(power.Supplies[3].Load)
	if spec != nil {
		r.loop, err = capping.New(*spec)
		must(err)
		each := power.Feeds[1]
		r.caps = r.loop.Rest(4*each, []float64{each, each, each, each})
	}
	return r
}

// draws returns what a device draws now, and lets it warm for some seconds.
func (r *rack) draws(seconds float64) inside.Power {
	live := r.tree.Live(r.heat, []bool{r.first, true})
	second := live[1] && !r.loads.Off
	in := inside.Input{PartOn: []bool{true}, Load: []float64{1}, Cap: []float64{r.partCap},
		SupplyOn: []bool{live[0], live[0], live[0], second, second, second}, Edge: edge.In{Air: edge.Air{Temperature: 25}}}
	state, out, err := r.device.Step(r.state, in, seconds)
	if err != nil {
		r.t.Fatal(err)
	}
	r.state = state
	return out.Power
}

func (r *rack) input(p inside.Power) feeds.Input {
	return feeds.Input{On: []bool{r.first, true}, Drawn: []float64{4 * p.Feeds[0], 4 * p.Feeds[1]}}
}

// step goes on for at most some seconds, to the next thing that happens, and returns the load of the second breaker in them.
func (r *rack) step(seconds float64) float64 {
	power := r.draws(1e-6) // the part and the supplies are too slow to warm in that
	load, each, input := power.Supplies[3].Load, power.Feeds[1], r.input(power)
	next := r.supply.ChangesIn(r.loads, load)
	if r.loop != nil {
		next = min(next, r.loop.ChangesIn(r.caps, 4*each))
	}
	if next > 0 {
		seconds = min(seconds, next)
	}
	var now []feeds.Now
	if r.heat, now, seconds = r.tree.Step(r.heat, input, seconds); seconds == 0 {
		return now[1].Load
	}
	r.loads = r.supply.Step(r.loads, load, seconds)
	if r.loop != nil {
		was := r.loop.Caps(r.caps)[0]
		r.caps = r.loop.Step(r.caps, 4*each, []float64{each, each, each, each}, seconds)
		if limit := r.loop.Caps(r.caps)[0]; limit != was {
			r.partCap = power.Parts[0].Watts - (each - limit)
		}
	}
	r.at += seconds
	return now[1].Load
}

// The numbers by hand are at TestALostFeedOpensTheBreakerOfTheOther of package breaker: loads of 0.622 and 1.262, and 83 or 512 s
// until the second breaker opens. The mean over 7 s passes 0.97 after 7 x 0.348 / 0.640 = 3.81 s, and the delay comes on top. The
// caps are 0.95 of the limit, 5937.5 W each, where 7890 were drawn. That is 1952 W less, and the part is left with 5490: 0.678 of
// what three supplies are rated for, where they have an efficiency of about 0.953. So 5760 W are drawn, 0.922 of the limit: below
// the target, as less is lost, and above 0.90, where the loop would let go.
//
// Supplies of 2100 W are at 7442 / 6300 = 1.181 on one feed, and were at 0.591. By a limit of 1.15 for 10 s they go off after
// 10 x 0.559 / 0.590 = 9.47 s, which is long before the breaker would open, and before a loop that takes 20 s.
func TestALostFeed(t *testing.T) {
	loop := func(delay float64) *capping.Spec {
		s := &capping.Spec{Limit: breakers, Cut: 0.97, Target: 0.95, Release: 0.90, Window: 7, Delay: delay,
			Hold: 30, Raise: 0.05}
		for range 4 {
			s.Members = append(s.Members, capping.Member{Weight: 1, Floor: 2000, Most: 9000})
		}
		return s
	}
	for _, c := range []struct {
		name    string
		runsOn  breaker.Reading
		rated   float64
		loop    *capping.Spec
		capped  float64 // s until the caps are in force, 0 for never
		breaker float64 // s until it opens, 0 for never
		supply  float64 // the same for the supplies
	}{
		{"without a cap", breaker.Early, 2700, nil, 0, 83, 0},
		{"without a cap, by the other reading", breaker.Late, 2700, nil, 0, 512, 0},
		{"capped within 20 s", breaker.Early, 2700, loop(16), 19.8, 0, 0},
		{"capped from outside, after 42 s", breaker.Early, 2700, loop(42), 45.8, 0, 0},
		{"capped too late", breaker.Early, 2700, loop(90), 93.8, 83, 0},
		{"small supplies, capped within 20 s", breaker.Early, 2100, loop(16), 19.8, 0, 9.47},
		{"small supplies, capped within 7 s", breaker.Early, 2100, loop(3), 6.8, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, h := range []float64{0.1, 1, 5} {
				r := newRack(t, c.runsOn, c.rated, c.loop)
				near(t, "the load before", r.step(1), 0.622, 0.01)
				r.first, r.at = false, 0
				capped, opened, off, last := 0.0, 0.0, 0.0, 0.0
				for r.at < 1000 {
					last = r.step(h)
					if capped == 0 && !math.IsInf(r.partCap, 1) {
						capped = r.at
					}
					if opened == 0 && r.heat.Breakers[1].Open {
						opened = r.at
					}
					if off == 0 && r.loads.Off {
						off = r.at
					}
				}
				within := 0.1
				if c.breaker > 0 {
					within = 0.04 * c.breaker // the curve of the supplies is a fit here, and straight lines there
				}
				near(t, "the time until the caps hold", capped, c.capped, 0.2)
				near(t, "the time until the breaker opens", opened, c.breaker, within)
				near(t, "the time until the supplies go off", off, c.supply, within)
				want := 0.0
				if c.breaker == 0 && c.supply == 0 {
					want = 0.922
				}
				near(t, "the load in the end", last, want, 0.01)
			}
		})
	}
}

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}
