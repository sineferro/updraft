// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"math"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// blade gives seven eighths of its heat to a cold plate and the rest to a little air.
func blade() DeviceKind {
	return DeviceKind{
		Parts: map[string]Part{
			"chip": {Idle: 300, Busy: 2800, Stores: 3000, Within: 0.002, Passes: 300, ToAir: 1},
			"rest": {Idle: 80, Busy: 320, Stores: 800, Within: 0.05, Passes: 20, ToAir: 0.5},
		},
		Fans:    map[string]Fan{"fan{1..2}": {Still: 2, Turning: 18}},
		Air:     []Stream{{Flow: 0.04, Stages: []Stage{{Past: []string{"fan{1..2}"}}, {Past: []string{"rest"}}}}},
		Coolant: []Stream{{Flow: 4, Passes: 0.6, Stages: []Stage{{Past: []string{"chip"}}}}},
		Stops:   100, InletLimit: new(32.),
	}
}

// openFloor is a hall with a row at a contained aisle, one at open aisles, and four racks on the open floor: two with liquid and
// a little air, and two with liquid alone. Four devices stand in no room.
func openFloor() Plant {
	p := aHall(2, "cold", "passive")
	p.Kinds.Devices["blade"] = blade()
	change(p.Kinds.Loops, "cdu", func(k *LoopKind) {
		k.Volume, k.Pump, k.Exchanger = 800, Pump{Head: 200, Falls: 100, At: 900, Watts: 6000},
			Exchanger{UA: 150e3, Flow: 1200, Water: 1500}
	})
	change(p.Loops, "cdu", func(l *Loop) { l.Water.Flow = 1500 })
	change(p.Rooms, "hall", func(r *Room) {
		r.Structure = Structure{Stores: 1e6, Passes: 10e3} // little, so that much happens soon
		r.Aisles = map[string]Aisle{"c1": {Kind: "doors", Side: "cold", Contained: true, Volume: 30},
			"c2": {Kind: "doors", Side: "cold", Volume: 30}, "h{1..2}": {Kind: "doors", Side: "hot", Volume: 30}}
	})
	change(p.Racks, "r1-{1..10}", func(r *Rack) { r.Door, r.DoorLoop = "", "" })
	change(p.Racks, "r2-{1..10}", func(r *Rack) { r.Door, r.DoorLoop = "", "" })
	p.Feeds["a3"] = Feed{On: "1-main", Breaker: "row", Rating: 130e3}
	p.Racks["nv-{1..2}"] = Rack{Kind: "rack", Room: "hall", Door: "passive", DoorLoop: "cdu", Devices: map[string]Device{
		"t{1..18}": {Kind: "blade", Feeds: []string{"a3"}, Loops: []string{"cdu"}, Load: new(0.6), Speed: new(1.0)}}}
	p.Racks["wet-{1..2}"] = Rack{Kind: "rack", Room: "hall", Devices: map[string]Device{
		"t{1..18}": {Kind: "tray", Feeds: []string{"a3"}, Loops: []string{"cdu"}, Load: new(0.6)}}}
	p.Devices = map[string]Device{"tub{1..4}": {Kind: "tray", Feeds: []string{"a3"}, Loops: []string{"cdu"}, Load: new(0.6)}}
	return p
}

// The losses that parts are held to.
var losses = []struct {
	name    string
	seconds int
	first   []Act
	acts    []timed
	moves   float64 // K that some inlet goes at least
	event   What    // that has to come
}{
	{name: "an air handler is lost", seconds: 180, acts: []timed{{5, Act{Do: AirHandlerOff, Of: "hall/crah1"}}}, moves: 2},
	{name: "all air handlers are lost", seconds: 180,
		acts: []timed{{5, Act{Do: AirHandlerOff, Of: "hall/crah{1..2}"}}}, moves: 8, event: InletOver},
	{name: "the pumps are lost", seconds: 120, acts: []timed{{5, Act{Do: PumpOff, Of: "cdu"}}}, moves: 0.5},
	{name: "a feed is lost", seconds: 180, acts: []timed{{5, Act{Do: FeedOff, Of: "1-main"}}}, moves: 2, event: DeviceDark},
	{name: "all fans stop", seconds: 120, acts: []timed{{5, Act{Do: FanSpeed, Of: "r{1..2}-{1..10}/n{1..10}", To: new(0.)}},
		{5, Act{Do: FanSpeed, Of: "nv-{1..2}/t{1..18}", To: new(0.)}}}, moves: 2},
	{name: "jobs start at once", seconds: 180,
		first: []Act{{Do: JobStop, Of: "train"}, {Do: Load, Of: "nv-{1..2}/t{1..18}", To: new(0.)}},
		acts:  []timed{{5, Act{Do: JobStart, Of: "train"}}}, moves: 0.05, event: BreakerOpened},
}

