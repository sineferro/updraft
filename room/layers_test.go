// SPDX-License-Identifier: Apache-2.0

package room

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
)

// oneRack is a rack of three machines of 1 m3/s, one in each layer, between an open cold aisle with tiles and the open room,
// which is so large that it stays as it is.
func oneRack(supplied float64) (Spec, Input) {
	spec := Spec{
		Layers: 3, Volume: 1e30, UnitsPush: 500, Floor: &Plenum{Volume: 1}, Units: []Unit{{Flow: 1, Coil: coil}},
		Aisles: []Aisle{{Volume: 30, Opening: 10}}, Racks: []Rack{{Cold: 0, Hot: Open}},
	}
	in := Input{Units: []UnitInput{{On: supplied > 0, Speed: supplied, Set: 20,
		Water: exchanger.Fluid{Temperature: 7, Flow: 1}}}, Opened: []bool{false}, Doors: make([]DoorInput, 1)}
	for l := range 3 {
		layers := make([]float64, 3)
		layers[l] = 1
		spec.Machines = append(spec.Machines, Machine{Face: face(1, 100), Layers: layers})
		in.Machines = append(in.Machines, MachineInput{In: true, Speed: 1})
	}
	return spec, in
}

// long is a step from air of one temperature that ends at rest, but for what is so large that it stays.
func long(t testing.TB, spec Spec, in Input, temperature float64) (State, Output) {
	t.Helper()
	m := model(t, spec)
	s := m.Start(temperature)
	s.Floor = 20
	var out Output
	for range 4 {
		s, out = m.Step(s, in, 1e9)
	}
	return s, out
}

func TestAnAisleByHand(t *testing.T) {
	for _, one := range []struct {
		name     string
		supplied float64
		closed   bool
		want     [3]float64
	}{
		{"with more than the machines take", 3.6, false, [3]float64{20, 20, 20}},
		{"with two thirds", 2, false, [3]float64{20, 20, 30}},
		{"with half", 1.5, false, [3]float64{20, 25, 30}},
		{"with none", 0, false, [3]float64{30, 30, 30}},
		{"closed, with what they take", 3, true, [3]float64{20, 20, 20}},
	} {
		spec, in := oneRack(one.supplied / 3.6)
		spec.Units[0].Flow = 3.6
		spec.Aisles[0].Contained, spec.Aisles[0].Leak = one.closed, 0.01
		_, out := long(t, spec, in, 30)
		for l, want := range one.want {
			near(t, one.name+": what a machine breathes", out.Machines[l].Inlet, want, 1e-9)
			near(t, one.name+": a layer", out.Aisles[0].Layers[l].Temperature, want, 1e-9)
		}
		near(t, one.name+": the mean", out.Aisles[0].Temperature, (one.want[0]+one.want[1]+one.want[2])/3, 1e-9)
		if one.supplied == 3.6 {
			top := out.Aisles[0].Layers[2]
			near(t, "what leaves over the top", -top.FromRoom, 0.6, 1e-9)
			near(t, "what goes up to it", out.Aisles[0].Layers[1].Up, 0.6+1, 1e-9)
		}
	}
}

// Machines of 1 m3/s in each layer, at an aisle of 20 C, with a hot aisle that their own exhaust holds at 40 C.
func TestHotAirComesToTheTopFirst(t *testing.T) {
	for _, one := range []struct {
		share, rise float64
		want        [3]float64
	}{{0.1, 18, [3]float64{20, 20, 26}}, {0.5, 10, [3]float64{20, 30, 40}}} {
		spec, in := oneRack(1)
		spec.Units[0].Flow = 3
		spec.Aisles = append(spec.Aisles, Aisle{Hot: true, Volume: 30})
		spec.Racks[0] = Rack{Cold: 0, Hot: 1, HotShare: one.share}
		in.Opened = make([]bool, 2)
		for i := range in.Machines {
			in.Machines[i].Exhaust = one.rise * edge.AirPerDegree
		}
		_, out := long(t, spec, in, 30)
		for l, want := range one.want {
			near(t, "what a machine breathes", out.Machines[l].Inlet, want, 1e-6)
		}
		near(t, "the share of the rack", out.Racks[0].HotShare, one.share, 0)
		near(t, "behind it", out.Racks[0].Behind, 40, 1e-6)
		// Each layer gets back what it took. The top one also gives what the machines take from it.
		hot := out.Aisles[1].Layers
		near(t, "into the bottom of the hot aisle", -hot[0].ToRacks, 1, 1e-9)
		near(t, "into the top of it, less what is taken from there", -hot[2].ToRacks, 1-3*one.share, 1e-9)
	}
}

