// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/sineferro/updraft/room"
)

// layered has all halls of a plant with layers of air.
func layered(p Plant, layers int) Plant {
	for name := range p.Rooms {
		change(p.Rooms, name, func(r *Room) { r.Layers = layers })
	}
	return p
}

// byLayer is every temperature by layer of the rooms of an output.
func byLayer(out Output) (all []float64) {
	for _, r := range out.Rooms {
		for _, l := range r.Layers {
			all = append(all, l.Temperature)
		}
		for _, a := range r.Aisles {
			for _, l := range a.Layers {
				all = append(all, l.Temperature)
			}
		}
	}
	return all
}

func TestInPartsAsWholeByLayer(t *testing.T) {
	notInBrowser(t)
	to := 0.6
	for _, c := range []struct {
		name  string
		plant func() Plant
		acts  []timed
	}{
		{"with a floor", func() Plant { return aSite(2) }, []timed{{5, Act{Do: AirHandlerSpeed, Of: "hall/crah1", To: &to}}}},
		{"without a floor", func() Plant {
			p := aSite(2)
			change(p.Rooms, "hall", func(r *Room) { r.Floor = nil })
			return p
		}, []timed{{5, Act{Do: AirHandlerOff, Of: "hall/crah1"}}}},
		{"an aisle that is opened", func() Plant { return aSite(2) }, []timed{{5, Act{Do: AisleOpen, Of: "hall/c1"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			apartBy, atRest, spread, compared := 0.0, math.Inf(1), 0.0, 0
			d := compare(t, layered(c.plant(), 3), 60, nil, c.acts, nil, func(_ *Model, _, _ State, whole, out Output) {
				want, got := byLayer(whole), byLayer(out)
				if len(want) != len(got) || len(want) == 0 {
					t.Fatalf("%d temperatures by layer, and %d", len(got), len(want))
				}
				most := 0.0
				for i := range want {
					most = max(most, math.Abs(got[i]-want[i]))
				}
				if compared == 0 {
					atRest = most
				}
				compared++
				apartBy = max(apartBy, most)
				spread = max(spread, slices.Max(want[:3])-slices.Min(want[:3]))
			})
			t.Logf("layers %.2g K apart at rest and %.3f K at most, inlets %.3f K", atRest, apartBy, d.inlet)
			if !(atRest <= 1e-3) || !(apartBy <= 0.01) || !(d.inlet <= 0.01) || !(spread > 0.2) {
				t.Errorf("layers %v K apart at rest and %v K later, inlets %v K, the layers of the room %v K", atRest, apartBy,
					d.inlet, spread)
			}
		})
	}
}

// counting counts the rounds of air.
type counting struct {
	*beside
	rounds *int
}

func (f counting) Reply(all []*room.Reply) ([]*Air, error) {
	*f.rounds++
	return f.beside.Reply(all)
}

func TestLayersCostNoRounds(t *testing.T) {
	notInBrowser(t)
	var most [2]int
	for i, layers := range []int{1, 3} {
		m := model(t, layered(aSite(2), layers))
		s, out := rest(t, m)
		a := split(t, m)
		a.become(t, s, out)
		rounds := 0
		a.hall.far = counting{a.far, &rounds}
		a.hall.Tell(Act{Do: AirHandlerOff, Of: "hall/crah1"})
		s = act(t, m, s, Act{Do: AirHandlerOff, Of: "hall/crah1"})
		for range 60 {
			before := rounds
			s, _ = a.step(t, s, nil, 1)
			most[i] = max(most[i], rounds-before)
		}
	}
	if most[0] < 1 || most[1] > most[0] {
		t.Errorf("a step of one layer has %d rounds, one of three %d", most[0], most[1])
	}
}

// twoLayers has the first pod answer with two layers where there are three.
type twoLayers struct{ *beside }

func (f twoLayers) Begin(all []*Begin) ([]*Report, error) {
	got, err := f.beside.Begin(all)
	port := got[0].Air.Port
	port.Room.In = port.Room.In[:2]
	return got, err
}

func TestAnotherCountOfLayersIsRefused(t *testing.T) {
	m := model(t, layered(aSite(2), 3))
	s, out := rest(t, m)
	a := split(t, m)
	a.become(t, s, out)
	s, _ = a.step(t, s, nil, 1)
	a.hall.far = twoLayers{a.far}
	if _, _, err := a.hall.Step(s, nil, 1); err != nil || !a.far.lost[0] || a.far.lost[1] {
		t.Errorf("lost are %v: %v", a.far.lost, err)
	}
	part := a.far.pods[1].Part()
	part.Keeps.Hall.Room = part.Keeps.Hall.Room[:2]
	if err := a.far.pods[1].Become(part); !errors.Is(err, errOther) {
		t.Errorf("a hall of two layers: %v", err)
	}
}

// A state with other lists than the hall has layers is refused, and no step is tried with it.
func TestAStateOfOtherLayersIsRefused(t *testing.T) {
	m := model(t, layered(aHall(1, "cold", ""), 3))
	s, _ := rest(t, m)
	for name, how := range map[string]func(*room.State){
		"the open room":  func(a *room.State) { a.Above = a.Above[:1] },
		"its structure":  func(a *room.State) { a.StructureAbove = nil },
		"the aisles":     func(a *room.State) { a.Aisles = a.Aisles[:len(a.Aisles)/3] },
		"a number of it": func(a *room.State) { a.Above = []float64{20, math.NaN()} },
	} {
		wrong := s.copied()
		how(&wrong.Rooms[0].Air)
		if _, _, err := m.Step(wrong, nil, 1); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}

func TestCarryKeepsLayers(t *testing.T) {
	warm := func(m *Model) (State, Names) {
		s, _ := rest(t, m)
		a := &s.Rooms[0].Air
		for i := range a.Aisles {
			a.Aisles[i] = 20 + float64(i)
		}
		for i := range a.Above {
			a.Above[i] = 31 + float64(i)
		}
		a.Room = 30
		return s, m.Names()
	}
	three, one := model(t, layered(aHall(2, "cold", ""), 3)), model(t, aHall(2, "cold", ""))
	for _, c := range []struct {
		from, to     *Model
		aisles, open []float64
	}{
		{three, three, []float64{20, 21, 22, 23, 24, 25}, []float64{30, 31, 32}},
		{three, one, []float64{20, 23}, []float64{30}},
		{one, three, []float64{20, 20, 20, 21, 21, 21}, []float64{30, 30, 30}},
	} {
		from, had := warm(c.from)
		at, _ := rest(t, c.to)
		s, _, err := c.to.Carry(at, had, c.to.Names(), from)
		if err != nil {
			t.Fatal(err)
		}
		air := s.Rooms[0].Air
		if !slices.Equal(air.Aisles[:len(c.aisles)], c.aisles) || !slices.Equal(air.Layers(), c.open) {
			t.Errorf("from %d layers to %d: aisles %v, room %v", len(from.Rooms[0].Air.Layers()), len(c.open), air.Aisles,
				air.Layers())
		}
	}
}
