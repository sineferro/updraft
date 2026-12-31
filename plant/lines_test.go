// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// phased is a PDU of 120 V whose banks are between two lines each, on a breaker of its own, and one of a single line.
func phased() Plant {
	return Plant{
		Kinds: Kinds{Devices: map[string]DeviceKind{"one": plain(1)}, Breakers: map[string]BreakerKind{"b": {Points: curve}},
			PDUs: map[string]PDUKind{"delta": {Volts: 120, Breaker: "b", Rating: 9000, Banks: []Bank{
				{Line: "L1-L2", Outlets: 2}, {Line: "L2-L3", Outlets: 2}, {Line: "L3-L1", Outlets: 2}}},
				"small": {Volts: 230, Outlets: 2}}},
		Feeds:   map[string]Feed{"row": {}},
		PDUs:    map[string]PDU{"a": {Kind: "delta", On: "row"}, "s": {Kind: "small", On: "row", Line: "L2"}},
		Devices: map[string]Device{},
	}
}

func TestLinesInTheStatus(t *testing.T) {
	p := phased()
	for outlet, w := range map[string]float64{"a/1": 1200, "a/3": 600, "a/5": 600, "s/1": 460} {
		p.Devices["on-"+strings.ReplaceAll(outlet, "/", "-")] = Device{Kind: "one", Feeds: []string{outlet}, Loads: watts(w)}
	}
	m := model(t, p)
	s, out := step(t, m, m.Start(20), 1)
	st := statusOf(t, m, s, out)
	inlet, bank, outlet := st.Feeds["a"], st.PDUs["a"].Banks[0], st.PDUs["a"].Outlets[0]
	near(t, "volts to neutral", *inlet.Volts, 120, 0)
	near(t, "volts between lines", *inlet.VoltsBetween, 207.846, 1e-3)
	near(t, "volts of a bank", *bank.Volts, 207.846, 1e-3)
	near(t, "volts of an outlet", *outlet.Volts, 207.846, 1e-3)
	near(t, "amperes of a bank", *bank.Amps, 5.7735, 1e-4)
	near(t, "amperes of an outlet", *outlet.Amps, 5.7735, 1e-4)
	// By hand: a bank's 10 A / sqrt(3) and one of half that, 60 degrees apart as they leave L1 and L2: 5.7735 and 2.8868 give
	// 7.6376. L3 has two of 2.8868, which give 5.
	for i, want := range []float64{7.6376, 7.6376, 5} {
		one := inlet.Three[i]
		near(t, "amperes of "+one.Line, *one.Amps, want, 1e-4)
		near(t, "the load of "+one.Line, one.Load, want*120/3000, 1e-5)
	}
	near(t, "the watts of L3", inlet.Three[2].Watts, 600, 1e-9)
	near(t, "the load of the breaker", inlet.Breaker.Load, 0.305505, 1e-6)
	if inlet.Line != "" || inlet.Three[0].Line != "L1" || inlet.Breaker.Warms != nil || bank.Line != "L1-L2" ||
		outlet.Line != "L1-L2" || bank.Three != nil || inlet.Amps != nil {
		t.Errorf("%+v, %+v, %+v", inlet, bank, outlet)
	}
	small := st.PDUs["s"].Outlets[0]
	near(t, "volts of a PDU of one line", *small.Volts, 230, 0)
	near(t, "its amperes", *small.Amps, 2, 1e-12)
	row := st.Feeds["row"]
	near(t, "the watts of L2 in the row", row.Three[1].Watts, 1360, 1e-9)
	if small.Line != "L2" || row.Volts != nil || row.Three[0].Amps != nil || row.Three[0].Load != 0 {
		t.Errorf("%+v, %+v", small, row)
	}

	s, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 1)
	if st = statusOf(t, m, s, out); *st.Feeds["a"].Volts != 0 || *st.PDUs["a"].Outlets[0].Volts != 0 ||
		*st.Feeds["a"].Three[0].Amps != 0 || *st.PDUs["a"].Outlets[0].Amps != 0 {
		t.Errorf("without power %+v", st.Feeds["a"])
	}
}

// All on one pair is 6000 W of 9000, and yet too much for two poles: sqrt(3) x 6000 / 9000 = 1.155.
func TestOneLineOpensABreaker(t *testing.T) {
	p := phased()
	p.Devices["n{1..2}"] = Device{Kind: "one", Feeds: []string{"a/{}"}, Loads: watts(3000)}
	m := model(t, p)
	s, out := step(t, m, m.Start(20), 1)
	load := statusOf(t, m, s, out).Feeds["a"].Breaker
	near(t, "the load", load.Load, 2/math.Sqrt(3), 1e-9)
	_, out = step(t, m, s, 2000)
	near(t, "when it opens", when(out.Events, BreakerOpened, "a"), 1+*load.OpensEarly, 1e-3)

	p.PDUs["a"] = PDU{Kind: "delta", On: "row"}
	p.Devices["n{1..2}"] = Device{Kind: "one", Feeds: []string{"a"}, Loads: watts(3000)} // on two banks
	m = model(t, p)
	_, out = step(t, m, m.Start(20), 2000)
	if times(out.Events, BreakerOpened) != 0 {
		t.Errorf("on two banks: %v", out.Events)
	}
}

