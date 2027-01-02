// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/internal/num"
	"github.com/sineferro/updraft/room"
)

// mostUnits is how many rack units a rack may have, usualUnits how many it has if nothing says, unitHigh and mostHeight are
// in mm, and rackUnit is how high a unit is, m.
const (
	mostUnits  = 100
	rackUnit   = 0.04445
	usualUnits = 42
	unitHigh   = 44.45
	mostHeight = 20000.
)

type probe struct {
	name  string
	given Probe
	feed  int
	unit  int // that it is at with its offset, or 0
	reads func(m *Model, s *State, out *Output) float64
}

// ProbeState is that of a probe.
type ProbeState struct {
	Temperature float64 `json:"temperature"` // its own, C
	Off         bool    `json:"off,omitempty"`
	Stuck       bool    `json:"stuck,omitempty"`
}

// unitsOf returns the rack units that a device takes.
func (c *compiler) unitsOf(d entry[Device], racked bool) (units [2]int, err error) {
	high := max(c.plant.Kinds.Devices[d.spec.Kind].Units, 1)
	low := d.spec.RU + d.nth*high
	switch {
	case d.spec.RU == 0:
		return units, nil
	case !racked:
		return units, errors.New("ru: it stands in no rack")
	case d.spec.RU < 1 || low+high-1 > mostUnits:
		return units, fmt.Errorf("ru: it takes the units %d to %d, and a rack has 1 to %d", low, low+high-1, mostUnits)
	}
	return [2]int{low, low + high - 1}, nil
}

// stack refuses two devices of a rack in one place.
func (m *Model) stack(rack int) error {
	var by [mostUnits + 1]string
	for i := range m.devices {
		d := &m.devices[i]
		if d.rack != rack || d.units[0] == 0 {
			continue
		}
		for u := d.units[0]; u <= d.units[1]; u++ {
			if by[u] != "" {
				return fmt.Errorf("%s and %s are both at the unit %d", by[u], d.name, u)
			}
			by[u] = d.name
		}
	}
	return nil
}

func (c *compiler) probes() error {
	all, err := each("/probes", c.plant.Probes)
	if err != nil {
		return err
	}
	c.m.byProbe = indexOf(all)
	for _, p := range all {
		made := probe{name: p.name, given: p.spec}
		if made.feed, err = c.m.byFeed.findOr("feed", numbered(p.spec.Feed, p.number), none); err != nil {
			return fmt.Errorf("/probes/%s/feed: %w", p.written, err)
		}
		if made.feed != none && c.m.feeds[made.feed].within {
			return fmt.Errorf("/probes/%s/feed: %s is an outlet or a bank, and a probe is plugged into the PDU itself", p.written,
				c.m.feeds[made.feed].name)
		}
		if !(p.spec.Lag >= 0 && p.spec.Lag <= 1e6) || !(math.Abs(p.spec.Error) <= 100) {
			return fmt.Errorf("/probes/%s: lag is 0 or more seconds, and error at most 100 K", p.written)
		}
		for _, name := range []*string{&made.given.Rack, &made.given.Room, &made.given.Aisle, &made.given.AirHandler,
			&made.given.Loop, &made.given.Feed} {
			*name = numbered(*name, p.number)
		}
		if err := c.m.placeProbe(&made); err != nil {
			return fmt.Errorf("/probes/%s: %w", p.written, err)
		}
		c.m.probes = append(c.m.probes, made)
	}
	return nil
}

// placeProbe finds what a probe reads.
func (m *Model) placeProbe(p *probe) (err error) {
	at := p.given
	places := 0
	for _, name := range []string{at.Rack, at.Room, at.Aisle, at.AirHandler, at.Loop} {
		if name != "" {
			places++
		}
	}
	if places != 1 {
		return errors.New("it is at one of rack, room, aisle, airHandler and loop")
	}
	if at.Rack == "" && (at.RU != 0 || at.Offset != [3]float64{}) {
		return errors.New("ru, offset: they are for one at a rack")
	}
	switch {
	case at.Rack != "":
		return m.placeAtRack(p)
	case at.Room != "":
		return m.placeInRoom(p)
	case at.Aisle != "":
		if at.Side != "" {
			return errors.New("side: an aisle has none")
		}
		r, name, err := m.inRoom(at.Aisle)
		if err != nil {
			return err
		}
		a, err := m.rooms[r].byAisle.find("aisle", name)
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Rooms[r].Aisles[a].Temperature }
		return err
	}
	if at.Side != "supply" && at.Side != "return" {
		return errors.New("side: supply or return")
	}
	back := at.Side == "return"
	if at.Loop != "" {
		i, err := m.byLoop.find("loop", at.Loop)
		p.reads = func(_ *Model, s *State, _ *Output) float64 {
			if back {
				return s.Loops[i].Coolant.Return
			}
			return s.Loops[i].Coolant.Supply
		}
		return err
	}
	r, u, err := m.airHandler(at.AirHandler)
	p.reads = func(_ *Model, _ *State, out *Output) float64 {
		if back {
			return out.Rooms[r].Units[u].Return
		}
		return out.Rooms[r].Units[u].Supply
	}
	return err
}

