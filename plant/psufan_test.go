// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"strings"
	"testing"
)

// fanned is a hall whose servers have two supplies on two feeds, each with a fan in it, and two fans of their own.
func fanned(contained string, limits [][2]float64) Plant {
	p := aHall(1, contained, "")
	change(p.Kinds.Devices, "server", func(k *DeviceKind) {
		k.Supplies = map[string]Supply{"psu1": {Cord: 1, Rated: 1500, Limits: limits},
			"psu2": {Cord: 2, Rated: 1500, Limits: limits}}
		k.Fans = map[string]Fan{"fan{1..2}": {Turning: 20}, "inner{1..2}": {Turning: 10, Supply: "psu{}"}}
		part := []string{}
		for name := range k.Parts {
			part = append(part, name)
		}
		k.Air = []Stream{{Flow: 0.1, Stages: []Stage{{Past: []string{"fan{1..2}", "inner{1..2}"}}, {Past: part}}}}
	})
	return p
}

func TestAFanGoesWithItsSupply(t *testing.T) {
	m := model(t, fanned("cold", nil))
	n1 := m.byDevice["r1-1/n1"]
	s, _ := rest(t, m)
	flow := func(acts ...Act) (free, a, b float64, live bool) {
		next := act(t, m, s, acts...)
		next, _ = step(t, m, next, 1)
		next, out := step(t, m, next, 1)
		return *statusOf(t, m, next, out).Devices["r1-1/n1"].Free, out.Devices[n1].Out.Feeds[0], out.Devices[n1].Out.Feeds[1],
			out.Devices[n1].Live
	}
	all, a, b, _ := flow()
	one, a1, b1, live := flow(Act{Do: SupplyFail, Of: "r1-1/n1/psu1"})
	if !(one < all*0.99) || a1 != 0 || !live {
		t.Errorf("with a supply that failed it moves %v of %v m3/s, and draws %v W there", one, all, a1)
	}
	near(t, "what the other supply draws", b1, a+b-10, 0.5)
	dead, _, _, _ := flow(Act{Do: FanOff, Of: "r1-1/n1/inner1"})
	near(t, "the flow with that fan dead alone", dead, one, 1e-12)
	dark, _, _, _ := flow(Act{Do: FeedOff, Of: "a1"})
	near(t, "the flow with its feed dark", dark, one, 1e-12)
	if both, _, _, _ := flow(Act{Do: SupplyFail, Of: "r1-1/n1/psu1"}, Act{Do: FanOff, Of: "r1-1/n1/fan1"}); !(both < one*0.99) {
		t.Errorf("another fan dead beside it leaves %v of %v", both, one)
	}
	if _, a, b, live = flow(Act{Do: SupplyFail, Of: "r1-1/n1"}); live || a != 0 || b != 0 {
		t.Errorf("without a supply it draws %v and %v W", a, b)
	}
	failed := act(t, m, s, Act{Do: SupplyFail, Of: "r1-1/n1/psu1"})
	next, out := step(t, m, failed, 1)
	if st := statusOf(t, m, next, out).Devices["r1-1/n1"].Supplies; !st["psu1"].Failed || st["psu2"].Failed ||
		!(st["psu2"].Load > 0) {
		t.Errorf("%+v, %+v", st["psu1"], st["psu2"])
	}
	if asJSON(t, act(t, m, failed, Act{Do: SupplyMend, Of: "r1-1/n1"})) != asJSON(t, s) {
		t.Error("to mend it does not undo it")
	}
	failed.Devices[n1].Failed = []bool{true}
	if _, _, err := m.Step(failed, nil, 1); err == nil {
		t.Error("a state with one supply too few was taken")
	}
}

// The machines of a contained aisle pull less once a supply of each has failed, so the pressure of a cold aisle rises. A hot
// one, which they blow into, then falls in pressure, as its air is drawn away as before.
func TestFailedSuppliesShowInTheAisle(t *testing.T) {
	for contained, c := range map[string]struct {
		aisle string
		way   float64
	}{"cold": {"c1", 1}, "hot": {"h1", -1}} {
		m := model(t, fanned(contained, nil))
		s, out := rest(t, m)
		before := statusOf(t, m, s, out).Rooms["hall"].Aisles[c.aisle].Pressure
		s, out = rest2(t, m, act(t, m, s, Act{Do: SupplyFail, Of: "r1-{1..10}/n{1..10}/psu1"}))
		if after := statusOf(t, m, s, out).Rooms["hall"].Aisles[c.aisle].Pressure; !(c.way*(after-before) > 0.1) {
			t.Errorf("%s: the pressure was %v Pa, and is %v", contained, before, after)
		}
	}
}

// A limit takes a supply off, and its fan turns on, as it is plugged in.
func TestAFanTurnsInASupplyThatIsOff(t *testing.T) {
	m := model(t, fanned("cold", [][2]float64{{0.9, 5}}))
	s, out := rest(t, m)
	all := *statusOf(t, m, s, out).Devices["r1-1/n1"].Free
	s.Devices = append([]DeviceState{}, s.Devices...)
	d := &s.Devices[m.byDevice["r1-1/n1"]]
	d.Supplies = append([]SupplyState{}, d.Supplies...)
	limit := *d.Supplies[0].Limit
	limit.Off = true
	d.Supplies[0].Limit = &limit
	s, out = step(t, m, s, 1)
	st := statusOf(t, m, s, out).Devices["r1-1/n1"]
	if !st.Supplies["psu1"].Off || math.Abs(*st.Free-all) > 1e-12 {
		t.Errorf("%+v, and it moves %v of %v", st.Supplies["psu1"], *st.Free, all)
	}
}

func TestAFanInNoSupply(t *testing.T) {
	p := fanned("cold", nil)
	change(p.Kinds.Devices, "server", func(k *DeviceKind) { k.Fans["fan{1..2}"] = Fan{Supply: "psu3"} })
	if _, err := New(p); err == nil || !strings.Contains(err.Error(), `fans/fan1/supply: there is no supply "psu3"`) {
		t.Errorf("%v", err)
	}
}
