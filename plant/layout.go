// SPDX-License-Identifier: Apache-2.0

package plant

// Layout is what hangs on what in a plant, by names: all that stays as it is while the plant runs. "" is no such thing, as for a
// feed that hangs on the mains. Aisles and air handlers are named within their room, as the acts name them: hall/cold-1.
type Layout struct {
	Feeds   []FeedLayout
	Devices []DeviceLayout
	Racks   []RackLayout
	Rooms   []RoomLayout
	Loops   []LoopLayout
	Probes  []ProbeLayout
}

// ProbeLayout is what a probe reads, and the room that its place is in, "" for one in a loop.
type ProbeLayout struct{ Name, Room, Reads string }

// FeedLayout is where a feed takes its power from.
type FeedLayout struct {
	Name  string
	On    string // the feed that it hangs on
	Other string // the feed that its transfer switch turns to
}

// DeviceLayout is where a device stands and what it hangs on.
type DeviceLayout struct {
	Name, Room, Rack string
	Feeds            []string // by cord
	Loops            []string // by circuit
}

// RackLayout is where a rack stands, and what its door hangs on.
type RackLayout struct {
	Name, Room         string
	Cold, Hot          string // the aisles that its devices breathe from and blow into, "" for the open room
	DoorLoop, DoorFeed string
}

// RoomLayout is what there is in a room besides its racks and devices.
type RoomLayout struct {
	Name        string
	Aisles      []AisleLayout
	AirHandlers []AirHandlerLayout
}

// AisleLayout is an aisle of a room.
type AisleLayout struct {
	Name           string
	Hot, Contained bool
}

// AirHandlerLayout is what an air handler hangs on.
type AirHandlerLayout struct{ Name, Feed, Loop string }

// LoopLayout is what a loop hangs on.
type LoopLayout struct {
	Name     string
	CooledBy string   // the loop that cools it
	Pumps    []string // the feed of each, from the one with the number 1
	Chillers []string // the feed of each, from the one with the number 1
}

// Layout returns what hangs on what, each list in the order of the names.
func (m *Model) Layout() (all Layout) {
	feed := func(i int) string {
		if i < 0 {
			return ""
		}
		return m.feeds[i].name
	}
	loop := func(i int) string {
		if i < 0 {
			return ""
		}
		return m.loops[i].name
	}
	for _, f := range m.feeds {
		all.Feeds = append(all.Feeds, FeedLayout{f.name, feed(f.on), feed(f.other)})
	}
	for _, d := range m.devices {
		to := DeviceLayout{Name: d.name}
		if d.room != none {
			to.Room = m.rooms[d.room].name
		}
		if d.rack != none {
			to.Rack = m.racks[d.rack].name
		}
		for _, i := range d.feeds {
			to.Feeds = append(to.Feeds, feed(i))
		}
		for _, b := range d.branches {
			to.Loops = append(to.Loops, loop(b.loop))
		}
		all.Devices = append(all.Devices, to)
	}
	aisle := func(room, n int) string {
		if n < 0 {
			return ""
		}
		return m.rooms[room].name + "/" + m.rooms[room].aisles[n].name
	}
	for _, r := range m.racks {
		to := RackLayout{Name: r.name, Room: m.rooms[r.room].name,
			Cold: aisle(r.room, r.kind.Cold), Hot: aisle(r.room, r.kind.Hot)}
		if r.door != nil {
			to.DoorLoop, to.DoorFeed = loop(r.water.loop), feed(r.feed)
		}
		all.Racks = append(all.Racks, to)
	}
	for i, h := range m.rooms {
		to := RoomLayout{Name: h.name}
		for n, a := range h.aisles {
			to.Aisles = append(to.Aisles, AisleLayout{aisle(i, n), a.spec.Side == "hot", a.spec.Contained})
		}
		for _, u := range h.units {
			to.AirHandlers = append(to.AirHandlers, AirHandlerLayout{h.name + "/" + u.name, feed(u.feed), loop(u.water.loop)})
		}
		all.Rooms = append(all.Rooms, to)
	}
	for _, l := range m.loops {
		to := LoopLayout{Name: l.name, CooledBy: loop(l.water.loop)}
		for n := range l.spec.Pumps {
			name := ""
			if len(l.feeds) > 0 {
				name = feed(l.feeds[n])
			}
			to.Pumps = append(to.Pumps, name)
		}
		for _, i := range l.chillOn {
			to.Chillers = append(to.Chillers, feed(i))
		}
		all.Loops = append(all.Loops, to)
	}
	for _, p := range m.probes {
		all.Probes = append(all.Probes, ProbeLayout{p.name, m.probeRoom(p.given), p.given.Reads})
	}
	return all
}

// probeRoom returns the name of the room that the place of a probe is in. The probe is one that has been placed.
func (m *Model) probeRoom(at Probe) string {
	in := none
	switch {
	case at.Rack != "":
		r, _ := m.byRack.find("rack", at.Rack)
		in = m.racks[r].room
	case at.Device != "":
		d, _ := m.byDevice.find("device", at.Device)
		in = m.devices[d].room
	case at.AirHandler != "":
		in, _, _ = m.airHandler(at.AirHandler)
	case at.Aisle != "":
		in, _, _ = m.inRoom(at.Aisle)
	case at.Room != "":
		return at.Room
	}
	if in == none {
		return ""
	}
	return m.rooms[in].name
}
