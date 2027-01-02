// SPDX-License-Identifier: Apache-2.0

package room

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/sineferro/updraft/edge"
)

// The curve of a pod goes through what the pod has worked out, rises everywhere, and ends at the flow that its machines move
// alone.
func TestTheCurveOfAPod(t *testing.T) {
	for _, c := range []struct{ flow, push, rises, alone float64 }{
		{9, 14, 1.5, 6}, {0.03, -83, 9, 9}, {-7.7, -32, 5, 1}, {6, 0, 2, 6}, {5, 12, 4.8, 0}, {2, 5, 0.1, 1},
	} {
		inner, square := bent(c.flow, c.push, c.rises, c.alone)
		p := Port{Supplied: c.flow, Opening: 3, Push: c.push, Inner: inner, Square: square}
		under := c.push + c.flow*math.Abs(c.flow)/9 // at which the tiles pass just that
		if got, _ := p.takes(under); math.Abs(got-c.flow) > 1e-9 || inner < 0 || square < 0 {
			t.Errorf("%+v: %v m3/s at %v Pa, by %v and %v", c, got, under, inner, square)
		}
		was := math.Inf(-1)
		for push := -100.; push <= 100; push += 0.5 {
			got, slope := p.takes(push)
			more, _ := p.takes(push + 1e-6)
			if !(got > was) || math.Abs((more-got)/1e-6-slope) > 1e-3*slope+1e-6 && math.Abs(got) > 0.1 {
				t.Errorf("%+v: at %v Pa it takes %v, rising by %v", c, push, got, slope)
			}
			was = got
		}
	}
	// A box with nothing but gaps is a square, and is met as one: Q = 2 sqrt(push).
	if inner, square := bent(6, 9, 3, 0); math.Abs(inner) > 1e-12 || math.Abs(square-0.25) > 1e-12 {
		t.Errorf("gaps alone have %v and %v", inner, square)
	}
}

func TestAPodIsAColdAisle(t *testing.T) {
	cold, hot := Aisle{Contained: true, Volume: 20, Opening: 3}, Aisle{Hot: true, Volume: 20}
	if _, err := NewPod(Spec{Volume: 100, Aisles: []Aisle{cold, hot}}, nil); err != nil {
		t.Fatal(err)
	}
	closed := hot
	closed.Contained = true
	for name, aisles := range map[string][]Aisle{"none": nil, "a hot one": {hot}, "two cold ones": {cold, cold},
		"a closed hot one": {cold, closed}} {
		if _, err := NewPod(Spec{Volume: 100, Aisles: aisles}, nil); err == nil {
			t.Errorf("a pod has %s", name)
		}
	}
}

// parts is a hall of three layers, as a whole and in parts: two pods with a cold aisle each and one of a rack that breathes
// from the open room, which all blow into a hot aisle that the hall has.
type parts struct {
	whole, hall Spec
	pods        []Spec
	in, hallIn  Input
	podsIn      []Input
	of          [][]int // the machines of the whole that each pod has
}

// draws is the layer of the room that the units draw from.
func inParts(floored bool, draws int) parts {
	spec, in := oneRack(1)
	spec.Volume, spec.Structure, spec.Units[0].Flow, spec.Units[0].Draws = 200, Structure{Stores: 1e5, Passes: 500}, 8, draws
	spec.Floor.Leak = 0.2
	spec.Aisles = []Aisle{{Volume: 30, Opening: 3, Contained: true}, {Volume: 30, Opening: 3}, {Hot: true, Volume: 30}}
	spec.Racks = []Rack{{Cold: 0, Hot: 2, Leak: 0.1}, {Cold: 1, Hot: 2, HotShare: 0.2}, {Cold: Open, Hot: 2, Leak: 0.1}}
	spec.Machines, in.Machines = nil, nil
	spec.Stack = 0.5
	for i, at := range []struct {
		rack   int
		layers []float64
	}{{0, []float64{1, 0, 0}}, {0, []float64{0, 1, 0}}, {1, nil}, {1, []float64{0, 0, 1}}, {2, []float64{0.5, 0.5, 0}}} {
		spec.Machines = append(spec.Machines, Machine{Rack: at.rack, Face: face(1, 100), Layers: at.layers})
		in.Machines = append(in.Machines, MachineInput{In: true, Speed: 0.6 + 0.1*float64(i),
			Exhaust: 10 * edge.AirPerDegree, Shed: 300})
	}
	if !floored {
		spec.Floor, spec.Aisles[0].Opening, spec.Aisles[0].Contained, spec.Aisles[1].Opening = nil, 0, false, 0
		spec.Racks[1].HotShare = 0.1
	}
	spec.Machines[0].Above, spec.Machines[2].Above = 2, 4 // within a rack, and so within a pod
	in.Opened, in.Doors, in.Heat = make([]bool, 3), make([]DoorInput, 3), 2000
	p := parts{whole: spec, in: in, hall: spec, hallIn: in, of: [][]int{{0, 1}, {2, 3}, {4}}}
	p.hall.Aisles, p.hall.Racks, p.hall.Machines = spec.Aisles[2:], nil, nil
	p.hallIn.Opened, p.hallIn.Doors, p.hallIn.Machines = make([]bool, 1), nil, nil
	for n, machines := range p.of {
		pod := Spec{Layers: 3, Stack: spec.Stack, Volume: spec.Volume, UnitsPush: spec.UnitsPush, Floor: spec.Floor,
			Aisles: []Aisle{spec.Aisles[2]}}
		rack := spec.Racks[n]
		rack.Hot = 0
		if rack.Cold != Open {
			pod.Aisles, rack.Cold, rack.Hot = []Aisle{spec.Aisles[n], spec.Aisles[2]}, 0, 1
		}
		pod.Racks = []Rack{rack}
		its := Input{Opened: make([]bool, len(pod.Aisles)), Doors: make([]DoorInput, 1)}
		for _, i := range machines {
			machine := spec.Machines[i]
			if machine.Rack = 0; machine.Above > 0 {
				machine.Above -= machines[0]
			}
			pod.Machines = append(pod.Machines, machine)
			its.Machines = append(its.Machines, in.Machines[i])
		}
		p.pods, p.podsIn = append(p.pods, pod), append(p.podsIn, its)
	}
	return p
}