func TestPartsOnTheOpenFloorAsWhole(t *testing.T) {
	notInBrowser(t)
	pod := Pod{Aisle: "hall/c1", Of: []string{"r1-{1..10}"}}
	for _, c := range []struct {
		name   string
		pods   map[string]Pod
		change func(*Plant)
		few    bool // losses, as one of the others has the rest
	}{
		{name: "racks of liquid alone", pods: map[string]Pod{"wet{1..2}": {Of: []string{"wet-{}"}}}},
		{name: "devices in no room", pods: map[string]Pod{"tubs": {Of: []string{"tub{1..4}"}}}, few: true},
		{name: "racks with a little air", pods: map[string]Pod{"nv{1..2}": {Of: []string{"nv-{}"}}}},
		{name: "a row that is all air", pods: map[string]Pod{"row": {Of: []string{"r2-{1..10}"}}}},
		{name: "a row cut in two at its aisles",
			pods: map[string]Pod{"left": {Of: []string{"r2-{1..3}"}}, "right": {Of: []string{"r2-{4..10}"}}}, few: true},
		{name: "all of it",
			pods: map[string]Pod{"p1": pod, "row": {Of: []string{"r2-{1..10}"}}, "nv{1..2}": {Of: []string{"nv-{}"}},
				"wet": {Of: []string{"wet-{1..2}"}}}},
		{name: "a hot aisle of two parts", pods: map[string]Pod{"p1": pod, "row": {Of: []string{"r2-{1..10}"}}},
			change: func(p *Plant) { change(p.Racks, "r2-{1..10}", func(r *Rack) { r.Hot = "h1" }) }, few: true},
		{name: "a row in the open", pods: map[string]Pod{"row": {Of: []string{"r2-{1..10}"}}},
			change: func(p *Plant) { change(p.Racks, "r2-{1..10}", func(r *Rack) { r.Cold, r.Hot = "", "" }) }, few: true},
		{name: "hot aisles under a ceiling", pods: map[string]Pod{"p1": pod, "row": {Of: []string{"r2-{1..10}"}}},
			change: func(p *Plant) {
				change(p.Rooms, "hall", func(r *Room) { r.Ceiling = &Plenum{Volume: 100, Leak: 1} })
			}, few: true},
		{name: "racks that go by the mix", pods: map[string]Pod{"left": {Of: []string{"r2-{1..3}"}}},
			change: func(p *Plant) { change(p.Kinds.Racks, "rack", func(k *RackKind) { k.ByMix = true }) }, few: true},
		{name: "no raised floor", pods: map[string]Pod{"left": {Of: []string{"r2-{1..3}"}}, "nv": {Of: []string{"nv-{1..2}"}}},
			change: func(p *Plant) { change(p.Rooms, "hall", func(r *Room) { r.Floor = nil }) }, few: true},
	} {
		for _, l := range losses {
			if c.few && l.event != InletOver && l.event != DeviceDark {
				continue
			}
			t.Run(c.name+"/"+l.name, func(t *testing.T) {
				t.Parallel()
				p := openFloor()
				p.Jobs = map[string]Job{"train": {Of: []string{"r{1..2}-{1..10}/n{1..10}", "nv-{1..2}/t{1..18}",
					"wet-{1..2}/t{1..18}"}, High: 1, Low: 0.1, Period: 7.3, Share: new(0.9)}}
				if c.change != nil {
					c.change(&p)
				}
				p.Pods = c.pods
				first := l.first
				if first == nil {
					first = []Act{{Do: JobStop, Of: "train"}}
				}
				d := compare(t, p, l.seconds, first, l.acts, nil)
				t.Logf("inlets %.2g K apart of %.2f, %d events %.3f s apart, %d missed", d.inlet, d.moved, d.events, d.event,
					len(d.missed))
				if !(d.moved >= l.moves) || l.event != "" && !slices.Contains(d.kinds, l.event) {
					t.Errorf("too little goes on: %v K, and %v", d.moved, d.kinds)
				}
				// Promised are 0.5 K and a step.
				if !(d.inlet <= 0.01) || !(d.event <= 0.001) || len(d.missed) > 0 {
					t.Errorf("inlets are %v K apart, events %v s, and there is no other for %v", d.inlet, d.event,
						d.missed[:min(3, len(d.missed))])
				}
			})
		}
	}
}