func TestTheLineGoesByTheSwitch(t *testing.T) {
	p := phased()
	p.Feeds["x"], p.Feeds["y"] = Feed{On: "row", Line: "L1"}, Feed{On: "row", Line: "L3"}
	p.Feeds["both"] = Feed{On: "x", Transfer: &Transfer{Other: "y", Waits: new(0.), Gap: new(0.), Returns: new(5.)}}
	p.Devices["n"] = Device{Kind: "one", Feeds: []string{"both"}, Loads: watts(900)}
	m := model(t, p)
	s, out := step(t, m, m.Start(20), 1)
	if got := statusOf(t, m, s, out).Feeds["both"].Line; got != "L1" {
		t.Errorf("it is on %q", got)
	}
	s, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "x"}), 2)
	st := statusOf(t, m, s, out).Feeds
	near(t, "L3 of the row", st["row"].Three[2].Watts, 900, 1e-9)
	if st["both"].Line != "L3" {
		t.Errorf("turned, it is on %q", st["both"].Line)
	}
}

func TestRefusedLines(t *testing.T) {
	for says, how := range map[string]func(*Plant){
		`/feeds/row/line: there is no line "L2-L1", but L1, L2`: func(p *Plant) { p.Feeds["row"] = Feed{Line: "L2-L1"} },
		`/pdus/s/line: there is no line "L4"`:                   func(p *Plant) { p.PDUs["s"] = PDU{Kind: "small", Line: "L4"} },
		"a/bank1 names a line, and what it hangs on":            func(p *Plant) { p.PDUs["a"] = PDU{Kind: "delta", Line: "L1"} },
		"/pdus/s: its kind has volts, so it has to name":        func(p *Plant) { p.PDUs["s"] = PDU{Kind: "small", On: "row"} },
		"/kinds/pdus/small: volts": func(p *Plant) {
			change(p.Kinds.PDUs, "small", func(k *PDUKind) { k.Volts = -1 })
		},
	} {
		p := phased()
		how(&p)
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%v, want %s", err, says)
		}
	}
}

// The pole that got hot is not the one that has the load now, which opens the breaker from cold.
func TestAnotherLineOpensABreaker(t *testing.T) {
	p := phased()
	p.PDUs = nil
	p.Feeds = map[string]Feed{"row": {Breaker: "b", Rating: 9000}, "x": {On: "row", Line: "L1"}, "y": {On: "row", Line: "L3"}}
	p.Devices["n"] = Device{Kind: "one", Feeds: []string{"x"}, Loads: watts(4200)}
	p.Devices["m"] = Device{Kind: "one", Feeds: []string{"y"}, Loads: watts(4200)}
	m := model(t, p)
	s, _ := step(t, m, act(t, m, m.Start(20), Act{Do: FeedOff, Of: "y"}), 60)
	s, out := step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "x"}, Act{Do: FeedOn, Of: "y"}), 1)
	st := statusOf(t, m, s, out)
	_, out = step(t, m, s, 1000)
	near(t, "when it opens", when(out.Events, BreakerOpened, "row"), st.Seconds+*st.Feeds["row"].Breaker.OpensEarly, 1e-3)
}

// A cap holds the watts of all lines together. A line opens the breaker below it, also in a state that was written and read.
func TestACapDoesNotHoldALine(t *testing.T) {
	p := phased()
	p.Devices["n{1..2}"] = Device{Kind: "one", Feeds: []string{"a/{}"}, Loads: watts(3000)}
	p.Kinds.Capping = map[string]CappingKind{"quick": {Delay: new(0.)}}
	p.Capping = map[string]Capping{"c": {Kind: "quick", Feed: "a"}}
	m := model(t, p)
	s, _ := step(t, m, m.Start(20), 60)
	var read State
	if err := json.Unmarshal([]byte(asJSON(t, s)), &read); err != nil {
		t.Fatal(err)
	}
	want, first := step(t, m, s, 2000)
	got, again := step(t, m, read, 2000)
	if asJSON(t, got) != asJSON(t, want) || when(first.Events, BreakerOpened, "a") != when(again.Events, BreakerOpened, "a") {
		t.Error("a state that was read goes on otherwise")
	}
	if times(first.Events, BreakerOpened) != 1 || times(first.Events, CappingCaps) != 0 {
		t.Errorf("%v", first.Events)
	}
	read.Feeds.Poles = nil
	if _, _, err := m.Step(read, nil, 1); err == nil {
		t.Error("a state without its poles was taken")
	}
}

// A PDU of one line has the volts to neutral, whichever it is, and one between two has those between them.
func TestAmperesByLine(t *testing.T) {
	for line, volts := range map[string]float64{"L1": 230, "L2": 230, "L3": 230, "L1-L2": 398.3717, "L2-L3": 398.3717,
		"L3-L1": 398.3717} {
		p := phased()
		p.PDUs["s"] = PDU{Kind: "small", On: "row", Line: line}
		p.Devices["n"] = Device{Kind: "one", Feeds: []string{"s"}, Loads: watts(2300)}
		m := model(t, p)
		s, out := step(t, m, m.Start(20), 1)
		is := statusOf(t, m, s, out).Feeds["s"]
		near(t, line+": volts", *is.Volts, volts, 1e-4)
		near(t, line+": amperes", *is.Amps, 2300/volts, 1e-4)
	}
}
