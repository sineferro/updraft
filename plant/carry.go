// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// Named is a thing of a plant by its name, and what it is where its state depends on that.
type Named struct {
	Name string `json:"name"`
	Is   string `json:"is,omitempty"`
}

// Names is what the lists of a State go by, in their order. It goes to JSON and back, so that it can be kept with a state for a
// plant that may be another by then.
type Names struct {
	Feeds    []Named     `json:"feeds"`
	Loops    []Named     `json:"loops"`
	Devices  []Named     `json:"devices"`
	Programs []Named     `json:"programs,omitempty"`
	Jobs     []Named     `json:"jobs,omitempty"`
	Probes   []Named     `json:"probes,omitempty"`
	Rooms    []RoomNames `json:"rooms"`
}

// RoomNames is what the lists of a RoomState go by.
type RoomNames struct {
	Name        string  `json:"name"`
	Aisles      []Named `json:"aisles"`
	AirHandlers []Named `json:"airHandlers"`
	Racks       []Named `json:"racks"`
}

// Carried says what became of the things of two plants in Carry, each as its kind and name: "feed a", "aisle hall/c1".
type Carried struct {
	Whole bool     // the state was taken as it was
	Kept  []string // go on as they were
	New   []string // were not there, and begin at rest
	Gone  []string // are no longer there, and what they were is dropped
	Other []string // are something else now, and begin at rest
}

// named lists things by their names. It is nil for none, as that is what JSON gives back.
func named[V any](all []V, of func(V) Named) (names []Named) {
	for _, one := range all {
		names = append(names, of(one))
	}
	return names
}

// Names returns what the lists of a state of this plant go by.
func (m *Model) Names() (n Names) {
	n.Feeds = named(m.feeds, func(f feed) Named {
		is := ""
		for i, has := range []bool{f.breaker != nil, f.ups != nil, f.turns, f.standby != nil} {
			if has {
				is += "bust"[i : i+1]
			}
		}
		return Named{f.name, is}
	})
	n.Loops = named(m.loops, func(l circuit) Named {
		chillers := 0
		if l.chills != nil {
			chillers = l.chills.Number
		}
		return Named{l.name, fmt.Sprintf("%d %d %t %d", l.spec.Pumps, chillers, l.water.loop == none && l.chills == nil, l.hold)}
	})
	n.Devices = named(m.devices, func(d device) Named {
		k := d.kind
		return Named{d.name, fmt.Sprint(k.inside == nil, k.cords, k.circuits, k.parts, k.watts, k.fans, k.supplyNames())}
	})
	n.Programs = named(m.cappers, func(c capper) Named { return Named{Name: c.name} })
	n.Jobs = named(m.jobs, func(j job) Named { return Named{Name: j.name} })
	n.Probes = named(m.probes, func(p probe) Named { return Named{Name: p.name} })
	for i := range m.rooms {
		h := &m.rooms[i]
		n.Rooms = append(n.Rooms, RoomNames{h.name,
			named(h.aisles, func(a entry[Aisle]) Named { return Named{a.name, fmt.Sprint(a.spec.Contained)} }),
			named(h.units, func(u unit) Named { return Named{u.name, fmt.Sprint(u.water.loop == none)} }),
			named(h.racks, func(r int) Named { return Named{m.racks[r].name, fmt.Sprint(m.racks[r].door != nil)} })})
	}
	return n
}

// fits tells whether two have lists of the same lengths.
func (n Names) fits(other Names) bool {
	return len(n.Feeds) == len(other.Feeds) && len(n.Loops) == len(other.Loops) && len(n.Devices) == len(other.Devices) &&
		len(n.Programs) == len(other.Programs) && len(n.Jobs) == len(other.Jobs) && len(n.Probes) == len(other.Probes) &&
		slices.EqualFunc(n.Rooms, other.Rooms, func(a, b RoomNames) bool {
			return len(a.Aisles) == len(b.Aisles) && len(a.AirHandlers) == len(b.AirHandlers) && len(a.Racks) == len(b.Racks)
		})
}

// glance is the length of a step that only says whether a state fits.
const glance = 1e-6