// aSiteOfHalls has two halls on one loop and one feed: that of openFloor, and another with a row of its own. By their names
// r1 is the row of the pod, r2 the open one, nv-1 a rack.
func aSiteOfHalls() Plant {
	p := openFloor()
	p.Rooms["east"] = aHall(1, "cold", "").Rooms["hall"]
	p.Racks["e-{1..10}"] = Rack{Kind: "rack", Room: "east", Cold: "c1", Hot: "h1", Door: "passive", DoorLoop: "cdu",
		Devices: map[string]Device{"n{1..10}": {Kind: "server", Feeds: []string{"a1", "b1"}, Load: new(0.6), Speed: new(1.0)}}}
	change(p.Feeds, "a{1..2}", func(f *Feed) { f.Rating = 100e3 })
	change(p.Feeds, "b{1..2}", func(f *Feed) { f.Rating = 100e3 })
	return p
}

// A site may be cut at a rack, a row, a pod and a hall, and at all of them at once. What goes on is the same, and so are the sums
// of each level: what it draws, the heat that it gives to air and to coolant, and the air and the coolant that pass it.
func TestASiteCutAtEachLevel(t *testing.T) {
	notInBrowser(t)
	rack, row := Pod{Of: []string{"nv-1"}}, Pod{Of: []string{"r2-{1..10}"}}
	pod, hall := Pod{Aisle: "hall/c1", Of: []string{"r1-{1..10}"}}, Pod{Room: "east", Of: []string{"e-{1..10}"}}
	levels := map[string][]string{"rack": {"nv-1/"}, "row": {"r2-"}, "pod": {"r1-"}, "hall": {"e-"},
		"other hall": {"r1-", "r2-", "nv-", "wet-"}, "no hall": {"tub"}, "site": {""}}
	dry := []int{2, 4}
	without := map[string][]int{"row": dry, "pod": dry, "hall": dry, "no hall": {3}}
	for name, pods := range map[string]map[string]Pod{"rack": {"rack": rack}, "row": {"row": row}, "pod": {"pod": pod},
		"hall": {"hall": hall}, "all": {"rack": rack, "row": row, "pod": pod, "hall": hall}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := aSiteOfHalls()
			p.Pods = pods
			apart, most := map[string][5]float64{}, map[string][5]float64{}
			note := func(what string, got, want [5]float64) {
				off, top := apart[what], most[what]
				for i := range want {
					off[i], top[i] = max(off[i], math.Abs(got[i]-want[i])), max(top[i], math.Abs(want[i]))
				}
				apart[what], most[what] = off, top
			}
			d := compare(t, p, 240, nil, []timed{{5, Act{Do: AirHandlerOff, Of: "hall/crah{1..2}"}},
				{5, Act{Do: AirHandlerOff, Of: "east/crah1"}}, {60, Act{Do: PumpOff, Of: "cdu"}},
				{120, Act{Do: FeedOff, Of: "1-main"}}}, nil,
				func(m *Model, w, s State, outW, out Output) {
					for level, of := range levels {
						note(level, sums(m, s, out, of), sums(m, w, outW, of))
					}
					loop := func(s State, out Output) [5]float64 {
						return [5]float64{out.Feeds[m.byFeed["1-main"]].Drawn, s.Loops[0].Coolant.Supply, out.Loops[0].Heat,
							s.Loops[0].Speed, s.Loops[0].Coolant.Return}
					}
					note("shared", loop(s, out), loop(w, outW))
				})
			worst := 0.0
			for what, off := range apart {
				for i, x := range off {
					if top := most[what][i]; top > 0 {
						worst = max(worst, x/top)
					} else if x > 0 || !slices.Contains(without[what], i) {
						t.Errorf("%s: of %v nothing is summed at %d", what, most[what], i)
					}
				}
			}
			t.Logf("inlets %.2g K apart of %.2f, sums by %.2g, %d events %.3f s apart", d.inlet, d.moved, worst, d.events,
				d.event)
			if !(d.moved > 10) || !slices.Contains(d.kinds, DeviceDark) || !slices.Contains(d.kinds, InletOver) {
				t.Errorf("too little goes on: %v K, and %v", d.moved, d.kinds)
			}
			if !(d.inlet <= 0.01) || !(d.event <= 0.001) || len(d.missed) > 0 || !(worst <= 1e-3) {
				t.Errorf("inlets are %v K apart, sums %v, events %v s, and there is no other for %v", d.inlet, worst, d.event,
					d.missed[:min(3, len(d.missed))])
			}
		})
	}
}

