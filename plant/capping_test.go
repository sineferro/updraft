// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"testing"

	"github.com/sineferro/updraft/edge"
)

// when returns the time of the first event of a kind, +Inf if there is none.
func when(events []Event, what What, of string) float64 {
	for _, e := range events {
		if e.What == what && (of == "" || e.Of == of) {
			return e.At
		}
	}
	return math.Inf(1)
}

func times(events []Event, what What) (n int) {
	for _, e := range events {
		if e.What == what {
			n++
		}
	}
	return n
}

// aRow is four devices of 7442 W on two feeds of 25 kW, with three supplies on each cord. A program may watch the second feed.
func aRow(rated, delay float64) Plant {
	supply := Supply{Cord: 1, Rated: rated, Efficiency: [][2]float64{{0.1, 0.90}, {0.2, 0.94}, {0.5, 0.96}, {1, 0.94}},
		Limits: [][2]float64{{1.15, 10}, {1.2, 0.1}}}
	other := supply
	other.Cord = 2
	p := Plant{
		Kinds: Kinds{
			Breakers: map[string]BreakerKind{"row": {Points: curve}},
			Devices: map[string]DeviceKind{"node": {Parts: map[string]Part{
				"all": {Idle: 1500, Busy: 7442, Stores: 1e4, ToAir: 1000}},
				Supplies: map[string]Supply{"a{1..3}": supply, "b{1..3}": other}}},
		},
		Feeds:   map[string]Feed{"a": {Breaker: "row", Rating: 25e3}, "b": {Breaker: "row", Rating: 25e3}},
		Devices: map[string]Device{"n{1..4}": {Kind: "node", Feeds: []string{"a", "b"}}},
	}
	if delay > 0 {
		p.Kinds.Capping = map[string]CappingKind{"rack": {Delay: &delay}}
		p.Capping = map[string]Capping{"hold": {Kind: "rack", Feed: "b"}}
	}
	return p
}

// The same rack is at TestALostFeed of package capping, with the numbers by hand: loads of 0.622 and 1.262, a breaker that opens
// after 83 or 512 s, caps in force after 3.81 s and the delay, and supplies of 2100 W that go off after 9.47 s. There the caps
// were taken off the parts once, and the row ended at 0.92 of its rating. Here a device keeps to its cap, so it is the target.
func TestALostFeed(t *testing.T) {
	never := math.Inf(1)
	for _, c := range []struct {
		name                    string
		late                    bool
		rated, delay            float64
		capped, breaker, supply float64
	}{
		{"without a cap", false, 2700, 0, never, 83, never},
		{"without a cap, by the other reading", true, 2700, 0, never, 512, never},
		{"capped within 20 s", false, 2700, 16, 19.8, never, never},
		{"capped from outside, after 42 s", false, 2700, 42, 45.8, never, never},
		{"capped too late", false, 2700, 90, 93.8, 83, never},
		{"small supplies, capped within 20 s", false, 2100, 16, 19.8, never, 9.47},
		{"small supplies, capped within 7 s", false, 2100, 3, 6.8, never, never},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, h := range []float64{0.1, 1, 5} {
				p := aRow(c.rated, c.delay)
				p.Step = &h
				if c.late {
					p.Kinds.Breakers["row"] = BreakerKind{Points: curve, RunsOn: "late"}
				}
				m := model(t, p)
				s, out := rest(t, m)
				near(t, "the load before", out.Feeds[1].Load, 0.622, 0.002)
				_, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 1000)
				same := func(what string, got, want, within float64) {
					t.Helper()
					if math.IsInf(want, 1) && math.IsInf(got, 1) {
						return
					}
					near(t, what, got, want, within)
				}
				same("the time until the caps hold", when(out.Events, CappingCaps, "hold"), c.capped, 0.1)
				same("the time until the breaker opens", when(out.Events, BreakerOpened, "b"), c.breaker, 0.04*c.breaker)
				same("the time until the supplies go off", when(out.Events, SupplyOff, "n1/b1"), c.supply, 0.05)
				want := 0.0
				if c.capped < never && c.breaker == never && c.supply == never {
					want = 0.95
				}
				near(t, "the load in the end", out.Feeds[1].Load, want, 1e-3)
				if n := times(out.Events, CappingCaps) + times(out.Events, CappingClear); want > 0 && n != 1 {
					t.Errorf("it caps and lets go %d times", n)
				}
			}
		})
	}
}