// A machine that is dark at the top of a rack is where the hot air comes over first.
func TestADarkMachineOnTop(t *testing.T) {
	spec, in := oneRack(1)
	spec.Units[0].Flow = 3
	spec.Aisles = append(spec.Aisles, Aisle{Hot: true, Volume: 30})
	spec.Racks[0] = Rack{Cold: 0, Hot: 1, HotShare: 0.1}
	in.Opened = make([]bool, 2)
	for i := range in.Machines {
		in.Machines[i].Exhaust = 18 * edge.AirPerDegree
	}
	in.Machines[2].Speed, in.Machines[2].Exhaust = 0, 0
	_, out := long(t, spec, in, 30)
	hot := out.Aisles[1].Layers[2].Temperature
	near(t, "the dark one on top", out.Machines[2].Inlet, hot, 0.1)
	if !(out.Machines[1].Inlet > 21 && out.Machines[0].Inlet < 20.001) {
		t.Errorf("below it: %v and %v", out.Machines[1].Inlet, out.Machines[0].Inlet)
	}
}

// Where air comes from the room into an aisle that lacks it: along the floor into an open cold one without tiles, and through
// gaps at any height into a closed one.
func TestWhereAirComesFromTheRoom(t *testing.T) {
	spec, in := oneRack(0)
	spec.Aisles[0].Opening = 0
	_, out := long(t, spec, in, 30)
	for _, l := range out.Aisles[0].Layers {
		near(t, "what a layer has without tiles", l.FromRoom, 1, 1e-9)
		near(t, "what goes up", l.Up, 0, 1e-9)
	}
	spec, in = oneRack(0)
	spec.Aisles[0].Contained, spec.Aisles[0].Leak = true, 0.01
	_, out = long(t, spec, in, 30)
	all := out.Aisles[0].FromRoom
	for _, l := range out.Aisles[0].Layers {
		near(t, "what a layer has of a closed aisle", l.FromRoom, all/3, 1e-9)
	}
	if !(all > 0) {
		t.Errorf("nothing comes: %v", all)
	}
}

// layered gives a hall some layers. Machines of which no place is told are in all of them alike.
func layered(spec Spec, layers int) Spec {
	spec.Layers = layers
	return spec
}

func TestTheMeanInletIsThatOfOneLayer(t *testing.T) {
	for _, aisle := range []int{openRow, coldContained} {
		for _, supply := range []float64{0.6, 0.8, 1.2} {
			for _, share := range []float64{0, 0.2} {
				spec, in := row(aisle, sealed, supply, nil)
				for i := range spec.Racks {
					spec.Racks[i].HotShare = share
				}
				_, one := rest(t, spec, in)
				_, three := rest(t, layered(spec, 3), in)
				near(t, "the mean inlet", three.Machines[0].Inlet, one.Machines[0].Inlet, 1e-6)
			}
		}
	}
}

func TestAClosedAisleIsNearlyAlike(t *testing.T) {
	spec, in := row(coldContained, sealed, 1.1, nil)
	_, out := rest(t, layered(spec, 3), in)
	l := out.Aisles[0].Layers
	if apart := max(l[0].Temperature, l[1].Temperature, l[2].Temperature) -
		min(l[0].Temperature, l[1].Temperature, l[2].Temperature); !(apart < 0.5) {
		t.Errorf("the layers are %v K apart: %+v", apart, l)
	}
}

// A closed aisle evens out in 600 s, by a factor of e. An open one also has to come to the room, which only its top meets: the
// slowest part of three layers then takes 600 / (2 - 2 cos(pi/7)) = 3029 s.
func TestStillAirEvensOut(t *testing.T) {
	for aisle, hours := range map[int]int{openRow: 6, coldContained: 1} {
		spec, in := row(aisle, 0, 0, nil)
		spec.Volume, spec.Structure = 100, Structure{}
		for i := range in.Machines {
			in.Machines[i] = MachineInput{In: true}
		}
		in.Units[0].On = false
		m := model(t, layered(spec, 3))
		s := m.Start(22)
		copy(s.Aisles, []float64{20, 30, 40})
		for range 3600 * hours {
			s, _ = m.Step(s, in, 1)
		}
		if apart := slices.Max(s.Aisles[:3]) - slices.Min(s.Aisles[:3]); !(apart < 0.1) {
			t.Errorf("after %d h the layers are %v K apart: %v", hours, apart, s.Aisles[:3])
		}
	}
}

// anyLayers is a random hall of some layers, and what it is told.
func anyLayers(random *rand.Rand) (Spec, Input) {
	spec, in := combination([]float64{0, sealed, delivered}[random.IntN(3)])
	spec.Layers = 2 + random.IntN(MostLayers-1)
	if random.IntN(4) == 0 {
		spec.Floor = nil
		for i := range spec.Racks {
			spec.Racks[i].ByMix = false
		}
	}
	if random.IntN(4) == 0 {
		spec.Ceiling = nil
	}
	for i := range spec.Machines {
		if random.IntN(4) > 0 {
			layers := make([]float64, spec.Layers)
			low := random.IntN(spec.Layers)
			high := min(low+1, spec.Layers-1)
			layers[low] = 0.25
			layers[high] += 0.75
			spec.Machines[i].Layers = layers
		}
	}
	return spec, in
}