// sums is what all devices do whose names begin so: W drawn, W to air and to coolant, m3/s of air and l/min of coolant.
func sums(m *Model, s State, out Output, begin []string) (all [5]float64) {
	for i, d := range m.devices {
		if !slices.ContainsFunc(begin, func(b string) bool { return strings.HasPrefix(d.name, b) }) {
			continue
		}
		did := &out.Devices[i].Out
		for _, watts := range did.Feeds {
			all[0] += watts
		}
		all[1] += did.Exhaust + did.Shed
		if d.room != none {
			all[3] += s.Devices[i].Air.Flow
		}
		for n, b := range d.branches {
			all[2] += did.Coolant[n].Heat
			all[4] += s.Loops[b.loop].Flows[b.at] * 60e3
		}
	}
	return all
}

// Touches names every pod whose part an act changes, whatever the act, and for one thing no other pod.
func TestWhatActsTouch(t *testing.T) {
	p := aSiteOfHalls()
	p.Pods = map[string]Pod{"nv": {Of: []string{"nv-1"}}, "r1": {Aisle: "hall/c1", Of: []string{"r1-{1..10}"}},
		"east": {Room: "east", Of: []string{"e-{1..10}"}}}
	p.Jobs = map[string]Job{"j": {Of: []string{"nv-{1..2}/t1"}, High: 1, Period: 9}}
	p.Kinds.Capping = map[string]CappingKind{"quick": {Delay: new(4.)}}
	p.Capping = map[string]Capping{"row": {Kind: "quick", Feed: "b1", Limit: 40e3},
		"own": {Kind: "quick", Of: []string{"r1-{1..10}"}, Limit: 60e3}}
	p.Probes = map[string]Probe{"front": {Rack: "nv-1", Side: "front"}, "room": {Room: "hall"}}
	change(p.Kinds.Devices, "server", func(k *DeviceKind) {
		change(k.Supplies, "psu1", func(s *Supply) { s.Rated, s.Limits, s.HoldUp = 1500, [][2]float64{{1.1, 7.3}}, 0.02 })
	})
	m := model(t, p)
	s, out := rest(t, m)
	for i := range s.Devices { // so that each act has something to undo
		for n := range s.Devices[i].Supplies {
			if l := m.devices[i].kind.supplies[n].limit; l != nil {
				s.Devices[i].Supplies = slices.Clone(s.Devices[i].Supplies)
				s.Devices[i].Supplies[n].Limit.Off = true
			}
		}
	}
	sp, err := m.Split()
	if err != nil {
		t.Fatal(err)
	}
	names := m.Pods()
	for _, c := range []struct {
		act  Act
		want []string
	}{
		{Act{Do: Load, Of: "nv-1/t1", To: new(0.1)}, []string{"nv"}},
		{Act{Do: Cap, Of: "r1-1/n1/cpu", To: new(9.)}, []string{"r1"}},
		{Act{Do: FanOff, Of: "e-1/n{1..2}/fan1"}, []string{"east"}},
		{Act{Do: DeviceOff, Of: "nv-2/t1"}, nil},
		{Act{Do: SupplyFail, Of: "r1-1/n1/psu1"}, []string{"r1"}},
		{Act{Do: SupplyReset, Of: "r{1..2}-1/n1/psu1"}, []string{"r1"}},
		{Act{Do: DoorOpen, Of: "nv-1"}, []string{"nv"}},
		{Act{Do: DoorOpen, Of: "nv-2"}, nil},
		{Act{Do: AirHandlerOff, Of: "east/crah1"}, []string{"east"}},
		{Act{Do: WaterFlow, Of: "east/crah1", To: new(9.)}, []string{"east"}},
		{Act{Do: AirHandlerOff, Of: "hall/crah1"}, nil},
		{Act{Do: AisleOpen, Of: "hall/c1"}, []string{"r1"}},
		{Act{Do: AisleOpen, Of: "east/c1"}, []string{"east"}},
		{Act{Do: CappingOff, Of: "own"}, []string{"r1"}},
		{Act{Do: CappingOff, Of: "row"}, nil},
		{Act{Do: ProbeOff, Of: "front"}, []string{"nv"}},
		{Act{Do: ProbeOff, Of: "room"}, nil},
		{Act{Do: JobStop, Of: "j"}, []string{"nv"}},
		{Act{Do: PumpOff, Of: "cdu"}, nil},
		{Act{Do: FeedOff, Of: "a1"}, nil},
	} {
		next := act(t, m, s, c.act)
		before, err := sp.Cut(s, out)
		if err != nil {
			t.Fatal(err)
		}
		after, err := sp.Cut(next, out)
		if err != nil {
			t.Fatal(err)
		}
		var touched, changed []string
		for n, is := range sp.Touches(c.act) {
			a, b := before[n].State, after[n].State
			a.On, a.Feeds, a.Loops = b.On, b.Feeds, b.Loops // told in each step
			if c.act.Do == JobStop && names[n] != "nv" {
				a.Jobs, b.Jobs = nil, nil // of no device there
			}
			if !reflect.DeepEqual(a, b) {
				changed = append(changed, names[n])
			}
			if is {
				touched = append(touched, names[n])
			}
		}
		if !slices.Equal(touched, c.want) || !slices.Equal(changed, c.want) {
			t.Errorf("%s of %s touches %v and changes %v, want %v", c.act.Do, c.act.Of, touched, changed, c.want)
		}
	}
}