// plain is a device of one part, whose load is in watts, without a loss.
func plain(cords int) DeviceKind {
	k := DeviceKind{Parts: map[string]Part{"all": {Busy: 1}}, Supplies: map[string]Supply{}}
	for cord := 1; cord <= cords; cord++ {
		k.Supplies["s"+digits(cord)] = Supply{Cord: cord, Rated: 1e4}
	}
	return k
}

// capped is a plant whose program cuts at once and lets go fast. Limits are such that 0.8 is the target.
func capped(devices map[string]Device, over ...Capping) Plant {
	p := Plant{
		Kinds: Kinds{Devices: map[string]DeviceKind{"one": plain(1), "two": plain(2), "out": {Outside: true, Cords: 2}},
			Capping: map[string]CappingKind{"quick": {Cut: new(0.9), Target: new(0.8), Release: new(0.7), Window: new(1.),
				Delay: new(0.), Hold: new(5.), Raise: new(0.1)}}},
		Feeds:   map[string]Feed{"a": {}, "b": {}},
		Devices: devices,
		Capping: map[string]Capping{},
	}
	for i, c := range over {
		c.Kind = "quick"
		p.Capping["c"+digits(i+1)] = c
	}
	return p
}

func watts(all float64) map[string]float64 { return map[string]float64{"all": all} }

// A cap is of what a device draws from the feed that is held. 1000 W on two feeds are 500 W on the held one, of a limit of 400:
// the target of 320 W leaves the device 640. The device on the other feed alone is no member.
func TestACapIsOfTheFeedThatIsHeld(t *testing.T) {
	m := model(t, capped(map[string]Device{"d": {Kind: "two", Feeds: []string{"a", "b"}, Loads: watts(1000)},
		"e": {Kind: "one", Feeds: []string{"a"}, Loads: watts(700)}}, Capping{Feed: "b", Limit: 400}))
	s, _ := rest(t, m)
	s, out := step(t, m, s, 10)
	st := statusOf(t, m, s, out)
	near(t, "the held feed", st.Feeds["b"].Watts, 320, 0.1)
	near(t, "the other feed", st.Feeds["a"].Watts, 1020, 0.1)
	near(t, "the cap of the device", *st.Devices["d"].Cap, 640, 0.2)
	if st.Devices["e"].Cap != nil || st.Capping["c1"].Capped != 1 || st.Capping["c1"].Limit != 400 {
		t.Errorf("%+v, %+v", st.Devices["e"], st.Capping["c1"])
	}
	// The first feed goes, and all of the device is on the held one. It still keeps to its cap there, at once.
	_, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 0.5)
	near(t, "the held feed alone", out.Feeds[1].Drawn, 320, 0.1)
}

// Of two programs over one device the lower cap holds, and the act `cap` is apart from both.
func TestTheLowerCapHolds(t *testing.T) {
	m := model(t, capped(map[string]Device{"d": {Kind: "one", Feeds: []string{"a"}, Loads: watts(1000)}},
		Capping{Feed: "a", Limit: 1000}, Capping{Of: []string{"d"}, Limit: 500}))
	s, _ := rest(t, m)
	s, out := step(t, m, s, 4)
	near(t, "under two programs", out.Feeds[0].Drawn, 400, 0.1)
	low, out := step(t, m, act(t, m, s, Act{Do: Cap, Of: "d", To: new(300.)}), 1)
	near(t, "with a cap of its own too", out.Feeds[0].Drawn, 300, 0)
	_, out = step(t, m, act(t, m, low, Act{Do: Uncap, Of: "d"}), 1)
	near(t, "once that is gone", out.Feeds[0].Drawn, 400, 0.1)
	s, out = step(t, m, act(t, m, s, Act{Do: CappingOff, Of: "c2"}), 1)
	near(t, "once one program is off", out.Feeds[0].Drawn, 800, 0.1)
	if st := statusOf(t, m, s, out).Capping["c2"]; !st.Off || st.Capped != 0 {
		t.Errorf("%+v", st)
	}
	if _, out = step(t, m, act(t, m, s, Act{Do: CappingOn, Of: "c2"}), 4); math.Abs(out.Feeds[0].Drawn-400) > 0.1 {
		t.Errorf("on again it holds %v W", out.Feeds[0].Drawn)
	}
}