// Carry returns a state of this plant that goes on from a state of another, or of this one as it was before. from is that state,
// and had the names of its plant. at is a state of this plant, as Rest gives it: what is not in the other one stays as in at.
// now is Names of this plant, in which a caller may have put other names, as it did in had, where it knows things by other ones.
//
// Where had and now are alike and this plant takes from as it is, that is the state. Else what is in both goes on by its name:
// temperatures, charges, the heat of breakers, what is switched off and set. The clock goes on. Flows of loops are those of at,
// as they go by what hangs on a loop now, and so are the caps of programs, which work them out anew. What is something else now
// begins as in at, and so does one whose state this plant no longer takes. The heat of what is gone leaves the plant with it,
// and what is new brings the heat that it has in at: no part of it is moved to anything else.
//
// The air of a device in no room is always that of at, as it is a number of the plant. Nothing that is given is changed.
func (m *Model) Carry(at State, had, now Names, from State) (State, Carried, error) {
	if !now.fits(m.Names()) {
		return State{}, Carried{}, errOther
	}
	if _, _, err := m.Step(at, nil, glance); err != nil {
		return State{}, Carried{}, fmt.Errorf("plant: the state to go on in: %w", err)
	}
	c := carrying{m: m, at: at, from: from}
	c.pairAll(had, now)
	if reflect.DeepEqual(had, now) {
		whole := from
		if reflect.DeepEqual(now, m.Names()) { // nobody renamed a thing: what else differs, Step and the air below see to
			whole.Of = at.Of
		}
		whole.Devices = slices.Clone(from.Devices)
		for i := range min(len(whole.Devices), len(m.devices)) {
			if m.devices[i].room == none {
				whole.Devices[i].Air = at.Devices[i].Air
			}
		}
		if _, _, err := m.Step(whole, nil, glance); err == nil {
			return whole, Carried{Whole: true, Kept: c.matched}, nil
		}
	}
	base := at
	base.Since, base.Step, base.Steps, base.Into = from.Since, from.Step, from.Steps, from.Into
	next := c.settle(base, c.parts)
	if _, _, err := m.Step(next, nil, glance); err != nil {
		return State{}, Carried{}, errors.Join(errors.New("plant: the state to carry cannot be read"), err)
	}
	c.told.Kept = slices.DeleteFunc(c.matched, func(of string) bool { return slices.Contains(c.told.Other, of) })
	return next, c.told, nil
}

// carrying is the way of the state of one plant into another, thing by thing.
type carrying struct {
	m        *Model
	at, from State
	parts    []piece
	matched  []string // in both
	told     Carried
}

// piece is the state of one thing, or some of it.
type piece struct {
	of  string
	put func(to *State)
}

func (c *carrying) add(of string, put func(to *State)) { c.parts = append(c.parts, piece{of, put}) }

// pair has each thing that is in both plants carried, by its places now and before, and whether it is still the same.
func (c *carrying) pair(kind string, now, had []Named, carry func(of string, i, j int, same bool)) {
	at := make(map[string]int, len(had))
	for j, one := range had {
		at[one.Name] = j
	}
	for i, one := range now {
		of := kind + " " + one.Name
		if j, was := at[one.Name]; was {
			c.matched = append(c.matched, of)
			carry(of, i, j, one.Is == had[j].Is)
			delete(at, one.Name)
		} else {
			c.told.New = append(c.told.New, of)
		}
	}
	for _, one := range had {
		if _, left := at[one.Name]; left {
			c.told.Gone = append(c.told.Gone, kind+" "+one.Name)
		}
	}
}

func (c *carrying) other(of string) { c.told.Other = append(c.told.Other, of) }

// lend puts one of a list in its place in another, where both lists have such.
func lend[V any](to, from []V, i, j int) {
	if i < len(to) && j < len(from) {
		to[i] = from[j]
	}
}

func (c *carrying) pairAll(had, now Names) {
	from := c.from
	c.pair("feed", now.Feeds, had.Feeds, func(of string, i, j int, same bool) {
		c.add(of, func(to *State) { lend(to.On, from.On, i, j) })
		if !same {
			c.other(of)
			return
		}
		c.add(of, func(to *State) {
			lend(to.Feeds.Breakers, from.Feeds.Breakers, i, j)
			lend(to.Feeds.Poles, from.Feeds.Poles, i, j)
			lend(to.Feeds.UPS, from.Feeds.UPS, i, j)
			lend(to.Feeds.Switches, from.Feeds.Switches, i, j)
			lend(to.Feeds.Starts, from.Feeds.Starts, i, j)
		})
	})
	c.pair("loop", now.Loops, had.Loops, func(of string, i, j int, same bool) {
		if !same {
			c.other(of)
			return
		}
		c.add(of, func(to *State) {
			flows := to.Loops[i].Flows
			lend(to.Loops, from.Loops, i, j)
			to.Loops[i].Flows = flows
		})
	})
	c.pair("device", now.Devices, had.Devices, func(of string, i, j int, same bool) {
		if !same {
			c.other(of)
			return
		}
		c.add(of, func(to *State) {
			air := to.Devices[i].Air
			lend(to.Devices, from.Devices, i, j)
			if c.m.devices[i].room == none {
				to.Devices[i].Air = air
			}
		})
	})
	c.pair("program", now.Programs, had.Programs, func(of string, i, j int, _ bool) {
		c.add(of, func(to *State) { // its caps are by the places of those in its group
			if j < len(from.Capping) && from.Capping[j].Off {
				to.Capping[i] = CappingState{Off: true}
			}
		})
	})
	c.pair("job", now.Jobs, had.Jobs, func(of string, i, j int, _ bool) {
		c.add(of, func(to *State) { lend(to.Jobs, from.Jobs, i, j) })
	})
	c.pair("probe", now.Probes, had.Probes, func(of string, i, j int, _ bool) {
		c.add(of, func(to *State) { lend(to.Probes, from.Probes, i, j) })
	})
	c.rooms(had.Rooms, now.Rooms)
}

