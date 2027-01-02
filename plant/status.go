// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"math"

	"github.com/sineferro/updraft/backup"
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/room"
)

// Status is what goes on in a plant, by names, in the units of a Plant. What does not apply or never comes is left out.
type Status struct {
	Seconds float64                   `json:"seconds"`
	Feeds   map[string]*FeedStatus    `json:"feeds,omitempty"`
	PDUs    map[string]*PDUStatus     `json:"pdus,omitempty"`
	Rooms   map[string]*RoomStatus    `json:"rooms,omitempty"`
	Racks   map[string]*RackStatus    `json:"racks,omitempty"`
	Devices map[string]*DeviceStatus  `json:"devices,omitempty"`
	Loops   map[string]*LoopStatus    `json:"loops,omitempty"`
	Capping map[string]*CappingStatus `json:"capping,omitempty"`
	Jobs    map[string]*JobStatus     `json:"jobs,omitempty"`
	Probes  map[string]*ProbeStatus   `json:"probes,omitempty"`
}

// CappingStatus is what a program that caps devices reads and does.
type CappingStatus struct {
	Off    bool    `json:"off,omitempty"`
	Watts  float64 `json:"watts"`           // of what it holds
	Limit  float64 `json:"limit"`           // W
	Capped int     `json:"capped"`          // devices that it caps
	Short  float64 `json:"short,omitempty"` // W above its target that the last cut did not find
}

// JobStatus is whether a job runs, and the load that it puts on its devices now: the mean if it is as short as a step.
type JobStatus struct {
	Runs bool    `json:"runs"`
	Load float64 `json:"load,omitempty"`
}

// UPSStatus is what a UPS does.
type UPSStatus struct {
	Gives     float64 `json:"gives"` // W
	OnBattery bool    `json:"onBattery"`
	Off       bool    `json:"off,omitempty"` // by a limit
	Charge    float64 `json:"charge"`        // of its battery, 0 to 1
	// Seconds until it is dark if its feed is lost now, or stays so, and its load stays. Left out if it never is.
	Bridges *float64 `json:"bridges,omitempty"`
}

// SupplyStatus is what a supply does that has a limit, or that goes on for a while without its feed.
type SupplyStatus struct {
	Load float64 `json:"load"`          // as a part of what it can give
	Off  bool    `json:"off,omitempty"` // by its limit
	// It is broken, as supply/fail has it.
	Failed bool `json:"failed,omitempty"`
}

// FeedStatus is what a feed carries.
type FeedStatus struct {
	Live  bool    `json:"live"`
	Watts float64 `json:"watts"`         // that it draws
	Off   bool    `json:"off,omitempty"` // it is switched off, as feed/off has it
	// The PDU that it is a bank or an outlet of.
	PDU string `json:"pdu,omitempty"`
	Lines
	// Of its breaker, if it has one.
	Breaker *BreakerStatus `json:"breaker,omitempty"`
	// If it is a UPS.
	UPS *UPSStatus `json:"ups,omitempty"`
	// If it is behind a transfer switch.
	Transfer *TransferStatus `json:"transfer,omitempty"`
	// If it is a generator.
	Generator *GeneratorStatus `json:"generator,omitempty"`
}

// TransferStatus is where a transfer switch stands.
type TransferStatus struct {
	On    string `json:"on"`              // the feed that it takes its power from, if that has any
	Other bool   `json:"other,omitempty"` // which is not its first
}

// GeneratorStatus is whether a generator runs.
type GeneratorStatus struct {
	Runs bool `json:"runs"` // and can give power, if its breaker is closed
	// Seconds until it does, while a switch calls for it. Left out if none does, or if it runs.
	Starts *float64 `json:"starts,omitempty"`
}

// BreakerStatus is how far a breaker is from opening. The two readings of its curve are two assumptions and no bounds.
type BreakerStatus struct {
	Open bool    `json:"open"`
	Load float64 `json:"load"` // as a part of its rating. Of three lines, that with the most
	// The steady load that would warm it as much, if its load goes up and down within a step.
	Warms *float64 `json:"warms,omitempty"`
	// The heat of each reading as a part of what opens it.
	Early float64 `json:"early"`
	Late  float64 `json:"late"`
	// Seconds until each reading opens it, if the load stays. Left out if it never does.
	OpensEarly *float64 `json:"opensEarly,omitempty"`
	OpensLate  *float64 `json:"opensLate,omitempty"`
	// The curve says nothing of this load, so those times mean nothing.
	OutsidePoints bool `json:"outsidePoints,omitempty"`
}

