// SPDX-License-Identifier: Apache-2.0

package room

import "github.com/sineferro/updraft/edge"

// output fills in what the flows say already.
func (m *Model) output(f *flows) Output {
	out := Output{
		Units: make([]UnitOutput, len(m.spec.Units)), Aisles: make([]AisleOutput, len(m.spec.Aisles)),
		Racks: make([]RackOutput, len(m.spec.Racks)), Machines: make([]MachineOutput, len(m.spec.Machines)),
		FloorPush: f.floor, CeilingPush: f.ceiling,
	}
	for i := range out.Units {
		out.Units[i].Flow = f.units[i]
	}
	for a := range out.Aisles {
		out.Aisles[a] = AisleOutput{Push: f.push[a], Supplied: f.supplied[a]}
	}
	return out
}

// outputRack says what a rack and its machines get, and steps its door.
func (m *Model) outputRack(r int, air *behind, in Input, f *flows, risen, now []float64,
	next *State, out *Output) {
	spec := m.spec.Racks[r]
	var colds, hots [MostLayers]float64
	for l := range m.layers {
		colds[l], hots[l] = now[m.zone(spec.Cold, l)], now[m.zone(spec.Hot, l)]
	}
	cold, hot := colds[:m.layers], hots[:m.layers]
	rack := &out.Racks[r]
	*rack = RackOutput{Flow: f.racks[r].total, Against: f.racks[r].against, HotShare: air.share,
		Behind: air.air.of(cold, hot), Out: air.out.of(cold, hot)}
	if spec.Door != nil {
		next.Doors[r], rack.Heat = air.door.after(air.intoIt.of(cold, hot))
		rack.Fans = spec.Door.watts(in.Doors[r])
	}
	var inlets, behinds [MostLayers]float64
	for l := range m.layers {
		inlets[l] = float64((1-air.hot[l])*cold[l]) + float64(air.hot[l]*hot[m.layers-1])
		behinds[l] = rack.Behind
	}
	if m.layers > 1 {
		through, _, _ := m.heights(r, in, f)
		rack.Layers = make([]RackLayerOutput, m.layers)
		for l := range rack.Layers {
			behinds[l] = air.layer(l).of(cold, hot)
			out := air.layer(l)
			if f.racks[r].total > 0 {
				out = air.throughDoor(spec.Door != nil, out)
			}
			rack.Layers[l] = RackLayerOutput{Inlet: inlets[l], HotShare: air.hot[l], Behind: behinds[l], Out: out.of(cold, hot),
				Gives: float64(f.racks[r].total * through[l])}
			for _, i := range m.inRack[r] {
				rack.Layers[l].Takes += float64(max(f.machines[i], 0) * m.parts[i][l])
			}
		}
	}
	for _, i := range m.inRack[r] {
		got := MachineOutput{Push: f.pushes[i]}
		behind := 0.0
		for l, part := range m.parts[i] {
			got.Inlet += float64(part * inlets[l])
			behind += float64(part * behinds[l])
		}
		if in.Machines[i].In {
			warmer := 0.0 // by what has come up to it from the machine below
			if risen != nil && risen[i] > 0 {
				warmer = risen[i] / float64(f.machines[i]*edge.AirPerDegree)
				got.Inlet += warmer
			}
			got.Air, got.Intake = m.spec.Machines[i].Face.Air(in.Machines[i].Speed, got.Push, got.Inlet, behind)
			got.Air.Layers = m.atHeights(i, in.Machines[i].Speed, got.Push, warmer, inlets[:m.layers], behinds[:m.layers])
		}
		out.Machines[i] = got
	}
}

