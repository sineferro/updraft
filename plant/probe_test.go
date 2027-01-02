// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
)

// probed is a hall whose servers stand in their racks from the unit 3 on, two units each, with some probes.
func probed(probes map[string]Probe) Plant {
	p := aHall(1, "cold", "passive")
	change(p.Kinds.Devices, "server", func(k *DeviceKind) { k.Units = 2 })
	r := p.Racks["r1-{1..10}"]
	n := r.Devices["n{1..10}"]
	n.RU = 3
	r.Devices["n{1..10}"] = n
	p.Racks["r1-{1..10}"], p.Probes = r, probes
	return p
}

func TestWhatAProbeReads(t *testing.T) {
	p := probed(map[string]Probe{
		"front":   {Rack: "r1-1", Side: "front", RU: 40},
		"mean":    {Rack: "r1-1", Side: "rear"},
		"n1":      {Rack: "r1-1", Side: "rear", RU: 4},
		"n2":      {Rack: "r1-1", Side: "rear", RU: 5},
		"up":      {Rack: "r1-1", Side: "rear", RU: 4, Offset: [3]float64{0.2, 0.05, 0.03}},
		"no":      {Rack: "r1-1", Side: "rear", RU: 30},
		"door":    {Rack: "r1-1", Side: "door", RU: 4},
		"hall":    {Room: "hall"},
		"floor":   {Room: "hall", Side: "floor"},
		"c1":      {Aisle: "hall/c1"},
		"h1":      {Aisle: "hall/h1"},
		"gives":   {AirHandler: "hall/crah1", Side: "supply"},
		"takes":   {AirHandler: "hall/crah1", Side: "return"},
		"cool":    {Loop: "cdu", Side: "supply"},
		"back":    {Loop: "cdu", Side: "return"},
		"wrong":   {Loop: "cdu", Side: "return", Error: -1.5},
		"x{1..2}": {Rack: "r1-{}", Side: "front", Feed: "{}-main"},
	})
	m := model(t, p)
	s, _ := rest(t, m)
	s = act(t, m, s, Act{Do: Load, Of: "r1-1/n1", To: new(1.)})
	s, out := step(t, m, s, 600)
	st := statusOf(t, m, s, out)
	reads := func(name string) float64 {
		if st.Probes[name].Temperature == nil {
			t.Fatalf("%s reads nothing", name)
		}
		return *st.Probes[name].Temperature
	}
	blows := func(device string) float64 {
		i := m.byDevice[device]
		air := s.Devices[i].Air
		return air.Temperature + out.Devices[i].Out.Exhaust/(edge.AirPerDegree*air.Flow)
	}
	hall, cdu := st.Rooms["hall"], st.Loops["cdu"]
	for name, want := range map[string]float64{
		"front": st.Devices["r1-1/n1"].Inlet, "x2": st.Devices["r1-2/n1"].Inlet, "mean": st.Racks["r1-1"].Behind,
		"n1": blows("r1-1/n1"), "n2": blows("r1-1/n2"), "up": blows("r1-1/n2"), "no": st.Racks["r1-1"].Behind,
		"door": st.Racks["r1-1"].Out, "hall": hall.Temperature, "floor": s.Rooms[0].Air.Floor,
		"c1": hall.Aisles["c1"].Temperature, "h1": hall.Aisles["h1"].Temperature, "gives": hall.AirHandlers["crah1"].Supply,
		"takes": hall.AirHandlers["crah1"].Return, "cool": cdu.Supply, "back": cdu.Return, "wrong": cdu.Return - 1.5,
	} {
		near(t, name, reads(name), want, 1e-12)
	}
	if !(reads("n1") > reads("n2")+2 && reads("n2") > reads("front")+5 && reads("n1") > reads("mean")+1 &&
		reads("mean") > reads("door")+1) {
		t.Errorf("behind the busy server %v, behind the next %v, and the mean %v is %v after the door", reads("n1"), reads("n2"),
			reads("mean"), reads("door"))
	}
	if up := st.Probes["up"]; up.At != "r1-1" || up.Side != "rear" || up.RU != 4 || *up.Offset != [3]float64{0.2, 0.05, 0.03} {
		t.Errorf("it is at %+v", up)
	}
	if x, front := st.Probes["x2"], st.Probes["front"]; x.Feed != "2-main" || front.Feed != "" {
		t.Errorf("they are plugged into %q and %q", x.Feed, front.Feed)
	}
	// Where next to nothing blows it reads what comes out of the rack.
	s.Devices[m.byDevice["r1-1/n1"]].Air.Flow = 1e-5
	near(t, "behind one that moves nothing", *probeStatusAfter(t, m, s, out, "n1").Temperature, st.Racks["r1-1"].Behind, 1e-12)
}

