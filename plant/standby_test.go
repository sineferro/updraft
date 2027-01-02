// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"slices"
	"strings"
	"testing"
)

// switched is backed, with its feed behind a switch to a generator.
func switched() Plant {
	p := backed(0, 0)
	p.Feeds["utility"] = Feed{}
	p.Feeds["gen"] = Feed{Generator: &Generator{Starts: new(12.)}}
	p.Feeds["main"] = Feed{On: "utility", Transfer: &Transfer{Other: "gen", Waits: new(3.), Gap: new(0.5), Returns: new(60.)}}
	return p
}

func TestAUPSBridgesUntilTheGeneratorRuns(t *testing.T) {
	var whole []Event
	for _, h := range []float64{0.3, 1, 60} {
		p := switched()
		p.Step = &h
		m := model(t, p)
		s, out := rest(t, m)
		if st := statusOf(t, m, s, out).Feeds; *st["main"].Transfer != (TransferStatus{On: "utility"}) ||
			*st["gen"].Generator != (GeneratorStatus{}) || st["utility"].Transfer != nil || st["utility"].Generator != nil {
			t.Errorf("at rest %+v, %+v", st["main"].Transfer, st["gen"].Generator)
		}
		s = act(t, m, s, Act{Do: FeedOff, Of: "utility"})
		was := asJSON(t, s)
		events := []Event{}
		var next State
		if next, out = step(t, m, s, 10); asJSON(t, s) != was {
			t.Error("a step changed the state that it was given")
		}
		s = next
		events = append(events, out.Events...)
		near(t, "until it runs", *statusOf(t, m, s, out).Feeds["gen"].Generator.Starts, 5, 1e-5)
		s, out = step(t, m, s, 30)
		events = append(events, out.Events...)
		if st := statusOf(t, m, s, out).Feeds; *st["main"].Transfer != (TransferStatus{On: "gen", Other: true}) ||
			*st["gen"].Generator != (GeneratorStatus{Runs: true}) || !(st["gen"].Watts > 500) || st["utility"].Watts != 0 {
			t.Errorf("on the generator %+v, %+v", st["main"].Transfer, st["gen"])
		}
		_, out = step(t, m, act(t, m, s, Act{Do: FeedOn, Of: "utility"}), 100)
		events = append(events, out.Events...)
		if slices.ContainsFunc(events, func(e Event) bool { return e.What == DeviceDark }) {
			t.Error("the UPS did not bridge it")
		}
		for _, want := range []Event{{0, UPSOnBattery, "ups", 0}, {3, GeneratorStarts, "gen", 0}, {15, GeneratorRuns, "gen", 0},
			{15, TransferOther, "main", 0}, {15.5, UPSOnMains, "ups", 0}, {100, TransferBack, "main", 0},
			{100, GeneratorStops, "gen", 0}} {
			if times(events, want.What) == 0 {
				t.Fatalf("no %s in %v", want.What, events)
			}
			i := slices.IndexFunc(events, func(e Event) bool { return e.What == want.What && e.Of == want.Of })
			near(t, string(want.What), events[i].At, want.At, 1e-5)
		}
		if whole == nil {
			whole = events
		}
		if len(events) != len(whole) {
			t.Errorf("by steps of %v s %v, and else %v", h, events, whole)
		}
	}
}

// In how many calls the time passes makes no difference, with the state in JSON in between.
func TestHowTimeIsCutChangesNothingForAGenerator(t *testing.T) {
	m := model(t, switched())
	from, _ := rest(t, m)
	from = act(t, m, from, Act{Do: FeedOff, Of: "utility"})
	whole, _ := step(t, m, from, 40)
	pieces := from
	for _, seconds := range []float64{2, 11, 2, 7, 18} {
		pieces, _ = step(t, m, pieces, seconds)
	}
	if asJSON(t, pieces) != asJSON(t, whole) || !whole.Feeds.Switches[m.byFeed["main"]].Other {
		t.Errorf("in pieces it ended with %s, and else with %s", asJSON(t, pieces), asJSON(t, whole))
	}
}

// A program that holds the generator caps what comes to it by the switch.
func TestAGeneratorIsHeldByCaps(t *testing.T) {
	p := switched()
	p.Kinds.Capping = map[string]CappingKind{"c": {Delay: new(1.)}}
	p.Capping = map[string]Capping{"hold": {Kind: "c", Feed: "gen", Limit: 400}}
	m := model(t, p)
	if len(m.cappers[0].members) != 1 {
		t.Fatalf("it holds %+v", m.cappers[0].members)
	}
	if unused := m.Unused(); len(unused) != 0 {
		t.Errorf("nothing hangs on %v", unused)
	}
	p = switched()
	p.Feeds["lone"] = Feed{On: "gen"}
	p.Capping = map[string]Capping{"hold": {Kind: "c", Feed: "lone", Limit: 400}}
	p.Kinds.Capping = map[string]CappingKind{"c": {Delay: new(1.)}}
	if _, err := New(p); err == nil {
		t.Error("a program without a device was taken")
	}
}

func TestRefusedOfSwitches(t *testing.T) {
	transfer := func(how func(*Transfer)) func(*Plant) {
		return func(p *Plant) { how(p.Feeds["main"].Transfer) }
	}
	feed := func(name string, how func(*Feed)) func(*Plant) { return func(p *Plant) { change(p.Feeds, name, how) } }
	for _, c := range []struct {
		says string
		how  func(*Plant)
	}{
		{`/feeds/main/transfer/other: there is no feed "x"`, transfer(func(x *Transfer) { x.Other = "x" })},
		{"/feeds/main/transfer/other: it has to name a feed", transfer(func(x *Transfer) { x.Other = "" })},
		{"/feeds/main/transfer: waits, gap, returns", transfer(func(x *Transfer) { x.Waits = nil })},
		{"/feeds/main/transfer: waits, gap, returns", transfer(func(x *Transfer) { x.Gap = new(-1.) })},
		{"/feeds/main/transfer: waits, gap, returns", transfer(func(x *Transfer) { x.Returns = new(1e7) })},
		{"/feeds/main/transfer: the feed has to be on another", feed("main", func(f *Feed) { f.On = "" })},
		{"/feeds/ups/transfer: the feed has to be on another, and no UPS", feed("ups", func(f *Feed) {
			f.Transfer = &Transfer{Other: "utility"}
		})},
		{"/feeds/gen/generator: it hangs on nothing", feed("gen", func(f *Feed) { f.On = "utility" })},
		{"/feeds/gen/generator/starts", feed("gen", func(f *Feed) { f.Generator = &Generator{} })},
		{"/feeds/gen/generator/starts", feed("gen", func(f *Feed) { f.Generator.Starts = new(0.5) })},
		{"feed gen is a generator that no switch calls for", feed("main", func(f *Feed) { f.Transfer = nil })},
		{"the first of the switch feed main hangs on a generator", feed("main", func(f *Feed) {
			f.On, f.Transfer.Other = "gen", "utility"
		})},
	} {
		p := switched()
		c.how(&p)
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
	m := model(t, switched())
	s := m.Start(20)
	s.Feeds.Starts[m.byFeed["gen"]] = 13
	if _, _, err := m.Step(s, nil, 1); err == nil {
		t.Error("a state with a start that is too long was taken")
	}
}