// told keeps the air of a plenum within what package room tells of all other air.
func told(temperature float64) float64 { return min(max(temperature, room.Coldest), room.Warmest) }

func (m *Model) placeInRoom(p *probe) error {
	i, err := m.byRoom.find("room", p.given.Room)
	if err != nil {
		return err
	}
	h := &m.rooms[i]
	switch side := p.given.Side; {
	case side == "":
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Rooms[i].Room }
	case side == "floor" && h.spec.Floor != nil:
		p.reads = func(_ *Model, s *State, _ *Output) float64 { return told(s.Rooms[i].Air.Floor) }
	case side == "ceiling" && h.spec.Ceiling != nil:
		p.reads = func(_ *Model, s *State, _ *Output) float64 { return told(s.Rooms[i].Air.Ceiling) }
	default:
		return errors.New("side: floor or ceiling if the room has that plenum, or nothing")
	}
	return nil
}

func (m *Model) placeAtRack(p *probe) error {
	i, err := m.byRack.find("rack", p.given.Rack)
	if err != nil {
		return err
	}
	r, up := &m.racks[i], p.given.Offset[2]
	if p.given.RU != 0 {
		p.unit = int(math.Floor(float64(p.given.RU) - 0.5 + up/rackUnit + 1))
	}
	if p.given.RU < 0 || p.given.RU == 0 && p.given.Offset != [3]float64{} || p.unit < 0 || p.unit > mostUnits ||
		p.given.RU > 0 && p.unit == 0 {
		return fmt.Errorf("ru, offset: it has to be from the unit 1 to %d, and an offset is from a unit", mostUnits)
	}
	switch p.given.Side {
	case "front":
		p.reads = func(m *Model, _ *State, out *Output) float64 { return m.inFront(i, out) }
	case "rear":
		device := none
		for n := range m.devices {
			if d := &m.devices[n]; d.rack == i && p.unit != 0 && d.units[0] <= p.unit && p.unit <= d.units[1] {
				device = n
			}
		}
		p.reads = func(m *Model, s *State, out *Output) float64 { return m.behind(i, device, s, out) }
	case "door":
		if r.door == nil {
			return errors.New("side: the rack has no door")
		}
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Rooms[r.room].Racks[r.inRoom].Out }
	default:
		return errors.New("side: front, rear or door")
	}
	return nil
}

// inFront returns the temperature of what comes to a rack.
func (m *Model) inFront(rack int, out *Output) float64 {
	r := &m.racks[rack]
	result := &out.Rooms[r.room]
	for n, d := range m.rooms[r.room].machines {
		if m.devices[d].rack == rack {
			return result.Machines[n].Inlet
		}
	}
	if r.kind.Cold < 0 {
		return result.Room
	}
	return result.Aisles[r.kind.Cold].Temperature
}

// behind returns the temperature of what a device blows out, or of what comes out of its rack if none is named or it moves
// next to nothing.
func (m *Model) behind(rack, device int, s *State, out *Output) float64 {
	const least = 0.01 // of its flow. With less, the heat that is left in it makes no jet
	r := &m.racks[rack]
	if device != none {
		air := s.Devices[device].Air
		if full := m.devices[device].kind.face.Total.Full; full > 0 && air.Flow > float64(least*full) {
			return air.Temperature + out.Devices[device].Out.Exhaust/float64(edge.AirPerDegree*air.Flow)
		}
	}
	return out.Rooms[r.room].Racks[r.inRoom].Behind
}

// settleProbes lets some seconds pass for all of them, without end at rest.
func (m *Model) settleProbes(s *State, h float64, out *Output) {
	for i := range m.probes {
		p, state := &m.probes[i], &s.Probes[i]
		if state.Stuck {
			continue
		}
		around := p.reads(m, s, out)
		if p.given.Lag > 0 {
			around += float64((state.Temperature - around) * num.Exp(-h/p.given.Lag))
		}
		state.Temperature = around
	}
}

// onProbe changes what a probe does.
func onProbe(set func(*ProbeState)) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, err := m.byProbe.find("probe", of)
		if err == nil {
			set(&s.Probes[i])
		}
		return err
	}
}

// ProbeStatus is what a probe shows, and where it is.
type ProbeStatus struct {
	Temperature *float64 `json:"temperature,omitempty"` // C. Left out if it is off, or its feed has no power
	// The place as the Plant has it, such as r1, hall/c1 or cdu.
	At     string      `json:"at"`
	Side   string      `json:"side,omitempty"`
	RU     int         `json:"ru,omitempty"`
	Offset *[3]float64 `json:"offset,omitempty"` // m
	Feed   string      `json:"feed,omitempty"`   // that it is plugged into. Left out for the mains
}

func (m *Model) probeStatus(i int, s *State, live []bool) *ProbeStatus {
	p, state := &m.probes[i], &s.Probes[i]
	at := p.given
	status := &ProbeStatus{At: strings.Join([]string{at.Rack, at.Room, at.Aisle, at.AirHandler, at.Loop}, ""), Side: at.Side,
		RU: at.RU, Feed: at.Feed}
	if at.Offset != [3]float64{} {
		status.Offset = &at.Offset
	}
	if !state.Off && has(p.feed, live) {
		status.Temperature = new(state.Temperature + at.Error)
	}
	return status
}
