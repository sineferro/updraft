// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

// holding is a plant whose contained aisles bear so many Pa.
func holding(p Plant, pascals float64) Plant {
	change(p.Kinds.Aisles, "doors", func(k *AisleKind) { k.Holds = &pascals })
	for name, r := range p.Rooms {
		for _, aisles := range []string{"c", "h"} {
			for n, a := range r.Aisles {
				if strings.HasPrefix(n, aisles) && !a.Contained {
					a.Kind = "open"
					r.Aisles[n] = a
				}
			}
		}
		p.Rooms[name] = r
	}
	p.Kinds.Aisles["open"] = AisleKind{Leak: 0.05, Opening: 3}
	return p
}

func bursts(events []Event) (all []Event) {
	for _, e := range events {
		if e.What == AisleBurst {
			all = append(all, e)
		}
	}
	return all
}

func aisleOf(t *testing.T, m *Model, s State, out Output, name string) float64 {
	t.Helper()
	return statusOf(t, m, s, out).Rooms["hall"].Aisles[name].Pressure
}

// between is a pressure that an aisle is not under at rest and is under after an act, and the act.
func between(t *testing.T, p Plant, aisle string, a Act) float64 {
	t.Helper()
	m := model(t, p)
	s, out := rest(t, m)
	was := aisleOf(t, m, s, out, aisle)
	s, out = step(t, m, act(t, m, s, a), 30)
	is := aisleOf(t, m, s, out, aisle)
	if !(math.Abs(is) > math.Abs(was)+1) {
		t.Fatalf("the act takes %s from %v to %v Pa", aisle, was, is)
	}
	return (math.Abs(was) + math.Abs(is)) / 2
}

func TestAContainmentThatGivesWay(t *testing.T) {
	to := func(x float64) *float64 { return &x }
	fans := func(speed float64) Act { return Act{Do: FanSpeed, Of: "r1-{1..10}/n{1..10}", To: to(speed)} }
	units := func(speed float64) Act { return Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: to(speed)} }
	for _, c := range []struct {
		name, contained, aisle string
		over                   bool
		speed                  float64 // of the fans of the servers
		cause, cure            Act
	}{{"a hot one, under too much", "hot", "h1", true, 0.4, fans(1), fans(0.4)},
		{"a cold one, under too little", "cold", "c1", false, 1, units(0.2), units(1)}} {
		t.Run(c.name, func(t *testing.T) {
			plant := func() Plant {
				p := aHall(1, c.contained, "")
				r := p.Racks["r1-{1..10}"]
				d := r.Devices["n{1..10}"]
				d.Speed = to(c.speed)
				r.Devices = map[string]Device{"n{1..10}": d}
				p.Racks["r1-{1..10}"] = r
				return p
			}
			holds := between(t, plant(), c.aisle, c.cause)
			m := model(t, holding(plant(), holds))
			s, out := rest(t, m)
			if len(bursts(out.Events)) > 0 || slices.Contains(s.Rooms[0].Opened, true) {
				t.Fatalf("it is open at rest, at %v Pa", holds)
			}
			s = act(t, m, s, c.cause)
			var gave []Event
			for at := 0; at < 30 && len(gave) == 0; at++ {
				s, out = step(t, m, s, 1)
				gave = bursts(out.Events)
			}
			if len(gave) != 1 || gave[0].Of != "hall/"+c.aisle || gave[0].At != m.Seconds(s) ||
				math.Abs(gave[0].Pressure) <= holds || (gave[0].Pressure > 0) != c.over {
				t.Fatalf("holding %v Pa, it tells %+v at %v s", holds, gave, m.Seconds(s))
			}
			// The step in which it went is as it was, and the next one has it open.
			if p := aisleOf(t, m, s, out, c.aisle); p != gave[0].Pressure {
				t.Errorf("in that step the aisle is at %v Pa, and gave way at %v", p, gave[0].Pressure)
			}
			text, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			var kept State
			if err := json.Unmarshal(text, &kept); err != nil {
				t.Fatal(err)
			}
			s, out = step(t, m, act(t, m, kept, c.cure), 30)
			if p := aisleOf(t, m, s, out, c.aisle); p != 0 || len(bursts(out.Events)) > 0 {
				t.Errorf("open and saved it is at %v Pa, and tells %+v", p, out.Events)
			}
			// Shut again it holds what it held, and gives way again under the same.
			shut := Act{Do: AisleShut, Of: "hall/" + c.aisle}
			s, out = step(t, m, act(t, m, s, shut), 30)
			if p := aisleOf(t, m, s, out, c.aisle); p == 0 || len(bursts(out.Events)) > 0 {
				t.Errorf("shut with the cause gone it is at %v Pa, and tells %+v", p, out.Events)
			}
			if _, out = step(t, m, act(t, m, s, c.cause), 30); len(bursts(out.Events)) != 1 {
				t.Errorf("with the cause there again it tells %+v", bursts(out.Events))
			}
		})
	}
}

func TestAContainmentThatIsNotReachedChangesNothing(t *testing.T) {
	without, with := model(t, aHall(2, "hot", "")), model(t, holding(aHall(2, "hot", ""), 1e6))
	a, _ := rest(t, without)
	b, _ := rest(t, with)
	off := Act{Do: AirHandlerOff, Of: "hall/crah{1..2}"}
	a, outA := step(t, without, act(t, without, a, off), 60)
	b, outB := step(t, with, act(t, with, b, off), 60)
	if asJSON(t, a) != asJSON(t, b) || asJSON(t, outA) != asJSON(t, outB) {
		t.Error("a containment that holds all changes what goes on")
	}
}

