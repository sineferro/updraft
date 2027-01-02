// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/exchanger"
)

// chain is trays on a loop that a chilled one cools, with two chillers on a feed, each of which can take 60 kW.
func chain() Plant {
	return Plant{
		Kinds: Kinds{Devices: map[string]DeviceKind{"tray": tray()}, Loops: map[string]LoopKind{
			"cdu": {Coolant: "pg25", Volume: 100, Pumps: 1, Pump: Pump{Head: 200, Falls: 100, At: 100}, Passes: 20,
				Exchanger: Exchanger{UA: 20e3, Flow: 100, Water: 100}},
			"chilled": {Coolant: "water", Volume: 1000, Pumps: 1, Pump: Pump{Head: 200, Falls: 100, At: 300},
				Chillers: &Chillers{Number: 2, Watts: 60e3, COP: 4, Restart: new(120.), Ramp: new(0.)}},
		}},
		Feeds:   map[string]Feed{"it": {}, "mech": {}},
		Devices: map[string]Device{"t{1..20}": {Kind: "tray", Feeds: []string{"it"}, Loops: []string{"plates"}}},
		Loops: map[string]Loop{"plates": {Kind: "cdu", Loop: "facility", Set: 25},
			"facility": {Kind: "chilled", Set: 10, ChillerFeeds: []string{"mech", "mech"}}},
	}
}

func TestALoopThatALoopCools(t *testing.T) {
	m := model(t, chain())
	s, out := rest(t, m)
	st := statusOf(t, m, s, out)
	plates, facility := st.Loops["plates"], st.Loops["facility"]
	given := func(out Output) (watts float64) { // by the trays to the coolant
		for _, d := range out.Devices {
			watts += d.Out.Coolant[0].Heat
		}
		return watts
	}
	heat := given(out)
	if !(heat > 39e3 && heat < 40e3) {
		t.Errorf("the trays give %v W to the coolant", heat)
	}
	near(t, "what the plates get rid of", plates.Watts, heat, 1e-2)
	near(t, "what the chillers take", facility.Watts, heat, 1e-2)
	near(t, "the supply of the plates", plates.Supply, 25, 1e-6)
	near(t, "the supply of the facility", facility.Supply, 10, 1e-6)
	near(t, "its return", facility.Return, 10+heat/(facility.Flow*litre*exchanger.Water), 1e-4)
	near(t, "the feed of the chillers", st.Feeds["mech"].Watts, heat/4, 1e-2)
	if len(facility.Chillers) != 2 || !facility.Chillers[0].Runs || plates.Chillers != nil {
		t.Errorf("chillers: %v, %v", facility.Chillers, plates.Chillers)
	}
	near(t, "what the chillers draw", *facility.ChillerWatts, heat/4, 1e-2)

	// All heat that goes into the coolants stays there while nothing takes it out.
	s = act(t, m, s, Act{Do: ChillerOff, Of: "facility"})
	stores := func(s State) float64 {
		a, b := s.Loops[m.byLoop["plates"]].Coolant, s.Loops[m.byLoop["facility"]].Coolant
		return 0.05*exchanger.PG25*(a.Supply+a.Return) + 0.5*exchanger.Water*(b.Supply+b.Return)
	}
	before, in := stores(s), 0.
	for range 2400 {
		s, out = step(t, m, s, 1)
		in += given(out)
	}
	near(t, "the heat of 2400 s", stores(s)-before, in, 1e-6*in)
	if s.Loops[m.byLoop["plates"]].Coolant.Supply < 25.5 {
		t.Errorf("the plates get %v C", s.Loops[m.byLoop["plates"]].Coolant.Supply)
	}
}

