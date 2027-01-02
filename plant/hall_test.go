// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"cmp"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/room"
)

// beside reaches pods in this process. All that crosses goes through JSON, as between two.
type beside struct {
	t    testing.TB
	pods []*PodRun
	lost []bool
}

func through[V any](t testing.TB, v V) (read V) {
	t.Helper()
	if err := json.Unmarshal([]byte(asJSON(t, v)), &read); err != nil {
		t.Fatal(err)
	}
	return read
}

func toAll[A, B any](f *beside, given []*A, do func(*PodRun, A) (B, error)) ([]*B, error) {
	all := make([]*B, len(given))
	for i, one := range given {
		if one == nil || f.lost[i] {
			continue
		}
		b, err := do(f.pods[i], through(f.t, *one))
		if err != nil {
			return nil, err
		}
		all[i] = new(through(f.t, b))
	}
	return all, nil
}

func (f *beside) Begin(all []*Begin) ([]*Report, error)   { return toAll(f, all, (*PodRun).Begin) }
func (f *beside) Reply(all []*room.Reply) ([]*Air, error) { return toAll(f, all, (*PodRun).Reply) }
func (f *beside) Lose(pod int)                            { f.lost[pod] = true }
func (f *beside) End(all []*room.Reply) ([]*Done, error)  { return toAll(f, all, (*PodRun).End) }

// apart is a plant in parts.
type apart struct {
	sp   *Split
	hall *Hall
	far  *beside
}

func split(t testing.TB, m *Model) apart {
	t.Helper()
	sp, err := m.Split()
	if err != nil {
		t.Fatal(err)
	}
	a := apart{sp: sp, far: &beside{t: t, lost: make([]bool, len(m.pods))}}
	for _, name := range m.Pods() {
		p, err := sp.Pod(name)
		if err != nil {
			t.Fatal(err)
		}
		a.far.pods = append(a.far.pods, p)
	}
	a.hall = sp.Hall(a.far)
	return a
}

func (a apart) become(t testing.TB, s State, out Output) {
	t.Helper()
	parts, err := a.hall.Start(s, out)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range a.far.pods {
		if err := p.Become(through(t, parts[i])); err != nil {
			t.Fatal(err)
		}
	}
}

func (a apart) parts(t testing.TB) (all []*PodPart) {
	for _, p := range a.far.pods {
		all = append(all, new(through(t, p.Part())))
	}
	return all
}

// step steps the plant, and gives all of it.
func (a apart) step(t testing.TB, s State, told Told, seconds float64) (State, Output) {
	t.Helper()
	s, out, err := a.hall.Step(s, told, seconds)
	if err == nil {
		s, out, err = a.hall.Collect(s, out, a.parts(t))
	}
	if err != nil {
		t.Fatal(err)
	}
	return s, out
}

// inPods has each row of a hall be a pod.
func inPods(p Plant, rows int) Plant {
	n := digits(rows)
	p.Pods = map[string]Pod{"p{1.." + n + "}": {Aisle: "hall/c{}", Of: []string{"r{}-{1..10}"}}}
	return p
}

// timed is an act at its second.
type timed struct {
	at int
	Act
}

// follow gives the acts of a second by what goes on.
type follow func(s State, out Output) []Act

// apartFrom is how far a plant in parts is from the whole one: K of an inlet at one instant, and s of an event.
type apartFrom struct {
	inlet, event float64
	events       int
	missed       []Event
	kinds        []What  // of the events of the whole plant
	moved        float64 // K that an inlet has gone in the whole plant
}

// compare runs a plant whole and in parts from one rest, by steps of a second, and shows both after each.
func compare(t *testing.T, p Plant, seconds int, first []Act, acts []timed, by follow,
	show ...func(m *Model, w, s State, outW, out Output),
) (d apartFrom) {
	t.Helper()
	m := model(t, p)
	s, _ := rest(t, m)
	s, out, err := m.Rest(act(t, m, s, first...), nil)
	if err != nil {
		t.Fatal(err)
	}
	began := out
	a := split(t, m)
	a.become(t, s, out)
	w, outW := s, out
	var events, eventsW []Event
	for at := range seconds {
		do := func(s State, out Output) (all []Act) {
			for _, one := range acts {
				if one.at == at {
					all = append(all, one.Act)
				}
			}
			if by != nil {
				all = append(all, by(s, out)...)
			}
			return all
		}
		if all := do(w, outW); len(all) > 0 {
			w = act(t, m, w, all...)
		}
		if all := do(s, out); len(all) > 0 {
			s = act(t, m, s, all...)
			a.hall.Tell(all...)
		}
		w, outW = step(t, m, w, 1)
		s, out = a.step(t, s, nil, 1)
		for _, each := range show {
			each(m, w, s, outW, out)
		}
		events, eventsW = append(events, out.Events...), append(eventsW, outW.Events...)
		for i := range out.Devices {
			now, got := outW.Devices[i].Inlet, out.Devices[i].Inlet
			d.inlet = max(d.inlet, math.Abs(got-now))
			d.moved = max(d.moved, math.Abs(now-began.Devices[i].Inlet))
		}
	}
	d.events = len(eventsW)
	for _, e := range eventsW {
		if !slices.Contains(d.kinds, e.What) {
			d.kinds = append(d.kinds, e.What)
		}
	}
	d.event, d.missed = pair(eventsW, events)
	return d
}

