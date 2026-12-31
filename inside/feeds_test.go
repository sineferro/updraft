// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"math"
	"testing"

	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/loss"
)

// Four devices of 7442 W, each with three supplies of 2700 W on each of two feeds, whose breakers are rated 25 kW. Each device
// lives through the loss of a feed, and the rack does not. TestALostFeedOpensTheBreakerOfTheOther of package breaker has the
// numbers by hand, with straight lines between the points of the efficiency: loads of 0.622 and 1.262, and 83 s. The curve that
// is fitted to the points here differs from the lines by less than a hundredth of the draw.
func TestARackThatLosesAFeed(t *testing.T) {
	lost, err := loss.Fit([]loss.Point{{Load: 0.1, Efficiency: 0.90}, {Load: 0.2, Efficiency: 0.94},
		{Load: 0.5, Efficiency: 0.96}, {Load: 1, Efficiency: 0.94}})
	if err != nil {
		t.Fatal(err)
	}
	s := Spec{Parts: []Part{{Idle: 1500, Busy: 7442}}, Feeds: 2}
	for i := range 6 {
		s.Supplies = append(s.Supplies, Supply{Feed: i / 3, Rated: 2700, Loss: lost})
	}
	device := model(t, s)
	b, err := breaker.New(breaker.Curve{Points: []breaker.Point{{Load: 1.11, Seconds: 1100}, {Load: 1.2, Seconds: 310},
		{Load: 1.395, Seconds: 100}, {Load: 1.55, Seconds: 60}, {Load: 1.8, Seconds: 33}}, Warmest: 1}, breaker.Early)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := feeds.New([]feeds.Feed{{From: feeds.Mains, Breaker: b, Rating: 25000},
		{From: feeds.Mains, Breaker: b, Rating: 25000}})
	if err != nil {
		t.Fatal(err)
	}

	limit := math.Inf(1)
	on := []bool{true, true}
	input := func(live []bool) (feeds.Input, Power) {
		in := Input{PartOn: []bool{true}, Load: []float64{1}, Cap: []float64{limit}}
		for _, supply := range s.Supplies {
			in.SupplyOn = append(in.SupplyOn, live[supply.Feed])
		}
		out := device.power(in, []float64{0})
		return feeds.Input{On: on, Drawn: []float64{4 * out.Feeds[0], 4 * out.Feeds[1]}}, out
	}
	before, _ := input(on)
	state, now := tree.Rest(tree.Start(), before)
	near(t, "the load before", now[1].Load, 0.622, 0.005)

	on = []bool{false, true}
	after, out := input(tree.Live(state, on))
	_, now, _ = tree.Step(state, after, 1)
	near(t, "the load after", now[1].Load, 1.262, 0.01)
	_, _, left := tree.Step(state, after, 1000)
	near(t, "the time that is left", left, 83, 3)
	if out.Parts[0].Watts != 7442 || out.Supplies[3].Load >= 1 {
		t.Errorf("the device does %+v", out)
	}

	// 20 s later the devices are capped, and the breaker holds. Without that they are dark in the end.
	warm, _, _ := tree.Step(state, after, 20)
	limit = 4900
	capped, _ := input(tree.Live(warm, on))
	if _, _, left := tree.Step(warm, capped, 1e6); left != 1e6 {
		t.Errorf("capped, it still opens after %v s", left)
	}
	limit = math.Inf(1)
	open, _, _ := tree.Step(state, after, 100)
	if _, out = input(tree.Live(open, on)); out.Parts[0].Watts != 0 {
		t.Errorf("without a feed the device draws %v W", out.Parts[0].Watts)
	}
}