// RoomStatus is the air of a room.
type RoomStatus struct {
	Temperature float64 `json:"temperature"` // of the open room
	// Pa of the floor and of the ceiling against the open room, above 0 where they are higher. Each is left out in a room
	// without it.
	FloorPressure   *float64 `json:"floorPressure,omitempty"`
	CeilingPressure *float64 `json:"ceilingPressure,omitempty"`
	// What follows up to Up is there in a hall with layers of air: its height in rack units, the temperatures of the open
	// room from the bottom up, and the m3/s that go from each layer into the one above.
	Units       int                          `json:"units,omitempty"`
	Layers      []float64                    `json:"layers,omitempty"`
	Up          []float64                    `json:"up,omitempty"`
	Aisles      map[string]*AisleStatus      `json:"aisles,omitempty"`
	AirHandlers map[string]*AirHandlerStatus `json:"airHandlers,omitempty"`
	// There is no answer for it now, see the event RoomOutOfRange. Temperatures stop at -40 and 100 C.
	OutOfRange bool `json:"outOfRange,omitempty"`
}

// Opening is why a contained aisle stands open.
type Opening struct {
	By       string  `json:"by" enum:"act,burst" doc:"An act opened it, or its containment gave way."`
	Pressure float64 `json:"pressure,omitempty" doc:"Pa against the room at which it gave way."`
}

// AisleStatus is the air of an aisle.
type AisleStatus struct {
	Temperature float64 `json:"temperature"`
	Pressure    float64 `json:"pressure"` // Pa against the open room, above 0 where it is higher
	// What follows is there in a hall with layers of air, from the bottom up, flows in m3/s. In each layer what comes from the
	// room and from below, less what goes up, is what goes to the racks, with what is supplied at the bottom, or at the top of
	// a hot aisle.
	Layers   []float64 `json:"layers,omitempty"`   // C
	Up       []float64 `json:"up,omitempty"`       // into the layer above
	Supplied *float64  `json:"supplied,omitempty"` // from the floor, and of a hot aisle below 0, as it leaves
	FromRoom []float64 `json:"fromRoom,omitempty"`
	ToRacks  []float64 `json:"toRacks,omitempty"` // below 0 from them
	// Left out if it is shut, and of an aisle that is not contained.
	Opened *Opening `json:"opened,omitempty"`
}

// RackLayerStatus is one layer of a rack. Flows are in m3/s.
type RackLayerStatus struct {
	Inlet    float64 `json:"inlet"`    // C
	Takes    float64 `json:"takes"`    // from the cold side
	HotShare float64 `json:"hotShare"` // of it that is from the hot side
	Behind   float64 `json:"behind"`   // C
	Out      float64 `json:"out"`      // C
	Gives    float64 `json:"gives"`    // to the hot side, below 0 from it
}

// AirHandlerStatus is what an air handler does.
type AirHandlerStatus struct {
	Flow   float64 `json:"flow"`
	Return float64 `json:"return"` // C
	Supply float64 `json:"supply"` // C
	Watts  float64 `json:"watts"`  // to its water
	// How fast its fan turns now, and what it is set to, 0 to 1.
	Speed float64 `json:"speed"`
	Set   float64 `json:"set"`
	// C of the metal of its coil and the water in it. Left out for a coil that stores nothing.
	Metal *float64 `json:"metal,omitempty"`
}

// RackStatus is what happens behind the devices of a rack.
type RackStatus struct {
	Behind float64  `json:"behind"`         // C, before a door
	Out    float64  `json:"out"`            // C, after it
	Door   *float64 `json:"door,omitempty"` // W to the water of the door
	// Pa of its front less that of its back, which helps the fans of its devices, or below 0 works against them.
	Drop float64 `json:"drop"`
	// m3/s past its devices to the hot side. Below 0 hot air comes back.
	Leaks float64 `json:"leaks"`
	// Layers is from the bottom up, in a hall with layers of air.
	Layers []RackLayerStatus `json:"layers,omitempty"`
}

