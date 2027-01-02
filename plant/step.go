// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/sineferro/updraft/capping"
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/loop"
	"github.com/sineferro/updraft/room"
)

// Told is what somebody says of devices that are outside, by name, as means since the last call. Like all of package edge it is
// in m3/s and W, also for coolant, where a file has l/min. What is not in it goes on as it was told last.
type Told map[string]edge.Out

// Output is what went on in the last of the steps that a call took, and the events of all of them.
type Output struct {
	Events  []Event
	Feeds   []feeds.Now
	Devices []DeviceOutput
	Rooms   []room.Output
	Loops   []loop.Output
	Capping []CappingOutput
	of      string // the digest of the plant that it is of, for Status
}

// DeviceOutput is what a device did.
type DeviceOutput struct {
	Live   bool // a feed gives it power, and it is not off
	Inlet  float64
	Sensor float64 // C, what the sensor at its inlet shows
	Out    edge.Out
	Inside *inside.Output // nil for one that is outside
	swing  []float64      // by cord, how far a job that goes by its mean takes it from the middle of high and low, W
}

// Event is something that happened, at the seconds of the plant. What happens to a breaker, a supply, a UPS or a program that
// caps has its very instant, but for supplies within a millisecond, which have that of the last. All else has the end of the step
// in which it was so.
type Event struct {
	At   float64 `json:"at"`
	What What    `json:"what"`
	Of   string  `json:"of"`
	// Of AisleBurst alone: Pa against the room under which the containment gave way.
	Pressure float64 `json:"pressure,omitempty"`
}

// What happened.
type What string

// The events. Each says a thing once, until it has ended.
const (
	BreakerOpened What = "breaker/opened"
	DeviceDark    What = "device/dark" // it is off, or no feed gives it power
	DeviceLive    What = "device/live"
	InletOver     What = "inlet/over-limit"
	InletUnder    What = "inlet/under-limit"
	PartOver      What = "part/over-limit"
	PartUnder     What = "part/under-limit"
	OutOfRange    What = "device/out-of-range"  // too hot or too cold for the equations
	LoopWet       What = "loop/below-dew-point" //nolint:gosec // no password, though its name has a pw
	LoopDry       What = "loop/above-dew-point"
	// A room has no answer: a closed aisle gets no air, or air is too hot or too cold for the equations. What is told of it and
	// of what stands in it until it has one again says nothing.
	RoomOutOfRange What = "room/out-of-range"
	RoomInRange    What = "room/in-range"

	// The containment of an aisle was under more pressure than it holds, either way, and the aisle is open from here on, until
	// an act shuts it.
	AisleBurst What = "aisle/burst"

	ChillerStopped What = "chiller/stopped" // it is off or has no power, or waits to start again
	ChillerRuns    What = "chiller/runs"
	ChillerFull    What = "chiller/full" // it has come all the way up its ramp

	TransferOther   What = "transfer/other" // to the other feed
	TransferBack    What = "transfer/back"
	GeneratorStarts What = "generator/starts" // a switch calls for it
	GeneratorRuns   What = "generator/runs"
	GeneratorStops  What = "generator/stops"

	UPSOnBattery What = "ups/on-battery" // its feed has no power
	UPSOnMains   What = "ups/on-mains"
	UPSEmpty     What = "ups/empty"
	UPSOff       What = "ups/off"    // by a limit
	SupplyOff    What = "supply/off" // by a limit
	SupplyOn     What = "supply/on"  // by itself
	CappingCaps  What = "capping/caps"
	CappingClear What = "capping/clear"
	CappingShort What = "capping/short" // all are as low as they go, and the limit is not held
)

func (o *Output) note(at float64, what What, of string) {
	o.Events = append(o.Events, Event{At: at, What: what, Of: of})
}

// instant is the shortest time in seconds that counts as one.
const instant = 1e-9

// Step returns the plant after some seconds. It goes there in steps of its own, of at most Plant.Step seconds each, and ends one
// at each instant in which something happens to the power, or in which a job turns. Nothing that is given is changed.
//
// In each step the devices go first, with the air and coolant that the last one left them, then the feeds, the rooms and the
// loops. So what one does to another comes a step later.
func (m *Model) Step(s State, told Told, seconds float64) (State, Output, error) {
	if !(seconds >= 1e-6 && seconds <= 1e9) {
		return State{}, Output{}, errors.New("plant: a step has 1e-6 to 1e9 seconds")
	}
	next, err := m.take(s, told)
	if err != nil {
		return State{}, Output{}, err
	}
	out := Output{of: m.digest}
	if err := m.steps(&next, seconds, &out, nil); err != nil {
		return State{}, Output{}, err
	}
	if err := m.check(&next); err != nil { // nothing is to go on from a number that is none
		return State{}, Output{}, err
	}
	next.Pods = nil // what they owed each other is no more, as all is worked out at once
	return next, out, nil
}