func TestTheRestOfAContainmentThatDoesNotHold(t *testing.T) {
	sound := model(t, aHall(1, "hot", ""))
	s, out := rest(t, sound)
	holds := math.Abs(aisleOf(t, sound, s, out, "h1")) / 2
	open, outOpen, err := sound.Rest(act(t, sound, s, Act{Do: AisleOpen, Of: "hall/h1"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := model(t, holding(aHall(1, "hot", ""), holds))
	got, outGot := rest(t, m)
	gave := bursts(outGot.Events)
	h1, err := m.rooms[0].byAisle.find("aisle", "h1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Rooms[0].Opened[h1] || len(gave) != 1 || !(gave[0].Pressure > holds) {
		t.Fatalf("holding %v Pa it rests with %v, and tells %+v", holds, got.Rooms[0].Opened, gave)
	}
	for i := range outGot.Devices {
		near(t, "an inlet at rest", outGot.Devices[i].Inlet, outOpen.Devices[i].Inlet, 1e-4)
	}
	near(t, "the room at rest", got.Rooms[0].Air.Room, open.Rooms[0].Air.Room, 1e-4)
	if !m.Holds() || sound.Holds() {
		t.Errorf("a containment that can give way is %v, and one that cannot %v", m.Holds(), sound.Holds())
	}
}

func TestPressuresThatAreNotHeld(t *testing.T) {
	for says, p := range map[string]Plant{
		"holds: above 0":  holding(aHall(1, "hot", ""), 0),
		"holds: above 0 ": holding(aHall(1, "hot", ""), -4),
		"has nothing to give way": func() Plant {
			p := holding(aHall(1, "hot", ""), 4)
			change(p.Rooms, "hall", func(r *Room) { r.Aisles["c{1..1}"] = Aisle{Kind: "doors", Side: "cold", Volume: 30} })
			return p
		}(),
	} {
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), strings.TrimSpace(says)) {
			t.Errorf("want %q, got %v", says, err)
		}
	}
}

// A pod that has an aisle of its own opens it as the whole plant does, and keeps it open.
func TestTheContainmentOfAPodGivesWay(t *testing.T) {
	notInBrowser(t)
	slow, full := 0.2, 1.0
	units := func(speed *float64) Act { return Act{Do: AirHandlerSpeed, Of: "hall/crah{1..3}", To: speed} }
	holds := between(t, aSite(3), "c1", units(&slow))
	var open []bool
	d := compare(t, holding(aSite(3), holds), 90, nil,
		[]timed{{5, units(&slow)}, {40, units(&full)}, {60, Act{Do: AisleShut, Of: "hall/c1"}}}, nil,
		func(m *Model, w, s State, _, _ Output) {
			if w.Steps == s.Steps && w.Steps%10 == 0 {
				open = append(open, slices.Equal(w.Rooms[0].Opened, s.Rooms[0].Opened))
			}
		})
	if !slices.Contains(d.kinds, AisleBurst) || len(open) == 0 || slices.Contains(open, false) {
		t.Errorf("it tells %v, and what is open is the same at %v", d.kinds, open)
	}
	if !(d.inlet <= 0.1) || !(d.event <= 1) || len(d.missed) > 0 {
		t.Errorf("inlets are %v K apart, events %v s, and there is no other for %v", d.inlet, d.event, d.missed)
	}
}

// The status says of an aisle that stands open why it does, which is kept with the state.
func TestAnOpenAisleSaysWhy(t *testing.T) {
	slow := 0.2
	units := Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: &slow}
	holds := between(t, aHall(1, "cold", ""), "c1", units)
	m := model(t, holding(aHall(1, "cold", ""), holds))
	opening := func(s State, out Output) string {
		t.Helper()
		return asJSON(t, statusOf(t, m, s, out).Rooms["hall"].Aisles["c1"].Opened)
	}
	s, out := rest(t, m)
	if got := opening(s, out); got != "null" {
		t.Errorf("shut it says %s", got)
	}
	open, shut := Act{Do: AisleOpen, Of: "hall/c1"}, Act{Do: AisleShut, Of: "hall/c1"}
	acted, actedOut := step(t, m, act(t, m, s, open), 1)
	if got := opening(acted, actedOut); got != `{"by":"act"}` {
		t.Errorf("opened by an act it says %s", got)
	}
	s = act(t, m, s, units)
	var gave []Event
	for at := 0; at < 30 && len(gave) == 0; at++ {
		s, out = step(t, m, s, 1)
		gave = bursts(out.Events)
	}
	if len(gave) != 1 {
		t.Fatalf("it tells %+v", gave)
	}
	burst := asJSON(t, Opening{By: "burst", Pressure: gave[0].Pressure})
	if got := opening(s, out); got != burst {
		t.Errorf("burst it says %s, not %s", got, burst)
	}
	var kept State
	if err := json.Unmarshal([]byte(asJSON(t, s)), &kept); err != nil {
		t.Fatal(err)
	}
	// An act that opens what has given way does not make it whole.
	again, againOut := step(t, m, act(t, m, kept, open), 1)
	if got := opening(again, againOut); got != burst {
		t.Errorf("saved and opened it says %s, not %s", got, burst)
	}
	mended, mendedOut := step(t, m, act(t, m, again, shut, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: new(1.0)}), 1)
	if got := opening(mended, mendedOut); got != "null" {
		t.Errorf("shut again it says %s", got)
	}
}