// A part is said by the name of a pod, without its hall where no two halls have one of that name, or by the name of a room.
func TestPartNames(t *testing.T) {
	p := aSiteOfHalls()
	p.Pods = map[string]Pod{"hall/p1": {Aisle: "hall/c1", Of: []string{"r1-{1..10}"}}, "hall/row": {Of: []string{"r2-{1..10}"}},
		"east/row": {Of: []string{"e-{1..10}"}}}
	m := model(t, p)
	for said, want := range map[string]string{"p1": "hall/p1", "hall/p1": "hall/p1", "hall/row": "hall/row", "east": "east"} {
		if got, err := m.PartName(said); err != nil || got != want {
			t.Errorf("%q is %q: %v", said, got, err)
		}
	}
	for said, says := range map[string]string{"row": "east/row, hall/row: say which", "p2": `no such pod or room: "p2"`} {
		if _, err := m.PartName(said); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%q: %v, want %q", said, err, says)
		}
	}
	sp, err := m.Split("p1", "east")
	if err != nil || !slices.Equal(sp.Parts(), []string{"hall/p1", "east"}) {
		t.Errorf("cut into %v: %v", sp.Parts(), err)
	}
}

// The long comparisons of parts with the whole hold to bounds, which say nothing of bits and are the same on each processor. In
// a browser, where they run one after another, TestTheSameBitsInParts stands for them.
func notInBrowser(t *testing.T) {
	t.Helper()
	if runtime.GOARCH == "wasm" {
		t.Skip("TestTheSameBitsInParts runs parts here")
	}
}

// A plant cut at every level has the same bits on each processor, through what is lost and done to it.
func TestTheSameBitsInParts(t *testing.T) {
	p := aSiteOfHalls()
	p.Pods = map[string]Pod{"rack": {Of: []string{"nv-1"}}, "row": {Of: []string{"r2-{1..10}"}},
		"pod": {Aisle: "hall/c1", Of: []string{"r1-{1..10}"}}, "hall": {Room: "east", Of: []string{"e-{1..10}"}}}
	p.Jobs = map[string]Job{"train": {Of: []string{"r{1..2}-{1..10}/n{1..10}", "nv-{1..2}/t{1..18}"}, High: 1, Low: 0.1,
		Period: 7.3, Share: new(0.9)}}
	p.Kinds.Capping = map[string]CappingKind{"quick": {Delay: new(4.)}}
	p.Capping = map[string]Capping{"of-hall": {Kind: "quick", Feed: "b1", Limit: 40e3},
		"of-pod": {Kind: "quick", Of: []string{"r1-{1..10}"}, Limit: 60e3}}
	m := model(t, p)
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	acts := map[int]Act{5: {Do: AirHandlerOff, Of: "hall/crah{1..2}"}, 10: {Do: AirHandlerOff, Of: "east/crah1"},
		15: {Do: PumpOff, Of: "cdu"}, 20: {Do: FeedOff, Of: "1-main"}, 25: {Do: JobStop, Of: "train"},
		30: {Do: AisleOpen, Of: "hall/c1"}, 35: {Do: FanOff, Of: "e-1/n{1..2}/fan1"}}
	h := sha256.New()
	for at := range 45 {
		if do, is := acts[at]; is {
			s = act(t, m, s, do)
			a.become(t, s, out)
		}
		s, out = a.step(t, s, nil, 1)
		for i := range out.Devices {
			for _, x := range []float64{out.Devices[i].Inlet, s.Devices[i].Air.Flow} {
				h.Write(binary.LittleEndian.AppendUint64(nil, math.Float64bits(x)))
			}
		}
		for _, l := range out.Loops {
			h.Write(binary.LittleEndian.AppendUint64(nil, math.Float64bits(l.Heat)))
		}
	}
	const want = "0c8e5bc398fbfc62a1ed9a9825c04b7c5da015418ca8b98a8491341c77755aea"
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		t.Errorf("the bits of a plant in parts are %s, want %s", got, want)
	}
}