// atHeights returns what a machine breathes in each layer that it has a part of, and nil if that is one or nothing says where
// it is.
func (m *Model) atHeights(i int, speed, push, warmer float64, inlets, behinds []float64) (all []edge.Layer) {
	if m.spec.Machines[i].Layers == nil {
		return nil
	}
	for l, part := range m.parts[i] {
		if part > 0 {
			air, _ := m.spec.Machines[i].Face.Air(speed, push, inlets[l]+warmer, behinds[l])
			all = append(all, edge.Layer{Temperature: air.Temperature, Share: part})
		}
	}
	if len(all) < 2 {
		return nil
	}
	return all
}

// indices returns the two measures of a hall. The air that units give has the temperature given.
func (m *Model) indices(out *Output, in Input, given float64) (returned, supply float64) {
	units, machines, before, after := 0.0, 0.0, 0.0, 0.0
	for _, u := range out.Units {
		units += max(u.Flow, 0)
	}
	for i, machine := range out.Machines {
		if machine.Intake > 0 {
			machines += machine.Intake
			rise := float64(float64(machine.Intake*edge.AirPerDegree) * (machine.Inlet - given))
			before += rise
			after += rise + in.Machines[i].Exhaust
		}
	}
	if units == 0 || machines == 0 || after <= 0 {
		return 0, 0
	}
	return machines / units, before / after
}

// closed says whether an aisle is shut off from the room now.
func (m *Model) closed(in Input, a int) bool {
	return a != Open && m.spec.Aisles[a].Contained && !in.Opened[a]
}

// starved says whether machines at a closed aisle run mostly on the air of their own racks. Nothing but leaks bounds what they
// breathe then.
func (m *Model) starved(out *Output, in Input) bool {
	moved, runs := make([]float64, len(m.spec.Aisles)), make([]bool, len(m.spec.Aisles))
	least := make([]float64, len(m.spec.Aisles)) // of less than that no search says where it comes from
	for i, machine := range out.Machines {
		rack := m.spec.Racks[m.spec.Machines[i].Rack]
		for _, a := range []int{rack.Cold, rack.Hot} {
			if a != Open && in.Machines[i].In && in.Machines[i].Speed > 0 {
				moved[a] += max(machine.Intake, 0)
				least[a] += float64(edge.Still * float64(in.Machines[i].Speed*m.spec.Machines[i].Face.Intake.Full))
				runs[a] = true
			}
		}
	}
	for a, aisle := range out.Aisles {
		others := aisle.FromRoom
		if m.spec.Aisles[a].Hot {
			others = -others
		}
		others = max(others, 0) + max(aisle.Supplied, 0)
		if runs[a] && m.closed(in, a) && !(others > max(moved[a]/2, least[a])) {
			return true
		}
	}
	return false
}

// Coldest and Warmest are the ends of what the equations are for, C. No temperature in an Output is beyond them.
const (
	Coldest = -40
	Warmest = 100
)

// bound keeps the temperatures that are told within those that the equations are for, and says whether it had to.
func (o *Output) bound() (had bool) {
	keep := func(all ...*float64) {
		for _, value := range all {
			kept := min(max(*value, Coldest), Warmest)
			had = had || kept != *value
			*value = kept
		}
	}
	keep(&o.Room)
	for l := range o.Layers {
		keep(&o.Layers[l].Temperature)
	}
	for i := range o.Units {
		keep(&o.Units[i].Return, &o.Units[i].Supply)
	}
	for i := range o.Aisles {
		keep(&o.Aisles[i].Temperature)
		for l := range o.Aisles[i].Layers {
			keep(&o.Aisles[i].Layers[l].Temperature)
		}
	}
	for i := range o.Racks {
		keep(&o.Racks[i].Behind, &o.Racks[i].Out)
		for l := range o.Racks[i].Layers {
			layer := &o.Racks[i].Layers[l]
			keep(&layer.Inlet, &layer.Behind, &layer.Out)
		}
	}
	for i := range o.Machines {
		machine := &o.Machines[i]
		keep(&machine.Inlet, &machine.Air.Temperature, &machine.Air.Sensor)
	}
	return had
}