// probeStatusAfter is what a probe shows of a state that a test has changed.
func probeStatusAfter(t *testing.T, m *Model, s State, out Output, name string) *ProbeStatus {
	m.settleProbes(&s, 1, &out)
	return statusOf(t, m, s, out).Probes[name]
}

// A probe trails what is around it, reads nothing without power, and may stick. What it hangs at goes on.
func TestAProbeLagsSticksAndGoesDark(t *testing.T) {
	for _, length := range []float64{1, 20} {
		p := probed(map[string]Probe{"slow": {Loop: "cdu", Side: "supply", Lag: 60, Feed: "a1"}})
		p.Step = &length
		m := model(t, p)
		s := m.Start(20)
		s.Probes[0].Temperature = 50
		reads := func() *float64 {
			_, out := step(t, m, s, length)
			return statusOf(t, m, s, out).Probes["slow"].Temperature
		}
		s, _ = rest(t, m)
		is := s.Loops[0].Coolant.Supply
		near(t, "at rest", *reads(), is, 1e-9)
		s.Probes[0].Temperature = is + 10
		s, _ = step(t, m, s, 60)
		near(t, "after its lag", *reads(), is+10*math.Exp(-1), 1e-3)
		s = act(t, m, s, Act{Do: ProbeStick, Of: "slow"})
		was := *reads()
		s, _ = step(t, m, s, 60)
		near(t, "while it is stuck", *reads(), was, 0)
		s = act(t, m, s, Act{Do: ProbeOff, Of: "slow"})
		if reads() != nil {
			t.Error("it reads while it is off")
		}
		s = act(t, m, s, Act{Do: ProbeOn, Of: "slow"}, Act{Do: FeedOff, Of: "a1"})
		if reads() != nil {
			t.Error("it reads without power")
		}
		s = act(t, m, s, Act{Do: FeedOn, Of: "a1"})
		s, _ = step(t, m, s, 600)
		near(t, "once it is on again", *reads(), s.Loops[0].Coolant.Supply, 1e-2)
	}
}