// steps lets some seconds pass. x is for a hall whose pods are worked out elsewhere, and nil for a whole plant.
func (m *Model) steps(next *State, seconds float64, out *Output, x *exchange) error {
	for left := seconds; left >= instant; {
		h := min(left, m.step-next.Into)
		if m.step-next.Into < instant {
			h = min(left, m.step)
		}
		live := m.tree.Live(next.Feeds, next.On)
		for i := range m.loops {
			// A longer step than a loop can bear would swing between it and its devices.
			most := m.loops[i].longest(next.Loops[i].Flows)
			if math.IsInf(most, 1) && len(m.pumps(next, i, live)) > 0 { // they start, and how much they move is not known yet
				most = m.loops[i].least
			}
			h = min(h, most)
		}
		went, err := m.advance(next, h, out, x)
		if err != nil {
			return err
		}
		left -= went
	}
	return nil
}

// longest is loop.Output.Longest for the flows that a loop has now.
func (l *circuit) longest(flows []float64) float64 {
	sum := 0.0
	for _, flow := range flows {
		sum += flow
	}
	if !(sum > 0) {
		return math.Inf(1)
	}
	return l.spec.Volume / 8 / sum
}

// Tell returns the state with what devices outside do, without that any time passes. Nothing that is given is changed.
func (m *Model) Tell(s State, told Told) (State, error) { return m.take(s, told) }

// take returns a copy of a state that may be changed but for the lists of its devices, with what was told in it.
func (m *Model) take(s State, told Told) (State, error) {
	if err := m.check(&s); err != nil {
		return State{}, err
	}
	s = s.copied()
	for i := range m.devices { // a state of before the file said other air would keep it for ever
		if d := &m.devices[i]; d.room == none {
			s.Devices[i].Air.Temperature, s.Devices[i].Air.Sensor = d.air, d.air
		}
	}
	if s.Step != m.step {
		s.Since, s.Step, s.Steps, s.Into = m.Seconds(s), m.step, 0, 0
		for i := range s.Jobs { // one may be played by this step that went by its mean, or the other way round
			if j := &s.Jobs[i]; !j.Stopped && (j.Left > 0) != m.jobs[i].played {
				*j = m.jobs[i].begin()
			}
		}
	}
	for name, out := range told {
		i, err := m.byDevice.find("device", name)
		if err != nil {
			return State{}, fmt.Errorf("plant: %w", err)
		}
		if err := m.devices[i].fits(&out); err != nil {
			return State{}, err
		}
		out.Feeds, out.Coolant = slices.Clone(out.Feeds), slices.Clone(out.Coolant)
		s.Devices[i].Told = &out
	}
	return s, nil
}

// copied shares only the lists within the devices, and what a step replaces as a whole.
func (s State) copied() State {
	s.On, s.Devices = slices.Clone(s.On), slices.Clone(s.Devices)
	s.Feeds = s.Feeds.Copied()
	s.Rooms, s.Loops = slices.Clone(s.Rooms), slices.Clone(s.Loops)
	s.Capping, s.Jobs, s.Probes = slices.Clone(s.Capping), slices.Clone(s.Jobs), slices.Clone(s.Probes)
	for i := range s.Rooms {
		r := &s.Rooms[i]
		r.AirHandlers, r.Opened, r.Doors = slices.Clone(r.AirHandlers), slices.Clone(r.Opened), slices.Clone(r.Doors)
		r.Gave = slices.Clone(r.Gave)
	}
	for i := range s.Loops {
		s.Loops[i].Chillers = slices.Clone(s.Loops[i].Chillers)
	}
	return s
}

// soonest is how short a step may be that ends where a supply or a program that caps does something, in seconds.
const soonest = 1e-6