// A hall in pods is the hall as a whole, in every layer, and each pod's net air is what its tiles supply.
func TestAHallInPodsIsTheHallByLayer(t *testing.T) {
	for name, c := range map[string]struct {
		floored bool
		draws   int
	}{"with a floor": {true, 2}, "without": {false, 2}, "with a still top of the room": {false, 0}} {
		floored, p := c.floored, inParts(c.floored, c.draws)
		whole, hall := model(t, p.whole), model(t, p.hall)
		want, wantOut, ok := whole.Rest(whole.Start(22), p.in)
		if !ok {
			t.Fatalf("%s: the whole hall has no rest", name)
		}
		var pods []*Pod
		var states []State
		for _, spec := range p.pods {
			pod, err := NewPod(spec, []int{len(spec.Aisles) - 1})
			if err != nil {
				t.Fatal(err)
			}
			pods, states = append(pods, pod), append(states, pod.m.Start(22))
		}
		in := p.hallIn
		in.Shares = [][]int{{0}, {0}, {0}}
		s := hall.Start(22)
		replies := make([]Reply, len(pods))
		for n := range replies {
			replies[n] = Reply{Floor: 22, Room: s.Layers(), Shared: []Shared{{Temperature: s.Layers()}}}
		}
		const seconds = 20
		owed := make([]float64, len(pods))
		ports, outs := make([]Port, len(pods)), make([]Output, len(pods))
		next := slices.Clone(states)
		var out Output
		for range 3000 {
			var after State
			for range 2 {
				in.Ports = nil
				for n, pod := range pods {
					_, _, ports[n] = pod.Step(states[n], p.podsIn[n], replies[n], new(Flows), seconds)
					in.Ports = append(in.Ports, ports[n].Warmed(owed[n]/seconds))
				}
				after, out = hall.Step(s, in, seconds)
				under := after.Floor
				if !floored {
					under = after.Room
				}
				for n := range replies {
					replies[n] = Reply{FloorPush: out.FloorPush, Floor: under, Room: after.Layers(),
						Shared: []Shared{hall.Share(in, after, out, 0)}, Took: out.Took[n]}
				}
			}
			s = after
			for n, pod := range pods {
				next[n], outs[n], ports[n] = pod.Step(states[n], p.podsIn[n], replies[n], new(Flows), seconds)
				owed[n] += (ports[n].Gives() - replies[n].Took) * seconds
			}
			states = slices.Clone(next)
		}
		each := func(what string, got, want []float64) {
			t.Helper()
			for l := range want {
				near(t, fmt.Sprintf("%s: %s, layer %d", name, what, l), got[l], want[l], 1e-6)
			}
		}
		each("the room", s.Layers(), want.Layers())
		each("the hot aisle", s.Aisles, want.Aisles[6:9])
		for l, layer := range out.Layers {
			near(t, fmt.Sprintf("%s: air up from layer %d of the room", name, l), layer.Up, wantOut.Layers[l].Up, 1e-6)
		}
		for n, machines := range p.of {
			if p.pods[n].Racks[0].Cold != Open {
				each(fmt.Sprintf("cold aisle %d", n), states[n].Aisles[:3], want.Aisles[3*n:3*n+3])
			}
			for k, i := range machines {
				near(t, fmt.Sprintf("%s: inlet %d", name, i), outs[n].Machines[k].Inlet, wantOut.Machines[i].Inlet, 1e-6)
			}
			near(t, name+": heat owed", owed[n], 0, 1e-3)
			net := 0.0
			for _, place := range append([]Beside{ports[n].Room}, ports[n].Shared...) {
				for l := range place.In {
					net += place.In[l] - place.Takes[l]
				}
			}
			near(t, fmt.Sprintf("%s: the net air of port %d", name, n), net, ports[n].Supplied, 1e-9)
		}
	}
}

