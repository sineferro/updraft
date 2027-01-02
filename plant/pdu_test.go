// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

// strips is a rack of six devices of 1000 W, each on a PDU A and a PDU B with two banks of four outlets.
func strips() Plant {
	bank := Bank{Breaker: "b", Rating: 2000, Outlets: 4}
	return Plant{
		Kinds: Kinds{Devices: map[string]DeviceKind{"two": plain(2)}, Breakers: map[string]BreakerKind{"b": {Points: curve}},
			PDUs: map[string]PDUKind{"strip": {Breaker: "b", Rating: 8000, Banks: []Bank{bank, bank}}, "plain": {Outlets: 3}}},
		Feeds: map[string]Feed{"row-{1..2}": {}},
		PDUs:  map[string]PDU{"r{1..2}-a": {Kind: "strip", On: "row-1"}, "r{1..2}-b": {Kind: "strip", On: "row-2"}},
		Racks: map[string]Rack{"r{1..2}": {Room: "hall", Devices: map[string]Device{
			"n{1..6}": {Kind: "two", Feeds: []string{"r{}-a", "r{}-b"}, Loads: watts(1000)}}}},
		Rooms:  map[string]Room{"hall": {Volume: 100}},
		Probes: map[string]Probe{"p{1..2}": {Rack: "r{}", Side: "front", Feed: "r{}-a"}},
	}
}