// A rack as a group. The rack beside it is not capped, and what a group cannot give is told.
func TestARackIsAGroup(t *testing.T) {
	p := aHall(1, "", "")
	p.Kinds.Capping = capped(nil).Kinds.Capping
	p.Capping = map[string]Capping{"c": {Kind: "quick", Of: []string{"r1-1"}, Limit: 4000}}
	m := model(t, p)
	s, _ := rest(t, m)
	s, out := step(t, m, s, 30)
	st := statusOf(t, m, s, out)
	near(t, "the rack", st.Capping["c"].Watts, 3200, 5)
	if one, other := st.Devices["r1-1/n1"], st.Devices["r1-2/n1"]; one.Cap == nil || other.Cap != nil ||
		other.Watts < 1.5*one.Watts {
		t.Errorf("%+v beside %+v", one, other)
	}
	if st.Capping["c"].Capped != 10 || st.Capping["c"].Short != 0 {
		t.Errorf("%+v", st.Capping["c"])
	}
	// Ten machines need some 2.2 kW with nothing to do.
	p.Capping["c"] = Capping{Kind: "quick", Of: []string{"r1-1/n{1..10}"}, Limit: 1000}
	m = model(t, p)
	s, _ = rest(t, m)
	s, out = step(t, m, s, 30)
	if st := statusOf(t, m, s, out).Capping["c"]; !(st.Short > 1000) || times(out.Events, CappingShort) != 1 ||
		math.Abs(st.Watts-800-st.Short) > 0.02*st.Watts {
		t.Errorf("a limit that is too low: %+v, %v", st, out.Events)
	}
}

// The draw of another device goes away, and the program lets go: from 400 W by 100 more every 5 s, with a wait of 1 s after each.
func TestAProgramLetsGo(t *testing.T) {
	m := model(t, capped(map[string]Device{"d": {Kind: "one", Feeds: []string{"a"}, Loads: watts(650)},
		"e": {Kind: "one", Feeds: []string{"a"}, Loads: watts(400)}}, Capping{Feed: "a", Limit: 1000, Of: []string{"d"}}))
	s, _ := rest(t, m)
	s, out := step(t, m, s, 5)
	near(t, "d and e", out.Feeds[0].Drawn, 800, 0.1)
	s, out = step(t, m, act(t, m, s, Act{Do: DeviceOff, Of: "e"}), 100)
	near(t, "d alone", out.Feeds[0].Drawn, 650, 0)
	if at := when(out.Events, CappingClear, "c1") - 5; !(at > 15 && at < 21) || statusOf(t, m, s, out).Devices["d"].Cap != nil {
		t.Errorf("the cap is gone at %v s", at)
	}
}