// Where the hall finds more through the tiles than a pod reckoned with, it goes to the room: to the top of it while the aisle
// is open, and to all layers alike through the gaps of a closed one. Less than comes in is taken out.
func TestMoreThroughTheTilesThanAPodReckonedWith(t *testing.T) {
	port := Port{Supplied: 1, Room: Beside{In: []float64{0, 0, 0.25}, Takes: []float64{0, 0, 0}, Above: []float64{0, 0, 0},
		Temperature: []float64{20, 25, 30}}, Floor: 18}
	closed := port
	closed.Square = 1
	const k = edge.AirPerDegree
	for name, c := range map[string]struct {
		port     Port
		supplied float64
		in       []float64
		takes    []float64
		above    []float64
	}{
		"open": {port, 1.1, []float64{0, 0, 0.35}, []float64{0, 0, 0}, []float64{0, 0, k * 0.1 * -12}},
		"closed": {closed, 1.3, []float64{0.1, 0.1, 0.35}, []float64{0, 0, 0},
			[]float64{k * 0.1 * -2, k * 0.1 * -7, k * 0.1 * -12}},
		"less than comes in": {port, 0.5, []float64{0, 0, 0}, []float64{0, 0, 0.25}, []float64{0, 0, k * -0.5 * -12}},
	} {
		got := c.port.supplying(c.supplied)
		for l := range 3 {
			near(t, name+": in", got.Room.In[l], c.in[l], 1e-9)
			near(t, name+": out", got.Room.Takes[l], c.takes[l], 1e-9)
			near(t, name+": heat", got.Room.Above[l], c.above[l], 1e-9)
		}
		near(t, name+": supplied", got.Supplied, c.supplied, 0)
	}
	if !slices.Equal(port.Room.In, []float64{0, 0, 0.25}) {
		t.Errorf("what was given is changed: %v", port.Room.In)
	}
}

// A reply or a port with a list of another length is of another hall or pod.
func TestListsOfAnotherLength(t *testing.T) {
	p := inParts(true, 2)
	pod, err := NewPod(p.pods[0], []int{1})
	if err != nil {
		t.Fatal(err)
	}
	three, two := []float64{1, 2, 3}, []float64{1, 2}
	reply := func() Reply { return Reply{Room: three, Shared: []Shared{{Temperature: three}}} }
	_, _, made := pod.Step(pod.m.Start(22), p.podsIn[0], reply(), new(Flows), 1)
	if !pod.Knows(reply()) || !pod.Makes(made) {
		t.Fatal("its own lists are refused")
	}
	for name, wrong := range map[string]func(*Reply){
		"a short room":   func(r *Reply) { r.Room = two },
		"no shared":      func(r *Reply) { r.Shared = nil },
		"a short shared": func(r *Reply) { r.Shared[0].Temperature = two },
	} {
		r := reply()
		if wrong(&r); pod.Knows(r) {
			t.Errorf("a reply with %s is taken", name)
		}
	}
	for name, wrong := range map[string]func(*Port){
		"no shared":    func(o *Port) { o.Shared = nil },
		"a short room": func(o *Port) { o.Room.In = two },
		"short heat":   func(o *Port) { o.Room.Above = two },
		"short takes":  func(o *Port) { o.Shared = []Beside{o.Shared[0]}; o.Shared[0].Takes = two },
		"short still":  func(o *Port) { o.Room.Still = nil },
		"no layers":    func(o *Port) { o.Room.Temperature = nil },
	} {
		o := made
		if wrong(&o); pod.Makes(o) {
			t.Errorf("a port with %s is taken", name)
		}
	}
}

// The still top of a pod's open aisle changes its air with the room. A pod says how much of what it gives is that, and the hall
// does not count it as air that passes the layer.
func TestStillAirOfAPodIsNotAirThatPasses(t *testing.T) {
	p := inParts(true, 2)
	still := p.pods[1]
	still.Machines = slices.Clone(still.Machines)
	still.Machines[1].Layers = []float64{0, 1, 0}
	still.Aisles = slices.Clone(still.Aisles)
	still.Aisles[0].Opening = 0 // each layer takes from the room what it lacks, and the top one lacks nothing
	pod, err := NewPod(still, []int{1})
	if err != nil {
		t.Fatal(err)
	}
	s := pod.m.Start(22)
	_, _, port := pod.Step(s, p.podsIn[1], Reply{Room: s.Layers(), Shared: []Shared{{Temperature: s.Layers()}}}, new(Flows), 1)
	const changes = 30. / 3 / alone
	near(t, "still air at the top", port.Room.Still[2], changes, 1e-9)
	near(t, "still air at the bottom", port.Room.Still[0], 0, 0)
	hall := model(t, p.hall)
	b := balance{lines: [][]float64{{0}, {0, 0}, {0, 0, 0}}, heat: make([]float64, 3), gains: make([]float64, 3),
		still: make([]float64, 3)}
	hall.beside(&b, Open, port.Room)
	near(t, "what the hall takes for still", b.still[2], changes*edge.AirPerDegree, 1e-6)
}