// pair finds for each event of one run the same of the other, and returns how far they are apart at most, and those without
// one.
func pair(a, b []Event) (most float64, missed []Event) {
	order := func(x, y Event) int {
		return cmp.Or(strings.Compare(string(x.What), string(y.What)), strings.Compare(x.Of, y.Of), cmp.Compare(x.At, y.At))
	}
	slices.SortFunc(a, order)
	slices.SortFunc(b, order)
	for len(a) > 0 || len(b) > 0 {
		switch {
		case len(b) == 0 || len(a) > 0 && (a[0].What != b[0].What || a[0].Of != b[0].Of) && order(a[0], b[0]) < 0:
			missed, a = append(missed, a[0]), a[1:]
		case len(a) == 0 || a[0].What != b[0].What || a[0].Of != b[0].Of:
			missed, b = append(missed, b[0]), b[1:]
		default:
			most = max(most, math.Abs(a[0].At-b[0].At))
			a, b = a[1:], b[1:]
		}
	}
	return most, missed
}

// aSite has all in it that crosses between a hall and its pods: doors and trays on a loop, feeds with breakers that lines and
// programs hang on, a UPS, jobs across pods, and supplies with limits.
func aSite(rows int) Plant {
	p := inPods(aHall(rows, "cold", "passive"), rows)
	pods := p.Pods["p{1.."+digits(rows)+"}"]
	pods.Of = append(pods.Of, "t{}-1", "t{}-2")
	p.Pods = map[string]Pod{"p{1.." + digits(rows) + "}": pods}
	p.Devices = map[string]Device{"box": {Kind: "server", Room: "hall", Feeds: []string{"a1", "b1"}}}
	for n := 1; n <= rows; n++ {
		p.Devices["t"+digits(n)+"-{1..2}"] = Device{Kind: "tray", Room: "hall", Feeds: []string{"a" + digits(n)},
			Loops: []string{"cdu"}}
	}
	return p
}