// Without power a chiller stops at once, and after its restart it cools again: each at its instant, at any length of step.
func TestAChillerWaitsToStartAgain(t *testing.T) {
	for _, length := range []float64{0.7, 1, 60} {
		p := chain()
		p.Step = &length
		m := model(t, p)
		s, out := rest(t, m)
		if len(out.Events) != 0 {
			t.Errorf("at rest: %v", out.Events)
		}
		s = act(t, m, s, Act{Do: FeedOff, Of: "mech"})
		s, out = step(t, m, s, 10)
		want := []Event{{0, ChillerStopped, "facility/1", 0}, {0, ChillerStopped, "facility/2", 0}}
		if !slices.Equal(out.Events, want) {
			t.Errorf("steps of %v s: %v, want %v", length, out.Events, want)
		}
		near(t, "the feed without them", out.Feeds[m.byFeed["mech"]].Drawn, 0, 0)
		s = act(t, m, s, Act{Do: FeedOn, Of: "mech"}, Act{Do: ChillerOff, Of: "facility/2"})
		s, out = step(t, m, s, 119)
		if n := cools(statusOf(t, m, s, out)); n != 0 || out.Loops[m.byLoop["facility"]].Heat != 0 {
			t.Errorf("steps of %v s: %d cool before their time", length, n)
		}
		both := statusOf(t, m, s, out).Loops["facility"].Chillers
		near(t, "what the first waits for", both[0].Waits, 1, 1e-6)
		if !both[0].Live || both[0].Off || !both[1].Live || !both[1].Off || both[1].Waits != 120 {
			t.Errorf("steps of %v s: %+v", length, both)
		}
		s, out = step(t, m, s, 200)
		if len(out.Events) != 1 || out.Events[0].What != ChillerRuns || out.Events[0].Of != "facility/1" ||
			math.Abs(out.Events[0].At-130) > 1e-6 {
			t.Errorf("steps of %v s: %v, and one of them runs from 130 s", length, out.Events)
		}
		if n := cools(statusOf(t, m, s, out)); n != 1 {
			t.Errorf("%d cool", n)
		}
	}
}

// One chiller of two takes what it can. The rest of the heat warms the water, and there is no rest.
func TestTooFewChillers(t *testing.T) {
	p := chain()
	p.Kinds.Loops["chilled"].Chillers.Watts = 30e3
	m := model(t, p)
	s, out := rest(t, m)
	if both := out.Loops[m.byLoop["facility"]].Heat; !(both > 39e3) {
		t.Errorf("both take %v W", both)
	}
	s = act(t, m, s, Act{Do: ChillerOff, Of: "facility/1"})
	if _, _, err := m.Rest(s, nil); err == nil || !strings.Contains(err.Error(), "the loop facility") {
		t.Errorf("it rests: %v", err)
	}
	_, out = step(t, m, s, 600)
	near(t, "one", out.Loops[m.byLoop["facility"]].Heat, 30e3, 1)
	if s, _ = step(t, m, s, 600); s.Loops[m.byLoop["facility"]].Coolant.Supply < 10.5 {
		t.Errorf("it gives %v C", s.Loops[m.byLoop["facility"]].Coolant.Supply)
	}
	p.Kinds.Loops["chilled"].Chillers.Watts = 15e3
	if _, _, err := model(t, p).Rest(model(t, p).Start(20), nil); err == nil {
		t.Error("two that are too small bring it to rest")
	}
}

// Steps of a minute and of a tenth of a second agree on what happens once the chillers have stopped, and later run again.
func TestAChainInCoarseSteps(t *testing.T) {
	run := func(length float64) (all []float64) {
		p := chain()
		p.Step = &length
		m := model(t, p)
		s, _ := rest(t, m)
		s = act(t, m, s, Act{Do: ChillerOff, Of: "facility"})
		for i := range 10 {
			if i == 5 {
				s = act(t, m, s, Act{Do: ChillerOn, Of: "facility"})
			}
			s, _ = step(t, m, s, 120)
			for _, l := range s.Loops {
				all = append(all, l.Coolant.Supply, l.Coolant.Return)
			}
		}
		return all
	}
	fine, coarse := run(0.1), run(60)
	if warmest := slices.Max(fine); warmest < 28 {
		t.Errorf("it warms to %v C", warmest)
	}
	for i := range fine {
		near(t, "a coolant", coarse[i], fine[i], 0.5)
	}
}

