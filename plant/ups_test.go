// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"testing"
)

// backed is a device of 500 W behind a UPS of 1000 W without losses, that lasts for 100 s at its rating. With an exponent of 1 it
// lasts for 200 s at half of that. It is charged at 300 W, within 1000 s.
func backed(transfer, holdUp float64) Plant {
	k := plain(1)
	k.Supplies["s1"] = Supply{Rated: 1000, HoldUp: holdUp}
	return Plant{
		Kinds: Kinds{Devices: map[string]DeviceKind{"one": k}, Breakers: map[string]BreakerKind{"b": {Points: curve}},
			UPS: map[string]UPSKind{"box": {Rated: 1000, Runtimes: [][2]float64{{1, 100}}, Exponent: new(1.), Transfer: transfer,
				Charge: Charge{Watts: 300, Seconds: new(1000.), Knee: new(0.2)}}}},
		Feeds: map[string]Feed{"main": {}, "in": {On: "main", Breaker: "b", Rating: 1000}, "ups": {On: "in", UPS: "box"},
			"out": {On: "ups"}},
		Devices: map[string]Device{"d": {Kind: "one", Feeds: []string{"out"}, Loads: watts(500)}},
	}
}

func TestAUPSBridgesIsChargedAndRunsEmpty(t *testing.T) {
	for _, h := range []float64{0.1, 1, 7} {
		p := backed(0, 0)
		p.Step = &h
		m := model(t, p)
		in, ups := m.byFeed["in"], m.byFeed["ups"]
		s, out := rest(t, m)
		near(t, "the feed before", out.Feeds[in].Drawn, 500, 1e-9)
		if st := statusOf(t, m, s, out).Feeds["ups"].UPS; st.OnBattery || st.Charge != 1 || st.Gives != 500 ||
			math.Abs(*st.Bridges-200) > 1e-9 {
			t.Errorf("%+v", st)
		}
		s, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "main"}), 70)
		if out.Feeds[in].Drawn != 0 || out.Feeds[ups].Given != 500 || !out.Devices[0].Live ||
			times(out.Events, UPSOnBattery) != 1 || when(out.Events, UPSOnBattery, "ups") != 0 {
			t.Errorf("on its battery: %+v, %v", out.Feeds, out.Events)
		}
		near(t, "used", s.Feeds.UPS[m.byFeed["ups"]].Used, 0.35, 1e-9)
		// 300 W on top of the load, on the breaker before it. After 50 s a twentieth is back.
		s, out = step(t, m, act(t, m, s, Act{Do: FeedOn, Of: "main"}), 50)
		near(t, "the feed while it is charged", out.Feeds[in].Load, 0.8, 1e-9)
		near(t, "what the UPS draws", out.Feeds[ups].Drawn, 800, 1e-9)
		near(t, "used after that", s.Feeds.UPS[m.byFeed["ups"]].Used, 0.30, 1e-9)
		if when(out.Events, UPSOnMains, "ups") != 70 {
			t.Errorf("%v", out.Events)
		}
		s, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "in"}), 200)
		near(t, "the instant at which it is empty", when(out.Events, UPSEmpty, "ups"), 120+140, 1e-6)
		if st := statusOf(t, m, s, out); out.Devices[0].Live || st.Feeds["ups"].Live || *st.Feeds["ups"].UPS.Bridges != 0 {
			t.Errorf("it is empty, and %+v", st.Feeds["ups"])
		}
		// With its feed it gives power again at once.
		if _, out = step(t, m, act(t, m, s, Act{Do: FeedOn, Of: "in"}, Act{Do: FeedOn, Of: "main"}), 7); !out.Devices[0].Live {
			t.Error("its feed is back, and it is dark")
		}
		// Turned off itself it gives nothing, though it is fed.
		if _, out = step(t, m, act(t, m, m.Start(22), Act{Do: FeedOff, Of: "ups"}), 7); out.Devices[0].Live {
			t.Error("it is off, and gives power")
		}
	}
}

// A gap of 8 ms is bridged by supplies that last for 20 ms at their rating, so 40 at half of it, and by none that store nothing.
func TestATransferIsAGap(t *testing.T) {
	for _, c := range []struct {
		transfer, holdUp float64
		dark             int
	}{{0.008, 0.02, 0}, {0.008, 0, 1}, {0.008, 0.003, 1}, {0, 0, 0}} {
		m := model(t, backed(c.transfer, c.holdUp))
		s, _ := rest(t, m)
		s, out := step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "in"}), 10)
		if n := times(out.Events, DeviceDark); n != c.dark || !out.Devices[0].Live {
			t.Errorf("%+v: dark %d times: %v", c, n, out.Events)
		}
		near(t, "what the battery gave", s.Feeds.UPS[m.byFeed["ups"]].Used, (10-c.transfer)/200, 1e-9)
		// And back, with the same gap.
		if _, out = step(t, m, act(t, m, s, Act{Do: FeedOn, Of: "in"}), 10); times(out.Events, DeviceDark) != c.dark {
			t.Errorf("%+v: on the way back: %v", c, out.Events)
		}
	}
	// Whoever asks between an act and the next step hears of the gap.
	m := model(t, backed(0.008, 0))
	s, _ := rest(t, m)
	if live := m.Live(act(t, m, s, Act{Do: FeedOff, Of: "in"})); live[m.byFeed["out"]] {
		t.Error("it gives power in its gap")
	}
}

