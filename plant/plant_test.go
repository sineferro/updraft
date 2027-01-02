// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/room"
)

func near(t testing.TB, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

var curve = [][2]float64{{1.11, 1100}, {1.2, 310}, {1.395, 100}, {1.55, 60}, {1.8, 33}}

// server has two parts in a row behind two fans, 1000 W in all, and two supplies on two cords. All here is invented.
func server() DeviceKind {
	efficiency := [][2]float64{{0.1, 0.90}, {0.5, 0.96}, {1, 0.94}}
	return DeviceKind{
		Parts: map[string]Part{
			"cpu":       {Idle: 60, Busy: 240, Stores: 500, Within: 0.05, Passes: 12, ToAir: 0.5, Limit: new(85.)},
			"gpu{1..2}": {Idle: 50, Busy: 350, Stores: 900, Within: 0.03, Passes: 20, ToAir: 0.5, Limit: new(85.)},
		},
		Fans: map[string]Fan{"fan{1..2}": {Still: 2, Turning: 28}},
		Supplies: map[string]Supply{"psu1": {Cord: 1, Rated: 1500, Efficiency: efficiency}, "psu2": {Cord: 2, Rated: 1500,
			Efficiency: efficiency}},
		Air: []Stream{{Flow: 0.08, Stages: []Stage{{Past: []string{"fan{1..2}"}}, {Past: []string{"cpu"}},
			{Past: []string{"gpu{1..2}"}, Behind: map[string][]string{"gpu{1..2}": {"fan{}"}}}}}},
		Stops: 100, InletLimit: new(32.),
	}
}

// tray has a part on a cold plate, and nothing that moves air.
func tray() DeviceKind {
	return DeviceKind{Parts: map[string]Part{"chip": {Idle: 100, Busy: 2000, Stores: 1500, Within: 0.004, Passes: 100, ToAir: 1}},
		Coolant: []Stream{{Flow: 2.5, Passes: 0.4, Stages: []Stage{{Past: []string{"chip"}}}}}}
}

func coil() Exchanger { return Exchanger{UA: 60e3, Flow: 4, Water: 500} }

// aHall is one of rows alike: each has ten racks of ten servers between a cold and a hot aisle, on two feeds, and an air handler
// for ten racks. Its aisles are open, or one of them is contained.
func aHall(rows int, contained, door string) Plant {
	p := Plant{
		Kinds: Kinds{
			Breakers: map[string]BreakerKind{"row": {Points: curve}},
			Devices:  map[string]DeviceKind{"server": server(), "tray": tray()},
			Racks:    map[string]RackKind{"rack": {Leak: new(0.016), Gap: 0.003, HotShare: new(0.1)}},
			Aisles:   map[string]AisleKind{"doors": {Leak: 0.05, Opening: 3}},
			AirHandlers: map[string]AirHandlerKind{"crah": {Flow: 9, Fan: 4000, Coil: coil(), Passes: 100,
				Stores: new(0.), Ramp: new(0.)}},
			Doors: map[string]DoorKind{"passive": {Coil: Exchanger{UA: 1925, Flow: 1.11, Water: 40}, Stores: 50e3,
				Drag: [2]float64{2.5, 6.8}, Passes: 6}},
			Loops: map[string]LoopKind{"cdu": {Coolant: "water", Volume: 300, Pumps: 2, Pump: Pump{Head: 200, Falls: 100, At: 400,
				Watts: 2000}, Exchanger: Exchanger{UA: 50e3, Flow: 500, Water: 600}}},
		},
		Feeds: map[string]Feed{"{1..2}-main": {}, "a{1.." + digits(rows) + "}": {On: "1-main", Breaker: "row", Rating: 50e3},
			"b{1.." + digits(rows) + "}": {On: "2-main", Breaker: "row", Rating: 50e3}},
		Rooms: map[string]Room{"hall": {Volume: 400 * float64(rows), Structure: Structure{Stores: 10e6, Passes: 10e3}, Push: 100,
			Floor: &Plenum{Volume: 100, Leak: 0.01},
			Aisles: map[string]Aisle{"c{1.." + digits(rows) + "}": {Kind: "doors", Side: "cold", Contained: contained == "cold",
				Volume: 30},
				"h{1.." + digits(rows) + "}": {Kind: "doors", Side: "hot", Contained: contained == "hot", Volume: 30}},
			AirHandlers: map[string]AirHandler{"crah{1.." + digits(rows) + "}": {Kind: "crah", Set: 20, Feed: "1-main",
				Water: &Water{Temperature: 8, Flow: 600}}}}},
		Racks: map[string]Rack{},
	}
	if contained == "hot" {
		p.Rooms["hall"].Floor.Leak = 5
	}
	for row := range rows {
		n := digits(row + 1)
		r := Rack{Kind: "rack", Room: "hall", Cold: "c" + n, Hot: "h" + n, Devices: map[string]Device{
			"n{1..10}": {Kind: "server", Feeds: []string{"a" + n, "b" + n}, Load: new(0.6), Speed: new(1.0)}}}
		if door != "" {
			r.Door, r.DoorLoop = door, "cdu"
		}
		p.Racks["r"+n+"-{1..10}"] = r
	}
	if door != "" {
		p.Loops = map[string]Loop{"cdu": {Kind: "cdu", Water: Water{Temperature: 12, Flow: 600}, Set: 18,
			Feeds: []string{"1-main", "2-main"}}}
	}
	return p
}

func digits(n int) string { text, _ := json.Marshal(n); return string(text) }

func model(t testing.TB, p Plant) *Model {
	t.Helper()
	m, err := New(p)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func rest(t testing.TB, m *Model) (State, Output) {
	t.Helper()
	s, out, err := m.Rest(m.Start(20), nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, out
}

func step(t testing.TB, m *Model, s State, seconds float64) (State, Output) {
	t.Helper()
	next, out, err := m.Step(s, nil, seconds)
	if err != nil {
		t.Fatal(err)
	}
	return next, out
}

func act(t testing.TB, m *Model, s State, acts ...Act) State {
	t.Helper()
	next, err := m.Act(s, acts...)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

func asJSON(t testing.TB, v any) string {
	t.Helper()
	text, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// At rest all that is drawn leaves by water: by coils, doors and loops.
func TestAtRestTheHeatLeavesAsItCame(t *testing.T) {
	for _, contained := range []string{"", "cold", "hot"} {
		for _, door := range []string{"", "passive"} {
			p := aHall(2, contained, door)
			p.Devices = map[string]Device{"box": {Kind: "server", Room: "hall", Feeds: []string{"a1", "b1"}, Speed: new(1.0)}}
			m := model(t, p)
			s, out := rest(t, m)
			in, leaves := 0.0, 0.0
			for _, d := range out.Devices {
				in += d.Out.Feeds[0] + d.Out.Feeds[1]
			}
			if in < 200*600 {
				t.Errorf("%q %q: 201 servers draw %v W", contained, door, in)
			}
			in += 2 * 4000 // the fans of the air handlers
			for _, u := range out.Rooms[0].Units {
				leaves += u.Heat
			}
			for _, l := range out.Loops {
				if l.Heat < 10e3 {
					t.Errorf("%q %q: the doors take %v W", contained, door, l.Heat)
				}
				leaves += l.Heat
			}
			near(t, contained+" "+door+": heat", leaves, in, 1e-4*in)

			later, _ := step(t, m, s, 60)
			near(t, "the room a minute after rest", later.Rooms[0].Air.Room, s.Rooms[0].Air.Room, 1e-3)
			near(t, "a part a minute after rest", later.Devices[7].Inside.Parts[1], s.Devices[7].Inside.Parts[1], 1e-3)
		}
	}
}

// cascade is one device on two feeds, each of which carries it alone for a while, and a small one below that opens at once.
func cascade() Plant {
	return Plant{
		Kinds: Kinds{Breakers: map[string]BreakerKind{"quick": {Points: curve, TestedFrom: &[2]float64{0, 0}}},
			Devices: map[string]DeviceKind{"load": {Parts: map[string]Part{"all": {Busy: 1}},
				Supplies: map[string]Supply{"s1": {Cord: 1, Rated: 1e4}, "s2": {Cord: 2, Rated: 1e4}}}}},
		Feeds: map[string]Feed{"a": {Breaker: "quick", Rating: 1000}, "b": {Breaker: "quick", Rating: 1000}},
		Devices: map[string]Device{"d": {Kind: "load", Feeds: []string{"a", "b"}, Loads: map[string]float64{"all": 1300}},
			"other": {Kind: "load", Feeds: []string{"b", "b"}, Loads: map[string]float64{"all": 100}}},
	}
}

func TestABreakerOpensAtItsInstant(t *testing.T) {
	m := model(t, cascade())
	s, _ := rest(t, m)
	b, err := breaker.New(breaker.Curve{Points: points(curve)}, breaker.Early)
	if err != nil {
		t.Fatal(err)
	}
	opens := b.TripsIn(b.Rest(0.75*0.75), 1.4*1.4)
	if !(opens > 10 && opens < 100 && opens != math.Trunc(opens)) {
		t.Fatalf("it opens after %v s", opens)
	}
	s, out := step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 200)
	want := []Event{{opens, BreakerOpened, "b", 0}, {opens, DeviceDark, "d", 0}, {opens, DeviceDark, "other", 0}}
	if len(out.Events) != 3 || !slices.EqualFunc(out.Events, want, func(a, b Event) bool {
		return a.What == b.What && a.Of == b.Of && math.Abs(a.At-b.At) < 1e-6
	}) {
		t.Errorf("events are %v, want %v", out.Events, want)
	}
	if now := out.Feeds[1]; now.Live || now.Drawn != 0 || m.Seconds(s) != 200 {
		t.Errorf("at %v b is %+v", m.Seconds(s), now)
	}
}

func points(pairs [][2]float64) (all []breaker.Point) {
	for _, p := range pairs {
		all = append(all, breaker.Point{Load: p[0], Seconds: p[1]})
	}
	return all
}

// A breaker that is closed on the load that has opened it opens at once, and the time goes on.
func TestClosedWhileHot(t *testing.T) {
	p := cascade()
	m := model(t, p)
	s, _ := rest(t, m)
	s, _ = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 100)
	hot := s.Feeds.Breakers[1].Heat[0]
	s = act(t, m, s, Act{Do: BreakerOpen, Of: "b"})
	s.Feeds.Breakers[1].Heat = [2]float64{10, 10} // as after a short circuit
	s = act(t, m, s, Act{Do: BreakerClose, Of: "b"})
	next, out := step(t, m, s, 5)
	if len(out.Events) == 0 || out.Events[0] != (Event{100, BreakerOpened, "b", 0}) || m.Seconds(next) != 105 || !(hot > 0) {
		t.Errorf("events are %v at %v", out.Events, m.Seconds(next))
	}
}

func TestHowTimeIsCutChangesNothing(t *testing.T) {
	m := model(t, aHall(2, "cold", "passive"))
	from, _ := rest(t, m)
	from = act(t, m, from, Act{Do: FeedOff, Of: "a1"}, Act{Do: AirHandlerOff, Of: "hall/crah1"}, Act{Do: PumpsRun, Of: "cdu",
		To: new(1.)})
	whole, out := step(t, m, from, 120)
	if !slices.ContainsFunc(out.Events, func(e Event) bool { return e.What == BreakerOpened && e.At != math.Trunc(e.At) }) {
		t.Fatalf("no breaker opened within a step: %v", out.Events)
	}
	pieces, events := from, []Event(nil)
	for _, seconds := range []float64{1, 1, 3, 40, 60, 15} {
		// Through JSON each time, as a program does that saves it.
		var read State
		if err := json.Unmarshal([]byte(asJSON(t, pieces)), &read); err != nil {
			t.Fatal(err)
		}
		pieces, out = step(t, m, read, seconds)
		events = append(events, out.Events...)
	}
	if asJSON(t, pieces) != asJSON(t, whole) {
		t.Error("in pieces and through JSON it ended otherwise")
	}
	_, again := step(t, m, from, 120)
	if !slices.Equal(events, again.Events) {
		t.Errorf("events are %v, want %v", events, again.Events)
	}
	// Go gives the entries of a map in another order each time.
	other := model(t, aHall(2, "cold", "passive"))
	if same, _ := step(t, other, from, 120); asJSON(t, same) != asJSON(t, whole) {
		t.Error("another model of the same plant ended otherwise")
	}
}

// The same with all that happens to power: a program that caps, supplies that go off, batteries, and jobs of both sorts.
func TestHowTimeIsCutChangesNothingForPower(t *testing.T) {
	p := aRow(2100, 3.3)
	change(p.Kinds.Devices, "node", func(k *DeviceKind) {
		for _, name := range []string{"a{1..3}", "b{1..3}"} {
			change(k.Supplies, name, func(s *Supply) { s.HoldUp, s.Retries, s.RetryAfter = 0.02, -1, 5 })
		}
	})
	p.Kinds.UPS = backed(0.008, 0).Kinds.UPS
	p.Kinds.Devices["one"] = plain(1)
	p.Feeds["ups"] = Feed{On: "b", UPS: "box"}
	p.Devices["d{1..2}"] = Device{Kind: "one", Feeds: []string{"ups"}}
	p.Jobs = map[string]Job{"fast": {Of: []string{"n1"}, High: 1, Low: 0.2, Period: 0.7},
		"slow{1..2}": {Of: []string{"d{}"}, High: 300, Low: 100, Period: 3.3, Share: new(0.3)}}
	m := model(t, p)
	from, _ := rest(t, m)
	from = act(t, m, from, Act{Do: FeedOff, Of: "a"})
	was := asJSON(t, from)
	whole, out := step(t, m, from, 60)
	if times(out.Events, CappingCaps) == 0 {
		t.Errorf("nothing was capped: %v", out.Events)
	}
	whole, out = step(t, m, act(t, m, whole, Act{Do: FeedOff, Of: "b"}), 60)
	if times(out.Events, UPSOnBattery) == 0 {
		t.Errorf("no battery: %v", out.Events)
	}
	pieces := from
	for i, seconds := range []float64{1, 2, 17, 40, 1, 9, 50} {
		var read State
		if err := json.Unmarshal([]byte(asJSON(t, pieces)), &read); err != nil {
			t.Fatal(err)
		}
		if i == 4 {
			read = act(t, m, read, Act{Do: FeedOff, Of: "b"})
		}
		pieces, _ = step(t, m, read, seconds)
	}
	if asJSON(t, pieces) != asJSON(t, whole) {
		t.Errorf("in pieces it ended otherwise:\n%s\n%s", asJSON(t, pieces), asJSON(t, whole))
	}
	if asJSON(t, from) != was {
		t.Error("a step changed the state that it was given")
	}

	for name, spoil := range map[string]func(*State){
		"ups":               func(s *State) { s.Feeds.UPS = nil },
		"programs":          func(s *State) { s.Capping = nil },
		"jobs":              func(s *State) { s.Jobs = s.Jobs[1:] },
		"supplies":          func(s *State) { s.Devices[m.byDevice["n1"]].Supplies = nil },
		"a limit":           func(s *State) { s.Devices[m.byDevice["n1"]].Supplies[0].Limit = nil },
		"its window":        func(s *State) { s.Devices[m.byDevice["n1"]].Supplies[0].Limit.Loads = nil },
		"a member":          func(s *State) { s.Capping[0].Loop.Caps = s.Capping[0].Loop.Caps[1:] },
		"what it has read":  func(s *State) { s.Capping[0].Loop.Drawn[0].Values = []float64{1} },
		"charge":            func(s *State) { s.Feeds.UPS[m.byFeed["ups"]].Used = 2 },
		"a gap":             func(s *State) { s.Feeds.UPS[m.byFeed["ups"]].Gap = -1 },
		"a job that stands": func(s *State) { s.Jobs[1].Left = 0 },
	} {
		var bad State
		if err := json.Unmarshal([]byte(asJSON(t, whole)), &bad); err != nil {
			t.Fatal(err)
		}
		spoil(&bad)
		if _, _, err := m.Step(bad, nil, 1); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}

	// A job is played by short steps and goes by its mean in long ones, and a state goes on from either to the other.
	p.Step = new(60.)
	coarse := model(t, p)
	for i, m := range []*Model{coarse, m, coarse} {
		whole, _ = step(t, m, whole, 90)
		near(t, "the time", m.Seconds(whole), 120+90*float64(i+1), 1e-9)
		if played := whole.Jobs[1].Left > 0; played != (m != coarse) {
			t.Errorf("by steps of %v s the slow job is played: %v", m.step, played)
		}
	}
	whole = act(t, m, whole, Act{Do: JobStop, Of: "slow1"})
	if whole, _ = step(t, coarse, whole, 60); !whole.Jobs[1].Stopped {
		t.Error("a job that was stopped runs by another step")
	}
}

// A loop cuts long steps, so that what hangs on it does not swing with it, and soon follows pumps that stop or start.
func TestALoopCutsCoarseSteps(t *testing.T) {
	run := func(length float64) (chips []float64) {
		p := aHall(1, "cold", "passive")
		r := p.Racks["r1-{1..10}"]
		r.Devices["t"] = Device{Kind: "tray", Feeds: []string{"a1"}, Loops: []string{"cdu"}, Load: new(1.)}
		p.Racks["r1-{1..10}"], p.Step = r, &length
		m := model(t, p)
		s, _ := rest(t, m)
		s = act(t, m, s, Act{Do: PumpsRun, Of: "cdu", To: new(0.)})
		for range 3 {
			s, _ = step(t, m, s, 20)
			chips = append(chips, s.Devices[m.byDevice["r1-1/t"]].Inside.Parts[0])
		}
		s = act(t, m, s, Act{Do: PumpsRun, Of: "cdu", To: new(2.)})
		for range 3 {
			s, _ = step(t, m, s, 60)
			chips = append(chips, s.Devices[m.byDevice["r1-1/t"]].Inside.Parts[0])
		}
		return chips
	}
	fine, coarse := run(0.1), run(60)
	for i := range fine {
		near(t, "a chip", coarse[i], fine[i], 3.5)
	}
}

// What a sensor at an inlet shows follows from the model, and is told beside what the device breathes, which is another thing.
func TestTheInletSensorIsTold(t *testing.T) {
	p := aHall(1, "hot", "")
	change(p.Kinds.Devices, "server", func(k *DeviceKind) { k.Misreads = 0.5 })
	change(p.Kinds.Racks, "rack", func(k *RackKind) { k.HotShare = new(0.5) })
	m := model(t, p)
	s, _ := rest(t, m)
	s = act(t, m, s, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: new(0.3)})
	s, out := step(t, m, s, 60)
	got, air := statusOf(t, m, s, out).Devices["r1-1/n1"], s.Devices[m.byDevice["r1-1/n1"]].Air
	near(t, "the sensor", got.InletSensor, air.Sensor, 0)
	if !(got.InletSensor > 20) || math.Abs(got.InletSensor-got.Inlet) < 0.01 {
		t.Errorf("the sensor shows %v, and the device breathes %v", got.InletSensor, got.Inlet)
	}
}

// Steps of 1 s and of 0.1 s agree within what docs/guide.md says.
func TestShorterStepsAgree(t *testing.T) {
	run := func(length float64) (room, part, supply float64) {
		p := aHall(1, "cold", "passive")
		p.Step = &length
		m := model(t, p)
		s, _ := rest(t, m)
		s = act(t, m, s, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: new(0.5)}, Act{Do: PumpsRun, Of: "cdu", To: new(0.)})
		s, _ = step(t, m, s, 60)
		return s.Rooms[0].Air.Aisles[0], s.Devices[0].Inside.Parts[1], s.Loops[0].Coolant.Return
	}
	aisle, part, back := run(1)
	fineAisle, finePart, fineBack := run(0.1)
	if aisle < 21 {
		t.Errorf("the aisle has %v C, and nothing happened", aisle)
	}
	near(t, "the aisle", aisle, fineAisle, 0.1)
	near(t, "a part", part, finePart, 0.2)
	near(t, "the coolant", back, fineBack, 0.2)
}

// A device that somebody else steps, by what Next gives, does what it does when the plant steps it.
func TestADeviceFromOutside(t *testing.T) {
	kind := DeviceKind{Parts: map[string]Part{"chip": {Idle: 100, Busy: 1000, Stores: 1500, Passes: 60, ToAir: 1}},
		Fans:    map[string]Fan{"fan": {Turning: 50}},
		Air:     []Stream{{Flow: 0.08, Stages: []Stage{{Past: []string{"fan", "chip"}}}}},
		Coolant: []Stream{{Flow: 2, Passes: 0.4}}, Stops: 100}
	with := func(kind DeviceKind) Plant {
		p := aHall(1, "cold", "passive")
		p.Kinds.Devices["probe"] = kind
		r := p.Racks["r1-{1..10}"]
		r.Devices = map[string]Device{"n{1..9}": r.Devices["n{1..10}"], "x": {Kind: "probe", Feeds: []string{"a1"},
			Loops: []string{"cdu"}}}
		if !kind.Outside {
			x := r.Devices["x"]
			x.Speed = new(1.0)
			r.Devices["x"] = x
		}
		p.Racks["r1-{1..10}"] = r
		return p
	}
	whole := model(t, with(kind))
	outer := model(t, with(DeviceKind{Outside: true, Circuits: 1, Flow: 0.08, Stops: 100}))
	flow, passes := 2., 0.4 // which are rounded as those of a plant are
	mine, err := inside.New(inside.Spec{Feeds: 1, Line: 0.6, Movers: []inside.Mover{{Turning: 50}},
		Parts: []inside.Part{{Idle: 100, Busy: 1000, Body: inside.Body{Stores: 1500, Passes: 60, ToAir: 1}}},
		Air: []inside.Stream{{Full: 0.08, Exponent: 0.33, Chassis: 0.4, Hole: 0.5, Stages: []inside.Stage{{Movers: []int{0},
			Parts: []inside.Place{{Index: 0}}}}}},
		Coolant: []inside.Stream{{Full: flow * litre, Passes: passes * litre, Capacity: exchanger.Water}}})
	if err != nil {
		t.Fatal(err)
	}
	a, b := whole.Start(20), outer.Start(20)
	bodies := make([]inside.State, len(outer.Devices()))
	for i := range bodies {
		bodies[i] = mine.Start(20)
	}
	for second := range 100 {
		if second == 50 {
			a, b = act(t, whole, a, Act{Do: AirHandlerOff, Of: "hall/crah1"}), act(t, outer, b, Act{Do: AirHandlerOff,
				Of: "hall/crah1"})
		}
		told := Told{}
		for i, name := range outer.Devices() {
			if !strings.HasSuffix(name, "/x") {
				continue
			}
			var out inside.Output
			bodies[i], out, err = mine.Step(bodies[i], inside.Input{PartOn: []bool{true}, MoverOn: []bool{true},
				SupplyOn: []bool{},
				Load:     []float64{1}, Cap: []float64{math.Inf(1)}, Speed: []float64{1}, Edge: outer.Next(b, i)}, 1)
			if err != nil {
				t.Fatal(err)
			}
			told[name] = out.Edge
		}
		a, _ = step(t, whole, a, 1)
		if b, _, err = outer.Step(b, told, 1); err != nil {
			t.Fatal(err)
		}
	}
	if asJSON(t, a.Rooms) != asJSON(t, b.Rooms) || asJSON(t, a.Loops) != asJSON(t, b.Loops) || asJSON(t, a.Feeds) != asJSON(t,
		b.Feeds) {
		t.Errorf("the plants differ:\n%s\n%s", asJSON(t, a.Loops)+asJSON(t, a.Feeds), asJSON(t, b.Loops)+asJSON(t, b.Feeds))
	}
	if a.Rooms[0].Air.Aisles[0] < 21 {
		t.Errorf("nothing happened: %+v", a.Rooms[0].Air)
	}

	for _, told := range []Told{{"r1-1/x": {}}, {"nobody": {}}, {"r1-1/n1": {Feeds: []float64{1, 1}}},
		{"r1-1/x": {Feeds: []float64{math.NaN()}, Coolant: make([]edge.Branch, 1)}},
		{"r1-1/x": {Feeds: []float64{-1}, Coolant: make([]edge.Branch, 1)}}} {
		if _, _, err := outer.Step(b, told, 1); err == nil {
			t.Errorf("%v was taken", told)
		}
	}
	// It is dark once its feed is, though its owner still says that it draws.
	b = act(t, outer, b, Act{Do: FeedOff, Of: "a1"})
	_, out := step(t, outer, b, 1)
	if i := outer.byDevice["r1-1/x"]; out.Devices[i].Out.Feeds[0] != 0 || out.Devices[i].Live {
		t.Errorf("%+v", out.Devices[i])
	}
}

// The numbers of a Plant reach the packages below in their units.
func TestUnits(t *testing.T) {
	p := aHall(1, "cold", "passive")
	r := p.Racks["r1-{1..10}"]
	r.Devices["t"] = Device{Kind: "tray", Feeds: []string{"a1"}, Loops: []string{"cdu"}}
	p.Kinds.Racks["rack"] = RackKind{Manifold: &Drop{Flow: 60, Drop: 30}}
	l := p.Loops["cdu"]
	l.Hold, l.Held = "pressure", new(20.)
	p.Loops["cdu"] = l
	kind := p.Kinds.Loops["cdu"]
	kind.Unit, kind.Common = &Drop{Flow: 100, Drop: 20}, &Drop{Flow: 100, Drop: 5}
	kind.Exchanger = Exchanger{Watts: 100e3, Difference: 10, Flow: 500, Water: 600}
	p.Kinds.Loops["cdu"] = kind
	m := model(t, p)
	_, out := rest(t, m)
	near(t, "the pressure that is held, Pa", out.Loops[0].Beyond, 20e3, 1e-6)
	spec := m.loops[0].spec
	near(t, "the volume, m3", spec.Volume, 0.3, 1e-15)
	near(t, "the head, Pa", spec.Pump.Head, 200e3, 1e-9)
	near(t, "the drop of the unit, Pa", spec.Unit.Drop, 20e3, 1e-9)
	near(t, "its flow, m3/s", spec.Unit.Flow, 100./60000, 1e-15)
	near(t, "the exponent", spec.Exponent, 1.7, 0)
	if len(spec.Manifolds) != 10 || len(spec.Branches) != 20 {
		t.Errorf("%d manifolds and %d branches", len(spec.Manifolds), len(spec.Branches))
	}
	passes := spec.Exchanger.Passes(exchanger.Of(500./60000, exchanger.Water), exchanger.Of(0.01, exchanger.Water))
	near(t, "what the exchanger passes, W/K", passes, 10e3, 1e-6)
	near(t, "a share of hot air that is left out", m.racks[0].kind.HotShare, 0.2, 0)
}

func TestFilledAndOrigins(t *testing.T) {
	p := aHall(1, "", "")
	p.Kinds.Loops, p.Kinds.Doors = nil, nil
	delete(p.Kinds.Devices, "tray")
	kind := p.Kinds.Racks["rack"]
	kind.HotShare, kind.Origin = nil, Origin{From: Published, Except: map[string]From{"gap": Measured}}
	p.Kinds.Racks["rack"] = kind
	m := model(t, p)
	filled := map[string]float64{}
	for _, f := range m.Filled() {
		filled[f.Place] = f.Is
	}
	want := map[string]float64{"/step": 1, "/kinds/racks/rack/hotShare": 0.2, "/kinds/breakers/row/testedFrom/0": 0,
		"/kinds/breakers/row/testedFrom/1": 1, "/kinds/devices/server/line": 0.6, "/kinds/devices/server/air/0/exponent": 0.33,
		"/kinds/devices/server/air/0/walls": 0.7, "/kinds/devices/server/air/0/chassis": 0.4,
		"/kinds/devices/server/air/0/hole":                 0.5,
		"/kinds/devices/server/fans/fan{1..2}/curve/rises": 0.02, "/kinds/devices/server/fans/fan{1..2}/curve/falls": 0.005,
		"/kinds/devices/server/parts/cpu/clockExponent":       2,
		"/kinds/devices/server/parts/gpu{1..2}/clockExponent": 2, "/kinds/airHandlers/crah/coil/exponent": 0.7,
		"/kinds/airHandlers/crah/coil/waterExponent": 0.7, "/kinds/airHandlers/crah/coil/waterPart": 0.5,
		"/rooms/hall/dewPoint": 10, "/rooms/hall/airHandlers/crah{1..1}/speed": 1}
	if !reflect.DeepEqual(filled, want) {
		t.Errorf("filled in are %v, want %v", filled, want)
	}
	got := m.Origins()
	if got[Published] != 1 || got[Measured] != 1 || got[Unstated] < 40 || len(got) != 3 {
		t.Errorf("numbers by their origin: %v", got)
	}
	groups := m.Stated()
	if i := slices.IndexFunc(groups, func(g Stated) bool { return g.Place == "/kinds/racks/rack" }); i < 0 ||
		!reflect.DeepEqual(groups[i].By, map[From]int{Published: 1, Measured: 1}) {
		t.Errorf("by place: %v", groups)
	}
}

func TestEvents(t *testing.T) {
	p := aHall(1, "", "")
	m := model(t, p)
	s, out := rest(t, m)
	if len(out.Events) != 0 {
		t.Fatalf("at rest: %v", out.Events)
	}
	at := func(events []Event, what What, of string) float64 {
		for _, e := range events {
			if e.What == what && e.Of == of {
				return e.At
			}
		}
		return math.Inf(1)
	}
	s, out = step(t, m, act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah1"}, Act{Do: FanOff, Of: "r1-3/n4"}), 1800)
	inlet, part := at(out.Events, InletOver, "r1-1/n1"), at(out.Events, PartOver, "r1-3/n4/gpu2")
	if !(inlet > 5 && inlet < 1800 && part < 1800) || at(out.Events, PartUnder, "r1-3/n4/gpu2") < 1e9 {
		t.Errorf("over their limits after %v and %v", inlet, part)
	}
	_, out = step(t, m, act(t, m, s, Act{Do: AirHandlerOn, Of: "hall/crah1"}, Act{Do: FanOn, Of: "r1-3/n4"}), 1800)
	if back := at(out.Events, PartUnder, "r1-3/n4/gpu2"); !(back > 1800 && back < 3600) || at(out.Events, InletUnder,
		"r1-1/n1") > 3600 {
		t.Errorf("it is well again after %v: %v", back, out.Events)
	}
}

func TestActs(t *testing.T) {
	p := aHall(1, "cold", "passive")
	p.Kinds.Doors["fans"] = DoorKind{Coil: Exchanger{UA: 1925, Flow: 1.11, Water: 40}, Stores: 50e3, Drag: [2]float64{2.5, 6.8},
		Passes: 6, Push: 10, Fans: 300}
	r := p.Racks["r1-{1..10}"]
	r.Door, r.DoorFeed = "fans", "b1"
	p.Racks["r1-{1..10}"] = r
	m := model(t, p)
	s, _ := rest(t, m)
	was := asJSON(t, s)
	n1, rack, unit := m.byDevice["r1-1/n1"], 0, 0
	// These have tests of their own, with a plant that has such things.
	seen := map[Verb]bool{SupplyReset: true, UPSReset: true, CappingOff: true, CappingOn: true, JobStop: true, JobStart: true,
		ChillerOff: true, ChillerOn: true, ProbeOff: true, ProbeOn: true, ProbeStick: true, SupplyFail: true, SupplyMend: true}
	for _, c := range []struct {
		act   Act
		after []Act // which then is undone
		get   func(State, Output) float64
		up    bool
	}{
		{Act{FeedOff, "a1", nil}, []Act{{FeedOn, "a1", nil}}, func(_ State,
			o Output) float64 {
			return o.Feeds[m.byFeed["b1"]].Drawn
		}, true},
		{Act{BreakerOpen, "a1", nil}, []Act{{BreakerClose, "a1", nil}},
			func(_ State, o Output) float64 { return o.Feeds[m.byFeed["b1"]].Drawn }, true},
		{Act{AirHandlerOff, "hall/crah1", nil}, []Act{{AirHandlerOn, "hall/crah1", nil}},
			func(_ State, o Output) float64 { return o.Rooms[0].Units[unit].Flow }, false},
		{Act{AirHandlerSpeed, "hall/crah1", new(0.5)}, []Act{{AirHandlerSpeed, "hall/crah1", new(1.)}},
			func(_ State, o Output) float64 { return o.Rooms[0].Units[unit].Flow }, false},
		{Act{AirHandlerSet, "hall/crah1", new(25.)}, []Act{{AirHandlerSet, "hall/crah1", new(20.)}},
			func(_ State, o Output) float64 { return o.Rooms[0].Units[unit].Supply }, true},
		{Act{WaterFlow, "hall/crah1", new(0.)}, []Act{{WaterFlow, "hall/crah1", new(600.)}},
			func(_ State, o Output) float64 { return o.Rooms[0].Units[unit].Supply }, true},
		{Act{FanOff, "r1-1/n1/fan1", nil}, []Act{{FanOn, "r1-1/n1/fan1", nil}},
			func(_ State, o Output) float64 { return o.Devices[n1].Out.Speed }, false},
		{Act{FanSpeed, "r1-1/n1", new(0.5)}, []Act{{FanSpeed, "r1-1/n1", new(1.)}},
			func(_ State, o Output) float64 { return o.Devices[n1].Out.Speed }, false},
		{Act{FanCurve, "r1-1/n1", nil}, []Act{{FanSpeed, "r1-1/n1", new(1.)}},
			func(_ State, o Output) float64 { return o.Devices[n1].Out.Speed }, false},
		{Act{PumpsRun, "cdu", new(1.)}, []Act{{PumpsRun, "cdu", new(2.)}}, func(_ State,
			o Output) float64 {
			return o.Loops[0].Flow
		}, false},
		{Act{PumpsHold, "cdu", new(0.5)}, []Act{{PumpsHold, "cdu", new(1.)}}, func(_ State,
			o Output) float64 {
			return o.Loops[0].Flow
		}, false},
		{Act{LoopSet, "cdu", new(20.)}, []Act{{LoopSet, "cdu", new(18.)}},
			func(s State, _ Output) float64 { return s.Loops[0].Coolant.Supply }, true},
		{Act{PumpOff, "cdu/2", nil}, []Act{{PumpOn, "cdu/2", nil}}, func(_ State, o Output) float64 { return o.Loops[0].Flow },
			false},
		{Act{PumpOff, "cdu", nil}, []Act{{PumpOn, "cdu/1", nil}, {PumpOn, "cdu", nil}},
			func(s State, _ Output) float64 { return float64(m.Pumps(s)[0]) }, false},
		{Act{WaterTemperature, "cdu", new(25.)}, []Act{{WaterTemperature, "cdu", new(12.)}},
			func(s State, _ Output) float64 { return s.Loops[0].Coolant.Supply }, true},
		{Act{DoorOpen, "r1-1", nil}, []Act{{DoorShut, "r1-1", nil}}, func(_ State,
			o Output) float64 {
			return o.Rooms[0].Racks[rack].Out
		}, true},
		{Act{DoorStopWater, "r1-1", nil}, []Act{{DoorStartWater, "r1-1", nil}},
			func(_ State, o Output) float64 { return o.Rooms[0].Racks[rack].Heat }, false},
		{Act{DoorSpeed, "r1-1", new(0.)}, []Act{{DoorSpeed, "r1-1", new(1.)}},
			func(_ State, o Output) float64 { return o.Rooms[0].Racks[rack].Fans }, false},
		{Act{AisleOpen, "hall/c1", nil}, []Act{{AisleShut, "hall/c1", nil}},
			func(_ State, o Output) float64 { return math.Abs(o.Rooms[0].Aisles[0].Push) }, false},
		{Act{DeviceOff, "r1-1/n1", nil}, []Act{{DeviceOn, "r1-1/n1", nil}},
			func(_ State, o Output) float64 { return o.Devices[n1].Out.Feeds[0] }, false},
		{Act{Load, "r1-1/n1/gpu2", new(1.)}, []Act{{Load, "r1-1/n1/gpu2", new(0.6)}},
			func(_ State, o Output) float64 { return o.Devices[n1].Out.Feeds[0] }, true},
		{Act{Cap, "r1-1/n1", new(100.)}, []Act{{Uncap, "r1-1/n1", nil}},
			func(_ State, o Output) float64 { return o.Devices[n1].Out.Feeds[0] }, false},
	} {
		value := func(s State) float64 {
			if c.act.Do == AirHandlerSet || c.act.Do == WaterFlow || c.act.Do == WaterTemperature {
				next, out := step(t, m, s, 60)
				return c.get(next, out)
			}
			next, _ := step(t, m, s, 1)
			next, out := step(t, m, next, 1)
			return c.get(next, out)
		}
		seen[c.act.Do] = true
		done := act(t, m, s, c.act)
		before, after := value(s), value(done)
		if c.up && !(after > before+1e-3) || !c.up && !(after < before-1e-6) {
			t.Errorf("%s: it was %v and is %v", c.act.Do, before, after)
		}
		first, is := done, asJSON(t, done)
		for _, a := range c.after {
			seen[a.Do] = true
			done = act(t, m, done, a)
		}
		if asJSON(t, first) != is {
			t.Errorf("%s changed the state that it was given", c.after[0].Do)
		}
		if asJSON(t, done) != was {
			t.Errorf("%s: %s does not undo it", c.act.Do, c.after[0].Do)
		}
	}
	if asJSON(t, s) != was {
		t.Error("an act or a step changed the state that it was given")
	}
	for _, v := range Verbs() {
		if !seen[v.Do] || v.Of == "" {
			t.Errorf("no test does %s, or it does not say to what it is done", v.Do)
		}
	}

	for _, a := range []Act{{"feed/burn", "a1", nil}, {FeedOff, "c1", nil}, {FeedOff, "a1", new(1.)}, {Load, "r1-1/n1", nil},
		{Load, "r1-1/n1", new(1.5)}, {Load, "r1-1/n1/gpu3", new(1.)}, {Load, "r1-1/n1", new(math.NaN())}, {Load, "x", new(1.)},
		{FanSpeed, "r1-1/n1", new(1.1)}, {PumpsRun, "cdu", new(3.)}, {PumpsRun, "cdu", new(0.5)}, {PumpsHold, "cdu", new(2.)},
		{PumpOff, "cdu/0", nil}, {PumpOff, "cdu/3", nil}, {PumpOff, "cdu/01", nil}, {PumpOff, "x/1", nil},
		{BreakerOpen, "1-main", nil}, {AirHandlerOff, "crah1", nil}, {AirHandlerSet, "hall/crah1", new(1000.)},
		{WaterFlow, "hall/crah1", new(-1.)}, {WaterFlow, "nowhere", new(1.)}, {AisleOpen, "hall/h1", nil}, {DoorOpen, "r2-1",
			nil},
		{Cap, "r1-1/n1", new(-1.)}, {FeedOff, "a{1..", nil}, {SupplyReset, "r1-1/n1", nil}, {SupplyReset, "r1-1/n1/gpu1", nil},
		{UPSReset, "a1", nil}, {CappingOff, "a1", nil}, {JobStop, "a1", nil}} {
		if _, err := m.Act(s, Act{Do: FeedOff, Of: "a1"}, a); err == nil || !strings.HasPrefix(err.Error(), string(a.Do)+" of ") {
			t.Errorf("%v: %v", a, err)
		}
	}
	slow := act(t, m, s, Act{Do: FanSpeed, Of: "r1-{1..2}/n{3..4}", To: new(0.5)})
	for i, name := range m.Devices() {
		ok := slices.Contains([]string{"r1-1/n3", "r1-1/n4", "r1-2/n3", "r1-2/n4"}, name)
		if (slow.Devices[i].Speeds[0] == 0.5) != ok {
			t.Errorf("two ranges: %s has the speeds %v", name, slow.Devices[i].Speeds)
		}
	}
	if _, err := m.Act(s, Act{Do: FeedOff, Of: "a{1..60000}{1..60000}"}); err == nil {
		t.Error("an act may name anything")
	}
	open := act(t, m, s, Act{Do: DoorOpen, Of: "r1-{2..3}"})
	if d := open.Rooms[0].Doors; d[0].Open || !d[1].Open || !d[2].Open || d[3].Open {
		t.Errorf("a range opened %v", d)
	}
}

// Losing the feed of a thing stops it: a pump, an air handler, the fans of a door.
func TestWhatHangsOnAFeed(t *testing.T) {
	m := model(t, aHall(1, "", "passive"))
	s, before := rest(t, m)
	s = act(t, m, s, Act{Do: FeedOff, Of: "1-main"})
	s, _ = step(t, m, s, 1)
	s, out := step(t, m, s, 1)
	if flow := out.Rooms[0].Units[0].Flow; flow != 0 {
		t.Errorf("the air handler moves %v", flow)
	}
	if now, was := out.Loops[0].Flow, before.Loops[0].Flow; !(now > 0 && now < was) {
		t.Errorf("one of two pumps moves %v, and both %v", now, was)
	}
	// 4000 W of the fan and 2000 W of a pump on top of the row.
	near(t, "the first main before", before.Feeds[m.byFeed["1-main"]].Drawn-before.Feeds[m.byFeed["a1"]].Drawn, 6000, 1e-9)
	near(t, "the second main now", out.Feeds[m.byFeed["2-main"]].Drawn-out.Feeds[m.byFeed["b1"]].Drawn, 2000, 1e-9)
	if out.Feeds[m.byFeed["1-main"]].Drawn != 0 {
		t.Error("a dead feed draws")
	}
	if got := m.Pumps(s); !slices.Equal(got, []int{1}) {
		t.Errorf("%v pumps run", got)
	}
	s, out = step(t, m, act(t, m, s, Act{Do: PumpOff, Of: "cdu/2"}), 1)
	near(t, "the second main with its pump off", out.Feeds[m.byFeed["2-main"]].Drawn, out.Feeds[m.byFeed["b1"]].Drawn, 1e-9)
	if got := m.Pumps(s); !slices.Equal(got, []int{0}) {
		t.Errorf("%v pumps run once the other is off", got)
	}
}

// As many pumps run as are wanted, as long as there are enough that can: one that waits takes over from one that stands, or that
// has lost its feed, and draws from its own feed.
func TestAPumpThatWaitsTakesOver(t *testing.T) {
	p := aHall(1, "", "passive")
	l := p.Loops["cdu"]
	l.Running = new(1)
	p.Loops["cdu"] = l
	m := model(t, p)
	s, before := rest(t, m)
	pumps := func(out Output) [2]float64 { // what they draw: the fan of the air handler hangs on the first main too
		return [2]float64{out.Feeds[m.byFeed["1-main"]].Drawn - out.Feeds[m.byFeed["a1"]].Drawn,
			out.Feeds[m.byFeed["2-main"]].Drawn - out.Feeds[m.byFeed["b1"]].Drawn}
	}
	if got := pumps(before); got != [2]float64{6000, 0} {
		t.Fatalf("the first pump alone draws %v", got)
	}
	for _, c := range []struct {
		name  string
		acts  []Act
		draw  [2]float64
		moves bool
	}{
		{"the first stands", []Act{{PumpOff, "cdu/1", nil}}, [2]float64{4000, 2000}, true},
		{"the first has no feed", []Act{{FeedOff, "1-main", nil}}, [2]float64{0, 2000}, true},
		{"the one that waits stands", []Act{{PumpOff, "cdu/2", nil}}, [2]float64{6000, 0}, true},
		{"the first is back", []Act{{PumpOff, "cdu/1", nil}, {PumpOn, "cdu/1", nil}}, [2]float64{6000, 0}, true},
		{"none is left", []Act{{PumpOff, "cdu/1", nil}, {FeedOff, "2-main", nil}}, [2]float64{4000, 0}, false},
	} {
		next, _ := step(t, m, act(t, m, s, c.acts...), 1)
		next, out := step(t, m, next, 1)
		got := pumps(out)
		near(t, c.name+": the first main", got[0], c.draw[0], 1e-9)
		near(t, c.name+": the second main", got[1], c.draw[1], 1e-9)
		if run := m.Pumps(next)[0]; (run == 1) != c.moves || run > 1 {
			t.Errorf("%s: %d run", c.name, run)
		}
		if want := map[bool]float64{true: before.Loops[0].Flow}[c.moves]; math.Abs(out.Loops[0].Flow-want) > 1e-9 {
			t.Errorf("%s: %v m3/s, want %v", c.name, out.Loops[0].Flow, want)
		}
	}
}

// An air handler that hangs on a loop gives its heat to it, and warms once the pumps stand.
func TestAnAirHandlerOnALoop(t *testing.T) {
	p := aHall(1, "", "passive")
	change(p.Rooms, "hall", func(r *Room) {
		change(r.AirHandlers, "crah{1..1}", func(a *AirHandler) { a.Loop, a.Water = "cdu", nil })
	})
	m := model(t, p)
	s, out := rest(t, m)
	doors := 0.0
	for _, r := range out.Rooms[0].Racks {
		doors += r.Heat
	}
	unit := out.Rooms[0].Units[0]
	if !(unit.Heat > 1000) {
		t.Fatalf("the air handler gives %v W to the loop", unit.Heat)
	}
	near(t, "the heat of the loop", out.Loops[0].Heat, doors+unit.Heat, 0.1)
	if _, err := m.Act(s, Act{Do: WaterFlow, Of: "hall/crah1", To: new(1.)}); err == nil {
		t.Error("it has a water of its own")
	}
	s, _ = step(t, m, act(t, m, s, Act{Do: PumpsRun, Of: "cdu", To: new(0.)}), 1)
	if _, out = step(t, m, s, 1); out.Rooms[0].Units[0].Heat != 0 || !(out.Rooms[0].Units[0].Supply > unit.Supply+0.5) {
		t.Errorf("with no pump: %+v, and before %+v", out.Rooms[0].Units[0], unit)
	}
}

// Pumps hold a flow or a pressure in the units of the file, whatever hangs on them.
func TestWhatPumpsHold(t *testing.T) {
	for _, c := range []struct {
		hold       string
		held, then float64
		get        func(*LoopStatus) float64
	}{
		{"flow", 40, 30, func(l *LoopStatus) float64 { return l.Flow }},
		{"pressure", 50, 40, func(l *LoopStatus) float64 { return l.Push }},
	} {
		p := aHall(1, "", "passive")
		change(p.Loops, "cdu", func(l *Loop) { l.Hold, l.Held = c.hold, &c.held })
		m := model(t, p)
		s, out := rest(t, m)
		is := statusOf(t, m, s, out).Loops["cdu"]
		near(t, c.hold, c.get(is), c.held, 1e-6)
		if !(is.Speed > 0 && is.Speed < 1) {
			t.Errorf("%s: the pumps run at %v, so nothing is held", c.hold, is.Speed)
		}
		s, out = step(t, m, act(t, m, s, Act{Do: PumpsHold, Of: "cdu", To: &c.then}), 1)
		near(t, c.hold+" after an act", c.get(statusOf(t, m, s, out).Loops["cdu"]), c.then, 1e-6)
	}
}

// What a kind says of its air, and of the clock of a part, comes to the model as it is.
func TestTheNumbersOfAKind(t *testing.T) {
	made := func(how func(*DeviceKind)) (*Model, *device) {
		p := aHall(1, "", "")
		change(p.Kinds.Devices, "server", how)
		m := model(t, p)
		return m, &m.devices[0]
	}
	_, d := made(func(k *DeviceKind) { k.Line, k.Misreads, k.Intake = new(0.3), 0.2, &Intake{Flow: 0.05, Stops: 90} })
	if want := (edge.Face{Total: edge.Passage{Full: 0.08, Stops: 100, Line: 0.3}, Intake: edge.Passage{Full: 0.05, Stops: 90,
		Line: 0.3}, Misreads: 0.2}); d.kind.face != want {
		t.Errorf("its face is %+v, want %+v", d.kind.face, want)
	}
	clock := func(exponent float64) float64 {
		m, _ := made(func(k *DeviceKind) { change(k.Parts, "gpu{1..2}", func(p *Part) { p.ClockExponent = &exponent }) })
		s, _ := rest(t, m)
		_, out := step(t, m, act(t, m, s, Act{Do: Cap, Of: "r1-1/n1/gpu1", To: new(120.)}), 1)
		return out.Devices[0].Inside.Power.Parts[m.devices[0].kind.partAt(t, "gpu1")].Clock
	}
	if one, three := clock(1), clock(3); !(one < 0.9 && three > one+0.05) {
		t.Errorf("under one cap the clock is %v with the exponent 1, and %v with 3", one, three)
	}
}

func (k *deviceKind) partAt(t *testing.T, name string) int {
	t.Helper()
	i := slices.Index(k.parts, name)
	if i < 0 {
		t.Fatalf("there is no part %s", name)
	}
	return i
}

// A cap on one part leaves the one beside it alone, and the last one that is taken off leaves no list.
func TestACapOnOnePart(t *testing.T) {
	m := model(t, aHall(1, "", ""))
	s, before := rest(t, m)
	one, two := m.devices[0].kind.partAt(t, "gpu1"), m.devices[0].kind.partAt(t, "gpu2")
	capped := act(t, m, s, Act{Do: Cap, Of: "r1-1/n1/gpu1", To: new(120.)})
	_, out := step(t, m, capped, 1)
	now, was := out.Devices[0].Inside.Power.Parts, before.Devices[0].Inside.Power.Parts
	near(t, "the one with a cap", now[one].Watts, 120, 1e-9)
	near(t, "the one without", now[two].Watts, was[two].Watts, 0.01)
	if both := act(t, m, capped, Act{Do: Cap, Of: "r1-1/n1/gpu2", To: new(130.)},
		Act{Do: Uncap, Of: "r1-1/n1/gpu1", To: nil}); len(both.Devices[0].Caps) == 0 {
		t.Error("taking off one cap took off both")
	} else if none := act(t, m, both, Act{Do: Uncap, Of: "r1-1/n1/gpu2"}); none.Devices[0].Caps != nil {
		t.Errorf("no cap is left, and there is %v", none.Devices[0].Caps)
	}
}

// The status has the units of the file, and a door and a coolant only where there is one.
func TestStatusHasTheUnitsOfTheFile(t *testing.T) {
	p := aHall(1, "", "passive")
	change(p.Racks, "r1-{1..10}", func(r *Rack) {
		r.Devices["t"] = Device{Kind: "tray", Feeds: []string{"a1"}, Loops: []string{"cdu"}}
	})
	m := model(t, p)
	s, out := rest(t, m)
	st := statusOf(t, m, s, out)
	near(t, "the flow of the loop, l/min", st.Loops["cdu"].Flow, out.Loops[0].Flow*60000, 1e-9)
	near(t, "the push, kPa", st.Loops["cdu"].Push, out.Loops[0].Push/1000, 1e-9)
	if tray := st.Devices["r1-1/t"]; len(tray.Coolant) != 1 || !(tray.Coolant[0] > 0.1 && tray.Coolant[0] < 100) ||
		tray.Flow != nil {
		t.Errorf("a tray has %+v", tray)
	}
	if n := st.Devices["r1-1/n1"]; n.Coolant != nil || n.Flow == nil {
		t.Errorf("a server with air alone has %+v", n)
	}
	if door := st.Racks["r1-1"].Door; door == nil || *door != out.Rooms[0].Racks[0].Heat || *door == 0 {
		t.Errorf("the door gives %v W to its water", door)
	}
	m = model(t, aHall(1, "", ""))
	s, out = rest(t, m)
	if st := statusOf(t, m, s, out); st.Racks["r1-1"].Door != nil || len(st.Loops) != 0 {
		t.Errorf("without a door: %+v", st.Racks["r1-1"])
	}
}

// A call that ends with a step makes no difference, so there has to be a way to know where one does.
func TestWholeSteps(t *testing.T) {
	p := backed(0, 0)
	p.Step = new(0.7)
	m := model(t, p)
	s := m.Start(20)
	for _, c := range []struct{ into, seconds, want float64 }{
		{0, 0.5, 0}, {0, 0.7, 0.7}, {0, 2, 1.4}, {0.3, 0.3, 0}, {0.3, 0.4, 0.4}, {0.3, 1.5, 1.1}} {
		at := s
		if c.into > 0 {
			at, _ = step(t, m, s, c.into)
		}
		near(t, "whole steps", m.WholeSteps(at, c.seconds), c.want, 1e-12)
	}
}

func TestFeedsOnWhichNothingHangs(t *testing.T) {
	p := aHall(1, "cold", "passive")
	p.Feeds["x{1..2}"], p.Feeds["before-x"] = Feed{On: "before-x"}, Feed{}
	for name, on := range map[string]string{"door": "", "unit": "before-unit", "before-unit": "", "pump": "", "cord": ""} {
		p.Feeds[name] = Feed{On: on}
	}
	r := p.Racks["r1-{1..10}"]
	r.DoorFeed = "door"
	p.Racks["r1-{1..10}"] = r
	unit := p.Rooms["hall"].AirHandlers["crah{1..1}"]
	unit.Feed = "unit"
	p.Rooms["hall"].AirHandlers["crah{1..1}"] = unit
	l := p.Loops["cdu"]
	l.Feeds = []string{"a1", "pump"}
	p.Loops["cdu"] = l
	p.Devices = map[string]Device{"alone": {Kind: "server", Room: "hall", Feeds: []string{"cord", "a1"}, Speed: new(1.0)}}
	if got, want := model(t, p).Unused(), []string{"before-x", "x1", "x2"}; !slices.Equal(got, want) {
		t.Errorf("nothing hangs on %q, want %q", got, want)
	}
}

func TestNoRest(t *testing.T) {
	m := model(t, aHall(1, "", ""))
	s := act(t, m, m.Start(20), Act{Do: AirHandlerOff, Of: "hall/crah1"})
	if _, _, err := m.Rest(s, nil); !errors.Is(err, ErrNoRest) || !strings.Contains(err.Error(), "hall") {
		t.Errorf("a hall that nothing cools: %v", err)
	}
	p := aHall(1, "", "passive") // which is cooled by a loop alone, and that loop by nothing
	change(p.Rooms, "hall", func(r *Room) {
		change(r.AirHandlers, "crah{1..1}", func(a *AirHandler) { a.Loop, a.Water = "cdu", nil })
	})
	change(p.Loops, "cdu", func(l *Loop) { l.Water.Flow = 0 })
	m = model(t, p)
	if _, _, err := m.Rest(m.Start(20), nil); !errors.Is(err, ErrNoRest) {
		t.Errorf("a loop that nothing cools: %v", err)
	}
	p = cascade()
	kind := p.Kinds.Devices["load"]
	kind.Parts = map[string]Part{"all": {Busy: 1, Stores: 100}}
	p.Kinds.Devices["load"] = kind
	m = model(t, p)
	if _, _, err := m.Rest(m.Start(20), nil); !errors.Is(err, ErrNoRest) {
		t.Errorf("a part that nothing cools: %v", err)
	}
}

func TestAnOpenBreakerStaysOpenAtRest(t *testing.T) {
	m := model(t, cascade())
	s := act(t, m, m.Start(20), Act{Do: BreakerOpen, Of: "a"})
	s, out, err := m.Rest(s, nil)
	if err != nil || !s.Feeds.Breakers[0].Open || s.Feeds.Breakers[1].Open || out.Feeds[1].Drawn != 1400 || out.Feeds[0].Live {
		t.Errorf("%+v, %+v, %v", s.Feeds, out.Feeds, err)
	}
	st := statusOf(t, m, s, out)
	if b := st.Feeds["b"].Breaker; b.OpensEarly == nil || *b.OpensEarly > 100 || math.Abs(b.Load-1.4) > 1e-9 || b.OutsidePoints {
		t.Errorf("the breaker that has it all: %+v", b)
	}
	if b := st.Feeds["a"].Breaker; !b.Open || b.OpensEarly != nil {
		t.Errorf("the open one: %+v", b)
	}
}

func TestStates(t *testing.T) {
	m := model(t, aHall(1, "cold", "passive"))
	good, _ := rest(t, m)
	for name, spoil := range map[string]func(*State){
		"feeds":        func(s *State) { s.On = nil },
		"breakers":     func(s *State) { s.Feeds.Breakers = s.Feeds.Breakers[1:] },
		"devices":      func(s *State) { s.Devices = s.Devices[1:] },
		"rooms":        func(s *State) { s.Rooms = nil },
		"loops":        func(s *State) { s.Loops = nil },
		"loads":        func(s *State) { s.Devices[3].Loads = nil },
		"caps":         func(s *State) { s.Devices[3].Caps = []float64{1} },
		"speeds":       func(s *State) { s.Devices[3].Speeds = nil },
		"fans":         func(s *State) { s.Devices[3].FansOut = []bool{true} },
		"marks":        func(s *State) { s.Devices[3].Marks.Parts = []bool{true} },
		"pumps out":    func(s *State) { s.Loops[0].Out = []bool{true} },
		"bodies":       func(s *State) { s.Devices[3].Inside.Parts = nil },
		"aisles":       func(s *State) { s.Rooms[0].Air.Aisles = nil },
		"opened":       func(s *State) { s.Rooms[0].Opened = nil },
		"gave":         func(s *State) { s.Rooms[0].Gave = nil },
		"gave, shut":   func(s *State) { s.Rooms[0].Gave[0] = 5 },
		"air handlers": func(s *State) { s.Rooms[0].AirHandlers = nil },
		"doors":        func(s *State) { s.Rooms[0].Doors = nil },
		"metal":        func(s *State) { s.Rooms[0].Air.Doors = nil },
		"flows":        func(s *State) { s.Loops[0].Flows = nil },
		"pumps":        func(s *State) { s.Loops[0].Running = 3 },
		"no number":    func(s *State) { s.Rooms[0].Air.Room = math.NaN() },
		"time":         func(s *State) { s.Into = 2 },
	} {
		var bad State
		if err := json.Unmarshal([]byte(asJSON(t, good)), &bad); err != nil {
			t.Fatal(err)
		}
		if _, _, err := m.Step(bad, nil, 1); err != nil {
			t.Fatal(err)
		}
		spoil(&bad)
		if _, _, err := m.Step(bad, nil, 1); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
	for _, seconds := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		if _, _, err := m.Step(good, nil, seconds); err == nil {
			t.Errorf("a step of %v s was taken", seconds)
		}
	}
}

// A state goes to a plant whose numbers differ, and to none that has something else in it, though there be as much of it.
func TestAStateOfAnotherPlant(t *testing.T) {
	of := func(change func(*Plant)) *Model {
		p := aHall(1, "cold", "passive")
		p.Feeds["spare"] = Feed{}
		change(&p)
		return model(t, p)
	}
	was, _ := rest(t, of(func(*Plant) {}))
	for name, c := range map[string]struct {
		change func(*Plant)
		takes  bool
	}{
		"a number": {func(p *Plant) {
			hall := p.Rooms["hall"]
			hall.Volume++
			p.Rooms["hall"] = hall
		}, true},
		"a feed":         {func(p *Plant) { renamed(p.Feeds, "spare", "zero") }, false},
		"an air handler": {func(p *Plant) { renamed(p.Rooms["hall"].AirHandlers, "crah{1..1}", "else") }, false},
		"a device":       {func(p *Plant) { renamed(p.Racks["r1-{1..10}"].Devices, "n{1..10}", "m{1..10}") }, false},
	} {
		if _, _, err := of(c.change).Step(was, nil, 1); (err == nil) != c.takes {
			t.Errorf("%s: it gives %v", name, err)
		}
	}
}

func renamed[V any](all map[string]V, from, to string) { all[to] = all[from]; delete(all, from) }

// Racks in no aisle breathe the room, and a device in no room has air of its own.
func TestWithoutAisles(t *testing.T) {
	p := aHall(1, "", "")
	r := p.Racks["r1-{1..10}"]
	r.Cold, r.Hot = "", ""
	p.Racks["r1-{1..10}"] = r
	p.Devices = map[string]Device{"alone": {Kind: "server", Feeds: []string{"a1", "b1"}, Air: new(30.), Speed: new(1.0)}}
	m := model(t, p)
	if m.racks[0].kind.Cold != room.Open {
		t.Error("it is in an aisle")
	}
	s, out := rest(t, m)
	st := statusOf(t, m, s, out)
	near(t, "the inlet of one in the room", st.Devices["r1-1/n1"].Inlet, st.Rooms["hall"].Temperature, 1e-9)
	near(t, "that of one alone", st.Devices["alone"].Inlet, 30, 0)
	near(t, "its flow", *st.Devices["alone"].Flow, 0.08, 1e-9)
	if gpu := st.Devices["alone"].Parts["gpu1"]; gpu < 40 {
		t.Errorf("its part has %v C", gpu)
	}
}

func BenchmarkStep(b *testing.B) {
	for _, c := range []struct{ name, contained, door string }{{"open", "", ""}, {"contained", "cold", ""}, {"doors", "cold",
		"passive"}} {
		b.Run(c.name, func(b *testing.B) {
			p := aHall(48, c.contained, c.door) // 480 racks
			for name, r := range p.Racks {
				d := r.Devices["n{1..10}"]
				r.Devices = map[string]Device{"n{1..8}": d}
				p.Racks[name] = r
			}
			m := model(b, p)
			s := m.Start(20)
			b.ReportAllocs()
			for b.Loop() {
				s, _ = step(b, m, s, 1)
			}
		})
	}
}

// A step that a breaker cuts counts for a device only until that instant: a part that gives nothing off is as warm as the time
// that it had power says.
func TestACutStepIsShortForDevicesToo(t *testing.T) {
	m := model(t, Plant{
		Kinds: Kinds{
			Breakers: map[string]BreakerKind{"b": {Points: [][2]float64{{1.2, 100}, {2, 10}}, TestedFrom: &[2]float64{0, 0}}},
			Devices:  map[string]DeviceKind{"box": {Parts: map[string]Part{"all": {Busy: 1, Stores: 50}}}},
		},
		Feeds: map[string]Feed{"a": {Breaker: "b", Rating: 100}},
		Devices: map[string]Device{"box": {Kind: "box", Feeds: []string{"a"},
			Loads: map[string]float64{"all": 170}, Air: new(20.)}},
		Step: new(60.),
	})
	s, out := step(t, m, m.Start(20), 120)
	if len(out.Events) == 0 || out.Events[0].What != "breaker/opened" {
		t.Fatalf("it did not open first: %v", out.Events)
	}
	opened := out.Events[0].At
	if !(opened > 5 && opened < 55) {
		t.Fatalf("it opened after %v s", opened)
	}
	near(t, "the part", s.Devices[0].Inside.Parts[0], 20+170*opened/50, 1e-9)
}

// The cut for a small loop goes by the same time as the loop itself says.
func TestASmallLoopSaysHowLongAStepMayBe(t *testing.T) {
	m := model(t, aHall(2, "cold", "passive"))
	s, out := step(t, m, m.Start(20), 1)
	near(t, "the longest step", m.loops[0].longest(s.Loops[0].Flows), out.Loops[0].Longest, 1e-9*out.Loops[0].Longest)
}

// A rest with an open breaker is one: nothing moves from there, also not the breaker above, though the feed below has losses.
func TestRestBelowAnOpenBreaker(t *testing.T) {
	breaker := BreakerKind{Points: [][2]float64{{1.2, 100}, {2, 10}}}
	m := model(t, Plant{
		Kinds: Kinds{Breakers: map[string]BreakerKind{"b": breaker}},
		Feeds: map[string]Feed{"main": {Breaker: "b", Rating: 100}, "a": {On: "main", Breaker: "b", Rating: 100,
			Loss: &Loss{Rated: 1000, Efficiency: [][2]float64{{0.1, 0.8}, {0.5, 0.9}, {1, 0.9}}}}},
	})
	before, _, err := m.Rest(m.Start(20), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, _, err := m.Rest(act(t, m, before, Act{Do: BreakerOpen, Of: "a"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	later, _ := step(t, m, s, 100)
	if asJSON(t, before.Feeds) == asJSON(t, s.Feeds) || asJSON(t, later.Feeds) != asJSON(t, s.Feeds) {
		t.Errorf("before %s\nat rest %s\nlater %s", asJSON(t, before.Feeds), asJSON(t, s.Feeds), asJSON(t, later.Feeds))
	}
}

// Whoever tells a device may use the same lists for the next step.
func TestWhatIsToldIsCopied(t *testing.T) {
	m := model(t, Plant{
		Kinds: Kinds{Devices: map[string]DeviceKind{"o": {Outside: true, Circuits: 1, Flow: 0.1, Stops: 100}},
			Loops: aHall(1, "", "passive").Kinds.Loops},
		Feeds:   map[string]Feed{"{1..2}-main": {}},
		Devices: map[string]Device{"o": {Kind: "o", Feeds: []string{"1-main"}, Loops: []string{"cdu"}}},
		Loops:   aHall(1, "", "passive").Loops,
	})
	told := edge.Out{Feeds: []float64{100}, Coolant: []edge.Branch{{Heat: 50, Passes: 1e-4}}}
	s, _, err := m.Step(m.Start(20), Told{"o": told}, 1)
	if err != nil {
		t.Fatal(err)
	}
	was := asJSON(t, s)
	told.Feeds[0], told.Coolant[0].Heat = 7, 7
	if asJSON(t, s) != was {
		t.Error("the state follows what was told, after the step")
	}
}

// A contained aisle whose air handlers stop has no answer until they run again, and no temperature beyond 100 C is told.
func TestARoomWithoutAnAnswerIsMarked(t *testing.T) {
	m := model(t, aHall(1, "cold", ""))
	s, out := rest(t, m)
	if statusOf(t, m, s, out).Rooms["hall"].OutOfRange {
		t.Error("it is marked while its air handler runs")
	}
	of := func(what What) (n int) {
		for _, e := range out.Events {
			if e.What == what && e.Of == "hall" {
				n++
			}
		}
		return n
	}
	s, out = step(t, m, act(t, m, s, Act{Do: "airHandler/off", Of: "hall/crah1"}), 3*3600)
	hall := statusOf(t, m, s, out).Rooms["hall"]
	if !hall.OutOfRange || of(RoomOutOfRange) != 1 || of(RoomInRange) != 0 {
		t.Errorf("without air: %+v, %v", hall, out.Events)
	}
	if hot := s.Rooms[0].Air.Aisles[0]; !(hot > 100) || hall.Aisles["c1"].Temperature != 100 {
		t.Errorf("the aisle has %v C, and is told as %v", hot, hall.Aisles["c1"].Temperature)
	}
	s, out = step(t, m, act(t, m, s, Act{Do: "airHandler/on", Of: "hall/crah1"}), 3*3600)
	if statusOf(t, m, s, out).Rooms["hall"].OutOfRange || of(RoomInRange) != 1 {
		t.Errorf("with air again: %v", out.Events)
	}
}

// A plant may be seen coarsely, as nothing swings at any length. A coolant loop holds its plant to shorter steps by itself.
// What is allowed are the numbers of docs/guide.md, over ten minutes after the air handlers have slowed down.
func TestCoarseStepsAgree(t *testing.T) {
	run := func(length float64, contained, door string) (rooms, parts []float64) {
		p := aHall(1, contained, door)
		p.Step = &length
		m := model(t, p)
		s, _ := rest(t, m)
		s = act(t, m, s, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: new(0.6)})
		for range 10 {
			s, _ = step(t, m, s, 60)
			rooms, parts = append(rooms, s.Rooms[0].Air.Room), append(parts, s.Devices[0].Inside.Parts[1])
		}
		return rooms, parts
	}
	allowed := map[float64]struct{ room, part float64 }{5: {0.1, 0.2}, 10: {0.1, 0.4}, 30: {0.2, 1}, 60: {0.3, 2.5}}
	for _, contained := range []string{"", "cold", "hot"} {
		for _, door := range []string{"", "passive"} {
			fineRooms, fineParts := run(0.1, contained, door)
			for length, off := range allowed {
				rooms, parts := run(length, contained, door)
				for i := range rooms {
					name := fmt.Sprintf("aisle %q, door %q, steps of %v s, after %d min: ", contained, door, length, i+1)
					near(t, name+"the room", rooms[i], fineRooms[i], off.room)
					near(t, name+"a part", parts[i], fineParts[i], off.part)
				}
				near(t, "the room in the end", rooms[9], fineRooms[9], 0.02)
			}
		}
	}
}

// What the power does has its instant at any length of step, and so has the darkness that follows.
func TestDarknessHasItsInstantInCoarseSteps(t *testing.T) {
	dark := func(length float64) (opened, dark float64) {
		p := aHall(1, "", "")
		p.Step = &length
		m := model(t, p)
		s, _ := rest(t, m)
		s = act(t, m, s, Act{Do: FeedOff, Of: "a1"}, Act{Do: Load, Of: "r1-{1..10}/n{1..10}", To: new(1.)})
		_, out := step(t, m, s, 600)
		opened, dark = -1, -1
		for i, e := range out.Events {
			if i > 0 && e.At < out.Events[i-1].At {
				t.Errorf("steps of %v s: %v comes after %v", length, e, out.Events[i-1])
			}
			switch e.What {
			case BreakerOpened:
				opened = e.At
			case DeviceDark:
				dark = e.At
			}
		}
		return opened, dark
	}
	for _, length := range []float64{1, 5, 10, 30, 60} {
		if opened, dark := dark(length); !(opened > 0) || dark != opened {
			t.Errorf("steps of %v s: the breaker opened at %v, and the devices were dark at %v", length, opened, dark)
		}
	}
}

// Somebody looks closer for a while: the same state in models of other steps, whose clock goes on, also from within a step.
func TestAnotherLengthOfStepGoesOn(t *testing.T) {
	at := func(length float64) *Model {
		p := aHall(1, "cold", "")
		p.Step = &length
		return model(t, p)
	}
	coarse, fine := at(60), at(1)
	s, _ := rest(t, coarse)
	s = act(t, coarse, s, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: new(0.6)})
	seconds := 0.
	for i, m := range []*Model{coarse, fine, coarse, fine} {
		if whole := m.WholeSteps(s, 90); i > 0 && whole != map[*Model]float64{coarse: 60, fine: 90}[m] {
			t.Errorf("of 90 s from another step %v are whole", whole)
		}
		s, _ = step(t, m, s, 90)
		seconds += 90
		near(t, "the time", m.Seconds(s), seconds, 1e-9)
		near(t, "the time by the other", at(7).Seconds(s), seconds, 1e-9)
	}
	s, _ = step(t, coarse, s, 30)
	near(t, "whole steps of 45 s from within one of 60 s", at(45).WholeSteps(s, 100), 90, 1e-9)
	for name, spoil := range map[string]func(*State){"no step": func(s *State) { s.Step = 0 },
		"a time before all": func(s *State) { s.Since = -1 }} {
		bad := s
		spoil(&bad)
		if _, _, err := fine.Step(bad, nil, 1); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
}

func statusOf(t testing.TB, m *Model, s State, out Output) Status {
	t.Helper()
	st, err := m.Status(s, out)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// What is done already changes nothing: a job goes on where it is, a program keeps its caps, a supply its memory.
func TestAnActThatIsDoneAlready(t *testing.T) {
	jobs := model(t, swinging(4, 1))
	s, _ := step(t, jobs, jobs.Start(22), 1)
	if asJSON(t, act(t, jobs, s, Act{Do: JobStart, Of: "j"})) != asJSON(t, s) {
		t.Error("a job that runs begins anew")
	}
	caps := model(t, capped(map[string]Device{"d": {Kind: "one", Feeds: []string{"a"}, Loads: watts(1000)}},
		Capping{Feed: "a", Limit: 500}))
	s, _ = step(t, caps, caps.Start(22), 10)
	if s.Capping[0].Loop.Caps == nil {
		t.Fatal("nothing is capped")
	}
	if asJSON(t, act(t, caps, s, Act{Do: CappingOn, Of: "c1"})) != asJSON(t, s) {
		t.Error("a program that runs lets go of its caps")
	}
	supplies := model(t, guarded())
	s, _ = step(t, supplies, act(t, supplies, supplies.Start(22), Act{Do: FeedOff, Of: "a"}), 3)
	if asJSON(t, act(t, supplies, s, Act{Do: SupplyReset, Of: "d/s2"})) != asJSON(t, s) {
		t.Error("a supply that is on forgets how long it was above its limit")
	}
}

// The fans of a door stand without their feed, and less heat goes into its water.
func TestADoorWithoutItsFeed(t *testing.T) {
	p := aHall(1, "cold", "passive")
	p.Kinds.Doors["fans"] = DoorKind{Coil: Exchanger{UA: 1925, Flow: 1.11, Water: 40}, Stores: 50e3, Drag: [2]float64{2.5, 6.8},
		Passes: 6, Push: 10, Fans: 300}
	p.Feeds["door"] = Feed{}
	r := p.Racks["r1-{1..10}"]
	r.Door, r.DoorFeed = "fans", "door"
	p.Racks["r1-{1..10}"] = r
	m := model(t, p)
	s, _ := rest(t, m)
	after := func(acts ...Act) (all string) {
		next, out := step(t, m, act(t, m, s, acts...), 60)
		return asJSON(t, statusOf(t, m, next, out).Racks)
	}
	dark, stopped := after(Act{Do: FeedOff, Of: "door"}), []Act{}
	for i := range 10 {
		stopped = append(stopped, Act{Do: DoorSpeed, Of: "r1-" + digits(i+1), To: new(0.)})
	}
	if dark != after(stopped...) || dark == after() {
		t.Error("without their feed the fans do not stand as they do at a speed of 0")
	}
}

// At rest a chiller with power has waited for long enough.
func TestChillersAtRest(t *testing.T) {
	m := model(t, chain())
	s := act(t, m, m.Start(20), Act{Do: FeedOff, Of: "mech"})
	s, _ = step(t, m, s, 1)
	next, out, err := m.Rest(act(t, m, s, Act{Do: FeedOn, Of: "mech"}), nil)
	if err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, m, next, out); cools(st) != 2 {
		t.Errorf("%+v", st.Loops["facility"].Chillers)
	}
}

func TestFansThatMoveNothing(t *testing.T) {
	p := fanned("cold", nil)
	change(p.Kinds.Devices, "server", func(k *DeviceKind) { k.Fans["lost{1..2}"] = Fan{Turning: 5} })
	want := []string{"/kinds/devices/server/fans/lost1", "/kinds/devices/server/fans/lost2"}
	if got := model(t, p).Unmoving(); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// To work out the flows of air takes most of a step, so calls of a second at rest do it once, until something blows otherwise.
func TestTheFlowsAreWorkedOutOnceForManyCalls(t *testing.T) {
	p := aHall(2, "cold", "passive")
	m := model(t, p)
	s, _ := rest(t, m)
	solved := func() int64 { return m.air[0].Solved() }
	calls := func(n int) {
		for range n {
			s, _ = step(t, m, s, 1)
		}
	}
	calls(100)
	if got := solved(); got != 1 {
		t.Errorf("100 calls solve them %d times", got)
	}
	s = act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah1"})
	calls(100)
	if got := solved(); got != 2 {
		t.Errorf("with an air handler off they are solved %d times in all", got)
	}

	// A state that was saved goes on in a model that has never stepped with the bits of the one that goes on here.
	var read State
	if err := json.Unmarshal([]byte(asJSON(t, s)), &read); err != nil {
		t.Fatal(err)
	}
	here, out := step(t, m, s, 60)
	there, theirs := step(t, model(t, p), read, 60)
	if asJSON(t, here) != asJSON(t, there) || asJSON(t, out.Rooms) != asJSON(t, theirs.Rooms) {
		t.Error("with flows that were kept it ends otherwise")
	}
}