func TestAPDUGivesItsOutlets(t *testing.T) {
	p := strips()
	p.Racks["r{1..2}"].Devices["pinned"] = Device{Kind: "two", Feeds: []string{"r{}-a/1", "r{}-b/8"}, Loads: watts(200)}
	m := model(t, p)
	s := m.Start(20)
	s, out := step(t, m, s, 1)
	st := statusOf(t, m, s, out)
	of := func(pdu string) (all []string) {
		for _, o := range st.PDUs[pdu].Outlets {
			all = append(all, strings.TrimPrefix(o.Of, "r2/"))
		}
		return all
	}
	// The one that names its outlet has it, though it comes last. The others go to the bank with the most free ones.
	if got, want := fmt.Sprint(of("r2-a")), "[pinned n2 n4 n6 n1 n3 n5 ]"; got != want {
		t.Errorf("A has %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(of("r2-b")), "[n1 n2 n4 n6 n3 n5  pinned]"; got != want {
		t.Errorf("B has %s, want %s", got, want)
	}
	a := st.PDUs["r2-a"]
	near(t, "an outlet", a.Outlets[1].Watts, 500, 1e-9)
	near(t, "the first bank", a.Banks[0].Watts, 1600, 1e-9)
	near(t, "its load", a.Banks[0].Breaker.Load, 0.8, 1e-12)
	near(t, "all of it", st.Feeds["r2-a"].Watts, 3100, 1e-9)
	near(t, "what it hangs on", st.Feeds["row-1"].Watts, 6200, 1e-9)
	if a.Outlets[3].Bank != 1 || a.Outlets[4].Bank != 2 || !slices.Equal(a.Probes, []string{"p2"}) || len(st.PDUs) != 4 {
		t.Errorf("%+v", a)
	}
	if got := m.Unused(); len(got) != 0 {
		t.Errorf("unused: %v", got)
	}

	// An outlet that is off is not one without power, and a dead PDU takes its probe along.
	s = act(t, m, s, Act{Do: FeedOff, Of: "r2-a/{1..2}"}, Act{Do: FeedOff, Of: "r1-a"})
	s, out = step(t, m, s, 1)
	st = statusOf(t, m, s, out)
	near(t, "the bank without two", st.PDUs["r2-a"].Banks[0].Watts, 1000, 1e-9)
	near(t, "the other side of n2", st.PDUs["r2-b"].Outlets[1].Watts, 1000, 1e-9)
	off, dead := st.PDUs["r2-a"].Outlets[0], st.PDUs["r1-a"].Outlets[0]
	if off.On || off.Live || !dead.On || dead.Live || dead.Watts != 0 || st.Probes["p1"].Temperature != nil ||
		st.Probes["p2"].Temperature == nil {
		t.Errorf("off %+v, dead %+v", off, dead)
	}
	// All of r1 is on its B: the first bank, with four, goes to 2.0 of its rating and opens for itself. The other is at 1.1.
	_, out = step(t, m, s, 60)
	if opened := when(out.Events, BreakerOpened, "r1-b/bank1"); times(out.Events, BreakerOpened) != 1 || !(opened > 10 &&
		opened < 40) || when(out.Events, DeviceDark, "r1/n6") != opened || times(out.Events, DeviceDark) != 4 {
		t.Errorf("%v", out.Events)
	}
}

func TestRefusedOfPDUs(t *testing.T) {
	kind := func(how func(*PDUKind)) func(*Plant) { return func(p *Plant) { change(p.Kinds.PDUs, "strip", how) } }
	device := func(feeds ...string) func(*Plant) {
		return func(p *Plant) {
			p.Racks["r{1..2}"].Devices["x{1..2}"] = Device{Kind: "two", Feeds: feeds, Loads: watts(1)}
		}
	}
	for _, c := range []struct {
		says string
		how  func(*Plant)
	}{
		{"/kinds/pdus/strip: it has either outlets or banks", kind(func(k *PDUKind) { k.Outlets = 3 })},
		{"/kinds/pdus/strip: it has either outlets or banks", kind(func(k *PDUKind) { k.Banks = nil })},
		{"/kinds/pdus/strip: banks/0/outlets", kind(func(k *PDUKind) { k.Banks = []Bank{{}} })},
		{"/kinds/pdus/strip: banks/0/rating: a breaker", kind(func(k *PDUKind) { k.Banks = []Bank{{Breaker: "b", Outlets: 1}} })},
		{"/kinds/pdus/strip: rating: it is that of a breaker", kind(func(k *PDUKind) { k.Breaker = "" })},
		{"/kinds/pdus/strip: it has more than 1000", kind(func(k *PDUKind) { k.Banks = []Bank{{Outlets: 1001}} })},
		{"/pdus: with their outlets there are more than", func(p *Plant) {
			p.Kinds.PDUs["strip"] = PDUKind{Outlets: 1000}
			p.PDUs = map[string]PDU{"r{1..1000}-a": {Kind: "strip"}}
		}},
		{`/pdus/r{1..2}-a/kind: there is no kind of PDU "x"`, func(p *Plant) { p.PDUs["r{1..2}-a"] = PDU{Kind: "x"} }},
		{`/pdus/r1-a/on: there is no feed "x"`, func(p *Plant) { p.PDUs["r{1..2}-a"] = PDU{Kind: "strip", On: "x"} }},
		{"/pdus/row-1: there is a feed row-1 as well", func(p *Plant) { p.PDUs["row-1"] = PDU{Kind: "strip"} }},
		{"r1/x1 is plugged into r1-a/1 already", device("r{}-a/1", "r{}-b")},
		{"r1-a/bank1 is no outlet: it has to name one, as r1-a/1", device("r{}-a/bank1", "r{}-b")},
		{`there is no feed "r1-a/9"`, device("r{}-a/9", "r{}-b")},
		{"/pdus/r1-a: it has no outlet left for r1/y3", func(p *Plant) {
			p.Racks["r{1..2}"].Devices["y{1..3}"] = Device{Kind: "two", Feeds: []string{"r{}-a", "row-2"}, Loads: watts(1)}
		}},
		{"/probes/p{1..2}/feed: r1-a/3 is an outlet or a bank, and a probe is plugged into the PDU itself", func(p *Plant) {
			change(p.Probes, "p{1..2}", func(p *Probe) { p.Feed = "r{}-a/3" })
		}},
		{"/pdus/more: r1-a is no outlet: it has to name one", func(p *Plant) {
			p.PDUs["more"] = PDU{Kind: "plain", On: "r1-a"}
		}},
		{"/pdus/more2: more1 is plugged into r1-a/1 already", func(p *Plant) {
			p.PDUs["more{1..2}"] = PDU{Kind: "plain", On: "r1-a/1"}
		}},
		{"r1-a is no outlet: it has to name one", func(p *Plant) { p.Feeds["strip"] = Feed{On: "r1-a"} }},
	} {
		p := strips()
		c.how(&p)
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
}

// A CDU is a loop whose pumps hang on one feed, and that on two others by a switch within it.
func TestACDU(t *testing.T) {
	p := chain()
	k := p.Kinds.Loops["cdu"]
	k.Pumps = 2
	p.Kinds.Loops["cdu"] = k
	p.Feeds["cdu"] = Feed{On: "it", Transfer: &Transfer{Other: "mech", Waits: new(0.), Gap: new(0.), Returns: new(5.)}}
	p.Loops["plates"] = Loop{Kind: "cdu", Loop: "facility", Set: 25, Feeds: []string{"cdu", "cdu"}, Running: new(1)}
	p.Probes = map[string]Probe{"cdu-out": {Loop: "plates", Side: "supply", Feed: "cdu"}}
	m := model(t, p)
	s, out := rest(t, m)
	st := statusOf(t, m, s, out).Loops
	plates, facility := st["plates"], st["facility"]
	if !slices.Equal(plates.Pumps, []PumpStatus{{Runs: true, Live: true}, {Live: true}}) ||
		!slices.Equal(plates.Probes, []string{"cdu-out"}) || plates.Set != 25 || facility.Far != nil || facility.Probes != nil {
		t.Errorf("%+v, %+v", plates, facility)
	}
	near(t, "the water that comes", plates.Far.Supply, facility.Supply, 1e-9)
	near(t, "its flow", plates.Far.Flow, facility.Flow, 1e-9)
	near(t, "its return is that of the other loop", *plates.Far.Return, facility.Return, 1e-6)
	// A pump that fails is taken over from. Without power neither runs, and the sensor is dark.
	next, out := step(t, m, act(t, m, s, Act{Do: PumpOff, Of: "plates/1"}), 1)
	if got := statusOf(t, m, next, out).Loops["plates"].Pumps; !slices.Equal(got,
		[]PumpStatus{{Live: true, Off: true}, {Runs: true, Live: true}}) {
		t.Errorf("%+v", got)
	}
	next, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "it"}), 2)
	if got := statusOf(t, m, next, out); !got.Loops["plates"].Pumps[0].Runs || got.Feeds["cdu"].Transfer.On != "mech" {
		t.Errorf("on its other cord %+v", got.Loops["plates"].Pumps)
	}
	next, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "cdu"}), 2)
	if got := statusOf(t, m, next, out); got.Loops["plates"].Pumps[0] != (PumpStatus{}) ||
		got.Probes["cdu-out"].Temperature != nil || got.Loops["plates"].Flow != 0 {
		t.Errorf("without power %+v", got.Loops["plates"])
	}
	next, _ = step(t, m, act(t, m, s, Act{Do: LoopSet, Of: "plates", To: new(30.)}), 1200)
	near(t, "the supply once it is set otherwise", next.Loops[m.byLoop["plates"]].Coolant.Supply, 30, 0.1)
	if _, err := m.Act(s, Act{Do: LoopSet, Of: "plates", To: new(101.)}); err == nil {
		t.Error("101 C was taken")
	}
}