// In how many calls the time passes makes no difference, a state goes through JSON, and one that does not fit is refused.
func TestHowTimeIsCutChangesNothingForAChain(t *testing.T) {
	p := chain()
	p.Probes = map[string]Probe{"p": {Loop: "facility", Side: "supply", Lag: 40}}
	m := model(t, p)
	from, _ := rest(t, m)
	from = act(t, m, from, Act{Do: FeedOff, Of: "mech"})
	was := asJSON(t, from)
	whole, _ := step(t, m, from, 30)
	whole = act(t, m, whole, Act{Do: FeedOn, Of: "mech"})
	middle := whole
	whole, _ = step(t, m, whole, 200)
	pieces := middle
	for _, seconds := range []float64{1, 70, 9, 120} {
		pieces, _ = step(t, m, pieces, seconds)
	}
	if asJSON(t, pieces) != asJSON(t, whole) {
		t.Error("in pieces it ended otherwise")
	}
	if asJSON(t, from) != was {
		t.Error("a step or an act changed the state that it was given")
	}
	i := m.byLoop["facility"]
	for name, spoil := range map[string]func(*State){
		"no chillers":      func(s *State) { s.Loops[i].Chillers = nil },
		"one too few":      func(s *State) { s.Loops[i].Chillers = s.Loops[i].Chillers[1:] },
		"too long a wait":  func(s *State) { s.Loops[i].Chillers[0].Wait = 121 },
		"a wait below 0":   func(s *State) { s.Loops[i].Chillers[0].Wait = -1 },
		"heat below 0":     func(s *State) { s.Loops[i].Chilled = -1 },
		"strange chillers": func(s *State) { s.Loops[1-i].Chillers = make([]ChillerState, 1) },
		"no set point":     func(s *State) { s.Loops[i].Set = math.NaN() },
		"no probes":        func(s *State) { s.Probes = nil },
		"a probe":          func(s *State) { s.Probes[0].Temperature = math.Inf(1) },
	} {
		bad := whole.copied()
		spoil(&bad)
		if _, _, err := m.Step(bad, nil, 1); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
}

func TestRefusedOfChains(t *testing.T) {
	loop := func(name string, how func(*Loop)) func(*Plant) { return func(p *Plant) { change(p.Loops, name, how) } }
	kind := func(name string, how func(*LoopKind)) func(*Plant) {
		return func(p *Plant) { change(p.Kinds.Loops, name, how) }
	}
	chillers := func(how func(*Chillers)) func(*Plant) { return kind("chilled", func(k *LoopKind) { how(k.Chillers) }) }
	for _, c := range []struct {
		says string
		how  func(*Plant)
	}{
		{`/loops/plates/loop: there is no loop "x"`, loop("plates", func(l *Loop) { l.Loop = "x" })},
		{"/loops/plates: it has either a loop that cools it or water", loop("plates", func(l *Loop) { l.Water.Flow = 1 })},
		{"/loops/plates/loop: its kind has to say what it `passes`", kind("cdu", func(k *LoopKind) { k.Passes = 0 })},
		{"/loops/facility: its chillers cool it", loop("facility", func(l *Loop) { l.Water.Flow = 1 })},
		{"/loops/facility: its chillers cool it", loop("facility", func(l *Loop) { l.Loop = "plates" })},
		{"it ends up cooling itself", loop("plates", func(l *Loop) { l.Loop = "plates" })},
		{"/loops/facility: chillerFeeds: one for each of its 2", loop("facility", func(l *Loop) {
			l.ChillerFeeds = []string{"it"}
		})},
		{"/loops/plates: chillerFeeds: one for each of its 0", loop("plates", func(l *Loop) { l.ChillerFeeds = []string{"it"} })},
		{`/loops/facility/chillerFeeds: there is no feed "x"`, loop("facility", func(l *Loop) {
			l.ChillerFeeds = []string{"it", "x"}
		})},
		{"/kinds/loops/chilled: it has either an exchanger or chillers", kind("chilled", func(k *LoopKind) {
			k.Exchanger.UA = 1
		})},
		{"/kinds/loops/chilled: chillers: number: from 1", chillers(func(c *Chillers) { c.Number = 0 })},
		{"/kinds/loops/chilled: chillers: watts, cop: above 0", chillers(func(c *Chillers) { c.Watts = 0 })},
		{"/kinds/loops/chilled: chillers: watts, cop: above 0", chillers(func(c *Chillers) { c.COP = 0 })},
		{"/kinds/loops/chilled: chillers: restart: it has to say", chillers(func(c *Chillers) { c.Restart = nil })},
	} {
		p := chain()
		c.how(&p)
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
	m := model(t, chain())
	s := m.Start(20)
	for _, c := range []struct {
		act  Act
		says string
	}{
		{Act{WaterFlow, "facility", new(1.)}, "has no water of a facility"},
		{Act{WaterTemperature, "plates", new(1.)}, "has no water of a facility"},
		{Act{ChillerOff, "plates", nil}, "the loop plates has no chillers"},
		{Act{ChillerOff, "facility/3", nil}, "the chillers of facility are 1 to 2"},
		{Act{ChillerOff, "x", nil}, `there is no loop "x"`},
	} {
		if _, err := m.Act(s, c.act); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
	if unused := m.Unused(); len(unused) != 0 {
		t.Errorf("nothing hangs on %v", unused)
	}
}

func cools(st Status) (n int) {
	for _, c := range st.Loops["facility"].Chillers {
		if c.Runs {
			n++
		}
	}
	return n
}
