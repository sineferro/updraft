// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
)

// State is all that a device remembers. It goes to JSON and back with the same bits.
type State struct {
	Parts    []float64 `json:"parts"`              // C, of the body of each
	Supplies []float64 `json:"supplies,omitempty"` // the same
	// Dies are those of the die of each part, if any part has one of its own. Of the others they are that of the body.
	Dies []float64 `json:"dies,omitempty"`
	// Speeds are those of the movers that have curves, in their order.
	Speeds []float64 `json:"speeds,omitempty"`
}

// Output is what a device did in a step. Watts, flows and the temperatures of what passes are means over it, and those of parts
// and supplies are at its end.
type Output struct {
	Power           Power
	Parts, Supplies []Warmth
	Air, Coolant    []Passing // by stream
	Edge            edge.Out
	// Speeds has that of each mover in the step if any has curves, and is nil if none has.
	Speeds []float64 `json:",omitempty"`
	// OutOfRange says that something is too warm or too cold for the equations: air or coolant outside of -40 to 100 C, or a body
	// above 150 C.
	OutOfRange bool
}

// Warmth is how warm a part or a supply is, in C.
type Warmth struct {
	Temperature float64 // of its sensor
	Inlet       float64 // of what comes to it
}

// Passing is what passes in a stream.
type Passing struct {
	Flow   float64 // m3/s, below 0 backwards
	Outlet float64 // C, where it leaves
}

// Start returns a device whose bodies are all at one temperature, and whose movers that have curves stand.
func (m *Model) Start(temperature float64) State { return m.state(m.filled(temperature)) }

// temperatures is how many a device has: one for each body, and then one for each part if any has a die.
func (m *Model) temperatures() int {
	if m.dies {
		return len(m.bodies) + len(m.spec.Parts)
	}
	return len(m.bodies)
}

// filled returns all that a state holds: the temperatures, all the same, and then the speeds, all 0.
func (m *Model) filled(temperature float64) []float64 {
	n := m.temperatures()
	all := make([]float64, n+len(m.curved))
	for i := range all[:n] {
		all[i] = temperature
	}
	return all
}

func (m *Model) state(all []float64) State {
	n, b, t := len(m.spec.Parts), len(m.bodies), m.temperatures()
	state := State{Parts: all[:n:n], Supplies: all[n:b:b]}
	if m.dies {
		state.Dies = all[b:t:t]
	}
	if len(m.curved) > 0 {
		state.Speeds = all[t:]
	}
	return state
}

// Step returns what becomes of a device in some seconds, more than 0, in which its input holds. It changes nothing that it was
// given, and refuses an input or a state that lacks a number for something, or has one that makes no sense. For each body it is
// exact at any length, while what comes to the body has the same temperature. In a stage behind others that is the mean of the
// step, so there the error falls with the length of the step.
func (m *Model) Step(state State, in Input, seconds float64) (State, Output, error) {
	if err := m.check(in); err != nil {
		return State{}, Output{}, err
	}
	if len(state.Parts) != len(m.spec.Parts) || len(state.Supplies) != len(m.spec.Supplies) ||
		len(state.Dies) != m.temperatures()-len(m.bodies) || len(state.Speeds) != len(m.curved) {
		return State{}, Output{}, errors.New("inside: the state is that of another device")
	}
	if !(seconds >= shortest && seconds <= longest) {
		return State{}, Output{}, errors.New("inside: a step has 1e-9 to 1e9 seconds")
	}
	all := make([]float64, 0, m.temperatures()+len(m.curved))
	all = append(append(append(all, state.Parts...), state.Supplies...), state.Dies...)
	for _, speed := range state.Speeds {
		if !part(speed) {
			return State{}, Output{}, errors.New("inside: a speed of the state is from 0 to 1")
		}
	}
	for _, at := range all {
		if !(math.Abs(at) < math.Inf(1)) {
			return State{}, Output{}, errors.New("inside: a temperature of the state is no number")
		}
	}
	all = append(all, state.Speeds...)
	out := m.advance(all, in, seconds)
	return m.state(all), out, nil
}

const shortest, longest = 1e-9, 1e9 // s

