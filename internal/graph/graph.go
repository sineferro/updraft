// SPDX-License-Identifier: Apache-2.0

// Package graph answers questions in GraphQL about a plant: what hangs on what, and how it is. It holds no fact.
package graph

import (
	"context"
	_ "embed"
	"encoding/json"
	"slices"

	"github.com/sineferro/libhootl/api/gqlguard"

	"github.com/sineferro/updraft/plant"
)

// MaxAnswer is about the most bytes of an answer.
const MaxAnswer = 8 << 20

//go:embed schema.graphql
var schema string

// Schema is what can be asked.
func Schema() string { return schema }

// Graph answers questions. It is safe for concurrent use.
type Graph struct{ schema *gqlguard.Schema }

// New panics where the schema and the types here do not fit together.
func New() *Graph { return &Graph{gqlguard.New(schema, &root{}, MaxAnswer)} }

// Known is what is known of a plant beside how it is.
type Known struct {
	Why []string          // the plant is not valid
	Old map[string]string // by kind and name, as plant.Split.Things has them, the instant of what is not of now
	// Links are what is known of each device that another program has, by name.
	Links map[string]Link
}

// Link is what is known of a device that another program has.
type Link struct {
	State, Why string
	At         string // "" before it was first heard
	Scale      float64
}

// Ask answers a question about a plant at one instant. Its errors are those of gqlguard.
func (g *Graph) Ask(ctx context.Context, m *plant.Model, s plant.State, out plant.Output, known Known, text, operation string,
	variables map[string]any) (json.RawMessage, error) {
	is, err := m.Status(s, out)
	if err != nil {
		return nil, err
	}
	about := func(b *gqlguard.Budget) any {
		q := newQuestion(b, m.Layout(), is, known)
		q.lay = func(room string) []plant.Flow {
			flows, err := m.Flows(s, out, room)
			if err != nil { // Status has taken both, and the room is one of the plant
				panic(err)
			}
			return flows
		}
		return q
	}
	return g.schema.Ask(ctx, about, text, operation, variables)
}

// question is one that is being answered.
type question struct {
	*gqlguard.Budget
	is plant.Status
	Known

	feeds   map[string]plant.FeedLayout
	devices map[string]plant.DeviceLayout
	racks   map[string]plant.RackLayout
	rooms   map[string]plant.RoomLayout
	aisles  map[string]plant.AisleLayout
	units   map[string]plant.AirHandlerLayout
	loops   map[string]plant.LoopLayout

	all    plant.Layout
	probes map[string]plant.ProbeLayout
	// lay lays out the paths of the air of a room, and laid holds those that were asked for.
	lay  func(room string) []plant.Flow
	laid map[string][]plant.Flow
	// The edges the other way round.
	under, on    map[string][]string // by feed: the feeds and devices on it
	fanned       map[string][]string // by feed: air handlers
	doorsOn      map[string][]string // by feed: racks
	pumps, chill map[string][]at     // by feed
	holds        map[string][]string // by rack, its devices
	stands       map[string][]string // by room, its racks
	loose        map[string][]string // by room, its devices
	breathes     map[string][]string // by aisle, racks
	blows        map[string][]string
	passes       map[string][]string // by loop: devices
	cooling      map[string][]string // by loop: air handlers
	doorsIn      map[string][]string // by loop: racks
	cools        map[string][]string // by loop: loops
}

// at is a pump or a chiller of a loop.
type at struct {
	loop string
	n    int
}

func add[V comparable](to map[string][]V, by string, v V) {
	if by != "" && !slices.Contains(to[by], v) {
		to[by] = append(to[by], v)
	}
}

func newQuestion(b *gqlguard.Budget, l plant.Layout, is plant.Status, known Known) *question {
	q := &question{Budget: b, is: is, Known: known, all: l,
		probes: map[string]plant.ProbeLayout{}, laid: map[string][]plant.Flow{},
		feeds: map[string]plant.FeedLayout{}, devices: map[string]plant.DeviceLayout{}, racks: map[string]plant.RackLayout{},
		rooms: map[string]plant.RoomLayout{}, aisles: map[string]plant.AisleLayout{}, units: map[string]plant.AirHandlerLayout{},
		loops: map[string]plant.LoopLayout{},
		under: map[string][]string{}, on: map[string][]string{}, fanned: map[string][]string{}, doorsOn: map[string][]string{},
		pumps: map[string][]at{}, chill: map[string][]at{}, holds: map[string][]string{}, stands: map[string][]string{},
		loose: map[string][]string{}, breathes: map[string][]string{}, blows: map[string][]string{},
		passes: map[string][]string{}, cooling: map[string][]string{}, doorsIn: map[string][]string{},
		cools: map[string][]string{}}
	for _, f := range l.Feeds {
		q.feeds[f.Name] = f
		add(q.under, f.On, f.Name)
		add(q.under, f.Other, f.Name)
	}
	for _, d := range l.Devices {
		q.devices[d.Name] = d
		for _, feed := range d.Feeds {
			add(q.on, feed, d.Name)
		}
		for _, loop := range d.Loops {
			add(q.passes, loop, d.Name)
		}
		if d.Rack != "" {
			add(q.holds, d.Rack, d.Name)
		} else {
			add(q.loose, d.Room, d.Name)
		}
	}
	for _, r := range l.Racks {
		q.racks[r.Name] = r
		add(q.stands, r.Room, r.Name)
		add(q.breathes, r.Cold, r.Name)
		add(q.blows, r.Hot, r.Name)
		add(q.doorsIn, r.DoorLoop, r.Name)
		add(q.doorsOn, r.DoorFeed, r.Name)
	}
	for _, room := range l.Rooms {
		q.rooms[room.Name] = room
		for _, a := range room.Aisles {
			q.aisles[a.Name] = a
		}
		for _, u := range room.AirHandlers {
			q.units[u.Name] = u
			add(q.fanned, u.Feed, u.Name)
			add(q.cooling, u.Loop, u.Name)
		}
	}
	for _, p := range l.Probes {
		q.probes[p.Name] = p
	}
	for _, loop := range l.Loops {
		q.loops[loop.Name] = loop
		add(q.cools, loop.CooledBy, loop.Name)
		for n, feed := range loop.Pumps {
			add(q.pumps, feed, at{loop.Name, n})
		}
		for n, feed := range loop.Chillers {
			add(q.chill, feed, at{loop.Name, n})
		}
	}
	return q
}