// advance takes one step of at most h seconds, and returns how long it was: less if something happens to the power before.
func (m *Model) advance(s *State, h float64, out *Output, x *exchange) (float64, error) {
	began, live := m.Seconds(*s), m.tree.Live(s.Feeds, s.On)
	h = min(h, m.jobTurns(s), m.chillerTurns(s, live))
	bodies, err := m.runDevices(s, live, h, out)
	if err == nil {
		err = x.begin(s, live, h, out)
	}
	if err != nil {
		return 0, err
	}
	// What a device draws goes by its temperatures at the start, so this is the same for a shorter step.
	in := feeds.Input{On: s.On, Drawn: m.drawn(s, live, out), Swings: m.swings(out)}
	x.draws(&in, live)
	next, now, took := m.tree.Step(s.Feeds, in, h)
	turns := min(m.beginCapping(s, now, out), x.turns())
	turns = max(min(turns, x.supplies(m.supplyTurns(s, live, out, min(turns, took)))), soonest)
	if turns < took {
		next, now, took = m.tree.Step(s.Feeds, in, turns)
	}
	if took == 0 { // a breaker opens now, and what hangs on it is dark from here on
		m.turnFeeds(s.Feeds, next, began, out)
		m.powerEvents(s.Feeds, next, began, out)
		s.Feeds, out.Feeds = next, now
		return 0, nil
	}
	if took < h {
		h = took
		if bodies, err = m.runDevices(s, live, h, out); err == nil {
			err = x.begin(s, live, h, out)
		}
		if err != nil {
			return 0, err
		}
	}
	for i := range bodies {
		s.Devices[i].Inside = bodies[i]
	}
	m.pass(s, h)
	m.turnFeeds(s.Feeds, next, began, out)
	m.darken(s, began, out)
	m.stopChillers(s, live, began, out)
	m.powerEvents(s.Feeds, next, m.Seconds(*s), out)
	s.Feeds, out.Feeds = next, now
	m.settleSupplies(s, live, h, out)
	m.settleCapping(s, now, h, out)
	m.settleJobs(s, h)

	// What the rooms are told of the coolant, and the loops of doors and coils, is of before the step for both.
	rooms := make([]room.Input, len(m.rooms))
	for i := range m.rooms {
		rooms[i] = m.roomInput(s, i, live, out)
	}
	out.Rooms = make([]room.Output, len(m.rooms))
	if err := x.air(s, rooms, h, out); err != nil {
		return 0, err
	}
	for i := range m.rooms {
		s.Rooms[i].Air, out.Rooms[i] = m.rooms[i].model.StepOn(s.Rooms[i].Air, rooms[i], &m.air[i], h)
	}
	if err := x.end(s, out); err != nil {
		return 0, err
	}
	out.Loops = make([]loop.Output, len(m.loops))
	inputs := m.loopInputs(s, live, h, out)
	x.branches(inputs, h)
	for _, i := range m.coolest {
		l := &s.Loops[i]
		l.Coolant, out.Loops[i] = m.loops[i].model.Step(l.Coolant, inputs[i], h)
		l.Flows, l.Speed = out.Loops[i].Branches, out.Loops[i].Speed
		m.passOn(i, l, &out.Loops[i], inputs)
	}
	m.settleChillers(s, live, h, out)
	m.hand(s, out)
	m.settleProbes(s, h, out)
	m.mark(s, out)
	return h, nil
}

// pass moves a state on by some seconds of its grid.
func (m *Model) pass(s *State, h float64) {
	s.Into += h
	if m.step-s.Into < instant {
		s.Steps, s.Into = s.Steps+1, 0
	}
}