func TestInPartsAsWhole(t *testing.T) {
	notInBrowser(t)
	to := func(x float64) *float64 { return &x }
	light := []Act{{Do: Load, Of: "r{1..3}-{1..10}/n{1..10}", To: to(0)},
		{Do: FanSpeed, Of: "r{1..3}-{1..10}/n{1..10}", To: to(0.5)}}
	hot := func(m *Model) follow { // fans of the servers go by their inlet
		return func(s State, out Output) (all []Act) {
			for i := range m.devices {
				if d := &m.devices[i]; d.rack != none {
					speed := min(max(0.5+(out.Devices[i].Sensor-20)/10, 0.5), 1)
					all = append(all, Act{Do: FanSpeed, Of: d.name, To: &speed})
				}
			}
			return all
		}
	}
	for _, c := range []struct {
		name    string
		plant   func() Plant
		seconds int
		first   []Act
		acts    []timed
		follow  func(*Model) follow
		event   What // that has to come
	}{
		{name: "an air handler is lost", plant: func() Plant { return aSite(3) }, seconds: 180,
			acts: []timed{{5, Act{Do: AirHandlerOff, Of: "hall/crah1"}}}},
		{name: "the pumps are lost", plant: func() Plant { return aSite(3) }, seconds: 120,
			acts: []timed{{5, Act{Do: PumpOff, Of: "cdu"}}}},
		{name: "a feed is lost", plant: func() Plant { return aSite(3) }, seconds: 240,
			acts: []timed{{5, Act{Do: FeedOff, Of: "1-main"}}}, event: BreakerOpened},
		{name: "one pod alone", plant: func() Plant { return aSite(1) }, seconds: 120,
			acts: []timed{{5, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: to(0.7)}}}},
		{name: "an aisle is opened and shut", plant: func() Plant { return aSite(3) }, seconds: 120,
			acts: []timed{{5, Act{Do: AisleOpen, Of: "hall/c1"}}, {60, Act{Do: AisleShut, Of: "hall/c1"}}}},
		{name: "no raised floor", plant: func() Plant {
			p := aSite(3)
			change(p.Rooms, "hall", func(r *Room) { r.Floor = nil })
			return p
		}, seconds: 180, acts: []timed{{5, Act{Do: AirHandlerOff, Of: "hall/crah{1..2}"}}}},
		{name: "fans follow the heat", plant: func() Plant { return aSite(3) }, seconds: 180, first: light[1:],
			acts: []timed{{5, Act{Do: AirHandlerOff, Of: "hall/crah{1..2}"}}}, follow: hot},
		{name: "jobs start at once", plant: func() Plant {
			p := aSite(3)
			p.Jobs = map[string]Job{"train": {Of: []string{"r{1..3}-{1..10}/n{1..10}"}, High: 1, Low: 0.1, Period: 7.3}}
			p.Feeds["a{1..3}"] = Feed{On: "1-main", Breaker: "row", Rating: 14e3}
			return p
		}, seconds: 90, first: []Act{{Do: JobStop, Of: "train"}}, acts: []timed{{5, Act{Do: JobStart, Of: "train"}}},
			event: BreakerOpened},
		{name: "a program of the hall and one of a pod cap", plant: func() Plant {
			p := aSite(3)
			p.Kinds.Capping = map[string]CappingKind{"quick": {Delay: new(4.)}}
			p.Capping = map[string]Capping{"row": {Kind: "quick", Feed: "b1", Limit: 40e3},
				"own": {Kind: "quick", Of: []string{"r2-{1..10}"}, Limit: 60e3}}
			return p
		}, seconds: 120, first: light, acts: []timed{{5, Act{Do: Load, Of: "r{1..3}-{1..10}/n{1..10}", To: to(1)}},
			{40, Act{Do: FeedOff, Of: "a1"}}}, event: CappingCaps},
		{name: "a UPS runs out", plant: func() Plant {
			p := aSite(3)
			p.Kinds.UPS = map[string]UPSKind{"box": {Rated: 200e3, Runtimes: [][2]float64{{1, 20}, {0.5, 50}},
				Charge: Charge{Watts: 1000}}}
			p.Feeds["ups"] = Feed{On: "1-main", UPS: "box"}
			p.Feeds["a{1..3}"] = Feed{On: "ups", Breaker: "row", Rating: 50e3}
			return p
		}, seconds: 240, acts: []timed{{5, Act{Do: FeedOff, Of: "1-main"}}}, event: UPSEmpty},
		{name: "a pod with a room of its own", plant: func() Plant {
			p := aSite(2)
			p.Rooms["lab"] = p.Rooms["hall"]
			r := p.Racks["r1-{1..10}"]
			r.Room = "lab"
			p.Racks["l-{1..10}"] = r
			p.Pods["lab"] = Pod{Room: "lab", Of: []string{"l-{1..10}"}}
			return p
		}, seconds: 120, acts: []timed{{5, Act{Do: AirHandlerOff, Of: "lab/crah1"}}, {20, Act{Do: PumpOff, Of: "cdu"}}}},
		{name: "all power is lost", plant: func() Plant {
			p := inPods(aHall(1, "cold", ""), 1)
			change(p.Kinds.Aisles, "doors", func(k *AisleKind) { k.Opening = 2 })
			return p
		}, seconds: 30, acts: []timed{{5, Act{Do: FeedOff, Of: "{1..2}-main"}}}, event: DeviceDark},
		{name: "aisles without air from the start", plant: func() Plant {
			p := inPods(aHall(2, "cold", ""), 2)
			change(p.Rooms, "hall", func(r *Room) { r.Floor = nil })
			change(p.Kinds.Aisles, "doors", func(k *AisleKind) { k.Leak, k.Opening = 0.1, 0 })
			return p
		}, seconds: 30, acts: []timed{{5, Act{Do: AisleOpen, Of: "hall/c{1..2}"}}}, event: RoomInRange},
		{name: "supplies with limits", plant: func() Plant {
			p := aSite(3)
			change(p.Kinds.Devices, "server", func(k *DeviceKind) {
				for _, name := range []string{"psu1", "psu2"} {
					change(k.Supplies, name, func(s *Supply) {
						s.Rated, s.Limits, s.Retries, s.RetryAfter, s.HoldUp = 550, [][2]float64{{1.1, 7.3}}, -1, 11, 0.02
					})
				}
			})
			return p
		}, seconds: 60, acts: []timed{{5, Act{Do: FeedOff, Of: "a1"}}}, event: SupplyOff},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := c.plant()
			var by follow
			if c.follow != nil {
				by = c.follow(model(t, p))
			}
			d := compare(t, p, c.seconds, c.first, c.acts, by)
			t.Logf("inlets %.3f K apart of %.2f, %d events %.3f s apart", d.inlet, d.moved, d.events, d.event)
			if c.event != "" && !slices.Contains(d.kinds, c.event) {
				t.Errorf("nothing of it tells %v: %v", c.event, d.kinds)
			}
			// Promised are 0.5 K and a step. It is held to less, so that what eats up the margin shows.
			if !(d.inlet <= 0.1) || !(d.event <= 1) || len(d.missed) > 0 {
				t.Errorf("inlets are %v K apart, events %v s, and there is no other for %v", d.inlet, d.event, d.missed)
			}
		})
	}
}