func (c *carrying) rooms(had, now []RoomNames) {
	bare := func(all []RoomNames) []Named {
		return named(all, func(r RoomNames) Named { return Named{Name: r.Name} })
	}
	c.pair("room", bare(now), bare(had), func(of string, i, j int, _ bool) {
		if j >= len(c.from.Rooms) {
			return
		}
		from := c.from.Rooms[j]
		c.add(of, func(to *State) {
			air := &to.Rooms[i].Air
			own, n := *air, len(air.Layers())
			*air, to.Rooms[i].OutOfRange = from.Air, from.OutOfRange
			air.Aisles, air.Doors, air.Metal, air.Speeds = own.Aisles, own.Doors, own.Metal, own.Speeds
			air.Above, air.StructureAbove = byHeight(from.Air.Above, from.Air.Room, n),
				byHeight(from.Air.StructureAbove, from.Air.Structure, n)
		})
		c.aisles(i, now[i], had[j], from)
		c.pair("air handler", within(now[i].Name, now[i].AirHandlers), within(now[i].Name, had[j].AirHandlers),
			func(of string, a, b int, same bool) {
				c.add(of, func(to *State) {
					if b >= len(from.AirHandlers) {
						return
					}
					is := from.AirHandlers[b]
					if !same {
						is.Water = to.Rooms[i].AirHandlers[a].Water
					}
					to.Rooms[i].AirHandlers[a] = is
					lend(to.Rooms[i].Air.Metal, from.Air.Metal, a, b)
					lend(to.Rooms[i].Air.Speeds, from.Air.Speeds, a, b)
				})
			})
		c.pair("rack", now[i].Racks, had[j].Racks, func(of string, a, b int, same bool) {
			if !same {
				c.other(of)
				return
			}
			c.add(of, func(to *State) {
				lend(to.Rooms[i].Doors, from.Doors, a, b)
				lend(to.Rooms[i].Air.Doors, from.Air.Doors, a, b)
			})
		})
	})
}

func (c *carrying) aisles(i int, now, had RoomNames, from RoomState) {
	c.pair("aisle", within(now.Name, now.Aisles), within(now.Name, had.Aisles), func(of string, a, b int, same bool) {
		if !same {
			c.other(of)
		}
		c.add(of, func(to *State) {
			n, had := len(to.Rooms[i].Air.Layers()), len(from.Air.Layers())
			for l := range n {
				lend(to.Rooms[i].Air.Aisles, from.Air.Aisles, a*n+l, b*had+l*had/n)
			}
			if same {
				lend(to.Rooms[i].Opened, from.Opened, a, b)
				lend(to.Rooms[i].Gave, from.Gave, a, b)
			}
		})
	})
}

// byHeight gives a room of n layers what is above its bottom one, from a room whose bottom is first and that may have
// another count: each layer takes that at its height.
func byHeight(above []float64, first float64, n int) (to []float64) {
	had := len(above) + 1
	for l := 1; l < n; l++ {
		if at := l * had / n; at == 0 {
			to = append(to, first)
		} else {
			to = append(to, above[at-1])
		}
	}
	return to
}

// within is the names of what is in a room, as the acts have them.
func within(room string, all []Named) []Named {
	full := slices.Clone(all)
	for i := range full {
		full[i].Name = room + "/" + full[i].Name
	}
	return full
}

// settle puts as much into a state as the plant takes. What it does not take, as a wait that is longer than a switch now has
// one, stays as it was.
func (c *carrying) settle(s State, parts []piece) State {
	if len(parts) == 0 {
		return s
	}
	next := s.copied()
	for i := range next.Rooms {
		air := &next.Rooms[i].Air
		air.Aisles, air.Doors = slices.Clone(air.Aisles), slices.Clone(air.Doors)
		air.Metal, air.Speeds = slices.Clone(air.Metal), slices.Clone(air.Speeds)
	}
	for _, one := range parts {
		one.put(&next)
	}
	if _, _, err := c.m.Step(next, nil, glance); err == nil {
		return next
	}
	if len(parts) == 1 {
		c.other(parts[0].of)
		return s
	}
	half := len(parts) / 2
	return c.settle(c.settle(s, parts[:half]), parts[half:])
}