// check refuses an input that does not fit the device.
func (m *Model) check(in Input) error {
	parts, movers, circuits := len(m.spec.Parts), len(m.spec.Movers), len(m.coolant)
	switch {
	case len(in.PartOn) != parts || len(in.Load) != parts || len(in.Cap) != parts || in.Ready != nil && len(in.Ready) != parts ||
		in.Foul != nil && len(in.Foul) != parts:
		return errors.New("inside: PartOn, Load and Cap have a number for each part, and Ready and Foul too or none")
	case len(in.MoverOn) != movers || len(in.Speed) != movers:
		return errors.New("inside: MoverOn and Speed have a number for each mover")
	case in.Before != nil && (len(in.Before) != len(m.curved) || slices.ContainsFunc(in.Before, noSpeed)):
		return errors.New("inside: Before has a speed from 0 to 1 for each mover with curves, or is nil")
	case len(in.SupplyOn) != len(m.spec.Supplies):
		return errors.New("inside: SupplyOn has one for each supply")
	case len(in.Edge.Coolant) != circuits || in.Open != nil && len(in.Open) != circuits:
		return errors.New("inside: Edge.Coolant has one for each circuit, and Open too or none")
	case !passable(in.Edge.Air.Temperature, in.Edge.Air.Stream):
		return errors.New("inside: the air has a temperature from -273.15 to 1000 C, and a flow of at most 1e6 m3/s")
	}
	for i := range parts {
		switch {
		case !(in.Load[i] >= 0 && in.Load[i] <= 1e9):
			return fmt.Errorf("inside: the load of part %d is a number of 0 or more", i)
		case !(in.Cap[i] >= 0):
			return fmt.Errorf("inside: the cap of part %d is a number of 0 or more, or +Inf", i)
		case in.Foul != nil && !(in.Foul[i] >= 1 && in.Foul[i] <= 1e6):
			return fmt.Errorf("inside: part %d is clean at 1, and fouler above it", i)
		}
	}
	for i, speed := range in.Speed {
		if !part(speed) && !(speed == ByCurve && len(m.spec.Movers[i].Curves) > 0) {
			return fmt.Errorf("inside: the speed of mover %d is from 0 to 1, or ByCurve if it has curves", i)
		}
	}
	for i, coolant := range in.Edge.Coolant {
		if !passable(coolant.Temperature, coolant.Stream) || in.Open != nil && !part(in.Open[i]) {
			return fmt.Errorf("inside: circuit %d is open from 0 to 1, has a temperature from -273.15 to 1000 C, and a flow", i)
		}
	}
	return nil
}

func noSpeed(s float64) bool { return !part(s) }

func passable(temperature float64, s edge.Stream) bool {
	return temperature >= -273.15 && temperature <= 1000 && (!s.Told || math.Abs(s.Flow) <= 1e6)
}

// Rest returns a device as it is after a long time with the same input, with each mover that is left to its curves at the speed
// that they want there. It has none if a part is given heat that nothing takes. Leakage that grows faster than the heat that
// leaves a part ends in a body far above 150 C, and in OutOfRange.
func (m *Model) Rest(in Input) (State, Output, error) {
	state, out, _, err := m.rest(in)
	return state, out, err
}

// rest is Rest, and also counts how often the search for speeds has taken the device to rest.
func (m *Model) rest(in Input) (State, Output, int, error) {
	if err := m.check(in); err != nil {
		return State{}, Output{}, 0, err
	}
	all := m.filled(in.Edge.Air.Temperature)
	before := make([]float64, len(all))
	search, speed := resting{m: m, in: in}, 1.0
	if len(m.curved) > 0 {
		search.trial = make([]float64, len(all))
		if in.Before != nil {
			if k := slices.Index(m.warmed, true); k >= 0 {
				speed = in.Before[k]
			}
			if in.Edge.Air.Told {
				search.free = m.freeAir(in, in.Before)
			}
		}
	}
	// Only leakage, and by it the losses of the supplies, depends on temperatures, so without it the second round finds the
	// first.
	for range 1000 {
		copy(before, all)
		var out Output
		if len(m.curved) > 0 {
			out, speed = search.settle(all, speed)
		} else {
			out = m.advance(all, in, math.Inf(1))
		}
		most := 0.0
		for i, now := range all {
			if math.IsNaN(now) {
				return State{}, Output{}, 0, errors.New("inside: a part is given heat, and nothing takes it")
			}
			most = max(most, math.Abs(now-before[i]))
		}
		// A search costs too much to run again where nothing can have changed.
		if most <= 1e-10 || len(m.curved) > 0 && len(m.leaking) == 0 {
			return m.state(all), out, search.evaluations, nil
		}
	}
	return State{}, Output{}, 0, errors.New("inside: the device comes to no rest")
}

