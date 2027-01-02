// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
)

func TestStatusRefusesWhatDoesNotBelong(t *testing.T) {
	m, other := model(t, strips()), model(t, phased())
	s, out := step(t, m, m.Start(20), 1)
	theirs, theirOut := step(t, other, other.Start(20), 1)
	var read State
	if err := json.Unmarshal([]byte(asJSON(t, s)), &read); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		s   State
		out Output
	}{"no output": {read, Output{}}, "their output": {s, theirOut}, "their state": {theirs, out}} {
		if _, err := m.Status(c.s, c.out); err == nil {
			t.Errorf("%s: it was taken", name)
		}
	}
	read, out = step(t, m, read, 1)
	statusOf(t, m, read, out)
}

// All names that Feeds, Act and an event use can be looked up.
func TestEachFeedHasAStatus(t *testing.T) {
	m := model(t, strips())
	s, out := step(t, m, act(t, m, m.Start(20), Act{Do: FeedOff, Of: "r1-a/2"}, Act{Do: FeedOff, Of: "row-2"}), 1)
	st := statusOf(t, m, s, out)
	for _, name := range m.Feeds() {
		f := st.Feeds[name]
		if f == nil {
			t.Fatalf("%s has none", name)
		}
		pdu, _, within := strings.Cut(name, "/")
		if within != (f.PDU != "") || within && f.PDU != pdu || f.Off != (name == "r1-a/2" || name == "row-2") {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if st.Feeds["r1-b"].Live || st.Feeds["r1-a/bank1"].Breaker == nil {
		t.Error("a feed without its source is live, or a bank has no breaker")
	}
}

// What is told of power is of one instant, also as a step ends just where a switch turns.
func TestStatusIsOfOneInstant(t *testing.T) {
	p := phased()
	p.PDUs = nil
	p.Feeds = map[string]Feed{"a": {}, "b": {}, "both": {On: "a", Transfer: &Transfer{Other: "b", Waits: new(5.), Gap: new(0.),
		Returns: new(5.)}}}
	p.Devices["n"] = Device{Kind: "one", Feeds: []string{"both"}, Loads: watts(900)}
	m := model(t, p)
	s, _ := step(t, m, m.Start(20), 1)
	s, out := step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "a"}), 5)
	st := statusOf(t, m, s, out)
	if both := st.Feeds["both"]; both.Live != st.Devices["n"].Live || both.Live || both.Transfer.On != "a" {
		t.Errorf("%+v, and the device is live: %v", both, st.Devices["n"].Live)
	}
	s, out = step(t, m, s, 1)
	if both := statusOf(t, m, s, out).Feeds["both"]; !both.Live || both.Transfer.On != "b" || both.Watts != 900 {
		t.Errorf("a second later %+v", both)
	}
}

// Nothing that is done to a Plant once a model is made of it changes the model.
func TestAModelKeepsNothingOfItsPlant(t *testing.T) {
	for name, make := range map[string]func() Plant{"one of everything": bare, "chillers": chain, "PDUs": strips} {
		p := make()
		for _, b := range p.Kinds.Breakers {
			b.Points = slices.Clone(b.Points) // which the tests share
			p.Kinds.Breakers["b"] = b
		}
		m := model(t, p)
		run := func() string {
			s := m.Start(20)
			for _, l := range m.Loops() {
				if len(m.loops[m.byLoop[l]].chillOn) > 0 {
					s = act(t, m, s, Act{Do: ChillerOff, Of: l + "/1"})
					s, _ = step(t, m, s, 1)
					s = act(t, m, s, Act{Do: ChillerOn, Of: l + "/1"})
				}
			}
			s, out := step(t, m, s, 200)
			return asJSON(t, s) + asJSON(t, out.Events) + asJSON(t, statusOf(t, m, s, out))
		}
		want := run()
		if spoil(reflect.ValueOf(&p).Elem()) < 3 {
			t.Fatal("next to nothing was changed")
		}
		if run() != want {
			t.Errorf("%s: it goes otherwise", name)
		}
	}
}

// spoil changes all that a copy of a value shares with it, and counts that.
func spoil(v reflect.Value) (n int) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			n = spoil(v.Elem())
			v.Elem().SetZero()
			n++
		}
	case reflect.Struct:
		for i := range v.NumField() {
			n += spoil(v.Field(i))
		}
	case reflect.Slice:
		for i := range v.Len() {
			n += spoil(v.Index(i))
			v.Index(i).SetZero()
			n++
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			n += spoil(v.MapIndex(key))
		}
		v.Clear()
	}
	return n
}

// Coolant to and from a device that is outside is in m3/s, and l/min are found out.
func TestAFlowToldInLitres(t *testing.T) {
	d := device{kind: &deviceKind{circuits: 1}}
	for passes, good := range map[float64]bool{6. / 60000: true, 6: false} {
		if err := d.fits(&edge.Out{Coolant: []edge.Branch{{Passes: passes}}}); (err == nil) != good {
			t.Errorf("%v: %v", passes, err)
		}
	}
}