// What a hall and its pods have is a state as any: saved, read and gone on from in a new split it ends with the same bits. What
// one of them owes the other is in it.
func TestASplitPlantIsSavedWithItsPods(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	s = act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah1"})
	a := split(t, m)
	a.become(t, s, out)
	for range 5 {
		s, out = a.step(t, s, nil, 1)
	}
	if s.Pods == nil || s.Pods[0].Owed == 0 && s.Pods[1].Owed == 0 {
		t.Errorf("nothing is owed while the air changes: %+v", s.Pods)
	}
	b := split(t, model(t, aSite(2)))
	read, outB := through(t, s), out
	b.become(t, read, outB)
	for range 5 {
		s, _ = a.step(t, s, nil, 1)
		read, _ = b.step(t, read, nil, 1)
	}
	if asJSON(t, s) != asJSON(t, read) {
		t.Error("gone on from what was saved it ended otherwise")
	}
	// A whole plant goes on from it too, and owes nothing.
	if next, _ := step(t, m, s, 1); next.Pods != nil {
		t.Errorf("worked out whole it has %+v", next.Pods)
	}
}

// The heat that a pod gives a loop hangs on its air, and that on what the hall says last. What that changes goes into the next
// step.
func TestWhatAPodOwesALoopIsPaid(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	s, _ = a.step(t, s, nil, 1)
	p := a.far.pods[0]
	heat := func(a Air) (sum float64) {
		for _, b := range a.Branches {
			sum += b.Heat
		}
		return sum
	}
	b := p.last
	b.Steps, b.Into = s.Steps, s.Into
	told, err := p.Begin(b)
	if err != nil {
		t.Fatal(err)
	}
	hall := p.now.Keeps.Hall
	hall.Floor += 10
	done, err := p.End(hall)
	if err != nil {
		t.Fatal(err)
	}
	owed := heat(done.Air) - heat(told.Air)
	b.Steps++
	next, err := p.Begin(b)
	if err != nil {
		t.Fatal(err)
	}
	if near(t, "what the next step has on top", sum(next.Air.Late), owed, 1e-6*owed); !(owed > 100) {
		t.Errorf("the doors give only %v W more of air that is 10 K warmer", owed)
	}
}

