// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
)

// short is a chain whose three chillers take less than the trays give: each 5 kW, 240 s to restart and 180 s to come up.
func short(step, ramp float64) Plant {
	p := chain()
	p.Step = &step
	change(p.Kinds.Loops, "chilled", func(k *LoopKind) {
		k.Chillers = &Chillers{Number: 3, Watts: 5e3, COP: 4, Restart: new(240.), Ramp: new(ramp)}
	})
	change(p.Loops, "facility", func(l *Loop) { l.ChillerFeeds = []string{"mech", "mech", "mech"} })
	return p
}

// back is short with its chillers without power for a minute, and with it again.
func back(t *testing.T, length, ramp float64) (*Model, State) {
	m := model(t, short(length, ramp))
	s, _ := step(t, m, act(t, m, m.Start(20), Act{Do: FeedOff, Of: "mech"}), 60)
	return m, act(t, m, s, Act{Do: FeedOn, Of: "mech"})
}

func ups(t *testing.T, m *Model, s State, out Output) (all []float64) {
	for _, c := range statusOf(t, m, s, out).Loops["facility"].Chillers {
		all = append(all, c.Up)
	}
	return all
}

// After its wait a chiller comes up in a straight line, and all that the loop loses is what the chillers take, in every step.
func TestChillersComeUpByARamp(t *testing.T) {
	for _, length := range []float64{1, 60} {
		m, s := back(t, length, 180)
		chilled, plates := m.byLoop["facility"], m.byLoop["plates"]
		stored := func(s State) float64 {
			a := s.Loops[chilled].Coolant
			return 0.5 * exchanger.Water * (a.Supply + a.Return)
		}
		taken, full, at := 0., 0, 0.
		for at < 480 {
			was := stored(s)
			var out Output
			s, out = step(t, m, s, length)
			at += length
			heat := out.Loops[chilled].Heat
			taken += heat * length
			for _, e := range out.Events {
				if e.What == ChillerFull {
					full++
				}
			}
			if length == 1 {
				near(t, "what the loop keeps", stored(s)-was, out.Loops[plates].Heat-heat, 1e-4)
			}
			want := 15e3 * min(1, max(0, (at-240)/180))
			near(t, fmt.Sprintf("up at %v s by steps of %v s", at, length), ups(t, m, s, out)[0], want/15e3, 1e-9)
			if at <= 240 {
				near(t, "what they take while they wait", heat, 0, 0)
			}
		}
		if length == 1 { // a longer call takes more than one step, and tells of the last
			near(t, "the heat taken", taken, 15e3*(90+60), 1)
		}
		if full != 3 {
			t.Errorf("steps of %v s: %d times full", length, full)
		}
	}
}

// Lost on the way up a chiller is down at once, and waits the whole of its restart again.
func TestAChillerLostOnItsWayUp(t *testing.T) {
	m, s := back(t, 1, 180)
	s, _ = step(t, m, s, 330)
	s, out := step(t, m, act(t, m, s, Act{Do: ChillerOff, Of: "facility/2"}), 1)
	up := ups(t, m, s, out)
	near(t, "the one that is off", up[1], 0, 0)
	near(t, "another", up[0], 91./180, 1e-9)
	s, out = step(t, m, act(t, m, s, Act{Do: ChillerOn, Of: "facility/2"}), 240)
	near(t, "while it waits", ups(t, m, s, out)[1], 0, 0)
	s, out = step(t, m, s, 90)
	near(t, "on its way again", ups(t, m, s, out)[1], 0.5, 1e-9)
}

// The draw of each chiller goes by how far up it is.
func TestChillersDrawByHowFarTheyAreUp(t *testing.T) {
	p := short(1, 180)
	p.Feeds["other"] = Feed{}
	change(p.Loops, "facility", func(l *Loop) { l.ChillerFeeds = []string{"mech", "other", "other"} })
	m := model(t, p)
	s, _ := step(t, m, act(t, m, m.Start(20), Act{Do: ChillerOff, Of: "facility/2"}, Act{Do: ChillerOff, Of: "facility/3"}), 600)
	s, _ = step(t, m, act(t, m, s, Act{Do: ChillerOn, Of: "facility/2"}, Act{Do: ChillerOn, Of: "facility/3"}), 240+90)
	_, out := step(t, m, s, 1)
	st := statusOf(t, m, s, out)
	near(t, "the one that is up, beside two half up", st.Feeds["mech"].Watts/st.Feeds["other"].Watts, 1, 0.02)
}

