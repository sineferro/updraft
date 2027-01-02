// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"math"

	"github.com/sineferro/updraft/room"
)

// Flow is a path of the air of a room, and what goes along it now. The places are `floor`, `ceiling`, `room` for the open
// room, and `airHandler/`, `aisle/` and `rack/` before a name. A path up a place has that place at both ends.
type Flow struct {
	From, To string
	// Kind is `supply` or `return` for what goes to the machines or to an air handler, and what comes from them. `leak` is
	// through a plenum, `gap` between an aisle and the room, and `up` from a layer into the one above. Of a rack, `devices`
	// goes through its devices, `past` beside them, `over` round or over the row from the hot side to them, and `gives`
	// from its back to the hot side.
	Kind string
	// Layer is the layer of air, from 1 at the bottom, of the aisle or the rack, and else of the open room. It is that of `From`
	// on a path up, and 0 between an air handler and a plenum.
	Layer int
	Flow  float64 // m3/s, below 0 from To to From
	// Temperature is that of the air that goes, C. It says nothing where none does.
	Temperature float64
}

// airOf is one room, as its paths are laid out.
type airOf struct {
	h    *hall
	out  *room.Output
	all  []Flow
	many int // layers
}

// add lays a path, with the temperature that its air has if it goes this way, and the other way.
func (a *airOf) add(from, to, kind string, layer int, flow, ahead, back float64) {
	path := Flow{From: from, To: to, Kind: kind, Layer: layer}
	if math.Abs(flow) > rounding {
		path.Flow, path.Temperature = flow, ahead
		if flow < 0 {
			path.Temperature = back
		}
	}
	a.all = append(a.all, path)
}

// side returns the name and the temperature of a layer of an aisle, or of the open room.
func (a *airOf) side(aisle, layer int) (string, float64) {
	if aisle == room.Open {
		if a.out.Layers != nil {
			return "room", a.out.Layers[layer].Temperature
		}
		return "room", a.out.Room
	}
	name, of := "aisle/"+a.h.aisles[aisle].name, &a.out.Aisles[aisle]
	if of.Layers != nil {
		return name, of.Layers[layer].Temperature
	}
	return name, of.Temperature
}

// Flows lays out every path of the air of a room, by name, and says what goes along each. The paths and their order come from
// what the room is made of and from nothing that an act or a failure changes, so they are the same at any two times of a plant.
// In each place and layer but an air handler what comes is what goes. It takes a state and an output as Status does.
func (m *Model) Flows(s State, out Output, name string) ([]Flow, error) {
	if err := m.check(&s); err != nil {
		return nil, err
	}
	if out.of != m.digest {
		return nil, errors.New("plant: the output is not one that Step or Rest of this plant gave")
	}
	i, err := m.byRoom.find("room", name)
	if err != nil {
		return nil, err
	}
	h := &m.rooms[i]
	a := &airOf{h: h, out: &out.Rooms[i], many: max(h.spec.Layers, 1)}
	floor, ceiling := told(s.Rooms[i].Air.Floor), told(s.Rooms[i].Air.Ceiling)
	a.units(floor)
	a.plenums(floor, ceiling)
	_, bottom := a.side(room.Open, 0)
	for l := range a.many - 1 {
		_, here := a.side(room.Open, l)
		_, above := a.side(room.Open, l+1)
		a.add("room", "room", "up", l+1, a.out.Layers[l].Up, here, above)
	}
	for n, spec := range h.spec.Aisles {
		into, plenum, at := "floor", floor, 0
		if spec.Hot {
			into, plenum, at = "ceiling", ceiling, a.many-1
		}
		aisle, its := a.side(n, at)
		layer := at + 1
		if spec.Hot && h.spec.Ceiling == nil {
			into, plenum = a.side(room.Open, at)
		} else if !spec.Hot && h.spec.Floor == nil {
			into, plenum = "room", bottom
		}
		switch supplied := a.out.Aisles[n].Supplied; {
		case spec.Opening == 0:
		case spec.Hot:
			a.add(aisle, into, "return", layer, supplied, its, plenum)
		default:
			a.add(into, aisle, "supply", layer, supplied, plenum, its)
		}
		for l := range a.many {
			_, here := a.side(n, l)
			_, beside := a.side(room.Open, l)
			from := a.out.Aisles[n].FromRoom
			if a.out.Aisles[n].Layers != nil {
				from = a.out.Aisles[n].Layers[l].FromRoom
			}
			a.add("room", aisle, "gap", l+1, from, beside, here)
		}
		for l := range a.many - 1 {
			_, here := a.side(n, l)
			_, above := a.side(n, l+1)
			a.add(aisle, aisle, "up", l+1, a.out.Aisles[n].Layers[l].Up, here, above)
		}
	}
	for n, r := range h.racks {
		a.rack(n, m.racks[r].name, h.spec.Racks[n])
	}
	return a.all, nil
}