// advance takes a state through a step, and an endless one to its rest, at the speeds that are in it.
func (m *Model) advance(all []float64, in Input, seconds float64) Output {
	t := m.temperatures()
	bodies, dies, curved := all[:len(m.bodies)], all[len(m.bodies):t], all[t:]
	parts, streams := len(m.spec.Parts), len(m.air)
	around := in.Edge.Air.Temperature
	var small [64]float64
	numbers := small[:]
	if need := len(bodies) + parts + 2*streams; need > len(small) {
		numbers = make([]float64, need)
	}
	watts, numbers := numbers[:len(bodies)], numbers[len(bodies):]
	sensors, numbers := numbers[:parts], numbers[parts:]
	speeds, flows := numbers[:streams], numbers[streams:2*streams]

	warmth := make([]Warmth, len(bodies))
	for _, i := range m.leaking {
		p := m.part(&in, i)
		if p.split() && seconds < math.Inf(1) {
			sensors[i] = min(dies[i], hottest)
			continue
		}
		within := p.Body.Within
		if in.Foul != nil {
			within = float64(within * in.Foul[i])
		}
		sensors[i] = p.leaking(in.Load[i], in.Cap[i], bodies[i], within)
	}
	if len(m.curved) > 0 {
		if seconds < math.Inf(1) {
			m.follow(&in, bodies, dies, sensors, curved, seconds)
		}
		in.Speed = m.turned(in.Speed, curved)
	}
	out := Output{Power: m.power(in, sensors), Parts: warmth[:parts:parts], Supplies: warmth[parts:]}
	for i, p := range out.Power.Parts {
		watts[i] = p.Watts
	}
	for i, supply := range out.Power.Supplies {
		watts[parts+i] = supply.Drawn - supply.Given
	}
	passing := make([]Passing, streams+len(m.coolant))
	out.Air, out.Coolant = passing[:streams:streams], passing[streams:]
	if len(m.curved) > 0 {
		out.Speeds = slices.Clone(in.Speed)
		for i, on := range in.MoverOn {
			if !on {
				out.Speeds[i] = 0
			}
		}
	}
	out.Edge.Feeds = out.Power.Feeds
	if free := m.airflows(&in, speeds, flows); m.full > 0 {
		out.Edge.Speed = free / m.full
	}

	w := walk{m: m, in: &in, seconds: seconds, around: around, bodies: bodies, dies: dies, watts: watts, movers: out.Power.Movers,
		warmth: warmth}
	for i := range m.air {
		var heat float64
		heat, out.Air[i] = w.pass(&m.air[i], flows[i], speeds[i], around)
		out.Edge.Exhaust += heat
	}
	if len(m.coolant) > 0 {
		out.Edge.Coolant = make([]edge.Branch, len(m.coolant))
	}
	for i := range m.coolant {
		s, open := &m.coolant[i], 1.0
		if in.Open != nil {
			open = in.Open[i]
		}
		given := in.Edge.Coolant[i]
		speed, count := turning(&in, s.movers)
		flow := given.Flow / s.Full
		if !given.Told {
			flow = s.free(speed, count, len(s.movers), open)
		}
		out.Edge.Coolant[i].Passes = float64(s.Passes * open)
		out.Edge.Coolant[i].Heat, out.Coolant[i] = w.pass(s, flow, speed, given.Temperature)
	}
	for _, i := range m.loose {
		w.body(i, 0, 0, around)
	}
	for _, i := range m.looseMovers {
		w.shed += w.movers[i]
	}
	out.Edge.Shed = w.shed
	out.OutOfRange = w.strange
	return out
}

// walk goes along the streams of a device and takes each body through the step.
type walk struct {
	m                     *Model
	in                    *Input
	seconds, around       float64
	bodies, watts, movers []float64
	dies                  []float64 // of each part, if any has a die
	warmth                []Warmth
	shed                  float64 // W into the air around
	strange               bool

	// The last body, as many are alike.
	last                   Body
	lastPasses, lastStream float64
	lastWithin, lastDie    float64
	cooling                cooling
	pair                   pair
}