// DeviceStatus is what a device does and gets.
type DeviceStatus struct {
	Live  bool    `json:"live"`
	Watts float64 `json:"watts"`
	Inlet float64 `json:"inlet"` // C, of the air in front of it
	// C, what the sensor at its inlet shows. It is wrong by what misreads says, and the heat does not go by it.
	InletSensor float64 `json:"inletSensor"`
	// m3/s of air that pass it, and what the same speed of its fans moves with nothing in the way. Left out if it has no air.
	Flow *float64 `json:"flow,omitempty"`
	Free *float64 `json:"free,omitempty"`
	// The speed of its fans as the free flow has it, 0 to 1. Left out if it has no air.
	Speed *float64 `json:"speed,omitempty"`
	// Air is blown through it from its hot side to its cold one.
	Backwards bool `json:"backwards,omitempty"`
	// C of what it blows out. Left out where it moves next to nothing, stands in no room or is worked out elsewhere.
	Outlet *float64 `json:"outlet,omitempty"`
	// l/min by circuit.
	Coolant []float64 `json:"coolant,omitempty"`
	// By part, what its sensor shows, C. Left out for a device that is worked out elsewhere.
	Parts map[string]float64 `json:"parts,omitempty"`
	// Something in it is too hot or too cold for the equations.
	OutOfRange bool `json:"outOfRange,omitempty"`
	// W that programs of the plant let it draw in all. Left out if none caps it.
	Cap *float64 `json:"cap,omitempty"`
	// By name, if one of them has a limit or a hold-up, or has failed.
	Supplies map[string]*SupplyStatus `json:"supplies,omitempty"`
}

// LoopStatus is what goes round in a loop.
type LoopStatus struct {
	Supply float64 `json:"supply"` // C
	Return float64 `json:"return"` // C
	Cooled float64 `json:"cooled"` // C of what leaves its chillers or its exchanger, and of the supply if none flows
	Flow   float64 `json:"flow"`   // l/min
	Speed  float64 `json:"speed"`  // of the pumps that run
	Push   float64 `json:"push"`   // kPa
	Watts  float64 `json:"watts"`  // to what cools it
	Wet    bool    `json:"wet,omitempty"`
	Set    float64 `json:"set"` // C that it is to give its coolant
	// Its pumps, from the one with the number 1.
	Pumps []PumpStatus `json:"pumps"`
	// The other side of its exchanger. Left out if chillers cool it.
	Far *FarStatus `json:"far,omitempty"`
	// The names of the probes in it.
	Probes []string `json:"probes,omitempty"`
	// Of its chillers, if it has any: how many cool, and what they draw, W.
	Chillers     []ChillerStatus `json:"chillers,omitempty"`
	ChillerWatts *float64        `json:"chillerWatts,omitempty"`
}

func (m *Model) feedStatus(i int, s *State, out *Output, live []bool) *FeedStatus {
	f := m.feeds[i]
	now := out.Feeds[i]
	status := &FeedStatus{Live: live[i], Watts: now.Drawn, Lines: m.lines(i, s, out, live)}
	if status.Off = !s.On[i]; f.within {
		status.PDU = m.feeds[m.pdus[f.pdu].inlet].name
	}
	if f.breaker != nil {
		b := &BreakerStatus{Open: s.Feeds.Breakers[i].Open, Load: now.Load}
		warms := now.Load
		if root := math.Sqrt(now.MeanSquare); root > now.Load {
			warms = root
			b.Warms = &warms
		}
		b.OutsidePoints = !f.breaker.Covers(warms)
		b.Early, b.Late = f.breaker.Warmth(s.Feeds.Breakers[i])
		if !b.Open {
			early, late := m.tree.OpensIn(i, s.Feeds, now)
			b.OpensEarly, b.OpensLate = ever(early), ever(late)
		}
		status.Breaker = b
	}
	if f.ups != nil {
		status.UPS = upsStatus(f.ups, &s.Feeds.UPS[i], now.Given)
	}
	if f.other != none {
		status.Transfer = &TransferStatus{On: m.feeds[f.on].name}
		if s.Feeds.Switches[i].Other {
			status.Transfer = &TransferStatus{On: m.feeds[f.other].name, Other: true}
		}
	}
	if f.standby != nil {
		left := s.Feeds.Starts[i]
		status.Generator = &GeneratorStatus{Runs: left == 0}
		if left > 0 && left < f.standby.Starts {
			status.Generator.Starts = &left
		}
	}
	return status
}

