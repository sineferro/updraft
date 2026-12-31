// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"slices"
	"testing"
)

// guarded is a device of 1000 W on two feeds, with supplies of 800 W that last 0.02 s at that, and go off above 1.1 for 10 s.
func guarded() Plant {
	k := plain(2)
	for name, s := range k.Supplies {
		s.Rated, s.HoldUp, s.Limits, s.Retries, s.RetryAfter = 800, 0.02, [][2]float64{{1.1, 10}}, 1, 5
		k.Supplies[name] = s
	}
	return Plant{
		Kinds:   Kinds{Devices: map[string]DeviceKind{"two": k}},
		Feeds:   map[string]Feed{"a": {}, "b": {}},
		Devices: map[string]Device{"d": {Kind: "two", Feeds: []string{"a", "b"}, Loads: watts(1000)}},
	}
}

// By hand: each supply is at 0.625. After the first feed is lost its supply gives for 0.02 / 0.625 = 0.032 s, and then the other
// goes to 1.25. The mean over 10 s passes 1.1 after 10 x 0.475 / 0.625 = 7.6 s more. It is back 5 s later, once: then its mean
// begins from 0, and passes after 8.8 s.
func TestASupplyGoesOffAndComesBack(t *testing.T) {
	m := model(t, guarded())
	s, out := rest(t, m)
	near(t, "each feed at rest", out.Feeds[1].Drawn, 500, 1e-9)
	s, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 60)
	var got []float64
	for _, e := range out.Events {
		if e.What == SupplyOff || e.What == SupplyOn {
			got = append(got, e.At)
			if e.Of != "d/s2" {
				t.Errorf("%+v", e)
			}
		}
	}
	want := []float64{7.632, 12.632, 21.432}
	if len(got) != 3 || math.Abs(got[0]-want[0]) > 1e-6 || math.Abs(got[1]-want[1]) > 1e-6 || math.Abs(got[2]-want[2]) > 1e-6 {
		t.Errorf("it goes off and on at %v s, want %v", got, want)
	}
	if st := statusOf(t, m, s, out).Devices["d"]; st.Live || !st.Supplies["s2"].Off || out.Feeds[1].Drawn != 0 {
		t.Errorf("in the end: %+v, %v W", st, out.Feeds[1].Drawn)
	}
	// It has no retry left. Somebody puts it on, and a reset of one that is on does nothing.
	s = act(t, m, s, Act{Do: SupplyReset, Of: "d"})
	if asJSON(t, act(t, m, s, Act{Do: SupplyReset, Of: "d/s2"})) != asJSON(t, s) {
		t.Error("a supply that is on was reset")
	}
	s, out = step(t, m, s, 1)
	near(t, "the feed after the reset", out.Feeds[1].Drawn, 1000, 1e-9)
	// An off supply stays so at rest.
	s, _ = step(t, m, s, 60)
	if s, _ = rest2(t, m, s); !s.Devices[0].Supplies[1].Limit.Off {
		t.Error("the rest has put it on")
	}
}

func rest2(t *testing.T, m *Model, s State) (State, Output) {
	t.Helper()
	s, out, err := m.Rest(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, out
}

// While a supply lives on what it stores the device is live and no feed is drawn from.
func TestHoldUp(t *testing.T) {
	m := model(t, guarded())
	s, _ := rest(t, m)
	s = act(t, m, s, Act{Do: FeedOff, Of: "a"}, Act{Do: FeedOff, Of: "b"})
	held, out := step(t, m, s, 0.031)
	if d := out.Devices[0]; !d.Live || d.Out.Feeds[0] != 0 || d.Inside.Power.Parts[0].Watts != 1000 || len(out.Events) != 0 {
		t.Errorf("after 31 ms: %+v, %v", d, out.Events)
	}
	near(t, "what is used", held.Devices[0].Supplies[0].Used, 31./32, 1e-9)
	if _, out = step(t, m, held, 0.01); out.Devices[0].Live || times(out.Events, DeviceDark) != 1 {
		t.Errorf("after 41 ms: %+v, %v", out.Devices[0], out.Events)
	}
	// The feed is back in time, and all is stored again.
	back, out := step(t, m, act(t, m, held, Act{Do: FeedOn, Of: "b"}), 0.001)
	if back.Devices[0].Supplies[1].Used != 0 || back.Devices[0].Supplies[0].Used == 0 || !out.Devices[0].Live {
		t.Errorf("%+v", back.Devices[0].Supplies)
	}
	if s, out := rest2(t, m, s); out.Devices[0].Live || s.Devices[0].Supplies[0].Used != 1 {
		t.Error("it lives on what it stores for ever")
	}
}

// Many devices that are nearly alike do not cut a step into as many: supplies within a millisecond go at one instant.
func TestSuppliesThatAreAlikeGoTogether(t *testing.T) {
	p := guarded()
	d := p.Devices["d"]
	p.Devices = map[string]Device{}
	for i := range 40 {
		d.Loads = watts(1000 + float64(i)/100)
		p.Devices["d"+digits(i)] = d
	}
	m := model(t, p)
	s, _ := rest(t, m)
	_, out := step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 10)
	var at []float64
	for _, e := range out.Events {
		if e.What == SupplyOff {
			at = append(at, e.At)
		}
	}
	first := slices.Min(at)
	slices.Sort(at)
	if at = slices.Compact(at); len(at) > 12 || !(first > 7.6 && first < 7.632) {
		t.Errorf("they go off at %d instants from %v s on", len(at), first)
	}
}
