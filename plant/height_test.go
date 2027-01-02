// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/room"
)

// tall is a hall of three layers with one row, whose racks have one server that takes the units from ru on, eight of them.
func tall(ru int) Plant {
	p := layered(aHall(1, "cold", ""), 3)
	change(p.Kinds.Devices, "server", func(k *DeviceKind) { k.Units = 8 })
	change(p.Racks, "r1-{1..10}", func(r *Rack) {
		r.Devices = map[string]Device{"n1": {Kind: "server", RU: ru, Feeds: []string{"a1", "b1"},
			Load: new(0.6), Speed: new(1.0)}}
	})
	return p
}

func TestADeviceHasTheAirOfItsUnits(t *testing.T) {
	for _, c := range []struct {
		name  string
		ru    int
		units int       // of the racks
		want  []float64 // shares, nil for no layers
	}{
		{"across a boundary", 11, 0, []float64{0.5, 0.5}},
		{"in one layer", 1, 0, nil},
		{"with no place", 0, 0, nil},
		{"in racks of 24 units", 11, 24, []float64{0.75, 0.25}},
		{"above what the racks have", 41, 12, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := tall(c.ru)
			change(p.Kinds.Racks, "rack", func(k *RackKind) { k.Units = c.units })
			m := model(t, p)
			s, out := rest(t, m)
			air := s.Devices[m.byDevice["r1-1/n1"]].Air
			var shares []float64
			mean, sum := 0.0, 0.0
			for _, l := range air.Layers {
				shares = append(shares, l.Share)
				mean, sum = mean+l.Share*l.Temperature, sum+l.Share
			}
			if !slices.Equal(shares, c.want) {
				t.Fatalf("shares are %v, want %v", shares, c.want)
			}
			if c.want != nil {
				near(t, "the shares", sum, 1, 1e-12)
				near(t, "the mean of the layers", mean, air.Temperature, 1e-9)
				near(t, "what the device breathes", out.Devices[m.byDevice["r1-1/n1"]].Inlet, mean, 0.5)
			}
		})
	}
}