// PumpStatus is what one pump does. Those that run all have the speed of their loop.
type PumpStatus struct {
	Runs bool `json:"runs"`
	Live bool `json:"live"`          // it has power
	Off  bool `json:"off,omitempty"` // it stands, as pump/off has it
}

// ChillerStatus is what one chiller does.
type ChillerStatus struct {
	Runs bool `json:"runs"`
	Live bool `json:"live"`          // it has power
	Off  bool `json:"off,omitempty"` // as chiller/off has it
	// How far it has come up, 0 to 1: the part of all that it can that it takes.
	Up float64 `json:"up"`
	// Seconds with power until it cools again.
	Waits float64 `json:"waits,omitempty"`
}

// FarStatus is the water, or the coolant of another loop, that takes the heat of a loop.
type FarStatus struct {
	Supply float64  `json:"supply"`           // C, as it comes
	Return *float64 `json:"return,omitempty"` // C, of all of it as it leaves. Left out if none flows
	Flow   float64  `json:"flow"`             // l/min that comes, whatever a valve lets pass the exchanger
}

func (m *Model) loopStatus(i int, s *State, out *Output, live []bool) *LoopStatus {
	l, state, result := &m.loops[i], &s.Loops[i], &out.Loops[i]
	status := &LoopStatus{Supply: state.Coolant.Supply, Return: state.Coolant.Return, Cooled: result.Cooled,
		Flow:  result.Flow / litre,
		Speed: result.Speed, Push: result.Push / kilopascal, Watts: result.Heat, Wet: state.Wet, Set: state.Set,
		Pumps: make([]PumpStatus, l.spec.Pumps)}
	for n := range status.Pumps {
		status.Pumps[n] = PumpStatus{Live: len(l.feeds) == 0 || live[l.feeds[n]], Off: state.stands(n)}
	}
	for _, n := range m.pumps(s, i, live) {
		status.Pumps[n].Runs = true
	}
	if l.chills != nil {
		status.ChillerWatts = new(result.Heat / l.chills.COP)
		for n, c := range state.Chillers {
			on := m.powered(s, i, n, live)
			status.Chillers = append(status.Chillers, ChillerStatus{Runs: on && c.Wait == 0, Off: c.Off, Waits: c.Wait,
				Up: m.up(s, i, n, live), Live: len(l.chillOn) == 0 || live[l.chillOn[n]]})
		}
	} else {
		status.Far = &FarStatus{Supply: result.Far.Temperature, Flow: result.Far.Flow / litre}
		if result.Far.Flow > 0 {
			status.Far.Return = new(result.FarReturn)
		}
	}
	for _, p := range m.probes {
		if p.given.Loop == l.name {
			status.Probes = append(status.Probes, p.name)
		}
	}
	return status
}

