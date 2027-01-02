// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"
)

// lived is a hall with all that a state goes by lists of: two rows, doors on a loop, probes, a job and a program that caps.
func lived() Plant {
	p := aHall(2, "cold", "passive")
	delay, most := 5., 5000.
	p.Probes = map[string]Probe{"front": {Rack: "r1-1", Side: "front", RU: 40}, "other": {Rack: "r1-1", Side: "rear"}}
	p.Kinds.Capping = map[string]CappingKind{"program": {Delay: &delay}}
	p.Capping = map[string]Capping{"program": {Kind: "program", Limit: 1e5, Most: &most, Of: []string{"r1-1/n1"}}}
	p.Jobs = map[string]Job{"job": {Of: []string{"r1-2/n1"}, Low: 0.2, High: 0.9, Period: 60}}
	return p
}

// running is a state of m in which somebody has done much, and time has passed.
func running(t *testing.T, m *Model) State {
	t.Helper()
	s, _ := rest(t, m)
	s = act(t, m, s, Act{Do: FeedOff, Of: "a1"}, Act{Do: BreakerOpen, Of: "b2"}, Act{Do: AirHandlerOff, Of: "hall/crah2"},
		Act{Do: AisleOpen, Of: "hall/c1"}, Act{Do: DoorOpen, Of: "r1-1"}, Act{Do: PumpOff, Of: "cdu/1"},
		Act{Do: Load, Of: "r1-2/n2", To: new(0.25)}, Act{Do: DeviceOff, Of: "r2-1/n1"}, Act{Do: ProbeOff, Of: "other"},
		Act{Do: CappingOff, Of: "program"}, Act{Do: JobStop, Of: "job"})
	s, _ = step(t, m, s, 300)
	return s
}

// carried has s of the model from go on in a model of to, from its rest.
func carried(t *testing.T, from *Model, s State, to Plant) (*Model, State, State, Carried) {
	t.Helper()
	m := model(t, to)
	at, _ := rest(t, m)
	next, c, err := m.Carry(at, from.Names(), m.Names(), s)
	if err != nil {
		t.Fatal(err)
	}
	step(t, m, next, 1)
	return m, at, next, c
}

func TestAPlantThatIsTheSameTakesTheState(t *testing.T) {
	m := model(t, lived())
	s := running(t, m)
	_, _, next, c := carried(t, m, s, lived())
	if asJSON(t, next) != asJSON(t, s) {
		t.Error("the state is not as it was")
	}
	if !c.Whole || len(c.New)+len(c.Gone)+len(c.Other) != 0 || !slices.Contains(c.Kept, "feed a1") ||
		!slices.Contains(c.Kept, "device r1-1/n1") || !slices.Contains(c.Kept, "aisle hall/c1") {
		t.Errorf("it tells %+v", c)
	}
}

// What is in both plants goes on as it was by its name, whatever its place in the lists is now. What is new is as at rest.
func TestAChangedPlantGoesOn(t *testing.T) {
	m := model(t, lived())
	s := running(t, m)
	s.Rooms[0].Gave[0] = 7 // its aisle stands open, and now because it gave way

	changed := lived()
	changed.Feeds["a0"] = Feed{On: "1-main"}
	changed.Racks["r0"] = Rack{Kind: "rack", Room: "hall", Cold: "c1", Hot: "h1",
		Devices: map[string]Device{"n1": {Kind: "server", Feeds: []string{"a0", "b1"}}}}
	hall := changed.Rooms["hall"]
	hall.AirHandlers["crah0"] = AirHandler{Kind: "crah", Set: 20, Feed: "1-main", Water: &Water{Temperature: 8, Flow: 600}}
	maps.DeleteFunc(changed.Probes, func(name string, _ Probe) bool { return name == "front" })
	rack := changed.Racks["r2-{1..10}"]
	rack.Devices = map[string]Device{"n{1..9}": rack.Devices["n{1..10}"]}
	changed.Racks["r2-{1..10}"] = rack

	next, at, got, c := carried(t, m, s, changed)
	place := func(m *Model, of string) int { return slices.Index(m.Devices(), of) }
	feed := func(m *Model, of string) int { return slices.Index(m.Feeds(), of) }
	for _, name := range []string{"r1-1/n1", "r1-2/n2", "r2-1/n1"} {
		was, is := s.Devices[place(m, name)], got.Devices[place(next, name)]
		if asJSON(t, was) != asJSON(t, is) {
			t.Errorf("%s was %s and is %s", name, asJSON(t, was), asJSON(t, is))
		}
	}
	if got.On[feed(next, "a1")] || !got.On[feed(next, "a0")] || !got.Feeds.Breakers[feed(next, "b2")].Open ||
		got.Feeds.Breakers[feed(next, "b1")] != s.Feeds.Breakers[feed(m, "b1")] {
		t.Errorf("the feeds are %v with %+v", got.On, got.Feeds.Breakers)
	}
	room, old, fresh := got.Rooms[0], s.Rooms[0], at.Rooms[0]
	if asJSON(t, room.AirHandlers) != asJSON(t, []AirHandlerState{fresh.AirHandlers[0], old.AirHandlers[0], old.AirHandlers[1]}) {
		t.Errorf("the air handlers are %+v", room.AirHandlers)
	}
	if !room.Opened[0] || room.Gave[0] != 7 || room.Air.Room != old.Air.Room || room.Air.Aisles[0] != old.Air.Aisles[0] {
		t.Errorf("the hall is %+v, and was %+v", room, old)
	}
	if d := slices.Index(next.Names().Rooms[0].Racks, Named{Name: "r1-1", Is: "true"}); d < 0 || !room.Doors[d].Open {
		t.Errorf("the doors are %+v", room.Doors)
	}
	if got.Loops[0].Out == nil || !got.Loops[0].Out[0] || !slices.Equal(got.Loops[0].Flows, at.Loops[0].Flows) {
		t.Errorf("the loop is %+v", got.Loops[0])
	}
	if got.Probes[0] != s.Probes[1] || !got.Capping[0].Off || got.Jobs[0] != s.Jobs[0] {
		t.Errorf("probes %+v, programs %+v, jobs %+v", got.Probes, got.Capping, got.Jobs)
	}
	if next.Seconds(got) != m.Seconds(s) {
		t.Errorf("the clock is at %v", next.Seconds(got))
	}
	for list, want := range map[*[]string][]string{
		&c.New:  {"air handler hall/crah0", "device r0/n1", "feed a0", "rack r0"},
		&c.Gone: {"device r2-1/n10", "probe front"},
	} {
		for _, name := range want {
			if !slices.Contains(*list, name) {
				t.Errorf("%s is not told of in %v", name, *list)
			}
		}
	}
	if c.Whole || len(c.New) != 4 || len(c.Gone) != 11 || len(c.Other) != 0 || slices.Contains(c.Kept, "feed a0") ||
		!slices.Contains(c.Kept, "loop cdu") {
		t.Errorf("it tells %+v", c)
	}
}

