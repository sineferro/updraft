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
	layer int // of the air of its room that it is at, or none
	reads func(m *Model, s *State, out *Output) float64
}

// What a probe may read.
const (
	readsTemperature = "temperature"
	readsPressure    = "pressure"
	readsFlow        = "flow"
)

// ProbeState is that of a probe.
type ProbeState struct {
	Temperature float64 `json:"temperature"` // what it has: C, or Pa or m3/s for one that reads those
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
		made := probe{name: p.name, given: p.spec, layer: none}
		if made.given.Reads == "" {
			made.given.Reads = readsTemperature
		}
		if made.feed, err = c.m.byFeed.findOr("feed", numbered(p.spec.Feed, p.number), none); err != nil {
			return fmt.Errorf("/probes/%s/feed: %w", p.written, err)
		}
		if made.feed != none && c.m.feeds[made.feed].within {
			return fmt.Errorf("/probes/%s/feed: %s is an outlet or a bank, and a probe is plugged into the PDU itself", p.written,
				c.m.feeds[made.feed].name)
		}
		if !(p.spec.Lag >= 0 && p.spec.Lag <= 1e6) || !(math.Abs(p.spec.Error) <= 100) {
			return fmt.Errorf("/probes/%s: lag is 0 or more seconds, and error at most 100", p.written)
		}
		for _, name := range []*string{&made.given.Rack, &made.given.Room, &made.given.Aisle, &made.given.AirHandler,
			&made.given.Loop, &made.given.Device, &made.given.Feed} {
			*name = numbered(*name, p.number)
		}
		if err := c.m.placeProbe(&made); err != nil {
			return fmt.Errorf("/probes/%s: %w", p.written, err)
		}
		// The layer goes by the whole hall, which a part of a split plant does not have.
		if err := c.m.layerProbe(&made); err != nil {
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
	for _, name := range []string{at.Rack, at.Room, at.Aisle, at.AirHandler, at.Loop, at.Device} {
		if name != "" {
			places++
		}
	}
	if places != 1 {
		return errors.New("it is at one of rack, room, aisle, airHandler, loop and device")
	}
	if at.Rack == "" && at.Offset != [3]float64{} {
		return errors.New("offset: it is for one at a rack")
	}
	switch at.Reads {
	case readsTemperature:
	case readsPressure, readsFlow:
		if at.RU != 0 {
			return errors.New("ru: a pressure and a flow are of a whole place")
		}
		if at.Side != "" && (at.Reads == readsFlow || at.Room == "") {
			return fmt.Errorf("side: no side where a %s is read", at.Reads)
		}
	default:
		return errors.New("reads: temperature, pressure or flow")
	}
	switch {
	case at.Rack != "":
		return m.placeAtRack(p)
	case at.Room != "":
		return m.placeInRoom(p)
	case at.Aisle != "":
		return m.placeAtAisle(p)
	case at.Device != "":
		return m.placeAtDevice(p)
	case at.AirHandler != "":
		return m.placeAtAirHandler(p)
	}
	return m.placeInLoop(p)
}

// layerProbe finds the layer of air that a probe with a unit is at.
func (m *Model) layerProbe(p *probe) (err error) {
	at, unit, in := p.given, p.unit, none
	switch {
	case at.RU == 0:
		return nil
	case at.Rack != "":
		r, err := m.byRack.find("rack", at.Rack)
		if err != nil {
			return err
		}
		in = m.racks[r].room
	case at.Room != "":
		if in, err = m.byRoom.find("room", at.Room); err != nil {
			return err
		}
		if at.Side != "" {
			return errors.New("ru: at a hall it goes without a side, as a plenum has no layers")
		}
		unit = at.RU
	case at.Aisle != "":
		if in, _, err = m.inRoom(at.Aisle); err != nil {
			return err
		}
		unit = at.RU
	default:
		return errors.New("ru: a device, an air handler and a loop have no height to choose")
	}
	top := m.units(in)
	if at.Rack == "" && (unit < 1 || unit > top) {
		return fmt.Errorf("ru: it is from 1 to %d, the units of the hall", top)
	}
	layers := max(m.rooms[in].spec.Layers, 1)
	p.layer = max(min(int(float64((float64(unit)-0.5)*float64(layers))/float64(top)), layers-1), 0)
	return nil
}

// inLayer returns the temperature of the layer that a probe is at, and the mean if it is at none or the air has no layers.
func inLayer(layers []room.LayerOutput, layer int, mean float64) float64 {
	if layer < 0 || layer >= len(layers) {
		return mean
	}
	return layers[layer].Temperature
}

// told keeps the air of a plenum within what package room tells of all other air.
func told(temperature float64) float64 { return min(max(temperature, room.Coldest), room.Warmest) }

func (m *Model) placeInRoom(p *probe) error {
	i, err := m.byRoom.find("room", p.given.Room)
	if err != nil {
		return err
	}
	h := &m.rooms[i]
	pressure := p.given.Reads == readsPressure
	switch side := p.given.Side; {
	case p.given.Reads == readsFlow:
		return errors.New("reads: no flow is read at a hall")
	case side == "" && !pressure:
		p.reads = func(_ *Model, _ *State, out *Output) float64 {
			return inLayer(out.Rooms[i].Layers, p.layer, out.Rooms[i].Room)
		}
	case side == "floor" && h.spec.Floor != nil:
		if p.reads = func(_ *Model, s *State, _ *Output) float64 { return told(s.Rooms[i].Air.Floor) }; pressure {
			p.reads = func(_ *Model, _ *State, out *Output) float64 { return againstRoom(out.Rooms[i].FloorPush, false) }
		}
	case side == "ceiling" && h.spec.Ceiling != nil:
		if p.reads = func(_ *Model, s *State, _ *Output) float64 { return told(s.Rooms[i].Air.Ceiling) }; pressure {
			p.reads = func(_ *Model, _ *State, out *Output) float64 { return againstRoom(out.Rooms[i].CeilingPush, true) }
		}
	default:
		return errors.New("side: floor or ceiling if the room has that plenum, or nothing for a temperature")
	}
	return nil
}

func (m *Model) placeAtAisle(p *probe) error {
	if p.given.Side != "" {
		return errors.New("side: an aisle has none")
	}
	r, name, err := m.inRoom(p.given.Aisle)
	if err != nil {
		return err
	}
	a, err := m.rooms[r].byAisle.find("aisle", name)
	if err != nil {
		return err
	}
	switch p.given.Reads {
	case readsPressure:
		p.reads = func(m *Model, _ *State, out *Output) float64 {
			return againstRoom(out.Rooms[r].Aisles[a].Push, m.rooms[r].spec.Aisles[a].Hot)
		}
	case readsFlow:
		p.reads = func(m *Model, _ *State, out *Output) float64 {
			if m.rooms[r].spec.Aisles[a].Hot { // it leaves
				return -out.Rooms[r].Aisles[a].Supplied
			}
			return out.Rooms[r].Aisles[a].Supplied
		}
	default:
		p.reads = func(_ *Model, _ *State, out *Output) float64 {
			aisle := &out.Rooms[r].Aisles[a]
			return inLayer(aisle.Layers, p.layer, aisle.Temperature)
		}
	}
	return nil
}

func (m *Model) placeAtDevice(p *probe) error {
	i, err := m.byDevice.find("device", p.given.Device)
	if err != nil {
		return err
	}
	d := &m.devices[i]
	switch side := p.given.Side; {
	case p.given.Reads == readsPressure:
		return errors.New("reads: no pressure is read at a device")
	case p.given.Reads == readsFlow:
		if d.kind.face.Total.Full == 0 {
			return errors.New("reads: no flow is read of a device without air")
		}
		p.reads = func(m *Model, s *State, out *Output) float64 {
			if m.devices[i].machine != none {
				return s.Devices[i].Air.Flow
			}
			return float64(m.devices[i].kind.face.Total.Full * out.Devices[i].Out.Speed)
		}
	case side == "inlet":
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Devices[i].Inlet }
	case side == "outlet" && d.kind.inside == nil:
		return errors.New("side: a device that is worked out elsewhere does not say what it gives off")
	case side == "outlet":
		p.reads = func(m *Model, s *State, out *Output) float64 {
			if blown, ok := m.outlet(i, s, out); ok {
				return blown
			}
			if r := m.devices[i].rack; r != none {
				return m.behind(r, i, none, s, out)
			}
			return out.Devices[i].Inlet
		}
	default:
		return errors.New("side: inlet or outlet")
	}
	return nil
}