func TestRefusedOfProbes(t *testing.T) {
	for _, c := range []struct {
		says string
		p    Probe
	}{
		{"it is at one of rack, room", Probe{}},
		{"it is at one of rack, room", Probe{Room: "hall", Loop: "cdu"}},
		{`there is no rack "x"`, Probe{Rack: "x", Side: "front"}},
		{"side: front, rear or door", Probe{Rack: "r1-1"}},
		{"ru, offset: it has to be from the unit 1 to 100", Probe{Rack: "r1-1", Side: "rear", RU: 101}},
		{"ru, offset: it has to be from the unit 1 to 100", Probe{Rack: "r1-1", Side: "rear", RU: -1}},
		{"ru, offset: it has to be from the unit 1 to 100", Probe{Rack: "r1-1", Side: "rear", RU: 1,
			Offset: [3]float64{2: -0.03}}},
		{"an offset is from a unit", Probe{Rack: "r1-1", Side: "rear", Offset: [3]float64{1, 0, 0}}},
		{`there is no room "x"`, Probe{Room: "x"}},
		{"side: floor or ceiling", Probe{Room: "hall", Side: "ceiling"}},
		{`there is no aisle "x"`, Probe{Aisle: "hall/x"}},
		{"side: an aisle has none", Probe{Aisle: "hall/c1", Side: "front"}},
		{"side: supply, return or cooled", Probe{Loop: "cdu"}},
		{`there is no loop "x"`, Probe{Loop: "x", Side: "supply"}},
		{`there is no air handler "x"`, Probe{AirHandler: "hall/x", Side: "supply"}},
		{`/probes/p/feed: there is no feed "x"`, Probe{Room: "hall", Feed: "x"}},
		{"lag is 0 or more", Probe{Room: "hall", Lag: -1}},
		{"error at most 100", Probe{Room: "hall", Error: 101}},
	} {
		if _, err := New(probed(map[string]Probe{"p": c.p})); err == nil || !strings.Contains(err.Error(), c.says) ||
			!strings.HasPrefix(err.Error(), "/probes/p") {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
	noDoor := aHall(1, "cold", "")
	noDoor.Probes = map[string]Probe{"p": {Rack: "r1-1", Side: "door"}}
	if _, err := New(noDoor); err == nil || !strings.Contains(err.Error(), "the rack has no door") {
		t.Errorf("%v", err)
	}
	for says, how := range map[string]func(*Plant){
		"r1-1/n1 and r1-1/x are both at the unit 4": func(p *Plant) {
			p.Racks["r1-{1..10}"].Devices["x"] = Device{Kind: "server", Feeds: []string{"a1", "b1"}, RU: 4}
		},
		"ru: it takes the units 101 to 102": func(p *Plant) {
			change(p.Racks["r1-{1..10}"].Devices, "n{1..10}", func(d *Device) { d.RU = 83 })
		},
		"ru: it stands in no rack": func(p *Plant) {
			p.Devices = map[string]Device{"alone": {Kind: "server", Feeds: []string{"a1", "b1"}, RU: 1}}
		},
	} {
		p := probed(nil)
		how(&p)
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%v, want %s", err, says)
		}
	}
	m := model(t, probed(nil))
	if _, err := m.Act(m.Start(20), Act{Do: ProbeOff, Of: "x"}); err == nil {
		t.Error("a probe that is not there was turned off")
	}
}

// tallProbed is a hall of three layers, whose units 3, 21 and 40 lie in one each, with devices at those.
func tallProbed(probes map[string]Probe) Plant {
	p := layered(aHall(1, "", "passive"), 3)
	change(p.Rooms, "hall", func(r *Room) { r.Ceiling = &Plenum{Volume: 100, Leak: 0.1} })
	change(p.Kinds.Devices, "server", func(k *DeviceKind) { k.Units = 2 })
	change(p.Racks, "r1-{1..10}", func(r *Rack) {
		r.Devices = map[string]Device{}
		for name, ru := range map[string]int{"low": 3, "mid": 20, "high": 39} {
			r.Devices[name] = Device{Kind: "server", RU: ru, Feeds: []string{"a1", "b1"}, Load: new(0.6), Speed: new(1.0)}
		}
	})
	p.Probes = probes
	return p
}

func TestAProbeAtAHeightReadsItsLayer(t *testing.T) {
	probes := map[string]Probe{
		"front": {Rack: "r1-1", Side: "front"}, "rear": {Rack: "r1-1", Side: "rear"},
		"c": {Aisle: "hall/c1"}, "room": {Room: "hall"},
		"idle": {Rack: "r1-1", Side: "rear", RU: 30},
		"in":   {Device: "r1-1/mid", Side: "inlet"}, "out": {Device: "r1-1/mid", Side: "outlet"},
		"cooled":  {Loop: "cdu", Side: "cooled"},
		"floor":   {Room: "hall", Side: "floor", Reads: "pressure"},
		"ceiling": {Room: "hall", Side: "ceiling", Reads: "pressure"},
		"aisle":   {Aisle: "hall/h1", Reads: "pressure"},
		"drop":    {Rack: "r1-1", Reads: "pressure", Error: 2},
		"unit":    {AirHandler: "hall/crah1", Reads: "flow"},
		"device":  {Device: "r1-1/mid", Reads: "flow", Feed: "1-main"},
		"supply":  {Aisle: "hall/c1", Reads: "flow"},
		"leaves":  {Aisle: "hall/h1", Reads: "flow"},
	}
	for _, ru := range []int{3, 21, 40} {
		n := digits(ru)
		probes["front"+n] = Probe{Rack: "r1-1", Side: "front", RU: ru}
		probes["rear"+n] = Probe{Rack: "r1-1", Side: "rear", RU: ru}
		probes["c"+n] = Probe{Aisle: "hall/c1", RU: ru}
		probes["room"+n] = Probe{Room: "hall", RU: ru}
	}
	m := model(t, tallProbed(probes))
	s, out := rest(t, m)
	st := statusOf(t, m, s, out)
	reads := func(name string) float64 {
		p := st.Probes[name]
		for _, value := range []*float64{p.Temperature, p.Pressure, p.Flow} {
			if value != nil {
				return *value
			}
		}
		t.Fatalf("%s reads nothing", name)
		return 0
	}
	hall, rack, mid := st.Rooms["hall"], st.Racks["r1-1"], st.Devices["r1-1/mid"]
	blows := func(name string) float64 {
		d := st.Devices[name]
		return d.Inlet + out.Devices[m.byDevice[name]].Out.Exhaust/(edge.AirPerDegree*(*d.Flow))
	}
	want := map[string]float64{
		"c": hall.Aisles["c1"].Temperature, "room": hall.Temperature, "rear": rack.Behind,
		"rear3": blows("r1-1/low"), "rear21": blows("r1-1/mid"), "rear40": blows("r1-1/high"),
		"idle": rack.Layers[2].Behind, "in": mid.Inlet, "out": blows("r1-1/mid"), "cooled": st.Loops["cdu"].Supply,
		"floor": *hall.FloorPressure, "ceiling": *hall.CeilingPressure, "aisle": hall.Aisles["h1"].Pressure,
		"drop": rack.Drop + 2,
		"unit": hall.AirHandlers["crah1"].Flow, "device": *mid.Flow, "supply": *hall.Aisles["c1"].Supplied,
		"leaves": *hall.Aisles["h1"].Supplied,
	}
	for l, ru := range []int{3, 21, 40} {
		n := digits(ru)
		want["front"+n], want["c"+n] = rack.Layers[l].Inlet, hall.Aisles["c1"].Layers[l]
		want["room"+n] = hall.Layers[l]
	}
	for name, is := range want {
		near(t, name, reads(name), is, 1e-9)
	}
	mean, takes := 0.0, 0.0
	for _, l := range rack.Layers {
		mean, takes = mean+l.Inlet*l.Takes, takes+l.Takes
	}
	near(t, "the mean in front", reads("front"), mean/takes, 1e-9)
	near(t, "the outlet in the status", *mid.Outlet, blows("r1-1/mid"), 1e-9)
	near(t, "cooled in the status", st.Loops["cdu"].Cooled, reads("cooled"), 1e-9)
	if !(reads("room40") > reads("room3")) || st.Probes["in"].At != "r1-1/mid" || st.Probes["floor"].Temperature != nil {
		t.Errorf("the room reads %v and %v, and the probes %+v %+v", reads("room3"), reads("room40"), st.Probes["in"],
			st.Probes["floor"])
	}
	s, out = step(t, m, act(t, m, s, Act{Do: FeedOff, Of: "1-main"}), 1)
	if p := statusOf(t, m, s, out).Probes["device"]; p.Flow != nil {
		t.Errorf("without power it reads %v", *p.Flow)
	}
}

// A pressure that trails starts where there is none, and not at the temperature that a hall starts at.
func TestAProbeOfPressureStartsAtNone(t *testing.T) {
	m := model(t, tallProbed(map[string]Probe{"drop": {Rack: "r1-1", Reads: "pressure", Lag: 1e6}}))
	if got := m.Start(30).Probes[0].Temperature; got != 0 {
		t.Errorf("it starts at %v", got)
	}
}

// Each probe is read in the part of a split plant that has its place.
func TestProbesInPodsReadAsInTheWholePlant(t *testing.T) {
	p := inPods(tallProbed(map[string]Probe{
		"room": {Room: "hall", RU: 40}, "c": {Aisle: "hall/c1", RU: 40}, "h": {Aisle: "hall/h1", RU: 40},
		"in": {Device: "r1-1/mid", Side: "inlet"}, "flow": {Device: "r1-1/mid", Reads: "flow"},
		"front": {Rack: "r1-1", Side: "front", RU: 40},
	}), 1)
	m := model(t, p)
	s, out := rest(t, m)
	want := statusOf(t, m, s, out)
	a := split(t, m)
	a.become(t, s, out)
	for range 3 {
		s, out = a.step(t, s, nil, 1)
	}
	got := statusOf(t, m, s, out)
	for name, w := range want.Probes {
		g := got.Probes[name]
		for _, pair := range [][2]*float64{{g.Temperature, w.Temperature}, {g.Flow, w.Flow}} {
			if pair[1] != nil {
				if pair[0] == nil {
					t.Fatalf("%s reads nothing", name)
				}
				near(t, name, *pair[0], *pair[1], 0.01)
			}
		}
	}
}

func TestProbesThatAreRefusedByWhatTheyRead(t *testing.T) {
	for want, probe := range map[string]Probe{
		"reads: temperature, pressure or flow":           {Room: "hall", Reads: "smell"},
		"reads: no pressure is read at a device":         {Device: "r1-1/mid", Reads: "pressure"},
		"reads: no flow is read at a rack":               {Rack: "r1-1", Reads: "flow"},
		"reads: no pressure is read at a loop":           {Loop: "cdu", Reads: "pressure"},
		"side: no side where a pressure":                 {Rack: "r1-1", Side: "front", Reads: "pressure"},
		"side: floor or ceiling":                         {Room: "hall", Reads: "pressure"},
		"side: no side where a flow":                     {AirHandler: "hall/crah1", Side: "supply", Reads: "flow"},
		"ru: a pressure and a flow":                      {Aisle: "hall/c1", RU: 3, Reads: "pressure"},
		"ru: it is from 1 to 42":                         {Aisle: "hall/c1", RU: 43},
		"ru: at a hall it goes without a side":           {Room: "hall", Side: "floor", RU: 3},
		"ru: a device, an air handler and a loop":        {Device: "r1-1/mid", Side: "inlet", RU: 3},
		"side: inlet or outlet":                          {Device: "r1-1/mid"},
		`there is no device "x"`:                         {Device: "x", Side: "inlet"},
		"it is at one of rack, room":                     {Device: "r1-1/mid", Room: "hall"},
		"side: supply, return or cooled":                 {Loop: "cdu", Side: "front"},
		"offset: it is for one at a rack":                {Room: "hall", Offset: [3]float64{1}},
		"side: a device that is worked out elsewhere":    {Device: "far", Side: "outlet"},
		"reads: no flow is read of a device without air": {Device: "far", Reads: "flow"},
	} {
		p := tallProbed(map[string]Probe{"p": probe})
		p.Kinds.Devices["far"] = DeviceKind{Outside: true}
		p.Devices = map[string]Device{"far": {Kind: "far", Room: "hall", Feeds: []string{"a1"}}}
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
}
