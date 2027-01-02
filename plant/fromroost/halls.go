// SPDX-License-Identifier: Apache-2.0

package fromroost

import (
	"slices"
	"strconv"

	"github.com/sineferro/roost/format/layoutfile"

	"github.com/sineferro/updraft/plant"
)

// halls puts the rooms in, with the aisles and air handlers of each.
func (b *builder) halls() error {
	aisles := map[string]plant.AisleKind{}
	for _, name := range sorted(b.from.Halls) {
		h := b.from.Halls[name]
		at := "/halls/" + h.Layout + "/physics"
		if h.Room == nil || h.Room.Physics == nil {
			return refused(at, "the hall says nothing of its air")
		}
		air := h.Room.Physics
		room := plant.Room{Origin: origin(air.From), Volume: air.Volume, Layers: air.Layers,
			Stack:     air.Stack,
			Structure: plant.Structure(air.Structure),
			Floor:     plenum(air.Floor), Ceiling: plenum(air.Ceiling), Push: h.Push, DewPoint: new(h.DewPoint),
			Aisles: map[string]plant.Aisle{}, AirHandlers: map[string]plant.AirHandler{}}
		b.places["/rooms/"+name] = "/halls/" + name
		b.places["/rooms/"+name+"/aisles"] = at + "/aisles"
		for _, a := range air.Aisles {
			kind := name + "/" + a.Name
			made := plant.AisleKind{Origin: origin(air.From), Leak: airflow(a.Leak), Opening: airflow(a.Opening)}
			if a.HoldsTo > 0 {
				made.Holds = new(a.HoldsTo)
			}
			aisles[kind] = made
			b.places["/kinds/aisles/"+kind] = at + "/aisles/" + a.Name
			room.Aisles[a.Name] = plant.Aisle{Kind: kind, Side: a.Holds, Contained: a.Contained, Volume: a.Volume}
		}
		for unit, u := range h.AirHandlers {
			to := plant.AirHandler{Kind: u.Kind, Set: u.Set, Speed: new(u.Speed), Feed: u.Feed, Loop: u.Loop}
			if u.Water != nil {
				to.Water = new(plant.Water(*u.Water))
			}
			room.AirHandlers[unit] = to
		}
		if b.out.Rooms == nil {
			b.out.Rooms = map[string]plant.Room{}
		}
		b.out.Rooms[name] = room
	}
	if len(aisles) > 0 {
		b.out.Kinds.Aisles = aisles
	}
	return nil
}

// pods puts in those of the roost, by hall/name: rows at a contained cold aisle with the racks at it, and any other by the
// racks that it names. One where nothing stands, or with a rack that another pod has, is left to its hall. Those at a cold
// aisle come first, as only they say what has to be in them.
func (b *builder) pods() error {
	taken := map[string]bool{}
	for _, atCold := range []bool{true, false} {
		for _, hall := range sorted(b.from.Halls) {
			for _, p := range b.from.Halls[hall].Pods {
				cold := p.Aisle != "" && b.out.Rooms[hall].Aisles[p.Aisle].Side == layoutfile.Cold
				if cold != atCold {
					continue
				}
				var pod plant.Pod
				if cold {
					pod.Aisle = hall + "/" + p.Aisle
				}
				devices, free := 0, true
				for _, name := range sorted(b.out.Racks) {
					r, at := b.out.Racks[name], b.from.Stands[name]
					in := r.Room == hall && r.Cold == p.Aisle
					if !cold {
						in = r.Room == hall && (slices.Contains(p.Rows, at.Row) ||
							slices.Contains(p.Racks, at.Row+"/"+strconv.Itoa(at.Number)))
					}
					if in {
						pod.Of, devices, free = append(pod.Of, name), devices+len(r.Devices), free && !taken[name]
					}
				}
				if devices == 0 || !free {
					continue
				}
				for _, name := range pod.Of {
					taken[name] = true
				}
				if b.out.Pods == nil {
					b.out.Pods = map[string]plant.Pod{}
				}
				name := hall + "/" + p.Name
				b.out.Pods[name] = pod
				b.places["/pods/"+name] = "/halls/" + hall + "/pods/" + p.Name
			}
		}
	}
	return nil
}

// idleHeights takes out of the kinds of air handlers the heights that count in no hall, as a plenum is on that side of all
// that have one of the kind, and returns their places. The roost fills them in whatever the hall.
func (b *builder) idleHeights() map[string]bool {
	draws, blows := map[string]bool{}, map[string]bool{}
	for _, room := range b.out.Rooms {
		for _, u := range room.AirHandlers {
			if room.Layers > 1 {
				draws[u.Kind] = draws[u.Kind] || room.Ceiling == nil
				blows[u.Kind] = blows[u.Kind] || room.Floor == nil
			}
		}
	}
	idle := map[string]bool{}
	for name, kind := range b.out.Kinds.AirHandlers {
		if !draws[name] {
			kind.Draws, idle["/kinds/airHandlers/"+name+"/draws"] = nil, true
		}
		if !blows[name] {
			kind.Blows, idle["/kinds/airHandlers/"+name+"/blows"] = nil, true
		}
		b.out.Kinds.AirHandlers[name] = kind
	}
	return idle
}

func plenum(p *layoutfile.Plenum) *plant.Plenum {
	if p == nil {
		return nil
	}
	return &plant.Plenum{Volume: p.Volume, Leak: airflow(p.Leak)}
}