func TestAStateWithMoreLayersOfADeviceThanThereAreIsRefused(t *testing.T) {
	m := model(t, tall(11))
	s, _ := rest(t, m)
	for name, layers := range map[string][]edge.Layer{"too many": make([]edge.Layer, room.MostLayers+1),
		"no number": {{Temperature: math.NaN(), Share: 1}}} {
		wrong := s.copied()
		wrong.Devices = slices.Clone(wrong.Devices)
		wrong.Devices[0].Air.Layers = layers
		if _, _, err := m.Step(wrong, nil, 1); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
}

func TestAnAirHandlerDrawsAndBlowsAtItsHeights(t *testing.T) {
	// The racks have 42 units of 44.45 mm, so the middle of three layers is from 622.3 to 1244.6 mm.
	for _, c := range []struct {
		draws, blows *float64
		from, to     int
	}{
		{nil, nil, 2, 0},
		{new(1000.), new(700.), 1, 1},
		{new(1244.5), new(1244.7), 1, 2},
		{new(0.), new(20000.), 0, 2},
	} {
		p := tall(11)
		change(p.Rooms, "hall", func(r *Room) { r.Floor = nil })
		change(p.Kinds.AirHandlers, "crah", func(k *AirHandlerKind) { k.Draws, k.Blows = c.draws, c.blows })
		m := model(t, p)
		if u := m.rooms[0].spec.Units[0]; u.Draws != c.from || u.Blows != c.to {
			t.Errorf("draws %v and blows %v: layers %d and %d, want %d and %d", c.draws, c.blows, u.Draws, u.Blows, c.from, c.to)
		}
	}
}

// A number that counts for nothing in a hall is not said to be filled in for it.
func TestHeightsAreFilledInWhereTheyCount(t *testing.T) {
	for _, floor := range []bool{true, false} {
		p := tall(11)
		change(p.Rooms, "hall", func(r *Room) {
			if r.Ceiling = (&Plenum{Volume: 100, Leak: 1}); !floor {
				r.Floor, r.Ceiling = nil, nil
			}
		})
		var said []string
		for _, f := range model(t, p).Filled() {
			said = append(said, f.Place)
		}
		for _, place := range []string{"/kinds/airHandlers/crah/draws", "/kinds/airHandlers/crah/blows"} {
			if slices.Contains(said, place) == floor {
				t.Errorf("with a floor and a ceiling %v: %s in %v", floor, place, said)
			}
		}
	}
}

func TestHeightsThatAreRefused(t *testing.T) {
	for name, how := range map[string]func(*Plant){
		"draws": func(p *Plant) {
			change(p.Kinds.AirHandlers, "crah", func(k *AirHandlerKind) { k.Draws = new(-1.) })
		},
		"blows": func(p *Plant) {
			change(p.Kinds.AirHandlers, "crah", func(k *AirHandlerKind) { k.Blows = new(20001.) })
		},
		"units": func(p *Plant) { change(p.Kinds.Racks, "rack", func(k *RackKind) { k.Units = 101 }) },
	} {
		p := tall(11)
		how(&p)
		if _, err := New(p); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

// The sums of the status close in each layer of each aisle, as a reader of the JSON would work them out.
func TestTheStatusClosesInEachLayer(t *testing.T) {
	type aisle struct {
		Layers, Up, FromRoom, ToRacks []float64
		Supplied                      float64
	}
	for _, c := range []struct {
		contained string
		pods      bool // which share their hot aisle with the hall
	}{{"cold", false}, {"hot", false}, {"", false}, {"cold", true}, {"", true}} {
		contained := c.contained
		p := layered(aHall(2, contained, ""), 3)
		change(p.Rooms, "hall", func(r *Room) { r.Ceiling = &Plenum{Volume: 100, Leak: 1} })
		change(p.Kinds.Aisles, "doors", func(k *AisleKind) { k.Opening = 2 })
		if c.pods {
			p = inPods(p, 2)
		}
		m := model(t, p)
		s, out := rest(t, m)
		var parts apart
		if c.pods {
			parts = split(t, m)
			parts.become(t, s, out)
			s, out = parts.step(t, s, nil, 1)
		}
		for range 2 {
			status, err := m.Status(s, out)
			if err != nil {
				t.Fatal(err)
			}
			var read struct {
				Rooms map[string]struct {
					Units  int
					Layers []float64
					Up     []float64
					Aisles map[string]aisle
				}
				Racks map[string]struct {
					Layers []struct{ Inlet, Takes, HotShare, Behind, Out, Gives float64 }
				}
			}
			if err := json.Unmarshal([]byte(asJSON(t, status)), &read); err != nil {
				t.Fatal(err)
			}
			hall := read.Rooms["hall"]
			if hall.Units != 42 || len(hall.Layers) != 3 || len(hall.Up) != 2 || len(hall.Aisles) != 4 {
				t.Fatalf("%s: the hall is %+v", contained, hall)
			}
			for name, a := range hall.Aisles {
				if len(a.Layers) != 3 || len(a.Up) != 2 || len(a.FromRoom) != 3 || len(a.ToRacks) != 3 {
					t.Fatalf("%s: %s is %+v", contained, name, a)
				}
				moved := 0.0
				for l := range 3 {
					in := a.FromRoom[l]
					if l > 0 {
						in += a.Up[l-1]
					}
					if l < 2 {
						in -= a.Up[l]
					}
					if name[0] == 'c' && l == 0 || name[0] == 'h' && l == 2 {
						in += a.Supplied
					}
					moved = max(moved, math.Abs(a.ToRacks[l]))
					near(t, contained+": "+name+", the sum of a layer", in-a.ToRacks[l], 0, 1e-3)
				}
				if !(moved > 0.1) || !(math.Abs(a.Supplied) > 0.1) {
					t.Errorf("%s: %s moves %v and is supplied %v", contained, name, moved, a.Supplied)
				}
			}
			if rack := read.Racks["r1-1"].Layers; len(rack) != 3 || !(rack[0].Takes > 0 && rack[0].Inlet > 0) {
				t.Errorf("%s: the rack is %+v", contained, rack)
			}
			off := Act{Do: AirHandlerOff, Of: "hall/crah1"}
			if s = act(t, m, s, off); !c.pods {
				s, out = step(t, m, s, 30)
				continue
			}
			parts.hall.Tell(off)
			s, out = parts.step(t, s, nil, 30)
		}
	}
}

func TestOneLayerHasNoListsInItsStatus(t *testing.T) {
	m := model(t, aHall(1, "cold", ""))
	s, out := rest(t, m)
	status, err := m.Status(s, out)
	if err != nil {
		t.Fatal(err)
	}
	text := asJSON(t, status) + asJSON(t, s)
	for _, member := range []string{`"layers"`, `"up":[`, `"units"`, `"supplied"`, `"toRacks"`, `"Layers"`} {
		if strings.Contains(text, member) {
			t.Errorf("%s is in %s", member, text)
		}
	}
}

// A device has some of the heat that the one right below it sheds, in a plant in pods as in a whole one.
func TestHeatGoesUpAStackOfDevices(t *testing.T) {
	warmer := func(p Plant, stack float64, of string) float64 {
		change(p.Rooms, "hall", func(r *Room) { r.Stack = stack })
		m := model(t, p)
		_, out := rest(t, m)
		return out.Devices[m.byDevice[of]].Inlet
	}
	// two rows, so that the machines of the second pod have other numbers than in the whole plant
	stacked := func(ru ...int) Plant {
		p, one := layered(aHall(2, "cold", ""), 3), tall(11)
		change(p.Kinds.Devices, "server", func(k *DeviceKind) { k.Units = 8 })
		for _, row := range []string{"r1-{1..10}", "r2-{1..10}"} {
			change(p.Racks, row, func(r *Rack) {
				r.Devices = map[string]Device{}
				for n, at := range ru {
					d := one.Racks["r1-{1..10}"].Devices["n1"]
					d.RU = at
					r.Devices["n"+digits(n+1)] = d
				}
			})
		}
		return p
	}
	for _, c := range []struct {
		name string
		ru   []int
		of   string
		more bool
	}{
		{"right above", []int{11, 19}, "r1-1/n2", true},
		{"the lower one", []int{11, 19}, "r1-1/n1", false},
		{"above a gap", []int{11, 20}, "r1-1/n2", false},
	} {
		rise := warmer(stacked(c.ru...), 0.5, c.of) - warmer(stacked(c.ru...), 0, c.of)
		if (rise > 0.05) != c.more || math.Abs(rise) > 2 || !c.more && math.Abs(rise) > 0.01 {
			t.Errorf("%s: %v K warmer", c.name, rise)
		}
	}

	m := model(t, func() Plant {
		p := inPods(stacked(11, 19), 2)
		change(p.Rooms, "hall", func(r *Room) { r.Stack = 0.5 })
		return p
	}())
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	n2 := m.byDevice["r2-1/n2"]
	want := out.Devices[n2].Inlet
	for range 5 {
		s, out = a.step(t, s, nil, 1)
	}
	near(t, "in pods", out.Devices[n2].Inlet, want, 0.01)
}

// A layer of air has the rack units whose middle is in it, and one on a border goes up.
func TestLayerUnits(t *testing.T) {
	for _, c := range []struct {
		units, layers int
		want          string
	}{
		{48, 3, "1-16 17-32 33-48"},
		{42, 4, "1-10 11-21 22-31 32-42"},
		{42, 1, "1-42"},
		{1, 3, "1-0 1-1 2-1"}, // fewer units than layers leave some without one
	} {
		var got []string
		for l := range c.layers {
			from, to := LayerUnits(c.units, c.layers, l+1)
			got = append(got, fmt.Sprintf("%d-%d", from, to))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%d units in %d layers: %v, want %s", c.units, c.layers, got, c.want)
		}
	}
}