func TestPartsOfOtherStepsAreRefused(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	old := a.parts(t)
	s, out, err := a.hall.Step(s, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	parts := a.parts(t)
	if _, _, err := a.sp.Collect(s, out, parts); err != nil {
		t.Error(err)
	}
	if _, _, err := a.sp.Collect(s, out, []*PodPart{parts[0], old[1]}); err == nil ||
		!strings.Contains(err.Error(), "the pod p2 is at") {
		t.Errorf("a part of the step before: %v", err)
	}
	if _, _, err := a.sp.Collect(s, out, parts[:1]); err == nil {
		t.Error("it took one part for two")
	}
	if _, err := a.far.pods[0].Begin(Begin{Seconds: 1, Steps: s.Steps + 1}); !errors.Is(err, ErrStep) {
		t.Errorf("a pod begins a step that is not its next: %v", err)
	}
	if _, err := a.far.pods[0].End(room.Reply{}); !errors.Is(err, ErrStep) {
		t.Errorf("a pod ends a step that has not begun: %v", err)
	}
}

// Supplies that go within a millisecond go at once, in whatever parts they are.
func TestSuppliesOfPartsGoTogether(t *testing.T) {
	never := math.Inf(1)
	for _, c := range []struct {
		own  float64
		pods []float64
		want float64
	}{
		{never, []float64{-1, -1}, never},
		{0.3, []float64{-1, -1}, 0.3},
		{never, []float64{0.3005, 0.3}, 0.3005},
		{0.3008, []float64{0.3005, 0.3}, 0.3008},
		{0.3, []float64{0.3005, 0.302}, 0.3005},
		{0.4, []float64{-1, 0.3}, 0.3},
	} {
		x := &exchange{Hall: &Hall{}}
		for _, goes := range c.pods {
			x.last = append(x.last, Report{Goes: goes})
		}
		if got := x.supplies(c.own); got != c.want {
			t.Errorf("of %v and %v the step ends after %v s, want %v", c.own, c.pods, got, c.want)
		}
	}
}

// A hall whose pod is lost goes on with what that did last, and has it back at the step where the hall is by then.
func TestALostPod(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	s, out = a.step(t, s, nil, 1)
	drawn, was := out.Feeds[m.byFeed["a1"]].Drawn, a.parts(t)[0]
	a.far.lost[0] = true
	a.hall.last[0].Turns, a.hall.last[0].Goes = 0.5, 0.5 // as if a program and a supply had just been about to do something
	for range 20 {
		var err error
		if s, out, err = a.hall.Step(s, nil, 1); err != nil {
			t.Fatal(err)
		}
	}
	near(t, "the draw of the pod that is lost", out.Feeds[m.byFeed["a1"]].Drawn, drawn, 1e-6*drawn)
	near(t, "the room", s.Rooms[0].Air.Room, was.Keeps.Hall.Room[0], 0.01)
	if last := a.hall.last[0]; last.Turns != -1 || last.Goes != -1 {
		t.Errorf("what is lost turns in %v s and %v s, and would cut each step there", last.Turns, last.Goes)
	}
	if !(drawn > 1000) || a.far.pods[0].Seconds() != 1 || a.far.pods[1].Seconds() != 21 {
		t.Errorf("%v W, and the pods are at %v and %v s", drawn, a.far.pods[0].Seconds(), a.far.pods[1].Seconds())
	}
	// The pod went on too, for longer, with its hall as it was.
	if _, err := a.far.pods[0].Alone(30); err != nil || a.far.pods[0].Seconds() != 31 {
		t.Fatalf("alone it came to %v s: %v", a.far.pods[0].Seconds(), err)
	}
	alone := a.far.pods[0].Part()
	near(t, "an inlet in the pod alone", alone.Output.Devices[0].Inlet, was.Output.Devices[0].Inlet, 0.01)
	back, err := a.hall.Back(0, &alone, s, out)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.far.pods[0].Become(back); err != nil {
		t.Fatal(err)
	}
	a.hall.IsBack(0, back)
	a.far.lost[0] = false
	s, out = a.step(t, s, nil, 1)
	near(t, "the draw with the pod back", out.Feeds[m.byFeed["a1"]].Drawn, drawn, 1e-3*drawn)

	never := split(t, m)
	if _, err := never.far.pods[0].Alone(1); !errors.Is(err, ErrStep) {
		t.Errorf("a pod that has heard nothing yet goes on alone: %v", err)
	}
	never.become(t, s, out)
	never.far.lost[1] = true
	drawn = out.Feeds[m.byFeed["a2"]].Drawn
	if _, out, err = never.hall.Step(s, nil, 1); err != nil {
		t.Fatalf("with a pod that has never answered: %v", err)
	}
	near(t, "the draw with a pod that has never answered", out.Feeds[m.byFeed["a2"]].Drawn, drawn, 1e-3*drawn)
}

// silent loses the first pod just before the end of a step.
type silent struct {
	*beside
	now bool
}

func (f *silent) End(all []*room.Reply) ([]*Done, error) {
	f.lost[0] = f.lost[0] || f.now
	return f.beside.End(all)
}

// A pod that is lost in a step, or after one, in which all changes does not do that again in each step from then on: what it owed
// is had once, and it gives no more heat than comes up in it.
func TestAPodThatIsLostInAJump(t *testing.T) {
	m := model(t, aSite(2))
	rested, outR := rest(t, m)
	rested = act(t, m, rested, Act{Do: AirHandlerOff, Of: "hall/crah{1..2}"})
	for _, within := range []bool{false, true} {
		for lost := 1; lost <= 3; lost++ {
			a := split(t, m)
			a.become(t, rested, outR)
			f := &silent{beside: a.far}
			a.hall.far = f
			s := rested
			var out Output
			var owes, began float64
			var heats []float64
			for at := 1; at <= 6; at++ {
				if f.now = within && at == lost; f.now {
					owes, began = sum(a.far.pods[0].Part().Keeps.Late), a.far.pods[0].Seconds()
				}
				var err error
				if s, out, err = a.hall.Step(s, nil, 1); err != nil {
					t.Fatal(err)
				}
				last := a.hall.last[0]
				if last.Air.Owed != 0 || len(last.Air.Late) > 0 {
					t.Errorf("lost in step %d, within %v: after step %d it still has %v J owed", lost, within, at, last.Air.Late)
				}
				if at > lost {
					gives := last.Air.Port.Gives()
					for _, b := range last.Air.Branches {
						gives += b.Heat
					}
					heats = append(heats, gives)
					if !(last.Makes > 50e3) || gives > last.Makes*(1+1e-9) {
						t.Errorf("lost in step %d, within %v: it gives %v W of %v", lost, within, gives, last.Makes)
					}
				}
				f.lost[0] = f.lost[0] || at == lost
			}
			if slices.Max(heats)-slices.Min(heats) > 1e-6 {
				t.Errorf("lost in step %d, within %v: it gives %v W", lost, within, heats)
			}
			if !within {
				continue
			}
			// The hall has had what the pod owed as that step began, though the pod was not told.
			own := a.far.pods[0].Part()
			back, err := a.hall.Back(0, &own, s, out)
			if err != nil || own.State.Steps != int64(began) {
				t.Fatalf("the pod is at step %d: %v", own.State.Steps, err)
			}
			if still := sum(back.Keeps.Late); still != 0 || lost == 2 && !(math.Abs(owes) > 1e3) {
				t.Errorf("lost in step %d: it owed %v J, and is to pay %v J once it is back", lost, owes, still)
			}
		}
	}
}

// What a pod misses while it is away it has once it is back, whether it kept what it had or began anew.
func TestAPodThatIsBackHasWhatItMissed(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	for name, keeps := range map[string]bool{"it kept what it had": true, "it began anew": false} {
		a := split(t, m)
		a.become(t, s, out)
		now, last := a.step(t, s, nil, 1)
		a.far.lost[0] = true
		some := []Act{{Do: DeviceOff, Of: "r1-1/n1"}, {Do: Load, Of: "r1-1/n2", To: new(0.5)}}
		now = act(t, m, now, some...)
		a.hall.Tell(some...)
		for range 3 {
			var err error
			if now, last, err = a.hall.Step(now, nil, 1); err != nil {
				t.Fatal(err)
			}
		}
		var own *PodPart
		if keeps {
			own = new(a.far.pods[0].Part())
		}
		back, err := a.hall.Back(0, own, now, last)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.far.pods[0].Become(through(t, back)); err != nil {
			t.Fatal(err)
		}
		a.hall.IsBack(0, back)
		a.far.lost[0] = false
		now, last = a.step(t, now, nil, 1)
		if last.Devices[m.byDevice["r1-1/n1"]].Live || now.Devices[m.byDevice["r1-1/n2"]].Loads[0] != 0.5 {
			t.Errorf("%s: what was done while it was away is not so in it", name)
		}
	}
}

// One that does an act over and over while no step passes does not pile up what a pod is to hear.
func TestWhatAPodIsToHearDoesNotPileUp(t *testing.T) {
	m := model(t, aSite(2))
	a := split(t, m)
	s, out := rest(t, m)
	a.become(t, s, out)
	for range 100 {
		a.hall.Tell(Act{Do: DeviceOff, Of: "r1-1/n1"}, Act{Do: DeviceOn, Of: "r1-1/n{1..2}"})
	}
	want := []Act{{Do: DeviceOff, Of: "r1-1/n1"}, {Do: DeviceOn, Of: "r1-1/n1"}, {Do: DeviceOn, Of: "r1-1/n2"}}
	if got := a.hall.acts; !slices.Equal(got[0], want) || len(got[1]) != 0 {
		t.Errorf("they are to hear %v", got)
	}
}

// An answer that is not of this pod loses it, and the step goes on with what it said before.
func TestAPodThatAnswersForAnother(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	s, out = a.step(t, s, nil, 1)
	drawn := out.Feeds[m.byFeed["a1"]].Drawn
	a.hall.far = strange{a.far}
	_, out, err := a.hall.Step(s, nil, 1)
	if err != nil || !a.far.lost[0] || a.far.lost[1] {
		t.Fatalf("lost are %v: %v", a.far.lost, err)
	}
	near(t, "the draw of the pod that is lost", out.Feeds[m.byFeed["a1"]].Drawn, drawn, 1e-3*drawn)
}

// strange has the first pod report nothing that fits.
type strange struct{ *beside }

func (f strange) Begin(all []*Begin) ([]*Report, error) {
	got, err := f.beside.Begin(all)
	got[0] = &Report{}
	return got, err
}

func TestPodsThatAreRefused(t *testing.T) {
	for says, how := range map[string]func(*Plant){
		"/pods/p1: it has either an aisle or a room": func(p *Plant) { p.Pods["p1"] = Pod{Aisle: "hall/c1", Room: "hall"} },
		`/pods/p1/aisle: there is no aisle "c9"`:     func(p *Plant) { p.Pods["p1"] = Pod{Aisle: "hall/c9"} },
		"this one is hot":                            func(p *Plant) { p.Pods["p1"] = Pod{Aisle: "hall/h1"} },
		"is no rack, nor a device that stands in the room": func(p *Plant) {
			change(p.Pods, "p1", func(d *Pod) { d.Of = append(d.Of, "nobody") })
		},
		"r2-1 does not stand at the aisle of the pod": func(p *Plant) {
			change(p.Pods, "p1", func(d *Pod) { d.Of = append(d.Of, "r2-1") })
		},
		"breathes from the air of the pod, and is not in it": func(p *Plant) {
			change(p.Pods, "p1", func(d *Pod) { d.Of = []string{"r1-{2..10}"} })
		},
		"an aisle cannot lie in two pods": func(p *Plant) { p.Pods["other"] = p.Pods["p1"] },
		"/pods/p2/of: t1-1 is in p1 too": func(p *Plant) {
			change(p.Pods, "p2", func(d *Pod) { d.Of = append(d.Of, "t1-1") })
		},
		"the aisle hall/h1 is contained, and racks of p1 stand there": func(p *Plant) {
			*p = aHall(1, "hot", "")
			p.Pods = map[string]Pod{"p1": {Aisle: "hall/c1", Of: []string{"r1-{1..10}"}}}
		},
		"the aisle hall/c2 is contained, and racks of p2 stand there": func(p *Plant) {
			p.Pods["p2"] = Pod{Of: []string{"r2-{1..3}"}}
		},
		"/pods/p2/of: r2-1 and lab-1 stand in two rooms": func(p *Plant) {
			p.Rooms["lab"] = Room{Volume: 100}
			p.Racks["lab-1"] = Rack{Kind: "rack", Room: "lab"}
			p.Pods["p2"] = Pod{Of: []string{"r2-1", "lab-1"}}
		},
		"/pods/p3/of: r1-1 is in p1 too": func(p *Plant) { p.Pods["p3"] = Pod{Of: []string{"r1-1"}} },
		"it names no pods":               func(p *Plant) { p.Pods = nil },
	} {
		p := aSite(2)
		p.Pods = map[string]Pod{}
		for _, n := range []string{"1", "2"} {
			p.Pods["p"+n] = Pod{Aisle: "hall/c" + n, Of: []string{"r" + n + "-{1..10}", "t" + n + "-{1..2}"}}
		}
		if _, err := model(t, p).Split(); err != nil {
			t.Fatal(err)
		}
		how(&p)
		m, err := New(p)
		if err == nil {
			_, err = m.Split()
		}
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want %q, got %v", says, err)
		}
	}
}