func anyInput(random *rand.Rand, in *Input) {
	for i := range in.Units {
		in.Units[i].On, in.Units[i].Speed = random.IntN(3) > 0, float64(random.IntN(4))/3
		in.Units[i].Water.Flow = 5e-3 * float64(random.IntN(2))
	}
	for i := range in.Machines {
		in.Machines[i] = MachineInput{In: random.IntN(5) > 0, Speed: random.Float64() * float64(random.IntN(2)),
			Exhaust: random.Float64() * 4000, Shed: random.Float64() * 100}
	}
	for i := range in.Doors {
		in.Doors[i] = DoorInput{Open: random.IntN(4) == 0, Speed: float64(random.IntN(2)),
			Water: exchanger.Fluid{Temperature: 10 + random.Float64()*20, Flow: float64(random.IntN(2)) * 1e-3}}
	}
	for i := range in.Opened {
		in.Opened[i] = random.IntN(3) == 0
	}
	in.Heat = random.Float64() * 5000
}

// What comes into each layer of an aisle leaves it, and no heat is lost on the way.
func TestAnyLayersKeepHeatAndAir(t *testing.T) {
	random := rand.New(rand.NewPCG(9, 1))
	for range 300 {
		spec, in := anyLayers(random)
		m := model(t, spec)
		s := m.Start(15 + random.Float64()*20)
		for range 6 {
			anyInput(random, &in)
			var out Output
			s, out = kept(t, m, s, in, []float64{1e-9, 1, 30, 3600, 1e9}[random.IntN(5)])
			for a, aisle := range out.Aisles {
				below, moved := 0.0, 1.0
				for l, layer := range aisle.Layers {
					comes := layer.FromRoom + below - layer.Up - layer.ToRacks
					if l == 0 && !spec.Aisles[a].Hot {
						comes += aisle.Supplied
					}
					if l == spec.Layers-1 && spec.Aisles[a].Hot {
						comes -= aisle.Supplied
					}
					moved += math.Abs(layer.FromRoom) + math.Abs(layer.ToRacks) + math.Abs(layer.Up)
					near(t, "the air of a layer", comes, 0, 1e-9*moved)
					below = layer.Up
				}
				near(t, "over the top", below, 0, 0)
			}
		}
	}
}

// Without heat no air gets warmer or colder than what it began with and what cools it.
func TestLayersStayInTheRange(t *testing.T) {
	random := rand.New(rand.NewPCG(9, 2))
	for range 300 {
		spec, in := anyLayers(random)
		for i := range spec.Units {
			spec.Units[i].Fan = 0
		}
		m := model(t, spec)
		s := m.Start(20)
		for i := range s.Aisles {
			s.Aisles[i] = 10 + random.Float64()*30
		}
		anyInput(random, &in)
		in.Heat = 0
		for i := range in.Machines {
			in.Machines[i].Exhaust, in.Machines[i].Shed = 0, 0
		}
		for i := range in.Doors {
			in.Doors[i].Speed, in.Doors[i].Water.Temperature = 0, 25
		}
		for i := range in.Units {
			in.Units[i].Set, in.Units[i].Water.Temperature = 20, 15
		}
		next, _ := m.Step(s, in, []float64{1e-9, 1, 60, 1e9}[random.IntN(4)])
		for _, now := range append(next.Aisles, next.Room, next.Floor, next.Ceiling) {
			if !(now >= 10-1e-9 && now <= 40+1e-9) {
				t.Fatalf("something has %v C", now)
			}
		}
	}
}

func TestLayersRefused(t *testing.T) {
	for name, wrong := range map[string]func(*Spec){
		"fewer than none": func(s *Spec) { s.Layers = -1 }, "too many": func(s *Spec) { s.Layers = MostLayers + 1 },
		"a machine with two of three":     func(s *Spec) { s.Machines[0].Layers = []float64{0.5, 0.5} },
		"a machine that is not all there": func(s *Spec) { s.Machines[0].Layers = []float64{0.5, 0.4, 0} },
		"a part below 0":                  func(s *Spec) { s.Machines[0].Layers = []float64{1.5, -0.5, 0} },
	} {
		spec, _ := oneRack(1)
		wrong(&spec)
		if _, err := New(spec); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	spec, _ := oneRack(1)
	spec.Units, spec.Volume = nil, 1
	if _, err := NewPod(spec, nil); err == nil {
		t.Error("a pod of three layers was taken")
	}
	spec.Layers, spec.Machines[0].Layers, spec.Machines[1].Layers, spec.Machines[2].Layers = 1, nil, nil, nil
	if _, err := NewPod(spec, nil); err != nil {
		t.Error(err)
	}
}
