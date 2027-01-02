// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/inside"
)

// pumped is a tray whose pump moves its coolant alone.
func pumped() DeviceKind {
	k := tray()
	k.Fans = map[string]Fan{"pump": {Still: 5, Turning: 20}}
	k.Coolant[0].Stages = []Stage{{Past: []string{"pump"}}, {Past: []string{"chip"}}}
	return k
}

// oneOf is a plant with one device of a kind, at a load, in no room.
func oneOf(k DeviceKind, load float64, speed *float64) Plant {
	p := Plant{Kinds: Kinds{Devices: map[string]DeviceKind{"one": k}}, Feeds: map[string]Feed{"main": {}},
		Devices: map[string]Device{"d": {Kind: "one", Feeds: []string{"main", "main"}, Load: &load, Speed: speed}}}
	if len(k.Supplies) == 0 {
		p.Devices["d"] = Device{Kind: "one", Feeds: []string{"main"}, Load: &load, Speed: speed}
	}
	return p
}

// A fan of a plant that nothing pins is not at full speed: it follows the inlet and its parts.
func TestFansByACurve(t *testing.T) {
	m := model(t, oneOf(server(), 0.6, nil))
	s, out := rest(t, m)
	is := out.Devices[0].Out.Speed
	if !(is > 0.2 && is < 0.9) || !slices.Equal(s.Devices[0].Speeds, []float64{inside.ByCurve, inside.ByCurve}) {
		t.Errorf("at rest the fans turn at %v, and are set to %v", is, s.Devices[0].Speeds)
	}
	status, err := m.Status(s, out)
	if err != nil {
		t.Fatal(err)
	}
	if got := status.Devices["d"].Speed; got == nil || *got != is {
		t.Errorf("the status has the speed %v", got)
	}

	pinned := act(t, m, s, Act{Do: FanSpeed, Of: "d", To: new(1.0)})
	_, fast := step(t, m, pinned, 1)
	near(t, "a pinned speed", fast.Devices[0].Out.Speed, 1, 0)
	back := act(t, m, pinned, Act{Do: FanCurve, Of: "d"})
	again, _, err := m.Rest(back, nil)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "given back to its curve", again.Devices[0].Inside.Speeds[0], s.Devices[0].Inside.Speeds[0], 1e-6)

	full := model(t, oneOf(server(), 0.6, new(1.0)))
	_, out = rest(t, full)
	near(t, "a speed of the file", out.Devices[0].Out.Speed, 1, 0)
	if _, ok := filledOf(full)["/kinds/devices/one/fans/fan{1..2}/curve/rises"]; !ok {
		t.Errorf("the default curve is not named: %v", full.Filled())
	}
}

func filledOf(m *Model) map[string]float64 {
	all := map[string]float64{}
	for _, f := range m.Filled() {
		all[f.Place] = f.Is
	}
	return all
}

