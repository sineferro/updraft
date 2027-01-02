// SPDX-License-Identifier: Apache-2.0

package room

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/sineferro/updraft/edge"
)

// stacked is a rack in the open room with some machines of 0.1 m3/s, each right above the one before it, which all shed 54 W.
func stacked(machines int, stack float64) (Spec, Input) {
	spec := Spec{Volume: 100, Stack: stack, Racks: []Rack{{Cold: Open, Hot: Open}}}
	in := Input{Doors: make([]DoorInput, 1)}
	for i := range machines {
		machine := Machine{Face: face(0.1, 100)}
		if i+1 < machines {
			machine.Above = i + 2
		}
		spec.Machines = append(spec.Machines, machine)
		in.Machines = append(in.Machines, MachineInput{In: true, Speed: 1, Shed: 54})
	}
	return spec, in
}

// warmer is by how much the air of each machine is warmer than that of the room, and that behind the rack.
func warmer(t *testing.T, spec Spec, in Input) (inlets []float64, behind float64) {
	t.Helper()
	m := model(t, spec)
	_, out := m.Step(m.Start(22), in, 1)
	for _, machine := range out.Machines {
		inlets = append(inlets, machine.Inlet-out.Room)
		if machine.Intake > 0 {
			near(t, "what the machine is told", machine.Air.Temperature, machine.Inlet, 1e-12)
		}
	}
	return inlets, out.Racks[0].Behind - out.Room
}

func TestHeatGoesFromAMachineToTheOneAbove(t *testing.T) {
	const rise = 27 / (0.1 * edge.AirPerDegree)
	near(t, "the example", rise, 0.224, 5e-4)
	for name, c := range map[string]struct {
		machines int
		change   func(*Spec, *Input)
		want     []float64
	}{
		"two":                  {2, nil, []float64{0, rise}},
		"what it got stays":    {3, nil, []float64{0, rise, rise}},
		"the upper one stands": {2, func(_ *Spec, in *Input) { in.Machines[1].Speed = 0 }, []float64{0, 0}},
		"the lower one is out": {2, func(_ *Spec, in *Input) { in.Machines[0].In = false }, []float64{0, 0}},
		"it takes heat":        {2, func(_ *Spec, in *Input) { in.Machines[0].Shed = -54 }, []float64{0, 0}},
	} {
		spec, in := stacked(c.machines, 0.5)
		if c.change != nil {
			c.change(&spec, &in)
		}
		inlets, behind := warmer(t, spec, in)
		sum := 0.0
		for i, got := range inlets {
			near(t, name+": an inlet", got, c.want[i], 1e-12)
			sum += got
		}
		// What leaves a machine has what came in with it, and all have as much air.
		near(t, name+": behind the rack", behind, sum/float64(len(inlets)), 1e-12)
	}
}

// Fans that start move next to no air, which then takes next to none of the heat: it is no hotter than at 10 % of full air.
func TestLittleAirTakesLittleHeatAlong(t *testing.T) {
	const full = 27 / (0.1 * edge.AirPerDegree) // the rise at full air
	for _, c := range []struct{ speed, want float64 }{
		{0, 0}, {1e-6, full / 0.1}, {0.009, full / 0.1}, {0.011, full / 0.1}, {0.05, full / 0.1}, {0.1, full / 0.1},
		{0.15, full / 0.15}, {0.6, full / 0.6}, {1, full},
	} {
		spec, in := stacked(2, 0.5)
		in.Machines[1].Speed = c.speed
		inlets, _ := warmer(t, spec, in)
		near(t, fmt.Sprintf("an inlet at %g", c.speed), inlets[1], c.want, 1e-9)
	}
}

// The heat goes another way, and none of it is made or lost.
func TestTheHeatOfTheHallIsKeptUpTheStack(t *testing.T) {
	spec, in := stacked(3, 0.5)
	m := model(t, spec)
	spec.Stack = 0
	without := model(t, spec)
	a, b := m.Start(22), without.Start(22)
	for range 100 {
		a, _ = m.Step(a, in, 10)
		b, _ = without.Step(b, in, 10)
	}
	near(t, "the room", a.Room, b.Room, 1e-9)
}

func TestWithoutAStackTheBitsAreThoseOfNone(t *testing.T) {
	spec, in := stacked(3, 0)
	all := func(spec Spec) string {
		m := model(t, spec)
		s, out := m.Step(m.Start(22), in, 7)
		b, err := json.Marshal([]any{s, out})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	with := all(spec)
	for i := range spec.Machines {
		spec.Machines[i].Above = 0
	}
	if without := all(spec); with != without {
		t.Errorf("%s\n%s", with, without)
	}
}

func TestStacksRefused(t *testing.T) {
	for name, change := range map[string]func(*Spec){
		"below 0":            func(s *Spec) { s.Stack = -0.1 },
		"above 1":            func(s *Spec) { s.Stack = 1.1 },
		"no number":          func(s *Spec) { s.Stack = math.NaN() },
		"no such machine":    func(s *Spec) { s.Machines[0].Above = 3 },
		"itself":             func(s *Spec) { s.Machines[0].Above = 1 },
		"one of other racks": func(s *Spec) { s.Racks, s.Machines[1].Rack = append(s.Racks, s.Racks[0]), 1 },
	} {
		spec, _ := stacked(2, 0.5)
		change(&spec)
		if _, err := New(spec); err == nil {
			t.Errorf("%s is taken", name)
		}
	}
}