// One behind the other: the inner one is charged from the outer one's battery, and is the only one once that is empty.
func TestAUPSBehindAnother(t *testing.T) {
	p := backed(0, 0)
	p.Feeds["inner"] = Feed{On: "out", UPS: "box"}
	p.Devices["d"] = Device{Kind: "one", Feeds: []string{"inner"}, Loads: watts(500)}
	p.Devices["e"] = Device{Kind: "one", Feeds: []string{"out"}, Loads: watts(100)}
	p.Jobs = map[string]Job{"j": {Of: []string{"d"}, High: 700, Low: 300, Period: 1}}
	m := model(t, p)
	if _, out := rest2(t, m, act(t, m, m.Start(22), Act{Do: FeedOff, Of: "in"})); out.Devices[0].Live || out.Devices[1].Live {
		t.Error("at rest without the mains, a battery gives power")
	}
	s, out := rest(t, m)
	near(t, "the mean square before both", out.Feeds[m.byFeed["in"]].MeanSquare, 0.36+0.04, 1e-12)
	s, out = step(t, m, s, 1)
	near(t, "the feed of both", out.Feeds[m.byFeed["in"]].Drawn, 600, 1e-9)
	s, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "in"}), 1000)
	// 600 W last for 1000 / 600 x 100 s, and then the inner one goes on for 200.
	near(t, "the outer one", when(out.Events, UPSEmpty, "ups"), 1+1000./6, 1e-6)
	near(t, "the inner one", when(out.Events, UPSEmpty, "inner"), 1+1000./6+200, 1e-6)
	if _, out = rest2(t, m, s); out.Devices[0].Live || out.Devices[1].Live {
		t.Error("batteries that last for ever")
	}
}

// 0.95 of the rating for more than 30 s takes it off, on its battery and not on its feed, until somebody resets it.
func TestAUPSOverItsLimit(t *testing.T) {
	p := backed(0, 0)
	change(p.Kinds.UPS, "box", func(k *UPSKind) { k.BatteryLimits, k.Limits = [][2]float64{{0.9, 30}}, [][2]float64{{1.2, 5}} })
	p.Devices["d"] = Device{Kind: "one", Feeds: []string{"out"}, Loads: watts(950)}
	m := model(t, p)
	s, _ := rest(t, m)
	s, out := step(t, m, s, 100)
	if len(out.Events) != 0 {
		t.Fatalf("on its feed: %v", out.Events)
	}
	s, _ = step(t, m, act(t, m, s, Act{Do: Load, Of: "d", To: new(500.)}), 100)
	s = act(t, m, s, Act{Do: FeedOff, Of: "in"}, Act{Do: Load, Of: "d", To: new(950.)})
	s, out = step(t, m, s, 40)
	near(t, "it goes off", when(out.Events, UPSOff, "ups"), 200+30*0.4/0.45, 1e-6)
	s = act(t, m, s, Act{Do: FeedOn, Of: "in"})
	s, out = step(t, m, s, 10)
	if out.Devices[0].Live || !statusOf(t, m, s, out).Feeds["ups"].UPS.Off {
		t.Error("it came back by itself")
	}
	if _, out = rest2(t, m, s); out.Devices[0].Live {
		t.Error("at rest it is on again")
	}
	s = act(t, m, s, Act{Do: UPSReset, Of: "ups"})
	if _, out = step(t, m, s, 1); !out.Devices[0].Live {
		t.Error("the reset did nothing")
	}
	if asJSON(t, act(t, m, s, Act{Do: UPSReset, Of: "ups"})) != asJSON(t, s) {
		t.Error("one that is on was reset")
	}
}

// A job behind a UPS swings the breaker before it, as long as the feed is there.
func TestASwingGoesThroughAUPS(t *testing.T) {
	p := backed(0, 0)
	p.Jobs = map[string]Job{"j": {Of: []string{"d"}, High: 700, Low: 300, Period: 1}}
	m := model(t, p)
	_, out := rest(t, m)
	near(t, "the mean square", out.Feeds[m.byFeed["in"]].MeanSquare, 0.25+0.04, 1e-12)
}