// With no ramp a chiller takes all from one instant to the next, and neither the state nor the events say more of it.
func TestChillersWithoutARamp(t *testing.T) {
	m, s := back(t, 1, 0)
	s, out := step(t, m, s, 239)
	near(t, "while they wait", ups(t, m, s, out)[0], 0, 0)
	s, _ = step(t, m, s, 1)
	s, out = step(t, m, s, 1)
	near(t, "the first step after", ups(t, m, s, out)[0], 1, 0)
	near(t, "what they take", out.Loops[m.byLoop["facility"]].Heat, 15e3, 1e-9)
	kept := s.Loops[m.byLoop["facility"]].Chillers
	if slices.ContainsFunc(out.Events, func(e Event) bool { return e.What == ChillerFull }) || kept[0].Up != 0 {
		t.Errorf("%v, %+v", out.Events, kept)
	}
}

// The curve of a loop whose chillers come back hardly hangs on the length of the steps.
func TestTheRampInHalfTheStep(t *testing.T) {
	run := func(length float64) (all []float64) {
		m, s := back(t, length, 180)
		for range 20 {
			s, _ = step(t, m, s, 30)
			all = append(all, s.Loops[m.byLoop["facility"]].Coolant.Supply)
		}
		return all
	}
	whole, half := run(1), run(0.5)
	for i := range whole {
		near(t, fmt.Sprintf("the supply after %d s", 30*(i+1)), half[i], whole[i], 0.05)
	}
}

// rated is a coil as one is sold: the one of aHall is so large that the films at its metal say nothing.
func rated() Exchanger { return Exchanger{Watts: 120e3, Difference: 25, Flow: 9, Water: 500} }

// handled is four rows with contained cold aisles, whose air handlers have what is said.
func handled(step float64, stores, ramp *float64) Plant {
	p := aHall(4, "cold", "")
	p.Step = &step
	change(p.Kinds.AirHandlers, "crah", func(k *AirHandlerKind) {
		k.Coil, k.Stores, k.Ramp = rated(), stores, ramp
	})
	return p
}

// A handler whose numbers are left out has metal by the films of its coil and a ramp of 30 s, and New names both.
func TestWhatAnAirHandlerAndAChillerTakeIfLeftOut(t *testing.T) {
	p := handled(1, nil, nil)
	c := rated()
	films := exchanger.Exchanger{HotFlow: c.Flow, ColdFlow: c.Water * litre, HotPower: 0.7, ColdPower: 0.7, ColdPart: 0.5}
	var err error
	if films.UA, err = exchanger.Rate(c.Watts, c.Difference, exchanger.Of(c.Flow, edge.AirPerDegree),
		exchanger.Of(c.Water*litre, exchanger.Water)); err != nil {
		t.Fatal(err)
	}
	metal, cold := films.Halves(exchanger.Of(c.Flow, edge.AirPerDegree), exchanger.Of(c.Water*litre, exchanger.Water))
	filled := map[string]float64{}
	for _, f := range model(t, p).Filled() {
		filled[f.Place] = f.Is
	}
	near(t, "the store", filled["/kinds/airHandlers/crah/stores"], 15*(metal+cold), 1e-6)
	near(t, "the ramp of a handler", filled["/kinds/airHandlers/crah/ramp"], 30, 0)
	q := short(1, 0)
	q.Kinds.Loops["chilled"].Chillers.Ramp = nil
	for _, f := range model(t, q).Filled() {
		filled[f.Place] = f.Is
	}
	near(t, "the ramp of a chiller", filled["/kinds/loops/chilled/chillers/ramp"], 180, 0)
}