// Status names what is in a state and in the output that came with it, both of Step or both of Rest. What it tells of power is
// that of the output: what Act changes shows once a step has gone by. It refuses a state or an output of another plant, and an
// output that is of no step, as beside a state that was read from a file: Step or Rest gives one.
func (m *Model) Status(s State, out Output) (Status, error) {
	if err := m.check(&s); err != nil {
		return Status{}, err
	}
	if out.of != m.digest {
		return Status{}, errors.New("plant: the output is not one that Step or Rest of this plant gave")
	}
	st := Status{Seconds: m.Seconds(s), Feeds: map[string]*FeedStatus{}, PDUs: map[string]*PDUStatus{},
		Rooms: map[string]*RoomStatus{},
		Racks: map[string]*RackStatus{}, Devices: map[string]*DeviceStatus{}, Loops: map[string]*LoopStatus{},
		Capping: map[string]*CappingStatus{}, Jobs: map[string]*JobStatus{}, Probes: map[string]*ProbeStatus{}}
	live := make([]bool, len(m.feeds))
	for i := range live {
		live[i] = out.Feeds[i].Live
	}
	for i, f := range m.feeds {
		st.Feeds[f.name] = m.feedStatus(i, &s, &out, live)
	}
	for i := range m.pdus {
		st.PDUs[m.feeds[m.pdus[i].inlet].name] = m.pduStatus(&m.pdus[i], &s, &out, live)
	}
	for i, c := range m.cappers {
		state := &s.Capping[i]
		status := &CappingStatus{Off: state.Off, Watts: out.Capping[i].Watts, Limit: c.limit, Short: state.Loop.Short}
		if !state.Off && state.Loop.Caps != nil {
			status.Capped = caps(c.loop, state.Loop)
		}
		st.Capping[c.name] = status
	}
	for i := range m.jobs {
		j, status := &m.jobs[i], &JobStatus{Runs: !s.Jobs[i].Stopped}
		if status.Runs {
			if status.Load = j.mean(); j.played {
				status.Load = j.now(s.Jobs[i])
			}
		}
		st.Jobs[j.name] = status
	}
	capsNow := m.capsOf(&s)
	for i := range m.rooms {
		h, result := &m.rooms[i], &out.Rooms[i]
		status := &RoomStatus{Temperature: result.Room, OutOfRange: result.OutOfRange, Aisles: map[string]*AisleStatus{},
			AirHandlers: map[string]*AirHandlerStatus{}}
		for n, a := range h.aisles {
			aisle := aisleStatus(result.Aisles[n], h.spec.Aisles[n].Hot)
			aisle.Opened = opening(&s.Rooms[i], n)
			status.Aisles[a.name] = aisle
		}
		if result.Layers != nil {
			status.Units, status.Layers, status.Up = m.units(i), temperatures(result.Layers), rising(result.Layers)
		}
		if h.spec.Floor != nil {
			status.FloorPressure = new(againstRoom(result.FloorPush, false))
		}
		if h.spec.Ceiling != nil {
			status.CeilingPressure = new(againstRoom(result.CeilingPush, true))
		}
		for n, u := range h.units {
			d := result.Units[n]
			one := &AirHandlerStatus{Flow: d.Flow, Return: d.Return, Supply: d.Supply, Watts: d.Heat,
				Speed: m.fanSpeed(&s, i, n, live), Set: s.Rooms[i].AirHandlers[n].Speed}
			if h.spec.Units[n].Stores > 0 {
				one.Metal = new(s.Rooms[i].Air.Metal[n])
			}
			status.AirHandlers[u.name] = one
		}
		for n, r := range h.racks {
			rack := rackStatus(result.Racks[n], m.racks[r].door != nil)
			rack.Drop = m.drop(r, result)
			st.Racks[m.racks[r].name] = rack
		}
		// What passes a rack and not its devices goes past them.
		for n, d := range h.machines {
			st.Racks[m.racks[m.devices[d].rack].name].Leaks -= result.Machines[n].Intake
		}
		for _, r := range h.racks {
			if rack := st.Racks[m.racks[r].name]; math.Abs(rack.Leaks) <= rounding {
				rack.Leaks = 0
			}
		}
		st.Rooms[h.name] = status
	}
	for i := range m.devices {
		st.Devices[m.devices[i].name] = m.deviceStatus(i, &s, &out, capsNow)
	}
	for i := range m.loops {
		st.Loops[m.loops[i].name] = m.loopStatus(i, &s, &out, live)
	}
	for i := range m.probes {
		st.Probes[m.probes[i].name] = m.probeStatus(i, &s, live)
	}
	return st, nil
}

func rackStatus(result room.RackOutput, door bool) *RackStatus {
	status := &RackStatus{Behind: result.Behind, Out: result.Out, Leaks: result.Flow}
	if door {
		status.Door = &result.Heat
	}
	for _, l := range result.Layers {
		status.Layers = append(status.Layers, RackLayerStatus(l))
	}
	return status
}

