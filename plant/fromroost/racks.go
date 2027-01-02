// SPDX-License-Identifier: Apache-2.0

package fromroost

import (
	"slices"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/plant"
)

// rack is one that stands, and what it takes to put its units in it.
type rack struct {
	file      *layoutfile.Rack
	spots     map[string]layoutfile.Spot
	backwards bool                 // more of what is in it breathes from the rear than from the front
	pipes     *layoutfile.Manifold // one whose cost all that it has on loops pays, nil for none
}

// stands puts in the racks, but for their devices and what their pipes cost.
func (b *builder) stands() error {
	more := map[string]int{} // by rack, how many more breathe from the rear than from the front
	for _, name := range sorted(b.from.Stands) {
		placed := b.from.Stands[name]
		file := b.from.Racks[placed.Rack]
		if file == nil {
			return refused("/stands/racks/"+name, "the plant has no rack %s", placed.Rack)
		}
		r := &rack{file: file, spots: map[string]layoutfile.Spot{}}
		for _, s := range file.Spots {
			r.spots[s.Name] = s
		}
		b.racks[name] = r
	}
	for name, u := range b.from.Units {
		if u.Rack == "" {
			continue
		}
		r := b.racks[u.Rack]
		if r == nil {
			return refused("/stands/racks/"+u.Rack, "%s stands in a rack that is not there", name)
		}
		spot, ok := r.spots[u.Slot]
		if !ok {
			return refused("/stands/racks/"+u.Rack+"/slots/"+u.Slot, "the rack has no such slot")
		}
		switch spot.Breathes {
		case layoutfile.Rear:
			more[u.Rack]++
		case layoutfile.Front:
			more[u.Rack]--
		}
	}
	for _, name := range sorted(b.from.Stands) {
		placed, r := b.from.Stands[name], b.racks[name]
		r.backwards = more[name] > 0
		to, err := b.rack(name, placed, r)
		if err != nil {
			return err
		}
		if b.out.Racks == nil {
			b.out.Racks = map[string]plant.Rack{}
		}
		b.out.Racks[name] = to
		b.places["/racks/"+name] = "/stands/racks/" + name
		b.places["/racks/"+name+"/devices"] = "/stands/racks/" + name + "/slots"
	}
	return nil
}

func (b *builder) rack(name string, placed plantfile.PlacedRack, r *rack) (plant.Rack, error) {
	at := "/stands/racks/" + name
	to := plant.Rack{Room: placed.Hall, Devices: map[string]plant.Device{}}
	h, ok := b.from.Halls[placed.Hall]
	if !ok || h.Room == nil {
		return to, refused(at, "the plant has no hall %s", placed.Hall)
	}
	i := slices.IndexFunc(h.Room.Stands, func(s layoutfile.Stand) bool {
		return s.Row == placed.Row && s.Number == placed.Number
	})
	if i < 0 {
		return to, refused(at, "its hall has no such stand")
	}
	stand := h.Room.Stands[i]
	beside := func(side, contained string) string {
		if contained != "" {
			return contained
		}
		return stand.Row + "/" + side
	}
	to.Cold, to.Hot = beside(layoutfile.Front, stand.FrontAisle), beside(layoutfile.Rear, stand.RearAisle)
	if r.backwards {
		to.Cold, to.Hot = to.Hot, to.Cold
	}
	door := r.file.Door
	switch {
	case door == nil || door.Physics == nil:
		if placed.DoorLoop != "" {
			return to, refused("/racks/"+placed.Rack+"/door", "a loop serves the door, which says nothing of what it does")
		}
	case r.backwards:
		return to, refused(at, "its door is on the side that its machines breathe from")
	default:
		to.Door, to.DoorLoop, to.DoorFeed = placed.Rack, placed.DoorLoop, placed.DoorFeed
		b.door(placed.Rack, door.Physics)
	}
	return to, nil
}

func (b *builder) door(name string, d *layoutfile.DoorPhysics) {
	if b.out.Kinds.Doors == nil {
		b.out.Kinds.Doors = map[string]plant.DoorKind{}
	}
	b.out.Kinds.Doors[name] = plant.DoorKind{Origin: origin(d.From), Coil: exchanger(d.Coil, airflow(d.Coil.Flow)),
		Stores: d.Stores, Drag: d.Drag, Bypass: d.Bypass, Push: d.Push, Fans: d.Fans, Passes: d.Passes}
	b.places["/kinds/doors/"+name] = "/racks/" + name + "/door"
}

// manifoldOf is the manifold that serves a slot on a loop and costs the coolant something, nil for none.
func (b *builder) manifoldOf(rackName string, r *rack, slot, loop string) *layoutfile.Manifold {
	for i := range r.file.Manifolds {
		m := &r.file.Manifolds[i]
		if m.Drop != nil && slices.Contains(m.Serves, slot) &&
			slices.Contains(b.from.Loops[loop].Serves, rackName+"/"+m.Name) {
			return m
		}
	}
	return nil
}

// pipes gives each rack its kind, which has the one cost of pipes that the equations give what it has on a loop.
func (b *builder) pipes() error {
	for _, name := range sorted(b.racks) {
		r := b.racks[name]
		file := b.from.Stands[name].Rack
		on := map[string]*layoutfile.Manifold{} // by loop
		first := true
		for _, slot := range sorted(r.spots) {
			u, ok := b.from.Units[name+"/"+slot]
			if !ok {
				continue
			}
			for _, loop := range u.Loops {
				m := b.manifoldOf(name, r, slot, loop)
				if other, met := on[loop]; met && other != m {
					return refused("/racks/"+file+"/manifolds",
						"%s has two ways to the loop %s, and one way is what can be worked out", name, loop)
				}
				if !first && !sameDrop(r.pipes, m) {
					return refused("/racks/"+file+"/manifolds",
						"%s has pipes that cost more for one than another, and one cost is what can be worked out", name)
				}
				on[loop], r.pipes, first = m, m, false
			}
		}
		kind, id := plant.RackKind{Units: r.file.Units}, file
		if r.pipes != nil {
			kind.Manifold, id = drop(r.pipes.Drop), file+"/"+r.pipes.Name
		}
		if p := r.file.Physics; p != nil {
			kind.Origin, kind.ByMix = origin(p.From), p.ByMix
			kind.Leak, kind.Gap, kind.HotShare = new(airflow(p.Leak)), airflow(p.Gap), new(p.HotShare)
		}
		if b.out.Kinds.Racks == nil {
			b.out.Kinds.Racks = map[string]plant.RackKind{}
		}
		b.out.Kinds.Racks[id] = kind
		b.places["/kinds/racks/"+id] = "/racks/" + file + "/physics"
		to := b.out.Racks[name]
		to.Kind = id
		b.out.Racks[name] = to
	}
	return nil
}

func sameDrop(a, b *layoutfile.Manifold) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a.Drop == *b.Drop
}