func (m *Model) placeAtAirHandler(p *probe) error {
	r, u, err := m.airHandler(p.given.AirHandler)
	if err != nil {
		return err
	}
	switch side := p.given.Side; {
	case p.given.Reads == readsPressure:
		return errors.New("reads: no pressure is read at an air handler")
	case p.given.Reads == readsFlow:
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Rooms[r].Units[u].Flow }
	case side == "supply":
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Rooms[r].Units[u].Supply }
	case side == "return":
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Rooms[r].Units[u].Return }
	default:
		return errors.New("side: supply or return")
	}
	return nil
}

func (m *Model) placeInLoop(p *probe) error {
	if p.given.Reads != readsTemperature {
		return fmt.Errorf("reads: no %s is read at a loop", p.given.Reads)
	}
	i, err := m.byLoop.find("loop", p.given.Loop)
	if err != nil {
		return err
	}
	switch p.given.Side {
	case "supply":
		p.reads = func(_ *Model, s *State, _ *Output) float64 { return s.Loops[i].Coolant.Supply }
	case "return":
		p.reads = func(_ *Model, s *State, _ *Output) float64 { return s.Loops[i].Coolant.Return }
	case "cooled":
		p.reads = func(_ *Model, _ *State, out *Output) float64 { return out.Loops[i].Cooled }
	default:
		return errors.New("side: supply, return or cooled")
	}
	return nil
}