func aisleStatus(result room.AisleOutput, hot bool) *AisleStatus {
	status := &AisleStatus{Temperature: result.Temperature, Pressure: againstRoom(result.Push, hot)}
	if result.Layers == nil {
		return status
	}
	supplied := result.Supplied
	if hot { // it leaves
		supplied = -supplied
	}
	status.Layers, status.Up, status.Supplied = temperatures(result.Layers), rising(result.Layers), &supplied
	for _, l := range result.Layers {
		status.FromRoom, status.ToRacks = append(status.FromRoom, l.FromRoom), append(status.ToRacks, l.ToRacks)
	}
	return status
}

func opening(s *RoomState, a int) *Opening {
	switch {
	case !s.Opened[a]:
		return nil
	case s.Gave[a] != 0:
		return &Opening{By: "burst", Pressure: s.Gave[a]}
	}
	return &Opening{By: "act"}
}

// againstRoom returns the pressure against the open room of a place whose air helps the fans by a push: of a cold aisle and the
// floor that is the push itself, and of a hot aisle and the ceiling, which are behind the fans, the push turned.
func againstRoom(push float64, hot bool) float64 {
	if hot {
		return 0 - push // and not -push, as there is no -0 to tell
	}
	return push
}

func temperatures(layers []room.LayerOutput) (all []float64) {
	for _, l := range layers {
		all = append(all, l.Temperature)
	}
	return all
}

// rising is what goes up between the layers. Nothing goes on from the top one.
func rising(layers []room.LayerOutput) (all []float64) {
	for _, l := range layers[:len(layers)-1] {
		all = append(all, l.Up)
	}
	return all
}

func upsStatus(ups *backup.UPS, state *backup.State, gives float64) *UPSStatus {
	status := &UPSStatus{Gives: gives, OnBattery: state.OnBattery, Off: state.Limit.Off, Charge: 1 - state.Used}
	if !status.Off {
		status.Bridges = ever(ups.Bridges(*state, gives))
	}
	return status
}

func (m *Model) deviceStatus(i int, s *State, out *Output, caps [][]float64) *DeviceStatus {
	d, result := &m.devices[i], &out.Devices[i]
	status := &DeviceStatus{Live: result.Live, Inlet: result.Inlet, InletSensor: result.Sensor}
	for _, watts := range result.Out.Feeds {
		status.Watts += watts
	}
	if full := d.kind.face.Total.Full; full > 0 {
		free := float64(full * result.Out.Speed)
		flow := free
		if d.machine != none {
			flow = s.Devices[i].Air.Flow
		}
		status.Flow, status.Free, status.Speed = &flow, &free, new(result.Out.Speed)
		if d.machine != none {
			if blown, ok := m.outlet(i, s, out); ok && d.kind.inside != nil {
				status.Outlet = &blown
			}
			status.Backwards = out.Rooms[d.room].Machines[d.machine].Intake < -float64(edge.Still*d.kind.face.Intake.Full)
		}
	}
	for _, b := range d.branches {
		status.Coolant = append(status.Coolant, s.Loops[b.loop].Flows[b.at]/litre)
	}
	status.Cap = ever(whole(m.bounds(d, &s.Devices[i], caps), result.Out.Feeds))
	if state := &s.Devices[i]; d.kind.guarded || len(state.Failed) > 0 {
		status.Supplies = make(map[string]*SupplyStatus, len(d.kind.supplies))
		for n, supply := range d.kind.supplies {
			status.Supplies[supply.name] = &SupplyStatus{Load: result.Inside.Power.Supplies[n].Load,
				Off:    d.kind.guarded && state.Supplies[n].Limit != nil && state.Supplies[n].Limit.Off,
				Failed: len(state.Failed) > 0 && state.Failed[n]}
		}
	}
	if result.Inside != nil {
		status.OutOfRange, status.Parts = result.Inside.OutOfRange, make(map[string]float64, len(d.kind.parts))
		for n, name := range d.kind.parts {
			status.Parts[name] = result.Inside.Parts[n].Temperature
		}
	}
	return status
}

func ever(seconds float64) *float64 {
	if math.IsInf(seconds, 1) {
		return nil
	}
	return &seconds
}