// Whoever works out a device reads its cap before a step, and tells what came of it.
func TestTheCapOfADeviceOutside(t *testing.T) {
	m := model(t, capped(map[string]Device{"d": {Kind: "out", Feeds: []string{"a", "b"}},
		"e": {Kind: "one", Feeds: []string{"b"}, Loads: watts(100)}}, Capping{Feed: "b", Limit: 500, Most: new(1000.)}))
	if n := len(m.Filled()); m.Filled()[0].Place != "/capping/c1/floor" {
		t.Errorf("its floor is not told as filled in: %d, %v", n, m.Filled())
	}
	draw := func(s State, wants float64) Told {
		all := min(wants, m.Cap(s, 0))
		return Told{"d": edge.Out{Feeds: []float64{all / 4, all * 3 / 4}}}
	}
	s, _, err := m.Rest(m.Start(20), draw(m.Start(20), 800))
	if err != nil {
		t.Fatal(err)
	}
	if !math.IsInf(m.Cap(s, 0), 1) {
		t.Errorf("it has a cap of %v W before anything was read", m.Cap(s, 0))
	}
	var out Output
	for range 100 { // short against the window of 1 s, as the device obeys with the next call
		if s, out, err = m.Step(s, draw(s, 800), 0.1); err != nil {
			t.Fatal(err)
		}
	}
	near(t, "the feed", out.Feeds[1].Drawn, 400, 0.5)
	// 700 W were read, 300 too many. d has 1000 W to give and e 100, so d keeps 600 - 273 of its three quarters.
	near(t, "the cap of the whole device", m.Cap(s, 0), (600-300*1000/1100.)*4/3, 1)
	near(t, "in the status", *statusOf(t, m, s, out).Devices["d"].Cap, m.Cap(s, 0), 1e-9)
	// One that was told to be off draws nothing, and has its cap all the same: 327 W for one of two cords.
	off, _, err := m.Step(s, Told{"d": edge.Out{Feeds: []float64{0, 0}}}, 0.1)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the cap of one that draws nothing", m.Cap(off, 0), 2*(600-300*1000/1100.), 1)
	if !math.IsInf(m.Cap(s, 1), 1) {
		t.Error("one that is worked out here is for nobody else to cap")
	}
}

// A device that may draw nothing draws nothing, and stays so.
func TestACapOfNothing(t *testing.T) {
	m := model(t, capped(map[string]Device{"d": {Kind: "one", Feeds: []string{"a"}, Loads: watts(1000)},
		"e": {Kind: "one", Feeds: []string{"a"}, Loads: watts(300)}}, Capping{Feed: "a", Limit: 300, Of: []string{"d"}}))
	s, _ := rest(t, m)
	_, out := step(t, m, s, 3)
	near(t, "the feed", out.Feeds[0].Drawn, 300, 1e-9)
}

// Parts keep what they draw without a load: of 500 W each, 400 and 200 can go, so a cut of 200 W takes two thirds of 200 from the
// one and one third from the other.
func TestACapLeavesPartsWhatTheyNeed(t *testing.T) {
	p := capped(map[string]Device{"d": {Kind: "mix", Feeds: []string{"a"}, Loads: map[string]float64{"x": 1, "y": 1}}},
		Capping{Feed: "a", Limit: 1000})
	p.Kinds.Devices["mix"] = DeviceKind{Parts: map[string]Part{"x": {Idle: 100, Busy: 500, Stores: 1e4, ToAir: 100},
		"y": {Idle: 300, Busy: 500, Stores: 1e4, ToAir: 100}}}
	m := model(t, p)
	s, _ := rest(t, m)
	_, out := step(t, m, s, 4)
	parts := out.Devices[0].Inside.Power.Parts
	near(t, "the one that can give more", parts[0].Watts, 500-400./3, 0.1)
	near(t, "the other", parts[1].Watts, 500-200./3, 0.1)
}

// The limit of a feed is of all that hangs on it by way of others, and that of a UPS is of what it gives, not of what it draws.
// Before the UPS the program cuts too deep, as 1 W less behind it is 1.25 W less there, and goes up again by one step: from 275 W
// to 325, which draw 406.
func TestWhatALimitIsOf(t *testing.T) {
	for held, want := range map[string]float64{"main": 406.25, "in": 406.25, "ups": 400, "out": 400} {
		p := backed(0, 0)
		p.Kinds.UPS["box"] = UPSKind{Rated: 1000, Runtimes: [][2]float64{{1, 100}},
			Efficiency: [][2]float64{{0.2, 0.8}, {0.5, 0.8}, {1, 0.8}}, Charge: Charge{Watts: 300}}
		p.Kinds.Capping = capped(nil).Kinds.Capping
		p.Capping = map[string]Capping{"c": {Kind: "quick", Feed: held, Limit: 500}}
		m := model(t, p)
		s, _ := rest(t, m)
		_, out := step(t, m, s, 60)
		near(t, held, statusOf(t, m, s, out).Capping["c"].Watts, want, 2)
		f := out.Feeds[m.byFeed[held]]
		near(t, "the feed "+held, map[bool]float64{true: f.Given, false: f.Drawn}[held == "ups"], want, 2)
	}
}
