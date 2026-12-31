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
		{"ru, offset: they are for one at a rack", Probe{Room: "hall", RU: 1}},
		{`there is no room "x"`, Probe{Room: "x"}},
		{"side: floor or ceiling", Probe{Room: "hall", Side: "ceiling"}},
		{`there is no aisle "x"`, Probe{Aisle: "hall/x"}},
		{"side: an aisle has none", Probe{Aisle: "hall/c1", Side: "front"}},
		{"side: supply or return", Probe{Loop: "cdu"}},
		{`there is no loop "x"`, Probe{Loop: "x", Side: "supply"}},
		{`there is no air handler "x"`, Probe{AirHandler: "hall/x", Side: "supply"}},
		{`/probes/p/feed: there is no feed "x"`, Probe{Room: "hall", Feed: "x"}},
		{"lag is 0 or more", Probe{Room: "hall", Lag: -1}},
		{"error at most 100 K", Probe{Room: "hall", Error: 101}},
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