func TestACurveOfAKind(t *testing.T) {
	stated := server()
	stated.Fans = map[string]Fan{"fan{1..2}": {Still: 2, Turning: 28, Curve: &Curve{Inlet: [][2]float64{{0, 0.5}}}}}
	m := model(t, oneOf(stated, 1, nil))
	_, out := rest(t, m)
	near(t, "a curve of the inlet alone", out.Devices[0].Out.Speed, 0.5, 1e-9)

	parts := server()
	ofCPU := &Curve{Parts: [][2]float64{{0, 0.8}}, Of: []string{"cpu"}}
	parts.Fans = map[string]Fan{"fan{1..2}": {Still: 2, Turning: 28, Curve: ofCPU}}
	_, out = rest(t, model(t, oneOf(parts, 1, nil)))
	near(t, "a curve of a part alone", out.Devices[0].Out.Speed, 0.8, 1e-9)

	for name, bad := range map[string]Curve{
		"a part that is not there": {Of: []string{"gpu9"}},
		"nothing to follow":        {},
		"parts and no of":          {Inlet: [][2]float64{{0, 1}}, Rises: new(-1.0)},
		"a falling temperature":    {Inlet: [][2]float64{{30, 0.2}, {20, 0.5}}},
	} {
		k := server()
		k.Fans = map[string]Fan{"fan{1..2}": {Turning: 28, Curve: &bad}}
		if _, err := New(oneOf(k, 1, nil)); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

// A pump that moves no air follows no curve.
func TestAPumpOfCoolant(t *testing.T) {
	p := oneOf(pumped(), 1, nil)
	p.Devices["d"] = Device{Kind: "one", Feeds: []string{"main"}, Loops: []string{"w"}}
	p.Loops = map[string]Loop{"w": {Kind: "cdu", Water: Water{Temperature: 12, Flow: 600}, Set: 18}}
	p.Kinds.Loops = aHall(1, "", "passive").Kinds.Loops
	m := model(t, p)
	s, _ := rest(t, m)
	if !slices.Equal(s.Devices[0].Speeds, []float64{1}) || s.Devices[0].Inside.Speeds != nil {
		t.Errorf("the pump is set to %v, and has %v", s.Devices[0].Speeds, s.Devices[0].Inside.Speeds)
	}
	if _, err := m.Act(s, Act{Do: FanCurve, Of: "d"}); err == nil || !strings.Contains(err.Error(), "curve") {
		t.Errorf("a pump is given to its curve: %v", err)
	}
}

func TestADieInAPlant(t *testing.T) {
	k := server()
	gpu := k.Parts["gpu{1..2}"]
	gpu.Die = 25
	k.Parts["gpu{1..2}"] = gpu
	m := model(t, oneOf(k, 0, new(1.0)))
	s, _ := rest(t, m)
	s = act(t, m, s, Act{Do: Load, Of: "d", To: new(1.0)})
	next, out := step(t, m, s, 1)
	die := next.Devices[0].Inside.Dies[1]
	if !(die > next.Devices[0].Inside.Parts[1]+1) || out.Devices[0].Inside.Parts[1].Temperature != die {
		t.Errorf("the die is at %v, its sink at %v", die, next.Devices[0].Inside.Parts[1])
	}
	gpu.Within = 0
	k.Parts["gpu{1..2}"] = gpu
	if _, err := New(oneOf(k, 0, nil)); err == nil {
		t.Error("a die without within is taken")
	}
}

// Rest of a hall finds speeds and flows together, and ends, also where hot air comes back to the inlets.
func TestRestWithCurvesEnds(t *testing.T) {
	for _, contained := range []string{"", "cold", "hot"} {
		p := aHall(4, contained, "")
		for name, r := range p.Racks {
			d := r.Devices["n{1..10}"]
			d.Load, d.Speed = new(1.0), nil
			r.Devices = map[string]Device{"n{1..8}": d}
			p.Racks[name] = r
		}
		m := model(t, p)
		s, out, rounds, err := m.rest(m.Start(20), nil)
		if err != nil || rounds > 100 {
			t.Fatalf("%q: %d rounds, %v", contained, rounds, err)
		}
		t.Logf("%q: %d rounds, speed %v at an inlet of %v", contained, rounds, out.Devices[0].Out.Speed, out.Devices[0].Inlet)
		next, after := step(t, m, s, 10)
		for i := range after.Devices {
			near(t, "the speed a step after rest", after.Devices[i].Out.Speed, out.Devices[i].Out.Speed, 0.02)
			near(t, "its flow", next.Devices[i].Air.Flow, s.Devices[i].Air.Flow, 0.002)
		}
	}
}

// A state that was saved while the fans run up goes on with the same bits.
func TestFansOnTheirWayUp(t *testing.T) {
	p := aHall(1, "", "")
	d := p.Racks["r1-{1..10}"].Devices["n{1..10}"]
	d.Speed = nil
	p.Racks["r1-{1..10}"].Devices["n{1..10}"] = d
	m := model(t, p)
	s := m.Start(20)
	for range 10 {
		s, _ = step(t, m, s, 1)
	}
	if got := s.Devices[0].Inside.Speeds[0]; !(got > 0 && got < 0.5) {
		t.Fatalf("after 10 s the speed is %v", got)
	}
	var saved State
	if err := json.Unmarshal([]byte(asJSON(t, s)), &saved); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		s, _ = step(t, m, s, 1)
		saved, _ = step(t, m, saved, 1)
	}
	if asJSON(t, saved) != asJSON(t, s) {
		t.Error("the saved state goes on otherwise")
	}
	saved.Devices[0].Speeds = []float64{-0.5, inside.ByCurve}
	if _, _, err := m.Step(saved, nil, 1); err == nil {
		t.Error("a speed of -0.5 is taken")
	}
}

func BenchmarkHall320(b *testing.B) {
	for _, c := range []struct {
		name, contained string
		turning         bool
		layers          int
	}{{"open", "", false, 1}, {"contained", "cold", false, 1}, {"open-turning", "", true, 1},
		{"contained-turning", "cold", true, 1},
		{"layered-open", "", false, 3}, {"layered-contained", "cold", false, 3}, {"layered-open-turning", "", true, 3},
		{"layered-contained-turning", "cold", true, 3}} {
		b.Run(c.name, func(b *testing.B) {
			p := layered(aHall(4, c.contained, ""), c.layers)
			for name, r := range p.Racks {
				d := r.Devices["n{1..10}"]
				d.Speed = nil
				r.Devices = map[string]Device{}
				for n := range 8 { // up the rack, so that they lie in all layers
					d.RU = 5*n + 1
					r.Devices["n"+digits(n+1)] = d
				}
				p.Racks[name] = r
			}
			m := model(b, p)
			s, _ := rest(b, m)
			n := 0
			b.ReportAllocs()
			for b.Loop() {
				if c.turning {
					n++
					s.Devices = slices.Clone(s.Devices)
					for i := range s.Devices {
						v := slices.Clone(s.Devices[i].Speeds)
						for k := range v {
							v[k] = 0.5 + 0.004*float64(n%100)
						}
						s.Devices[i].Speeds = v
					}
				}
				s, _ = step(b, m, s, 1)
			}
		})
	}
}

// Fans on their curves are in parts where they are in the whole, on the way up and down.
func TestFansByACurveInParts(t *testing.T) {
	notInBrowser(t)
	p := openFloor()
	for _, rack := range p.Racks {
		for name, d := range rack.Devices {
			d.Speed = nil
			rack.Devices[name] = d
		}
	}
	p.Pods = map[string]Pod{"row": {Of: []string{"r2-{1..10}"}}}
	moved := 0.0
	compare(t, p, 60, nil, []timed{{5, Act{Do: Load, Of: "r2-{1..10}/n{1..10}", To: new(1.0)}}}, nil,
		func(m *Model, w, s State, outW, out Output) {
			for i := range out.Devices {
				near(t, m.devices[i].name+" speed", out.Devices[i].Out.Speed, outW.Devices[i].Out.Speed, 1e-3)
			}
			moved = max(moved, out.Devices[m.byDevice["r2-1/n1"]].Out.Speed)
		})
	if !(moved > 0.3 && moved < 1) {
		t.Errorf("the fans came to %v", moved)
	}
}