func (m *Model) placeAtRack(p *probe) error {
	i, err := m.byRack.find("rack", p.given.Rack)
	if err != nil {
		return err
	}
	r, up := &m.racks[i], p.given.Offset[2]
	if p.given.Reads == readsFlow {
		return errors.New("reads: no flow is read at a rack")
	}
	if p.given.Reads == readsPressure {
		p.reads = func(m *Model, _ *State, out *Output) float64 { return m.drop(i, &out.Rooms[r.room]) }
		return nil
	}
	if p.given.RU != 0 {
		p.unit = int(math.Floor(float64(p.given.RU) - 0.5 + up/rackUnit + 1))
	}
	if p.given.RU < 0 || p.given.RU == 0 && p.given.Offset != [3]float64{} || p.unit < 0 || p.unit > mostUnits ||
		p.given.RU > 0 && p.unit == 0 {
		return fmt.Errorf("ru, offset: it has to be from the unit 1 to %d, and an offset is from a unit", mostUnits)
	}
	switch p.given.Side {
	case "front":
		p.reads = func(m *Model, _ *State, out *Output) float64 { return m.inFront(i, p.layer, out) }
	case "rear":
		device := none
		for n := range m.devices {
			if d := &m.devices[n]; d.rack == i && p.unit != 0 && d.units[0] <= p.unit && p.unit <= d.units[1] {
				device = n
			}
		}
		p.reads = func(m *Model, s *State, out *Output) float64 { return m.behind(i, device, p.layer, s, out) }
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

// drop returns the pressure in front of a rack less that behind it: the pushes of both sides, which are on the side of its fans.
func (m *Model) drop(rack int, result *room.Output) (pa float64) {
	for _, a := range []int{m.racks[rack].kind.Cold, m.racks[rack].kind.Hot} {
		if a != room.Open {
			pa += result.Aisles[a].Push
		}
	}
	return pa
}

// inFront returns the temperature of what comes to a rack: in a layer of it, or of all of it.
func (m *Model) inFront(rack, layer int, out *Output) float64 {
	r := &m.racks[rack]
	result := &out.Rooms[r.room]
	if layers := result.Racks[r.inRoom].Layers; layers != nil {
		if layer >= 0 && layer < len(layers) {
			return layers[layer].Inlet
		}
		mean, takes, sum := 0.0, 0.0, 0.0
		for _, l := range layers {
			mean, takes, sum = mean+float64(l.Inlet*l.Takes), takes+l.Takes, sum+l.Inlet
		}
		if takes > 0 {
			return mean / takes
		}
		return sum / float64(len(layers))
	}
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

// outlet returns the temperature of what a device in a room blows out, and false if it moves next to nothing.
func (m *Model) outlet(device int, s *State, out *Output) (float64, bool) {
	const least = 0.01 // of its flow. With less, the heat that is left in it makes no jet
	d := &m.devices[device]
	air, full := s.Devices[device].Air, d.kind.face.Total.Full
	if d.machine != none && full > 0 && air.Flow > float64(least*full) {
		return air.Temperature + out.Devices[device].Out.Exhaust/float64(edge.AirPerDegree*air.Flow), true
	}
	return 0, false
}

// behind returns the temperature of what a device blows out, or of what comes out of its rack, in a layer or in all, if none is
// named or it moves next to nothing.
func (m *Model) behind(rack, device, layer int, s *State, out *Output) float64 {
	if device != none {
		if blown, ok := m.outlet(device, s, out); ok {
			return blown
		}
	}
	r := &m.racks[rack]
	result := &out.Rooms[r.room].Racks[r.inRoom]
	if layer >= 0 && layer < len(result.Layers) {
		return result.Layers[layer].Behind
	}
	return result.Behind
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

// ProbeStatus is what a probe shows, and where it is. It has the one of Temperature, Pressure and Flow that the probe reads, and
// none of them if it is off, or its feed has no power.
type ProbeStatus struct {
	Temperature *float64 `json:"temperature,omitempty"` // C
	Pressure    *float64 `json:"pressure,omitempty"`    // Pa
	Flow        *float64 `json:"flow,omitempty"`        // m3/s
	// The place as the Plant has it, such as r1, hall/c1, cdu or r1/n1.
	At     string      `json:"at"`
	Side   string      `json:"side,omitempty"`
	RU     int         `json:"ru,omitempty"`
	Offset *[3]float64 `json:"offset,omitempty"` // m
	Feed   string      `json:"feed,omitempty"`   // that it is plugged into. Left out for the mains
}

func (m *Model) probeStatus(i int, s *State, live []bool) *ProbeStatus {
	p, state := &m.probes[i], &s.Probes[i]
	at := p.given
	place := []string{at.Rack, at.Room, at.Aisle, at.AirHandler, at.Loop, at.Device}
	status := &ProbeStatus{At: strings.Join(place, ""), Side: at.Side, RU: at.RU, Feed: at.Feed}
	if at.Offset != [3]float64{} {
		status.Offset = &at.Offset
	}
	if !state.Off && has(p.feed, live) {
		switch value := new(state.Temperature + at.Error); at.Reads {
		case readsPressure:
			status.Pressure = value
		case readsFlow:
			status.Flow = value
		default:
			status.Temperature = value
		}
	}
	return status
}