func TestRefusedStoresAndRamps(t *testing.T) {
	for name, p := range map[string]Plant{"stores below 0": handled(1, new(-1.), nil), "stores": handled(1, new(2e9), nil),
		"ramp": handled(1, nil, new(-1.)), "a long ramp": handled(1, nil, new(2e6)), "chillers": short(1, -1),
		"a long one of chillers": short(1, 2e6)} {
		if _, err := New(p); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// The fan of a handler runs up and down by its ramp, and draws by the speed that it has. Without power it draws nothing.
func TestTheFanOfAnAirHandlerRamps(t *testing.T) {
	p := handled(1, new(0.), new(30.))
	p.Feeds["ah"] = Feed{}
	change(p.Rooms["hall"].AirHandlers, "crah{1..4}", func(u *AirHandler) { u.Feed = "ah" })
	m := model(t, p)
	s, out := rest(t, m)
	speed := func(s State, out Output) float64 {
		return statusOf(t, m, s, out).Rooms["hall"].AirHandlers["crah1"].Speed
	}
	near(t, "at rest", speed(s, out), 1, 0)
	s, out = step(t, m, act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah1"}), 15)
	near(t, "running out", speed(s, out), 0.5, 1e-9)
	near(t, "what the three others draw", statusOf(t, m, s, out).Feeds["ah"].Watts, 12000, 1e-6)
	s, out = step(t, m, s, 15)
	near(t, "run out", speed(s, out), 0, 1e-9)
	s, out = step(t, m, act(t, m, s, Act{Do: AirHandlerOn, Of: "hall/crah1"}), 15)
	st := statusOf(t, m, s, out)
	near(t, "running up", speed(s, out), 0.5, 1e-9)
	near(t, "its flow", st.Rooms["hall"].AirHandlers["crah1"].Flow, 4.5, 1e-9)
	_, out = step(t, m, s, 1)
	near(t, "what all draw", out.Feeds[m.byFeed["ah"]].Drawn, 12000+4000*0.125, 1e-6)
}

// The most that an inlet of the hall moves in a second while two of four handlers are lost, and come back.
func mostAtOnce(t *testing.T, p Plant) (most float64) {
	m := model(t, p)
	s, out := rest(t, m)
	inlets := func(out Output) (all []float64) {
		for _, d := range out.Devices {
			all = append(all, d.Inlet)
		}
		return all
	}
	was := inlets(out)
	for _, do := range []Verb{AirHandlerOff, AirHandlerOn} {
		s = act(t, m, s, Act{Do: do, Of: "hall/crah{1..2}"})
		for range 600 {
			s, out = step(t, m, s, 1)
			for i, now := range inlets(out) {
				most, was[i] = max(most, math.Abs(now-was[i])), now
			}
		}
	}
	return most
}

// Nothing that cools jumps: handlers lost and back move no inlet by much in a second.
func TestHandlersLostAndBackMakeNoStep(t *testing.T) {
	at, ramped := mostAtOnce(t, handled(1, new(0.), new(0.))), mostAtOnce(t, handled(1, nil, nil))
	t.Logf("the most in a second: %.2f K at once, %.2f K by metal and ramp", at, ramped)
	if !(ramped <= 1.5 && ramped < at/2) {
		t.Errorf("an inlet moves by %v K in a second, and by %v K at once", ramped, at)
	}
}

// A snapshot in the middle of the ramps of chillers, fans and metal goes on as the run that was not stopped.
func TestASnapshotInTheMiddleOfARamp(t *testing.T) {
	p := handled(1, nil, nil)
	q := short(1, 180)
	p.Kinds.Devices["tray"], p.Kinds.Loops = q.Kinds.Devices["tray"], q.Kinds.Loops
	p.Feeds["mech"], p.Loops = Feed{}, q.Loops
	p.Devices = q.Devices
	p.Feeds["it"] = Feed{}
	change(p.Rooms["hall"].AirHandlers, "crah{1..4}", func(u *AirHandler) { u.Loop, u.Water = "facility", nil })
	change(p.Kinds.AirHandlers, "crah", func(k *AirHandlerKind) { k.Passes = 100 })
	m := model(t, p)
	s, _ := step(t, m, act(t, m, m.Start(20), Act{Do: AirHandlerOff, Of: "hall/crah1"}), 100)
	s, _ = step(t, m, act(t, m, s, Act{Do: AirHandlerOn, Of: "hall/crah1"}, Act{Do: ChillerOff, Of: "facility/1"}), 10)
	s, _ = step(t, m, act(t, m, s, Act{Do: ChillerOn, Of: "facility/1"}), 270)
	s, _ = step(t, m, act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah2"}), 10)
	var read State
	if err := json.Unmarshal([]byte(asJSON(t, s)), &read); err != nil {
		t.Fatal(err)
	}
	if up, speed := read.Loops[m.byLoop["facility"]].Chillers[0].Up, read.Rooms[0].Air.Speeds[1]; up <= 0 || up >= 1 ||
		speed <= 0 || speed >= 1 {
		t.Fatalf("not in the middle: %v and %v", up, speed)
	}
	a, _ := step(t, m, s, 200)
	b, _ := step(t, m, read, 200)
	if asJSON(t, a) != asJSON(t, b) {
		t.Error("the snapshot goes another way")
	}
	for name, spoil := range map[string]func(*State){
		"no metal":   func(s *State) { s.Rooms[0].Air.Metal = nil },
		"one speed":  func(s *State) { s.Rooms[0].Air.Speeds = []float64{1} },
		"a speed":    func(s *State) { s.Rooms[0].Air.Speeds = []float64{2, 1, 1, 1} },
		"an up":      func(s *State) { s.Loops[m.byLoop["facility"]].Chillers = []ChillerState{{Up: 2}, {}, {}} },
		"no metal 2": func(s *State) { s.Rooms[0].Air.Metal = []float64{1, 2, 3} },
	} {
		bad := read.copied()
		spoil(&bad)
		if _, _, err := m.Step(bad, nil, 1); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}