// The fan of a unit runs out and its coil stays as warm as it was, though a unit before it is new.
func TestAUnitKeepsItsFanAndItsCoil(t *testing.T) {
	with := func(more ...string) Plant {
		p := lived()
		kind := p.Kinds.AirHandlers["crah"]
		kind.Stores, kind.Ramp = new(5e5), new(30.)
		p.Kinds.AirHandlers["crah"] = kind
		for _, name := range more {
			p.Rooms["hall"].AirHandlers[name] = AirHandler{Kind: "crah", Set: 20, Feed: "1-main",
				Water: &Water{Temperature: 8, Flow: 600}}
		}
		return p
	}
	m := model(t, with())
	s, _ := rest(t, m)
	s, _ = step(t, m, act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah2"}), 10)
	was := s.Rooms[0].Air
	if !(was.Speeds[1] > 0 && was.Speeds[1] < was.Speeds[0]) || was.Metal[0] == was.Metal[1] {
		t.Fatalf("crah2 does not run out: %+v", was)
	}
	_, at, got, c := carried(t, m, s, with("crah0"))
	is, fresh := got.Rooms[0].Air, at.Rooms[0].Air
	if want := slices.Concat(fresh.Speeds[:1], was.Speeds); !slices.Equal(is.Speeds, want) {
		t.Errorf("the fans turn at %v, not %v", is.Speeds, want)
	}
	if want := slices.Concat(fresh.Metal[:1], was.Metal); !slices.Equal(is.Metal, want) {
		t.Errorf("the coils are at %v, not %v", is.Metal, want)
	}
	if len(c.Other) != 0 || is.Room != was.Room {
		t.Errorf("the room is at %v, not %v, and it tells %+v", is.Room, was.Room, c)
	}
}

// A feed whose breaker opened has power once it has none, as nobody could close it, though all names are as before.
func TestABreakerThatMoved(t *testing.T) {
	m := model(t, cascade())
	s, _ := rest(t, m)
	s = act(t, m, s, Act{Do: BreakerOpen, Of: "a"})
	s, _ = step(t, m, s, 1)
	p := cascade()
	p.Feeds["a"] = Feed{}
	next, _, got, c := carried(t, m, s, p)
	if !next.Live(got)[0] || c.Whole || !slices.Equal(c.Other, []string{"feed a"}) || slices.Contains(c.Kept, "feed a") {
		t.Errorf("a has power: %v, and it tells %+v", next.Live(got)[0], c)
	}
}

// Water that a loop or a coil got from another loop is a number of the facility once it does. The state has none for it.
func TestWaterThatIsFromElsewhereNow(t *testing.T) {
	onLoop := func() Plant {
		p := lived()
		u := p.Rooms["hall"].AirHandlers["crah{1..2}"]
		u.Water, u.Loop = nil, "cdu"
		p.Rooms["hall"].AirHandlers["crah{1..2}"] = u
		return p
	}
	m := model(t, onLoop())
	s, _ := step(t, m, m.Start(20), 1)
	_, at, got, c := carried(t, m, s, lived())
	if w := got.Rooms[0].AirHandlers[0].Water; w != at.Rooms[0].AirHandlers[0].Water || w.Flow == 0 {
		t.Errorf("the air handler has the water %+v", w)
	}
	if c.Whole {
		t.Error("it was taken as it was")
	}
}

func TestALoopThatAFacilityCoolsNow(t *testing.T) {
	base := lived()
	kind := base.Kinds.Loops["cdu"]
	kind.Passes = 100
	base.Kinds.Loops["cdu"] = kind
	chained := lived()
	chained.Kinds.Loops["cdu"] = kind
	cdu0 := chained.Loops["cdu"]
	chained.Loops["top"] = Loop{Kind: "cdu", Water: Water{Temperature: 8, Flow: 600}, Set: 12, Feeds: cdu0.Feeds}
	cdu := cdu0
	cdu.Water, cdu.Loop = Water{}, "top"
	chained.Loops["cdu"] = cdu
	m := model(t, chained)
	s, _ := step(t, m, m.Start(20), 1)
	_, at, got, c := carried(t, m, s, base)
	if w := got.Loops[0].Water; w != at.Loops[0].Water || w.Flow == 0 {
		t.Errorf("the loop has the water %+v", w)
	}
	if !slices.Equal(c.Other, []string{"loop cdu"}) || !slices.Equal(c.Gone, []string{"loop top"}) {
		t.Errorf("it tells %+v", c)
	}
}

// The air of a device in no room is what its plant says, and no step changes it.
func TestTheAirOfADeviceInNoRoom(t *testing.T) {
	warm := func(air float64) Plant {
		p := cascade()
		d := p.Devices["d"]
		d.Air = &air
		p.Devices["d"] = d
		return p
	}
	m := model(t, warm(25))
	s, _ := rest(t, m)
	for _, c := range []struct {
		name string
		to   Plant
	}{{"the names are the same", warm(35)}, {"another feed", func() Plant { p := warm(35); p.Feeds["c"] = Feed{}; return p }()}} {
		_, _, got, _ := carried(t, m, s, c.to)
		if air := got.Devices[0].Air.Temperature; air != 35 {
			t.Errorf("%s: its air has %v C", c.name, air)
		}
		if s.Devices[0].Air.Temperature != 25 {
			t.Fatal("the state that was given has changed")
		}
	}
}

// A number of the new plant that no longer allows for what one thing was has that thing alone begin at rest.
func TestAWaitThatIsTooLongNow(t *testing.T) {
	standby := func(starts float64) Plant {
		p := cascade()
		p.Feeds["a"] = Feed{On: "street", Transfer: &Transfer{Other: "genset", Waits: new(1.), Gap: new(1.), Returns: new(1.)}}
		p.Feeds["street"], p.Feeds["genset"] = Feed{}, Feed{Generator: &Generator{Starts: &starts}}
		return p
	}
	m := model(t, standby(100))
	s, _ := rest(t, m)
	s = act(t, m, s, Act{Do: FeedOff, Of: "street"}, Act{Do: FeedOff, Of: "b"})
	s, _ = step(t, m, s, 5)
	_, _, got, c := carried(t, m, s, standby(3))
	if !slices.Equal(c.Other, []string{"feed genset"}) || c.Whole {
		t.Errorf("it tells %+v", c)
	}
	if got.On[slices.Index(m.Feeds(), "street")] || got.On[slices.Index(m.Feeds(), "b")] {
		t.Error("what was switched off is on")
	}
}

// What a state has at each place is what Names says, as whoever renames something in them counts on.
func TestNamesGoByTheListsOfAState(t *testing.T) {
	p := lived()
	m := model(t, p)
	s, _ := rest(t, m)
	n := m.Names()
	for i, f := range n.Feeds {
		if act(t, m, s, Act{Do: FeedOff, Of: f.Name}).On[i] {
			t.Errorf("feed %d is not %s", i, f.Name)
		}
	}
	for i, d := range n.Devices {
		if !act(t, m, s, Act{Do: DeviceOff, Of: d.Name}).Devices[i].Off {
			t.Errorf("device %d is not %s", i, d.Name)
		}
	}
	for i, u := range n.Rooms[0].AirHandlers {
		if !act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/" + u.Name}).Rooms[0].AirHandlers[i].Off {
			t.Errorf("air handler %d is not %s", i, u.Name)
		}
	}
	var read Names
	if err := json.Unmarshal([]byte(asJSON(t, n)), &read); err != nil {
		t.Fatal(err)
	}
	if _, c, err := m.Carry(s, read, n, s); err != nil || !c.Whole {
		t.Errorf("names through JSON: %+v, %v", c, err)
	}
}

func TestCarryRefuses(t *testing.T) {
	m := model(t, lived())
	s, _ := rest(t, m)
	other := model(t, cascade())
	theirs, _ := rest(t, other)
	broken := s
	broken.Step = 0
	for name, c := range map[string]struct {
		at   State
		now  Names
		from State
	}{
		"a state to go on in that is of another plant": {theirs, m.Names(), s},
		"names of another plant":                       {s, other.Names(), s},
		"a state without a clock":                      {s, m.Names(), broken},
	} {
		if _, _, err := m.Carry(c.at, m.Names(), c.now, c.from); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}