// runDevices works out what each device does in h seconds. It returns their insides after them, and changes no state.
func (m *Model) runDevices(s *State, live []bool, h float64, out *Output) ([]inside.State, error) {
	next := make([]inside.State, len(m.devices))
	out.Devices = make([]DeviceOutput, len(m.devices))
	insides := make([]inside.Output, len(m.devices))
	caps := m.capsOf(s)
	var use desk
	for i := range m.devices {
		d, state := &m.devices[i], &s.Devices[i]
		result := &out.Devices[i]
		result.Inlet, result.Sensor = state.Air.Temperature, state.Air.Sensor
		result.Live = d.live(state, live)
		job := m.jobOf(s, d)
		if d.kind.inside == nil {
			result.Out = d.told(state, live)
			if job != nil {
				result.Out, result.swing = job.swayed(result.Out, s.Jobs[d.job], h)
			}
			continue
		}
		var err error
		in := use.input(m, s, i, live, result.Live)
		if job != nil {
			in.Load = use.at(state, d, job.now(s.Jobs[d.job]))
			if job.byMean(h) {
				in.Load = use.at(state, d, job.high)
			}
		}
		if bounds := m.bounds(d, state, caps); len(bounds) > 0 {
			err = d.kind.held(state.Inside, &in, bounds)
		}
		if err == nil {
			if job != nil && job.byMean(h) {
				next[i], insides[i], result.swing, err = m.swung(d, state, job, in, &use, h)
			} else {
				next[i], insides[i], err = d.kind.run(state.Inside, in, h)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("plant: %s: %w", d.name, spoken(err, map[string][]string{"part": d.kind.parts}))
		}
		d.darken(&insides[i], live)
		result.Out, result.Inside = insides[i].Edge, &insides[i]
	}
	return next, nil
}

func (d *device) live(state *DeviceState, live []bool) bool {
	if d.kind.guarded || len(state.Failed) > 0 {
		for n := range d.kind.supplies {
			if d.gives(state, n, live) {
				return !state.Off
			}
		}
		return false
	}
	return !state.Off && slices.ContainsFunc(d.feeds, func(f int) bool { return live[f] })
}

// told is what a device outside does. Dark it draws nothing, though whoever works it out may not have seen that yet.
func (d *device) told(state *DeviceState, live []bool) edge.Out {
	out := *state.Told
	if !d.live(state, live) {
		out.Feeds = make([]float64, len(out.Feeds))
	}
	return out
}

// desk has the lists that one device after the other is told in.
type desk struct {
	supplies, fans []bool
	caps           []float64
	loads          []float64
	coolant        []edge.Coolant
}

func (k *desk) input(m *Model, s *State, i int, feedsLive []bool, live bool) inside.Input {
	d, state := &m.devices[i], &s.Devices[i]
	kind := d.kind
	on := kind.yes
	if !live {
		on = kind.no
	}
	k.coolant = m.coolant(s, d, k.coolant[:0])
	in := inside.Input{PartOn: on[:len(kind.parts)], MoverOn: on[:len(kind.fans)], SupplyOn: on[:len(kind.cordOf)],
		Load: state.Loads,
		Cap:  kind.noCap, Speed: state.Speeds, Edge: edge.In{Air: state.Air, Coolant: k.coolant}}
	// A rest takes a flow that a room tells as that of these speeds.
	in.Before = state.Inside.Speeds
	if (len(state.FansOut) > 0 || len(kind.fanIn) > 0) && live {
		k.fans = k.fans[:0]
		for n := range kind.fans {
			turns := len(state.FansOut) == 0 || !state.FansOut[n]
			if len(kind.fanIn) > 0 && kind.fanIn[n] != none {
				turns = turns && d.runs(state, kind.fanIn[n], feedsLive)
			}
			k.fans = append(k.fans, turns)
		}
		in.MoverOn = k.fans
	}
	if len(kind.cordOf) > 0 && live {
		k.supplies = k.supplies[:0]
		for n := range kind.cordOf {
			k.supplies = append(k.supplies, d.gives(state, n, feedsLive))
		}
		in.SupplyOn = k.supplies
	}
	if len(state.Caps) > 0 {
		k.caps = k.caps[:0]
		for _, watts := range state.Caps {
			if watts < 0 {
				watts = math.Inf(1)
			}
			k.caps = append(k.caps, watts)
		}
		in.Cap = k.caps
	}
	return in
}

// drawn sums what hangs on each feed directly.
func (m *Model) drawn(s *State, live []bool, out *Output) []float64 {
	drawn := make([]float64, len(m.feeds))
	add := func(feed int, watts float64) {
		if feed != none && live[feed] {
			drawn[feed] += watts
		}
	}
	for i := range m.devices {
		for cord, feed := range m.devices[i].feeds {
			add(feed, out.Devices[i].Out.Feeds[cord])
		}
	}
	for i := range m.rooms {
		h := &m.rooms[i]
		for n, u := range h.units {
			add(u.feed, m.fanWatts(s, i, n, live))
		}
		for n, r := range h.racks {
			if door := m.racks[r].door; door != nil {
				add(m.racks[r].feed, float64(door.Fans*cube(s.Rooms[i].Doors[n].Speed)))
			}
		}
	}
	for i := range m.loops {
		l := &m.loops[i]
		if len(l.feeds) == 0 || l.watts == 0 {
			continue
		}
		speed := cube(s.Loops[i].Speed) // of the last step, as the flow is settled after the feeds
		for _, n := range m.pumps(s, i, live) {
			add(l.feeds[n], float64(l.watts*speed))
		}
	}
	for i := range m.loops {
		l := &m.loops[i]
		if len(l.chillOn) == 0 || s.Loops[i].Chilled == 0 {
			continue
		}
		run, all := m.chillers(s, i, live), 0.0
		for _, n := range run {
			all += m.share(s, i, n)
		}
		for _, n := range run { // the heat is of the last step too
			share, of := m.share(s, i, n), all
			if all == 0 { // none had come up at all
				share, of = 1, float64(len(run))
			}
			add(l.chillOn[n], float64(s.Loops[i].Chilled/l.chills.COP*share)/of)
		}
	}
	return drawn
}

// fanSpeed returns how fast the fan of an air handler turns. One with a ramp still runs out without power.
func (m *Model) fanSpeed(s *State, i, n int, live []bool) float64 {
	u, set := m.rooms[i].units[n], s.Rooms[i].AirHandlers[n]
	switch {
	case m.rooms[i].spec.Units[n].Ramp > 0:
		return s.Rooms[i].Air.Speeds[n]
	case set.Off || !has(u.feed, live):
		return 0
	}
	return set.Speed
}

// fanWatts returns what that fan draws from its feed, if that has power: nothing while it is off, though it may run out.
func (m *Model) fanWatts(s *State, i, n int, live []bool) float64 {
	if s.Rooms[i].AirHandlers[n].Off {
		return 0
	}
	return float64(m.rooms[i].units[n].fan * cube(m.fanSpeed(s, i, n, live)))
}

// cube is how the draw of a fan or a pump goes with its speed.
func cube(speed float64) float64 { return float64(speed * float64(speed*speed)) }

// pumps returns those that run: the first of a loop that neither stand nor have a dead feed, up to as many as are wanted.
func (m *Model) pumps(s *State, i int, live []bool) (run []int) {
	l, state := &m.loops[i], &s.Loops[i]
	for n := 0; n < l.spec.Pumps && len(run) < state.Running; n++ {
		if !state.stands(n) && (len(l.feeds) == 0 || live[l.feeds[n]]) {
			run = append(run, n)
		}
	}
	return run
}

func (l *LoopState) stands(pump int) bool { return len(l.Out) > 0 && l.Out[pump] }

// has tells whether what hangs on a feed has power. What names none hangs on the mains.
func has(feed int, live []bool) bool { return feed == none || live[feed] }

func (m *Model) roomInput(s *State, i int, live []bool, out *Output) room.Input {
	h, state := &m.rooms[i], &s.Rooms[i]
	in := room.Input{Units: make([]room.UnitInput, len(h.units)), Opened: state.Opened,
		Machines: make([]room.MachineInput, len(h.machines)), Doors: make([]room.DoorInput, len(h.racks))}
	for n, u := range h.units {
		set := state.AirHandlers[n]
		in.Units[n] = room.UnitInput{On: !set.Off && has(u.feed, live), Speed: set.Speed, Set: set.Set,
			Water: m.water(s, u.water, set.Water)}
	}
	for n, d := range h.machines {
		told := &out.Devices[d].Out
		in.Machines[n] = room.MachineInput{In: true, Speed: told.Speed, Exhaust: told.Exhaust, Shed: told.Shed}
	}
	for _, d := range h.loose {
		in.Heat += out.Devices[d].Out.Exhaust + out.Devices[d].Out.Shed
	}
	for n, number := range h.racks {
		r := &m.racks[number]
		if r.door == nil {
			continue
		}
		set := state.Doors[n]
		in.Doors[n] = room.DoorInput{Open: set.Open, Speed: set.Speed, Water: m.water(s, r.water, r.water.fixed)}
		if !has(r.feed, live) {
			in.Doors[n].Speed = 0
		}
		if set.Shut {
			in.Doors[n].Water.Flow = 0
		}
	}
	return in
}

// loopInputs gathers what the branches of all loops did in this step.
func (m *Model) loopInputs(s *State, live []bool, h float64, out *Output) []loop.Input {
	all := make([]loop.Input, len(m.loops))
	for i := range m.loops {
		l, state := &m.loops[i], &s.Loops[i]
		n := len(l.spec.Branches)
		all[i] = loop.Input{Running: len(m.pumps(s, i, live)), Hold: l.hold, Held: float64(state.Held * l.unit), Set: state.Set,
			Passes: make([]float64, n), Heat: make([]float64, n), DewPoint: -273,
			Facility: m.water(s, l.water, state.Water)}
		if l.chills != nil {
			all[i].Chill = float64(m.chilling(s, i, live, h) * l.chills.Watts)
		}
		for r := range l.rooms {
			all[i].DewPoint = max(all[i].DewPoint, m.rooms[r].dewPoint)
		}
	}
	for i := range m.loops {
		if w := m.loops[i].water; w.loop != none {
			all[w.loop].Passes[w.at] = w.passes // and the heat comes once it is worked out, see passOn
		}
	}
	for i := range m.devices {
		for n, b := range m.devices[i].branches {
			branch := out.Devices[i].Out.Coolant[n]
			all[b.loop].Passes[b.at], all[b.loop].Heat[b.at] = branch.Passes, branch.Heat
		}
	}
	for i := range m.rooms {
		h := &m.rooms[i]
		for n, u := range h.units {
			if u.water.loop != none {
				all[u.water.loop].Passes[u.water.at], all[u.water.loop].Heat[u.water.at] = u.water.passes,
					out.Rooms[i].Units[n].Heat
			}
		}
		for n, number := range h.racks {
			w := m.racks[number].water
			if w.loop == none {
				continue
			}
			all[w.loop].Heat[w.at] = out.Rooms[i].Racks[n].Heat
			if !s.Rooms[i].Doors[n].Shut {
				all[w.loop].Passes[w.at] = w.passes
			}
		}
	}
	return all
}

// passOn gives the heat that a loop got rid of to the loop that cools it, which is worked out later.
func (m *Model) passOn(i int, l *LoopState, out *loop.Output, inputs []loop.Input) {
	if w := m.loops[i].water; w.loop != none {
		inputs[w.loop].Heat[w.at] = out.Heat
	}
	if m.loops[i].chills != nil {
		l.Chilled = out.Heat
	}
}

// hand gives the devices in rooms the air of the next step.
func (m *Model) hand(s *State, out *Output) {
	for i := range m.rooms {
		h := &m.rooms[i]
		for n, d := range h.machines {
			s.Devices[d].Air = out.Rooms[i].Machines[n].Air
			out.Devices[d].Inlet, out.Devices[d].Sensor = out.Rooms[i].Machines[n].Inlet, s.Devices[d].Air.Sensor
		}
		around := edge.Air{Temperature: out.Rooms[i].Room, Sensor: out.Rooms[i].Room}
		for _, d := range h.loose {
			s.Devices[d].Air, out.Devices[d].Inlet, out.Devices[d].Sensor = around, around.Temperature, around.Sensor
		}
	}
}

// turnFeeds notes which UPSes and switches turn, and which generators start or stop, which they do as a step begins.
func (m *Model) turnFeeds(was, now feeds.State, began float64, out *Output) {
	for i := range now.UPS {
		if now.UPS[i].OnBattery != was.UPS[i].OnBattery {
			out.note(began, map[bool]What{true: UPSOnBattery, false: UPSOnMains}[now.UPS[i].OnBattery], m.feeds[i].name)
		}
	}
	for i := range now.Switches {
		if other := now.Switches[i].Other; other != was.Switches[i].Other {
			out.note(began, map[bool]What{true: TransferOther, false: TransferBack}[other], m.feeds[i].name)
		}
		if g := m.feeds[i].standby; g != nil && was.Starts[i] != now.Starts[i] {
			switch g.Starts {
			case was.Starts[i]:
				out.note(began, GeneratorStarts, m.feeds[i].name)
			case now.Starts[i]:
				out.note(began, GeneratorStops, m.feeds[i].name)
			}
		}
	}
}

// darken notes which devices are dark or live, as they are from the beginning of a step.
func (m *Model) darken(s *State, began float64, out *Output) {
	for i := range m.devices {
		if dark := !out.Devices[i].Live; dark != s.Devices[i].Marks.Dark {
			s.Devices[i].Marks.Dark = dark
			out.note(began, map[bool]What{true: DeviceDark, false: DeviceLive}[dark], m.devices[i].name)
		}
	}
}

// powerEvents notes what happened to breakers and UPSes at the end of a step of the feeds.
func (m *Model) powerEvents(was, now feeds.State, ended float64, out *Output) {
	for i := range now.Breakers {
		if now.Breakers[i].Open && !was.Breakers[i].Open {
			out.note(ended, BreakerOpened, m.feeds[i].name)
		}
	}
	for i := range now.Starts {
		if now.Starts[i] == 0 && was.Starts[i] > 0 {
			out.note(ended, GeneratorRuns, m.feeds[i].name)
		}
	}
	for i := range now.UPS {
		if now.UPS[i].Used >= 1 && was.UPS[i].Used < 1 {
			out.note(ended, UPSEmpty, m.feeds[i].name)
		}
		if now.UPS[i].Limit.Off && !was.UPS[i].Limit.Off {
			out.note(ended, UPSOff, m.feeds[i].name)
		}
	}
}

// mark notes what of the air, the parts and the loops is now so and was not, or the other way round.
func (m *Model) mark(s *State, out *Output) {
	at := m.Seconds(*s)
	turn := func(was *bool, now bool, begins, ends What, of ...string) {
		if *was == now {
			return
		}
		*was = now
		if what := map[bool]What{true: begins, false: ends}[now]; what != "" {
			out.note(at, what, strings.Join(of, "/"))
		}
	}
	for i := range m.rooms {
		turn(&s.Rooms[i].OutOfRange, out.Rooms[i].OutOfRange, RoomOutOfRange, RoomInRange, m.rooms[i].name)
	}
	for i := range m.devices {
		d, state, result := &m.devices[i], &s.Devices[i], &out.Devices[i]
		turn(&state.Marks.Inlet, result.Inlet > d.kind.inlet, InletOver, InletUnder, d.name)
		if result.Inside == nil {
			continue
		}
		turn(&state.Marks.Strange, result.Inside.OutOfRange, OutOfRange, "", d.name)
		own := false // the list of the marks, as the state before has the same
		for n, limit := range d.kind.limits {
			over := result.Inside.Parts[n].Temperature > limit
			if over == (len(state.Marks.Parts) > 0 && state.Marks.Parts[n]) {
				continue
			}
			if !own {
				own = true
				state.Marks.Parts = append(make([]bool, 0, len(d.kind.limits)), state.Marks.Parts...)
				state.Marks.Parts = state.Marks.Parts[:len(d.kind.limits)]
			}
			turn(&state.Marks.Parts[n], over, PartOver, PartUnder, d.name, d.kind.parts[n])
		}
		if own && !slices.Contains(state.Marks.Parts, true) {
			state.Marks.Parts = nil
		}
	}
	for i := range out.Loops { // a pod has none
		turn(&s.Loops[i].Wet, out.Loops[i].Wet, LoopWet, LoopDry, m.loops[i].name)
	}
	m.burst(s, out)
}

// burst opens each closed aisle that is under more pressure than its containment holds, and says whether it opened one.
func (m *Model) burst(s *State, out *Output) (did bool) {
	for i := range m.rooms {
		h, state := &m.rooms[i], &s.Rooms[i]
		for a, holds := range h.holds {
			if holds == 0 || state.Opened[a] {
				continue
			}
			pressure := againstRoom(out.Rooms[i].Aisles[a].Push, h.spec.Aisles[a].Hot)
			if math.Abs(pressure) > holds {
				state.Opened[a], state.Gave[a], did = true, pressure, true
				out.Events = append(out.Events,
					Event{At: m.Seconds(*s), What: AisleBurst, Of: h.name + "/" + h.aisles[a].name, Pressure: pressure})
			}
		}
	}
	return did
}

// gaveWay puts into a state what an event AisleBurst of this plant tells.
func (m *Model) gaveWay(s *State, e Event) {
	r, name, err := m.inRoom(e.Of)
	if err != nil {
		return
	}
	if a, err := m.rooms[r].byAisle.find("aisle", name); err == nil {
		s.Rooms[r].Opened[a], s.Rooms[r].Gave[a] = true, e.Pressure
	}
}

// Holds says whether a containment of the plant can give way.
func (m *Model) Holds() bool {
	return slices.ContainsFunc(m.rooms, func(h hall) bool {
		return slices.ContainsFunc(h.holds, func(holds float64) bool { return holds > 0 })
	})
}

// Rest returns the plant as it is after a long time with what is switched and set as in a state, and what goes on then. No time
// passes in it. A breaker that is open stays so, and one that has more to carry than its rating is as warm as one that carries
// that, so a step from there will open it. An aisle under more pressure at rest than it holds is open, and the rest is that
// with it open. There may be no rest, as where heat goes into a room and nothing takes it out.
func (m *Model) Rest(s State, told Told) (State, Output, error) {
	next, out, _, err := m.rest(s, told)
	return next, out, err
}

// rest is Rest, and also counts the rounds.
func (m *Model) rest(s State, told Told) (State, Output, int, error) {
	next, err := m.take(s, told)
	if err != nil {
		return State{}, Output{}, 0, err
	}
	for i := range next.Capping {
		next.Capping[i].Loop = capping.State{}
	}
	next.Feeds, _ = m.tree.Rest(next.Feeds, feeds.Input{On: next.On, Drawn: make([]float64, len(m.feeds))})
	live := m.tree.Live(next.Feeds, next.On)
	m.restSupplies(&next, live, nil)
	out := Output{of: m.digest}
	m.settleChillers(&next, live, math.Inf(1), &out)
	for round := 1; round <= 1000; round++ {
		moved, err := m.settle(&next, live, &out)
		if err != nil {
			return State{}, Output{}, 0, err
		}
		if moved < 1e-7 {
			if m.burst(&next, &out) {
				continue // the rest is that with the aisle open
			}
			next.Feeds, out.Feeds = m.tree.Rest(next.Feeds, feeds.Input{On: next.On, Drawn: m.drawn(&next, live, &out),
				Swings: m.swings(&out)})
			m.restSupplies(&next, live, &out)
			m.restCapping(&next, out.Feeds, &out)
			m.darken(&next, m.Seconds(next), &out)
			m.stopChillers(&next, live, m.Seconds(next), &out)
			m.settleProbes(&next, math.Inf(1), &out)
			m.mark(&next, &out)
			return next, out, round, nil
		}
	}
	return State{}, Output{}, 0, fmt.Errorf("%w: what goes on in it keeps changing", ErrNoRest)
}

// ErrNoRest says that a plant never comes to rest.
var ErrNoRest = errors.New("plant: it comes to no rest")

// settle takes all to its rest by what the others gave it last, and returns by how much that has moved any of it, in K or in
// parts of a flow.
func (m *Model) settle(s *State, live []bool, out *Output) (moved float64, err error) {
	bodies, err := m.runDevices(s, live, math.Inf(1), out)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrNoRest, err)
	}
	before := make([]edge.Air, len(m.devices))
	for i := range bodies {
		for n, speed := range s.Devices[i].Inside.Speeds {
			if n < len(bodies[i].Speeds) {
				moved = max(moved, math.Abs(bodies[i].Speeds[n]-speed))
			}
		}
		s.Devices[i].Inside, before[i] = bodies[i], s.Devices[i].Air
	}
	rooms := make([]room.Input, len(m.rooms))
	for i := range m.rooms {
		rooms[i] = m.roomInput(s, i, live, out)
	}
	out.Rooms, out.Loops = make([]room.Output, len(m.rooms)), make([]loop.Output, len(m.loops))
	warms := "" // a room or a loop that nothing cools
	for i := range m.rooms {
		was := s.Rooms[i].Air
		var rests bool
		if s.Rooms[i].Air, out.Rooms[i], rests = m.rooms[i].model.Rest(was, rooms[i]); !rests {
			s.Rooms[i].Air, out.Rooms[i] = m.rooms[i].model.Step(was, rooms[i], 1)
			warms = "room " + m.rooms[i].name
		}
	}
	flows := false // of a loop have changed
	inputs := m.loopInputs(s, live, math.Inf(1), out)
	for _, i := range m.coolest {
		l, was := &s.Loops[i], s.Loops[i]
		var rests bool
		if l.Coolant, out.Loops[i], rests = m.loops[i].model.Rest(was.Coolant, inputs[i]); !rests {
			if m.loops[i].water.loop == none {
				return 0, fmt.Errorf("%w: more heat goes into the loop %s than is taken out", ErrNoRest, m.loops[i].name)
			}
			l.Coolant, out.Loops[i] = m.loops[i].model.Step(was.Coolant, inputs[i], 1)
			warms = "loop " + m.loops[i].name
		}
		l.Flows, l.Speed = out.Loops[i].Branches, out.Loops[i].Speed
		m.passOn(i, l, &out.Loops[i], inputs)
		moved = max(moved, math.Abs(l.Coolant.Supply-was.Coolant.Supply))
		for n, flow := range l.Flows {
			if flow != was.Flows[n] {
				flows = true
				moved = max(moved, math.Abs(flow-was.Flows[n])/max(math.Abs(flow), math.Abs(was.Flows[n])))
			}
		}
	}
	if warms != "" && !flows { // a loop may cool it, whose flows are not known at first
		return 0, fmt.Errorf("%w: heat goes into the %s, and nothing takes it out", ErrNoRest, warms)
	}
	m.hand(s, out)
	for i := range before {
		now := s.Devices[i].Air
		moved = max(moved, math.Abs(now.Temperature-before[i].Temperature))
		if now.Flow != before[i].Flow {
			moved = max(moved, math.Abs(now.Flow-before[i].Flow)/max(math.Abs(now.Flow), math.Abs(before[i].Flow)))
		}
	}
	return moved, nil
}