// Told a draw that cannot be squared, a plant refuses it, and does not go on for ever.
func TestADrawThatIsNone(t *testing.T) {
	m := model(t, capped(map[string]Device{"d": {Kind: "out", Feeds: []string{"a", "b"}}}))
	for _, watts := range []float64{1e160, math.Inf(1), math.NaN(), -1} {
		if _, _, err := m.Step(m.Start(20), Told{"d": {Feeds: []float64{watts, 0}}}, 1); err == nil {
			t.Errorf("%v W were taken", watts)
		}
	}
	p := chain()
	p.Kinds.Devices["tray"] = DeviceKind{Outside: true, Circuits: 1, Stops: 100}
	tray := model(t, p)
	for name, change := range map[string]func(*edge.Out){
		"none":    func(*edge.Out) {},
		"exhaust": func(o *edge.Out) { o.Exhaust = 1e16 },
		"shed":    func(o *edge.Out) { o.Shed = 1e16 },
		"heat":    func(o *edge.Out) { o.Coolant[0].Heat = -1e16 },
	} {
		told := edge.Out{Feeds: []float64{1}, Coolant: []edge.Branch{{Passes: 1e-4}}}
		change(&told)
		if _, _, err := tray.Step(tray.Start(20), Told{"t1": told}, 1); (err == nil) != (name == "none") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := tray.Act(tray.Start(20), Act{Do: WaterFlow, Of: "plates", To: new(1e160)}); err == nil ||
		!strings.Contains(err.Error(), "1e15") {
		t.Errorf("an act with 1e160 gives %v", err)
	}
}

// Without cooling all gets hotter for ever. A run that has come far beyond what the equations are for goes on, is marked, and all
// that is told of the air stops at one place.
func TestFarTooHot(t *testing.T) {
	p := aHall(1, "cold", "passive")
	p.Devices = map[string]Device{"alone": {Kind: "server", Room: "hall", Feeds: []string{"a1", "b1"}}}
	p.Probes = map[string]Probe{"floor": {Room: "hall", Side: "floor"}}
	m := model(t, p)
	s := m.Start(20)
	air := &s.Rooms[0].Air
	air.Room, air.Structure, air.Supply, air.Floor = 1500, 1500, 1500, 1500
	s = act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah1"}, Act{Do: WaterFlow, Of: "cdu", To: new(0.)})
	s, out := step(t, m, s, 5)
	st := statusOf(t, m, s, out)
	if hall := st.Rooms["hall"]; !hall.OutOfRange || hall.Temperature != 100 || st.Devices["alone"].Inlet != 100 ||
		*st.Probes["floor"].Temperature != 100 {
		t.Errorf("the hall %+v, the device %v, the floor %v", hall, st.Devices["alone"].Inlet, *st.Probes["floor"].Temperature)
	}

	m = model(t, chain())
	s = m.Start(20)
	for i := range s.Loops {
		s.Loops[i].Coolant.Supply, s.Loops[i].Coolant.Return = 1500, 1500
	}
	step(t, m, s, 5) // which fails the test if it is refused
}

// A closed hot aisle whose air handlers take less than its servers give is above the room in pressure: hot air comes back past
// the servers, and through one that stands.
func TestTheStatusTellsPressures(t *testing.T) {
	const leak = 0.016
	p := aHall(1, "hot", "")
	change(p.Rooms, "hall", func(r *Room) { r.Ceiling = &Plenum{Volume: 100, Leak: 0.1} })
	m := model(t, p)
	s, _ := rest(t, m)
	for _, c := range []struct {
		name      string
		speed     float64
		backwards bool
	}{{"drawn enough", 1, false}, {"drawn too little", 0.2, true}} {
		status := atRest(t, m, act(t, m, s, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: &c.speed},
			Act{Do: FanSpeed, Of: "r1-1/n1", To: new(0.0)}))
		hall, rack := status.Rooms["hall"], status.Racks["r1-1"]
		if hall.FloorPressure == nil || hall.CeilingPressure == nil || !(*hall.FloorPressure > 0) {
			t.Fatalf("%s: the plenums are at %v and %v", c.name, hall.FloorPressure, hall.CeilingPressure)
		}
		// Too little drawn: the hot aisle is above the room. Enough drawn: the units pull it and its ceiling below it.
		if under := hall.Aisles["h1"].Pressure > 0; under != c.backwards || (*hall.CeilingPressure > 0) != c.backwards {
			t.Errorf("%s: the hot aisle is at %v Pa, its ceiling at %v", c.name,
				hall.Aisles["h1"].Pressure, *hall.CeilingPressure)
		}
		near(t, c.name+": the drop", rack.Drop, hall.Aisles["c1"].Pressure-hall.Aisles["h1"].Pressure, 1e-12)
		near(t, c.name+": past the devices", rack.Leaks, math.Copysign(leak*math.Sqrt(math.Abs(rack.Drop)), rack.Drop), 1e-9)
		if (rack.Drop < 0) != c.backwards || status.Devices["r1-1/n1"].Backwards != c.backwards ||
			status.Devices["r1-1/n2"].Backwards {
			t.Errorf("%s: the drop is %v, n1 backwards %v, n2 %v", c.name, rack.Drop, status.Devices["r1-1/n1"].Backwards,
				status.Devices["r1-1/n2"].Backwards)
		}
	}
	open := aHall(1, "", "")
	change(open.Rooms, "hall", func(r *Room) { r.Floor = nil })
	m = model(t, open)
	s, _ = rest(t, m)
	if hall := atRest(t, m, s).Rooms["hall"]; hall.FloorPressure != nil || hall.CeilingPressure != nil {
		t.Errorf("without plenums they are at %v and %v", hall.FloorPressure, hall.CeilingPressure)
	}
}

// atRest returns the status of the rest from a state.
func atRest(t *testing.T, m *Model, s State) Status {
	t.Helper()
	s, out, err := m.Rest(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	return statusOf(t, m, s, out)
}