// A pod that is lost and gives no heat but takes some, as where machines that are outside are colder than their air, is not
// made to give less than none.
func TestALostPodThatOnlyTakesHeat(t *testing.T) {
	r := Report{Makes: -50, Air: Air{Branches: []edge.Branch{{Heat: -10}}}}
	r.calm()
	if got := r.Air.Branches[0].Heat; got != -10 {
		t.Errorf("it takes %v W, and took 10 W", got)
	}
}

// A step that would leave a number that is none comes to nothing, so that nothing goes on from it.
func TestAStepThatMakesNoSenseIsNotTaken(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	s.Rooms = slices.Clone(s.Rooms)
	s.Rooms[0].Air.Room, s.Rooms[0].Air.Structure = math.MaxFloat64, -math.MaxFloat64
	if next, _, err := m.Step(s, nil, 1); err == nil {
		t.Errorf("whole it gives %v C", next.Rooms[0].Air.Room)
	}
	a.far.lost = []bool{true, true} // what is no number does not go between them
	if next, _, err := a.hall.Step(s, nil, 1); err == nil {
		t.Errorf("in parts it gives %v C", next.Rooms[0].Air.Room)
	}
}

// A job that was stopped and started while a pod was away is not started again by the pod that comes back: it takes the jobs of
// the hall as they are.
func TestAPodThatIsBackDoesNotStartAJobAgain(t *testing.T) {
	p := aSite(2)
	p.Jobs = map[string]Job{"train": {Of: []string{"r{1..2}-{1..10}/n{1..10}"}, High: 1, Low: 0.1, Period: 60}}
	m := model(t, p)
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	a.far.lost[0] = true
	for _, do := range []Verb{JobStop, JobStart} {
		s = act(t, m, s, Act{Do: do, Of: "train"})
		a.hall.Tell(Act{Do: do, Of: "train"})
		var err error
		if s, out, err = a.hall.Step(s, nil, 1); err != nil {
			t.Fatal(err)
		}
	}
	for range 7 {
		var err error
		if s, out, err = a.hall.Step(s, nil, 1); err != nil {
			t.Fatal(err)
		}
	}
	own := a.far.pods[0].Part()
	back, err := a.hall.Back(0, &own, s, out)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := asJSON(t, back.State.Jobs), asJSON(t, s.Jobs); got != want {
		t.Errorf("it is to have the jobs %s, and the hall has %s", got, want)
	}
}