// units lays the paths to and from the air handlers. One through which air goes back has that of where it blows on both.
func (a *airOf) units(floor float64) {
	for n, u := range a.h.units {
		its, spec := a.out.Units[n], a.h.spec.Units[n]
		from, to, draws, blows := "ceiling", "floor", 0, 0
		if a.h.spec.Ceiling == nil {
			from, draws = "room", spec.Draws+1
		}
		if a.h.spec.Floor == nil {
			to, blows = "room", spec.Blows+1
		}
		name := "airHandler/" + u.name
		a.add(from, name, "return", draws, its.Flow, its.Return, its.Supply)
		a.add(name, to, "supply", blows, its.Flow, its.Supply, its.Supply)
	}
}

// plenums lays the leaks of floor and ceiling: what their air handlers move and their aisles do not.
func (a *airOf) plenums(floor, ceiling float64) {
	under, over := 0.0, 0.0
	for _, u := range a.out.Units {
		under, over = under+u.Flow, over+u.Flow
	}
	for n, spec := range a.h.spec.Aisles {
		if spec.Hot {
			over -= a.out.Aisles[n].Supplied
		} else {
			under -= a.out.Aisles[n].Supplied
		}
	}
	if a.h.spec.Floor != nil {
		_, bottom := a.side(room.Open, 0)
		a.add("floor", "room", "leak", 1, under, floor, bottom)
	}
	if a.h.spec.Ceiling != nil {
		_, top := a.side(room.Open, a.many-1)
		a.add("room", "ceiling", "leak", a.many, over, top, ceiling)
	}
}

// rack lays the paths of a rack, by its number in the room. What goes up behind its devices is what each layer gets too much.
func (a *airOf) rack(n int, name string, spec room.Rack) {
	its, name := &a.out.Racks[n], "rack/"+name
	var front, forward [room.MostLayers]float64
	taken := 0.0
	for i, machine := range a.h.spec.Machines {
		if machine.Rack != n {
			continue
		}
		intake := a.out.Machines[i].Intake
		taken += intake
		for l := range a.many {
			part := 1 / float64(a.many)
			if machine.Layers != nil {
				part = machine.Layers[l]
			}
			front[l] += float64(intake * part)
			forward[l] += float64(max(intake, 0) * part)
		}
	}
	past := (its.Flow - taken) / float64(a.many)
	up := 0.0
	for l := range a.many {
		cold, coldAt := a.side(spec.Cold, l)
		hot, hotAt := a.side(spec.Hot, l)
		_, hotTop := a.side(spec.Hot, a.many-1)
		share, gives, behind, after := its.HotShare, its.Flow, its.Behind, its.Out
		if its.Layers != nil {
			layer := its.Layers[l]
			share, gives, behind, after = layer.HotShare, layer.Gives, layer.Behind, layer.Out
		}
		over := float64(forward[l] * share)
		a.add(cold, name, "devices", l+1, front[l]-over, coldAt, behind)
		a.add(cold, name, "past", l+1, past, coldAt, behind)
		if spec.HotShare > 0 {
			a.add(hot, name, "over", l+1, over, hotTop, behind)
		}
		a.add(name, hot, "gives", l+1, gives, after, hotAt)
		if l < a.many-1 {
			up += front[l] + past - gives
			a.add(name, name, "up", l+1, up, behind, its.Layers[l+1].Behind)
		}
	}
}