// A PDU on another has an outlet of it, which no cord gets.
func TestAPDUOnAPDU(t *testing.T) {
	p := strips()
	p.PDUs["more"] = PDU{Kind: "plain", On: "r1-a/1"}
	m := model(t, p)
	s, out := step(t, m, m.Start(20), 1)
	if o := statusOf(t, m, s, out).PDUs["r1-a"].Outlets; o[0].Of != "more" || o[1].Of == "" {
		t.Errorf("%+v", o)
	}
}

// Pumps that stand in a device have no cords of their own, so they share its outlets, and no others.
func TestPumpsShareTheOutletOfTheirDevice(t *testing.T) {
	with := func(feeds, from []string) Plant {
		p := strips()
		p.Kinds.Loops = aHall(1, "", "passive").Kinds.Loops
		p.Kinds.Devices["tray"] = tray()
		p.Devices = map[string]Device{"t-{1..2}": {Kind: "tray", Room: "hall", Feeds: []string{"row-1"},
			Loops: []string{"pumps-{}"}}}
		p.Racks["r{1..2}"].Devices["pinned"] = Device{Kind: "two", Feeds: []string{"r{}-a/1", "r{}-b/8"}, Loads: watts(200)}
		p.Loops = map[string]Loop{"pumps-{1..2}": {Kind: "cdu", Water: Water{Temperature: 12, Flow: 600}, Set: 18, Feeds: feeds,
			From: from}}
		return p
	}
	for name, feeds := range map[string][]string{"by turns": {"r1-a/1", "r1-b/8"}, "both on one cord": {"r1-a/1", "r1-a/1"}} {
		m := model(t, with(feeds, []string{"r1/pinned"}))
		s, _ := step(t, m, m.Start(20), 1) // at whose end the pumps run
		s, out := step(t, m, s, 1)
		o := statusOf(t, m, s, out).PDUs["r1-a"].Outlets[0]
		// Half of 200 W, and the pumps of two loops, of 2000 W each.
		if want := 100 + 4000*float64(strings.Count(strings.Join(feeds, " "), "r1-a/1")); o.Of != "r1/pinned" ||
			math.Abs(o.Watts-want) > 1 {
			t.Errorf("%s: %s is plugged in there, and it gives %v W for %v", name, o.Of, o.Watts, want)
		}
	}
	for says, p := range map[string]Plant{
		"is plugged into r1-a/1 already":        with([]string{"r1-a/1", "r1-b/8"}, []string{"r2/pinned"}),
		`/from: there is no device "r1/nobody"`: with([]string{"r1-a/1", "r1-b/8"}, []string{"r1/nobody", "r1/pinned"}),
	} {
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want %q, got %v", says, err)
		}
	}
}

func TestWhatIsBehindAFeed(t *testing.T) {
	m := model(t, strips())
	for _, c := range []struct {
		feed, of string
		want     bool
	}{
		{"r1-a/5", "r1-a/5", true}, {"r1-a/5", "r1-a/bank2", true}, {"r1-a/5", "r1-a", true}, {"r1-a/5", "row-1", true},
		{"r1-a/5", "r1-a/bank1", false}, {"r1-a/5", "r1-a/6", false}, {"r1-a/bank2", "r1-a/5", false}, {"none", "r1-a", false},
	} {
		if got := m.Behind(c.feed, c.of); got != c.want {
			t.Errorf("%s behind %s: %v", c.feed, c.of, got)
		}
	}
}