// A pod that began anew gets what it owed when it was collected last, unless the hall has had that since.
func TestAPodThatBeganAnewOwesOnlyWhatTheHallHasNotHad(t *testing.T) {
	m := model(t, aSite(2))
	rested, outR := rest(t, m)
	rested = act(t, m, rested, Act{Do: AirHandlerOff, Of: "hall/crah{1..2}"})
	for name, c := range map[string]struct{ step, silent bool }{
		"nothing since": {}, "a step since": {step: true}, "lost in a step after it said so": {step: true, silent: true},
	} {
		a := split(t, m)
		a.become(t, rested, outR)
		f := &silent{beside: a.far}
		a.hall.far = f
		s, out := a.step(t, rested, nil, 1)
		owes := sum(s.Pods[0].Late)
		if c.step {
			f.now = c.silent
			var err error
			if s, out, err = a.hall.Step(s, nil, 1); err != nil {
				t.Fatal(err)
			}
		}
		want := owes
		if c.step {
			want = 0
		}
		back, err := a.hall.Back(0, nil, s, out)
		if err != nil {
			t.Fatal(err)
		}
		if got := sum(back.Keeps.Late); got != want || !(math.Abs(owes) > 1e3) {
			t.Errorf("%s: it is to pay %v J, want %v of the %v J that it owed", name, got, want, owes)
		}
	}
}