// body takes one body through the step, in a stream of a capacity in W/K, to which it would pass some W/K. It returns the watts
// that go into the stream.
func (w *walk) body(i int, passes, capacity, inlet float64) float64 {
	b := &w.m.bodies[i]
	w.warmth[i].Inlet = inlet
	if b.Stores == 0 {
		w.bodies[i], w.warmth[i].Temperature = w.around, w.around
		w.mirror(i)
		w.shed += w.watts[i]
		return 0
	}
	within, die := b.Within, 0.0
	if i < len(w.m.spec.Parts) {
		if p := &w.m.spec.Parts[i]; p.split() {
			die = p.Die
		}
		if w.in.Foul != nil {
			foul := w.in.Foul[i]
			passes /= foul
			within = float64(within * foul)
		}
	}
	split := die > 0
	if b.Stores != w.last.Stores || b.ToAir != w.last.ToAir || die != w.lastDie || within != w.lastWithin ||
		passes != w.lastPasses || capacity != w.lastStream {
		w.last, w.lastDie, w.lastWithin, w.lastPasses, w.lastStream = *b, die, within, passes, capacity
		w.cooling = b.cooling(grip(passes, capacity), w.seconds)
		switch {
		case split && w.seconds < math.Inf(1):
			w.pair = twoBodies(die, b.Stores, within, w.cooling.grip+b.ToAir, w.seconds)
		case split:
			w.pair = pair{die: die, sink: b.Stores}
		}
	}
	if split {
		die, to, intoStream, intoAir := w.cooling.pairStep(&w.pair, within, w.dies[i], w.bodies[i], w.watts[i], inlet, w.around)
		w.dies[i], w.bodies[i], w.warmth[i].Temperature = die, to, die
		w.shed += intoAir
		w.strange = w.strange || max(die, to) > hottest
		return intoStream
	}
	to, intoStream, intoAir := w.cooling.step(w.bodies[i], w.watts[i], inlet, w.around)
	w.bodies[i] = to
	w.warmth[i].Temperature = to + float64(within*w.watts[i])
	w.mirror(i)
	w.shed += intoAir
	w.strange = w.strange || to > hottest
	return intoStream
}

// mirror keeps the die of a part that is one body with its sink.
func (w *walk) mirror(i int) {
	if i < len(w.dies) {
		w.dies[i] = w.bodies[i]
	}
}

// pass lets a stream pass its stages with a flow, as a part of its full one, that comes in at a temperature. Speed is the mean of
// its movers that turn. It returns the watts that leave with the stream.
func (w *walk) pass(s *stream, flow, speed, inlet float64) (heat float64, out Passing) {
	size := math.Abs(flow)
	capacity := float64(s.capacity * size)
	if capacity < least {
		for _, st := range s.stages {
			for _, i := range st.movers {
				w.shed += w.movers[i]
			}
			for _, p := range st.places {
				w.body(p.Index, 0, 0, inlet)
			}
		}
		return 0, Passing{Outlet: inlet}
	}
	allPass := s.byFlow(size)
	even := s.even(w.in)
	// What has passed the bodies of the last stage, a share of the stream, and what has passed beside them.
	past, beside, share := inlet, inlet, 1.0
	for n := range s.stages {
		st := &s.stages[n]
		if flow < 0 {
			st = &s.stages[len(s.stages)-1-n]
		}
		if len(st.movers) > 0 {
			watts := 0.0
			for _, i := range st.movers {
				watts += w.movers[i]
			}
			heat += watts
			past += watts / capacity
			beside += watts / capacity
		}
		if len(st.places) == 0 {
			continue
		}
		now := 1.0
		if !st.whole || !even {
			now = 0
			for i := range st.places {
				p := &st.places[i]
				now += float64(p.Share * s.lane(w.in, p.Behind, speed, even))
			}
			now = min(now, 1)
		}
		past, beside = regroup(past, beside, share, now)
		share = now
		gained := 0.0
		for i := range st.places {
			p := &st.places[i]
			lane, passes := s.lane(w.in, p.Behind, speed, even), allPass
			if lane != 1 {
				passes = s.byFlow(float64(size * lane))
			}
			gained += w.body(p.Index, float64(w.m.bodies[p.Index].Passes*passes), float64(capacity*float64(p.Share*lane)), past)
		}
		heat += gained
		if share > 0 {
			past += gained / float64(capacity*share)
		}
		apart := float64(st.mixes * (beside - past))
		past, beside = past+float64((1-share)*apart), beside-float64(share*apart)
	}
	outlet := float64(share*past) + float64((1-share)*beside)
	w.strange = w.strange || !(min(inlet, outlet) >= -40 && max(inlet, outlet) <= 100)
	return heat, Passing{Flow: float64(flow * s.Full), Outlet: outlet}
}

// regroup returns the temperatures of what comes to the bodies of a stage and of what passes beside them, if those take another
// share of the stream than the bodies before.
func regroup(past, beside, before, now float64) (newPast, newBeside float64) {
	switch {
	case now > before:
		return (float64(before*past) + float64((now-before)*beside)) / now, beside
	case now < before: // so now is less than 1
		return past, (float64((1-before)*beside) + float64((before-now)*past)) / (1 - now)
	}
	return past, beside
}