// says has each pod say at the end of a step that its room has no answer, or that it has one, against what it said before.
type says struct {
	*beside
	end bool
}

func (f says) Begin(all []*Begin) ([]*Report, error) {
	got, err := f.beside.Begin(all)
	for _, r := range got {
		r.Air.OutOfRange = !f.end
	}
	return got, err
}

func (f says) Reply(all []*room.Reply) ([]*Air, error) {
	got, err := f.beside.Reply(all)
	for _, a := range got {
		if a != nil {
			a.OutOfRange = !f.end
		}
	}
	return got, err
}

func (f says) End(all []*room.Reply) ([]*Done, error) {
	got, err := f.beside.End(all)
	for _, d := range got {
		d.Air.OutOfRange = f.end
	}
	return got, err
}

// Whether a room is out of range goes by what a pod says at the end of a step, not by what it said before.
func TestTheHallGoesByTheEndOfAStepForOutOfRange(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	for _, end := range []bool{true, false} {
		a := split(t, m)
		a.become(t, s, out)
		a.hall.far = says{a.far, end}
		_, got, err := a.hall.Step(s, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rooms[0].OutOfRange != end {
			t.Errorf("at the end the pods say %v, and the hall has %v", end, got.Rooms[0].OutOfRange)
		}
	}
}

// unsure has the first pod draw more air from under the floor with each answer, so that the push never settles.
type unsure struct {
	*beside
	replies int
}

func (f *unsure) Reply(all []*room.Reply) ([]*Air, error) {
	got, err := f.beside.Reply(all)
	f.replies++
	got[0].Port.Supplied += 0.1 * float64(f.replies)
	return got, err
}

// A floor that has not settled is asked about twice, and a third time where next to no push is left, as where all stands.
func TestAThirdReplyWhereNextToNoPushIsLeft(t *testing.T) {
	m := model(t, aSite(2))
	s, out := rest(t, m)
	still := []Act{{Do: AirHandlerOff, Of: "hall/crah{1..2}"}, {Do: FanSpeed, Of: "r{1..2}-{1..10}/n{1..10}", To: new(0.)}}
	for _, c := range []struct {
		acts []Act
		want int
	}{{nil, 2}, {still, 3}} {
		a := split(t, m)
		next := act(t, m, s, c.acts...)
		a.become(t, next, out)
		for range 3 { // until the fans stand
			next, out = a.step(t, next, nil, 1)
		}
		f := &unsure{beside: a.far}
		a.hall.far = f
		_, got, err := a.hall.Step(next, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		if f.replies != c.want {
			t.Errorf("at %.3g Pa the hall asks again %d times, want %d", got.Rooms[0].FloorPush, f.replies, c.want)
		}
	}
}

// What passes the devices of a pod is told of the whole plant, as what passes those of a hall is.
func TestWhatPassesTheDevicesOfAPodIsTold(t *testing.T) {
	m := model(t, inPods(aHall(2, "cold", ""), 2))
	s, out := rest(t, m)
	whole := statusOf(t, m, s, out)
	parts := split(t, m)
	parts.become(t, s, out)
	s, out = parts.step(t, s, nil, 1)
	apart := statusOf(t, m, s, out)
	for _, rack := range []string{"r1-1", "r2-10"} {
		near(t, rack+": past the devices", apart.Racks[rack].Leaks, whole.Racks[rack].Leaks, 1e-3)
	}
}

// A pod that is lost is shown as it was collected last, with what passes its devices as it was then.
func TestWhatPassesTheDevicesOfALostPodStays(t *testing.T) {
	m := model(t, inPods(aHall(2, "cold", ""), 2))
	s, out := rest(t, m)
	whole := statusOf(t, m, s, out)
	parts := split(t, m)
	parts.become(t, s, out)
	parts.far.lost[0] = true
	s, out, err := parts.hall.Step(s, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	all := parts.parts(t)
	all[0] = nil
	if s, out, err = parts.hall.Collect(s, out, all); err != nil {
		t.Fatal(err)
	}
	apart := statusOf(t, m, s, out)
	for _, rack := range []string{"r1-1", "r2-10"} {
		near(t, rack+": past the devices", apart.Racks[rack].Leaks, whole.Racks[rack].Leaks, 1e-3)
	}
}
