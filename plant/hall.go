// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/loop"
	"github.com/sineferro/updraft/room"
)

// Within a step a hall and its pods tell each other what follows, in three rounds. Lists go by the order that Split gives both.

// Begin is what a hall says first: what a pod gets in this step. One that follows another with no End between them is in its
// place, as where a breaker opens and the step is to be shorter.
type Begin struct {
	Seconds float64 `json:"seconds"`
	// Where the step begins: see State.
	Steps   int64          `json:"steps"`
	Into    float64        `json:"into"`
	Live    []bool         `json:"live"`           // by feed
	Coolant []edge.Coolant `json:"coolant"`        // by place on a loop
	Caps    []float64      `json:"caps,omitempty"` // W, by device that a program of the hall caps, -1 for none
	Told    Told           `json:"told,omitempty"` // of its devices outside
	Acts    []Act          `json:"acts,omitempty"` // done to what is in it since its last step
}

// Report is what a pod does in a step.
type Report struct {
	Drawn  []float64   `json:"drawn"`            // W, by feed
	Swings [][]float64 `json:"swings,omitempty"` // W, by job and by feed
	Turns  float64     `json:"turns"`            // s until one of its programs does something, -1 for never
	Goes   float64     `json:"goes"`             // s until supplies go off, come on or run empty, -1 for never
	Capped []float64   `json:"capped,omitempty"` // W, by device that a program of the hall caps
	Makes  float64     `json:"makes"`            // W of heat that comes up in the pod
	Air    Air         `json:"air"`

	after *Air // as the step left it
}

// Air is the part of a report that hangs on the reply of the hall.
type Air struct {
	Port       *room.Port    `json:"port,omitempty"` // nil for a pod that has its room
	OutOfRange bool          `json:"outOfRange,omitempty"`
	Branches   []edge.Branch `json:"branches"` // by place on a loop
	// J that the hall has not had yet, or has had too much, beside all of the above: of the air, and by place on a loop. It is
	// had once, in the step that the report is of.
	Owed float64   `json:"owed,omitempty"`
	Late []float64 `json:"late,omitempty"`
}

// Done is what came of a step that has ended.
type Done struct {
	Air     Air            `json:"air"` // as it was at last. What is owed now is for the next report
	Events  []Event        `json:"events,omitempty"`
	Outside []edge.Air     `json:"outside,omitempty"` // that its devices outside get, by their order
	Capping []CappingState `json:"capping,omitempty"` // of its own programs, if it has devices outside
}

// Far is how a hall reaches its pods. Each call goes to all at once. What a pod answers is at its place, and nil if it is lost:
// the hall then goes on with what it said last, and does not ask it again in this step.
type Far interface {
	Begin([]*Begin) ([]*Report, error)
	Reply([]*room.Reply) ([]*Air, error)
	End([]*room.Reply) ([]*Done, error)
	// Lose is for a pod whose answer is not that of this pod. The hall goes on as if there had been none.
	Lose(pod int)
}

// Hall steps the hall of a split plant, and has its pods step with it. It is for one at a time.
type Hall struct {
	sp  *Split
	far Far
	knows
}

// knows is what a hall knows of its pods, each list by pod. What is in the lists is replaced and not changed.
type knows struct {
	from []PodPart // what each goes on from until it has answered
	last []Report
	has  []bool      // a last one
	did  []Output    // of the last step that was collected
	told []Told      // that it has not taken in yet
	acts [][]Act     // the same
	paid []instantOf // at which a step began that has what a pod owed, though the pod may not know
	had  []bool      // the hall has had what a pod owed when it was collected last
}

type instantOf struct {
	steps int64
	into  float64
	is    bool
}

// Hall returns the hall of a plant whose pods are reached by far. It has to Start first.
func (sp *Split) Hall(far Far) *Hall { return &Hall{sp: sp, far: far} }

// Start has the plant go on from a state and the output that came with it. It returns what each pod has to become, by their
// order. A pod that does not is worked out from that as long as it is lost.
func (h *Hall) Start(s State, out Output) ([]PodPart, error) {
	parts, err := h.sp.Cut(s, out)
	if err != nil {
		return nil, err
	}
	n := len(parts)
	h.knows = knows{from: parts, last: make([]Report, n), has: make([]bool, n), did: make([]Output, n), told: make([]Told, n),
		acts: make([][]Act, n), paid: make([]instantOf, n),
		had: make([]bool, n)}
	for i := range parts {
		h.did[i] = parts[i].Output
	}
	return parts, nil
}

// Keep returns what takes back all that the hall learns of its pods from now on, for a step that comes to nothing.
func (h *Hall) Keep() (undo func()) {
	was := h.knows
	h.last, h.has, h.did = slices.Clone(h.last), slices.Clone(h.has), slices.Clone(h.did)
	h.told, h.acts, h.paid = slices.Clone(h.told), slices.Clone(h.acts), slices.Clone(h.paid)
	h.had = slices.Clone(h.had)
	return func() { h.knows = was }
}

// Tell has pods hear in their next step of acts that Act has done to the state of the plant. The state of the pods need not be
// collected for that, unless what an act does hangs on it, as that of SupplyReset.
func (h *Hall) Tell(acts ...Act) {
	for n, now := range h.sp.within(acts) {
		if len(now) == 0 {
			continue
		}
		type deed struct {
			do Verb
			of string
		}
		again := map[deed]bool{}
		for _, a := range now {
			again[deed{a.Do, a.Of}] = true
		}
		// One that is done again is as if it had not been done before.
		before := slices.DeleteFunc(slices.Clone(h.acts[n]), func(a Act) bool { return again[deed{a.Do, a.Of}] })
		h.acts[n] = append(before, now...)
	}
}

// Back returns what a pod that was away is to become: what it has itself, or for nil what the hall knows of it, with all that it
// missed. s is the state of the plant that the hall has.
func (h *Hall) Back(n int, own *PodPart, s State, out Output) (PodPart, error) {
	sp := h.sp
	if own == nil {
		all, err := sp.Cut(s, out)
		if err != nil {
			return PodPart{}, err
		}
		all[n].Output = h.did[n]
		if h.had[n] { // it was paid since the pod was collected
			all[n].Keeps.Owed, all[n].Keeps.Late = 0, make([]float64, len(sp.pods[n].taps))
		}
		return all[n], nil
	}
	p, part := sp.pods[n], own.At(s)
	if err := p.m.check(&part.State); err != nil {
		return PodPart{}, err
	}
	if at := (instantOf{own.State.Steps, own.State.Into, true}); h.paid[n] == at {
		part.Keeps.Owed, part.Keeps.Late = 0, make([]float64, len(p.taps))
	}
	part.State = part.State.copied()
	for _, a := range h.acts[n] {
		if a.Do == JobStart || a.Do == JobStop { // At has taken the jobs of the hall, and a start again would begin a new high
			continue
		}
		if err := p.m.act(&part.State, a); err != nil {
			return PodPart{}, err
		}
	}
	for _, i := range p.outside {
		part.State.Devices[i].Told = s.Devices[p.devices[i]].Told
	}
	return part, nil
}

// IsBack says that a pod has become what Back returned.
func (h *Hall) IsBack(n int, part PodPart) {
	h.from, h.has[n] = slices.Clone(h.from), false
	h.from[n], h.told[n], h.acts[n], h.paid[n] = part, nil, nil, instantOf{}
}

// Collect puts what the pods have into a state and an output that Step gave, as Split.Collect does. What is nil is of a pod that
// is lost, and is shown as it was collected last.
func (h *Hall) Collect(s State, out Output, pods []*PodPart) (State, Output, error) {
	s, out, err := h.sp.Collect(s, out, pods)
	if err != nil {
		return s, out, err
	}
	for n, p := range h.sp.pods {
		if pods[n] == nil {
			p.show(&out, h.did[n], false)
			continue
		}
		h.had[n] = false
		if h.did[n] = pods[n].Output; len(h.acts[n]) > 0 || len(h.told[n]) > 0 { // the pod has not heard of them
			if s, err = h.sp.whole.take(s, h.told[n]); err != nil {
				return s, out, err
			}
			for _, a := range h.acts[n] {
				if err := h.sp.whole.act(&s, a); err != nil {
					return s, out, err
				}
			}
		}
	}
	return s, out, nil
}

// Step is Model.Step for a plant in parts. What it returns of the pods is as old as what it was given, but for their devices
// outside and the programs that cap those: Collect brings all up to date.
func (h *Hall) Step(s State, told Told, seconds float64) (State, Output, error) {
	sp := h.sp
	if !(seconds >= 1e-6 && seconds <= 1e9) {
		return State{}, Output{}, errors.New("plant: a step has 1e-6 to 1e9 seconds")
	}
	next, err := sp.whole.take(s, told)
	if err != nil {
		return State{}, Output{}, err
	}
	undo := h.Keep()
	for name, out := range told {
		i := sp.whole.byDevice[name]
		for n, p := range sp.pods {
			if slices.Contains(p.devices, i) {
				all := Told{}
				for name, out := range h.told[n] {
					all[name] = out
				}
				all[name] = out
				h.told[n] = all
			}
		}
	}
	part, out := sp.hall.cut(&next), sp.whole.blank()
	some := Output{of: sp.hall.m.digest}
	if err := sp.hall.m.steps(&part, seconds, &some, &exchange{Hall: h, whole: &next}); err != nil {
		undo()
		return State{}, Output{}, err
	}
	sp.hall.put(&next, part, true)
	// What a pod has opened the hall keeps too: a pod may be lost and begin anew before it is collected.
	for _, e := range some.Events {
		if e.What == AisleBurst {
			sp.whole.gaveWay(&next, e)
		}
	}
	if err := sp.whole.check(&next); err != nil { // as Model.Step does
		undo()
		return State{}, Output{}, err
	}
	sp.hall.show(&out, some, true)
	out.Events = some.Events
	slices.SortStableFunc(out.Events, func(a, b Event) int { return cmp.Compare(a.At, b.At) })
	return next, out, nil
}

// blank is an output of a plant with room for all that there is.
func (m *Model) blank() Output {
	out := Output{of: m.digest, Devices: make([]DeviceOutput, len(m.devices)), Rooms: make([]room.Output, len(m.rooms)),
		Loops: make([]loop.Output, len(m.loops)), Capping: make([]CappingOutput, len(m.cappers))}
	for i := range out.Rooms {
		h := &m.rooms[i]
		out.Rooms[i] = room.Output{Units: make([]room.UnitOutput, len(h.units)), Aisles: make([]room.AisleOutput, len(h.aisles)),
			Racks: make([]room.RackOutput, len(h.racks)), Machines: make([]room.MachineOutput, len(h.machines))}
	}
	return out
}

// exchange is what goes between hall and pods in one call of Step. All of it does nothing for a whole plant, where it is nil.
type exchange struct {
	*Hall
	whole *State
	live  []bool // by pod, whether it has answered in this step
	ports []int  // by pod, the number of its port in its room
	rooms []room.Input
	began instantOf
}

func (x *exchange) begin(s *State, live []bool, h float64, out *Output) error {
	if x == nil {
		return nil
	}
	m, all := x.sp.hall.m, make([]*Begin, len(x.sp.pods))
	x.began = instantOf{s.Steps, s.Into, true}
	caps := m.capsOf(s)
	for n, p := range x.sp.pods {
		b := &Begin{Seconds: h, Steps: s.Steps, Into: s.Into, Live: pick(live, p.feeds), Coolant: []edge.Coolant{},
			Told: x.told[n], Acts: x.acts[n]}
		for _, tap := range p.taps {
			b.Coolant = append(b.Coolant, s.coolantAt(tap))
		}
		all[n] = b
	}
	for _, far := range x.sp.fars {
		watts := -1.
		if of := caps[far.capper]; of != nil && !math.IsInf(of[far.member], 1) {
			watts = of[far.member]
		}
		all[far.pod].Caps = append(all[far.pod].Caps, watts)
	}
	reports, err := x.far.Begin(all)
	if err != nil {
		return err
	}
	x.live = make([]bool, len(reports))
	for n, r := range reports {
		if r != nil && !r.fits(x.sp.pods[n]) {
			x.far.Lose(n)
			r = nil
		}
		if x.live[n] = r != nil; r == nil && !x.has[n] {
			if r, err = x.guess(n, *s, *all[n]); err != nil {
				return err
			}
		}
		if r != nil {
			x.last[n], x.has[n] = *r, true
		}
		if !x.live[n] {
			x.last[n].Turns, x.last[n].Goes = -1, -1
			x.last[n].calm()
		}
	}
	at := make([]int, len(x.sp.pods))
	for _, far := range x.sp.fars {
		out.Devices = append(out.Devices, DeviceOutput{Out: edge.Out{Feeds: []float64{x.last[far.pod].Capped[at[far.pod]]}}})
		at[far.pod]++
	}
	return nil
}

// calm has a pod that is lost give no more heat for good than comes up in it. A step in which much changes may give many times
// that, as where the metal of its doors cools at once.
func (r *Report) calm() {
	air, gives, sum := &r.Air, 0.0, 0.0
	if air.Port != nil {
		gives = air.Port.Gives()
		sum = max(gives, 0)
	}
	net := gives
	for _, b := range air.Branches {
		net, sum = net+b.Heat, sum+max(b.Heat, 0)
	}
	more := net - r.Makes
	if !(more > 0) || sum == 0 {
		return
	}
	less := more / sum
	if air.Port != nil {
		port := air.Port.Warmed(-float64(less * max(gives, 0)))
		air.Port = &port
	}
	air.Branches = slices.Clone(air.Branches)
	for i := range air.Branches {
		b := &air.Branches[i]
		b.Heat -= float64(less * max(b.Heat, 0))
	}
}

// guess works out what a pod would report that has not answered since the plant began.
func (x *exchange) guess(n int, s State, b Begin) (*Report, error) {
	r := PodRun{p: x.sp.pods[n]}
	if err := r.Become(x.from[n].At(s)); err != nil {
		return nil, err
	}
	rep, err := r.Begin(b)
	return &rep, err
}

// rounding is what a flow may be below 0 for, m3/s, where all that a rack blows it breathes again.
const rounding = 1e-9

// bounded tells whether numbers can be worked with: of larger ones a square may have no answer, and a search no end.
func bounded(numbers ...float64) bool {
	return !slices.ContainsFunc(numbers, func(x float64) bool { return !(math.Abs(x) <= 1e15) })
}

func (r *Report) fits(p *share) bool {
	for _, swings := range r.Swings {
		if len(swings) != len(p.feeds) || !bounded(swings...) {
			return false
		}
	}
	return len(r.Drawn) == len(p.feeds) && len(r.Capped) == len(p.capped) && len(r.Swings) <= len(p.m.jobs) && r.Air.fits(p) &&
		bounded(r.Drawn...) && bounded(r.Capped...) && bounded(r.Makes)
}

func (a *Air) fits(p *share) bool {
	good := len(a.Branches) == len(p.taps) && (a.Port != nil) == (p.pod != nil) &&
		(a.Port == nil || p.pod.Makes(*a.Port)) &&
		(len(a.Late) == 0 || len(a.Late) == len(p.taps)) && bounded(a.Owed) && bounded(a.Late...)
	for _, b := range a.Branches {
		good = good && bounded(b.Heat, b.Passes)
	}
	if o := a.Port; o != nil {
		good = good && bounded(o.Supplied, o.Opening, o.Push, o.Inner, o.Square, o.Floor, o.Aisle) &&
			o.Inner >= 0 && o.Square >= 0 && o.Opening >= 0 && works(o.Room)
		for _, b := range o.Shared {
			good = good && bounded(b.Breathes) && works(b)
		}
	}
	return good
}

// works tells whether the lists of what a pod does to a place can be worked with.
func works(b room.Beside) bool {
	return bounded(b.In...) && bounded(b.Above...) && bounded(b.Temperature...) && bounded(b.Takes...) && bounded(b.Still...) &&
		!slices.ContainsFunc(b.In, func(in float64) bool { return in < -rounding }) &&
		!slices.ContainsFunc(b.Still, func(still float64) bool { return still < 0 })
}

func (x *exchange) draws(in *feeds.Input, live []bool) {
	if x == nil {
		return
	}
	for n, p := range x.sp.pods {
		for at, feed := range p.feeds {
			if live[feed] {
				in.Drawn[feed] += x.last[n].Drawn[at]
			}
			for job, swings := range x.last[n].Swings {
				in.Swings[job].Amplitude[feed] += swings[at]
			}
		}
	}
}

func (x *exchange) turns() float64 {
	first := math.Inf(1)
	if x != nil {
		for _, r := range x.last {
			if r.Turns >= 0 {
				first = min(first, r.Turns)
			}
		}
	}
	return first
}

// supplies returns after how many seconds supplies of the hall, which are its own, or of a pod do something: those that do it
// together do so wherever they are, as in a whole plant.
func (x *exchange) supplies(own float64) float64 {
	if x == nil {
		return own
	}
	first := own
	for _, r := range x.last {
		if r.Goes >= 0 {
			first = min(first, r.Goes)
		}
	}
	last := first
	for _, r := range x.last {
		if r.Goes <= first+together {
			last = max(last, r.Goes)
		}
	}
	if own <= first+together {
		last = max(last, own)
	}
	return last
}

// Rounds of a step: hall and pods exchange their air once more as long as that moves the push of a floor by more than settled,
// and stop at the most. One is mostly enough. After a jump, as where all
// fans stop, a second takes what is left from 0.4 to 0.03 K. A third is had only where next to no push is left: there, with
// devices outside that take heat, two left the inlets 0.7 K apart.
const (
	settled    = 1e-3 // Pa
	mostRounds = 2
	faint      = 1. // Pa
)

// air has the pods try again with what the hall makes of their reports, and gives the rooms the ports that come of it.
func (x *exchange) air(s *State, rooms []room.Input, h float64, out *Output) error {
	if x == nil {
		return nil
	}
	m, last := x.sp.hall.m, make([]float64, len(rooms))
	for n, p := range x.sp.whole.pods {
		if port := x.last[n].Air.Port; port != nil {
			last[p.room] = math.Inf(1)
		}
	}
	tried, states := make([]room.Output, len(rooms)), make([]room.State, len(rooms))
	low := false // a floor that has not settled has next to no push
	for round := 0; round < mostRounds || round == mostRounds && low; round++ {
		x.join(rooms, h)
		moved := 0.0
		low = false
		for i := range rooms {
			if len(rooms[i].Ports) > 0 {
				states[i], tried[i] = m.rooms[i].model.StepOn(s.Rooms[i].Air, rooms[i], &m.air[i], h)
				change := math.Abs(tried[i].FloorPush - last[i])
				moved, low = max(moved, change), low || change > settled && math.Abs(tried[i].FloorPush) < faint
				last[i] = tried[i].FloorPush
			}
		}
		if moved <= settled {
			return nil
		}
		again, err := x.far.Reply(x.replies(states, tried))
		if err != nil {
			return err
		}
		for n, air := range again {
			if x.live[n] = x.live[n] && air != nil; x.live[n] {
				if !air.fits(x.sp.pods[n]) {
					x.far.Lose(n)
					x.live[n] = false
					continue
				}
				x.last[n].Air = *air
			}
		}
	}
	x.join(rooms, h)
	return nil
}

func (x *exchange) join(rooms []room.Input, h float64) {
	x.ports, x.rooms = make([]int, len(x.sp.pods)), rooms
	for i := range rooms {
		rooms[i].Ports, rooms[i].Shares = nil, nil
	}
	for n, p := range x.sp.whole.pods {
		if air := &x.last[n].Air; air.Port != nil {
			port := air.Port.Warmed(air.Owed / h)
			x.ports[n] = len(rooms[p.room].Ports)
			rooms[p.room].Ports = append(rooms[p.room].Ports, port)
			rooms[p.room].Shares = append(rooms[p.room].Shares, x.sp.pods[n].shared)
		}
	}
}

// replies has nil for a pod that did not answer before.
func (x *exchange) replies(states []room.State, outs []room.Output) []*room.Reply {
	all := make([]*room.Reply, len(x.sp.pods))
	for n, p := range x.sp.whole.pods {
		if !x.live[n] {
			continue
		}
		all[n] = new(room.Reply)
		if x.sp.pods[n].pod == nil {
			continue
		}
		air, out := states[p.room], outs[p.room]
		*all[n] = room.Reply{FloorPush: out.FloorPush, Floor: air.Floor, Room: air.Layers(), Took: out.Took[x.ports[n]]}
		if x.sp.whole.rooms[p.room].spec.Floor == nil {
			all[n].Floor = air.Room
		}
		for _, a := range x.sp.pods[n].shared {
			all[n].Shared = append(all[n].Shared, x.sp.hall.m.rooms[p.room].model.Share(x.rooms[p.room], air, out, a))
		}
	}
	return all
}

// end has the pods take the step as done.
func (x *exchange) end(s *State, out *Output) error {
	if x == nil {
		return nil
	}
	states := make([]room.State, len(s.Rooms))
	for i := range s.Rooms {
		states[i] = s.Rooms[i].Air
	}
	all, err := x.far.End(x.replies(states, out.Rooms))
	if err != nil {
		return err
	}
	defer func() { // by what each pod said last
		for n, p := range x.sp.whole.pods {
			if x.sp.pods[n].pod == nil {
				continue
			}
			air := &x.last[n].Air
			if after := x.last[n].after; after != nil {
				air = after
			}
			out.Rooms[p.room].OutOfRange = out.Rooms[p.room].OutOfRange || air.OutOfRange
		}
	}()
	for n, done := range all {
		p := x.sp.pods[n]
		if done == nil || !x.live[n] {
			continue
		}
		if !done.Air.fits(p) || len(done.Outside) != len(p.outside) {
			x.far.Lose(n)
			continue
		}
		x.told[n], x.acts[n] = nil, nil
		out.Events = append(out.Events, done.Events...)
		for i, device := range p.outside {
			x.whole.Devices[p.devices[device]].Air = done.Outside[i]
		}
		if len(done.Capping) == len(p.cappers) {
			lay(x.whole.Capping, p.cappers, done.Capping)
		}
		x.last[n].after = &done.Air
	}
	return nil
}

func (x *exchange) branches(inputs []loop.Input, h float64) {
	if x == nil {
		return
	}
	for n, p := range x.sp.pods {
		for i, tap := range p.taps {
			b := x.last[n].Air.Branches[i]
			if late := x.last[n].Air.Late; len(late) > 0 {
				b.Heat += late[i] / h
			}
			inputs[tap.loop].Passes[tap.at], inputs[tap.loop].Heat[tap.at] = b.Passes, b.Heat
		}
		last := &x.last[n]
		switch {
		case last.after != nil:
			last.Air, last.after = *last.after, nil
			x.paid[n], x.had[n] = instantOf{}, true
		case last.Air.Owed != 0 || len(last.Air.Late) > 0: // it is lost since it said so
			x.paid[n], x.had[n] = x.began, true
		}
		last.Air.Owed, last.Air.Late = 0, nil // that is had now
	}
}

// PodPart is a pod at the end of a step, or a pod as it is to be.
type PodPart struct {
	State  State    `json:"state"` // of what is in the pod
	Keeps  PodState `json:"keeps"`
	Output Output   `json:"output"` // of its last step
}

// Cut returns what each pod is to go on from, by their order, for a state of the plant and the output that came with it.
func (sp *Split) Cut(s State, out Output) ([]PodPart, error) {
	s, err := sp.whole.take(s, nil)
	if err != nil {
		return nil, err
	}
	if len(out.Rooms) != len(s.Rooms) || len(out.Devices) != len(s.Devices) || len(out.Capping) != len(s.Capping) {
		return nil, errors.New("plant: the output is not one that Step or Rest of this plant gave")
	}
	all := make([]PodPart, len(sp.pods))
	for n, p := range sp.pods {
		all[n] = PodPart{State: p.cut(&s), Output: p.hide(out)}
		name := sp.whole.pods[n].name
		if i := slices.IndexFunc(s.Pods, func(k PodState) bool { return k.Of == name }); i >= 0 {
			all[n].Keeps = s.Pods[i]
			all[n].Keeps.Of = ""
			continue
		}
		all[n].Keeps.Late = make([]float64, len(p.taps))
		if p.pod == nil {
			continue
		}
		at := sp.whole.pods[n].room
		h, air, was := &sp.whole.rooms[at], s.Rooms[at].Air, out.Rooms[at]
		hall := room.Reply{FloorPush: was.FloorPush, Floor: air.Floor, Room: air.Layers()}
		if h.spec.Floor == nil {
			hall.Floor = air.Room
		}
		for _, a := range p.shared {
			hall.Shared = append(hall.Shared, h.model.Share(room.Input{}, air, was, sp.hall.rooms[at].aisles[a]))
		}
		all[n].Keeps.Hall = hall
	}
	return all, nil
}

// Collect puts what the pods have into a state and an output that Hall.Step gave. It refuses a pod that is at another step than
// the hall. What is nil leaves its pod as the two have it.
func (sp *Split) Collect(s State, out Output, pods []*PodPart) (State, Output, error) {
	if len(pods) != len(sp.pods) {
		return State{}, Output{}, fmt.Errorf("plant: it has %d pods", len(sp.pods))
	}
	s = s.copied()
	s.Devices = slices.Clone(s.Devices)
	for i := range s.Rooms {
		s.Rooms[i].Air.Aisles, s.Rooms[i].Air.Doors = slices.Clone(s.Rooms[i].Air.Aisles), slices.Clone(s.Rooms[i].Air.Doors)
	}
	all := sp.whole.blank()
	all.Events = out.Events
	sp.hall.show(&all, sp.hall.hide(out), true)
	was := s.Pods
	s.Pods = make([]PodState, len(pods))
	for n := range sp.pods {
		if i := slices.IndexFunc(was, func(k PodState) bool { return k.Of == sp.whole.pods[n].name }); i >= 0 {
			s.Pods[n] = was[i]
		}
	}
	for n, p := range sp.pods {
		part, name := pods[n], sp.whole.pods[n].name
		if part == nil {
			p.show(&all, p.hide(out), false)
			continue
		}
		if err := sp.Fits(n, *part, s); err != nil {
			return State{}, Output{}, err
		}
		p.put(&s, part.State, false)
		s.Pods[n] = part.Keeps
		if s.Pods[n].Of = name; len(part.Output.Devices) == len(p.devices) && len(part.Output.Rooms) == len(p.rooms) {
			p.show(&all, part.Output, false)
		}
	}
	return s, all, nil
}

// Fits says why a part is not that of a pod at the instant of a state of the plant.
func (sp *Split) Fits(n int, part PodPart, s State) error {
	p, name := sp.pods[n], sp.whole.pods[n].name
	if err := p.m.check(&part.State); err != nil || len(part.Keeps.Late) != len(p.taps) {
		return fmt.Errorf("plant: the pod %s is of another plant", name)
	}
	if at := &part.State; at.Steps != s.Steps || at.Into != s.Into || at.Step != s.Step || at.Since != s.Since {
		return fmt.Errorf("plant: the pod %s is at %v s, and the hall at %v s", name, p.m.Seconds(*at), sp.whole.Seconds(s))
	}
	return nil
}

// Touches says which pods acts change something in. An act that cannot be done touches none.
func (sp *Split) Touches(acts ...Act) []bool {
	all := make([]bool, len(sp.pods))
	for n, some := range sp.within(acts) {
		all[n] = len(some) > 0
	}
	return all
}

// within gives each pod those of some acts that change something in it, one for each name.
func (sp *Split) within(acts []Act) [][]Act {
	all := make([][]Act, len(sp.pods))
	for _, a := range acts {
		names, err := Expand(a.Of)
		if err != nil {
			continue
		}
		for _, of := range names {
			for n, p := range sp.pods {
				if p.has(sp.whole, deeds[a.Do].of, of) {
					all[n] = append(all[n], Act{a.Do, of, a.To})
				}
			}
		}
	}
	return all
}

// has tells whether a part has a thing that an act is done to. whole is the plant.
func (p *share) has(whole *Model, what, of string) bool {
	in := func(all index, name string) bool { _, is := all[name]; return is }
	at, name, _ := strings.Cut(of, "/")
	r, there := p.m.byRoom[at]
	switch what {
	case aDevice, aPart, aFan, aSupply:
		if !in(whole.byDevice, of) {
			of = of[:max(strings.LastIndex(of, "/"), 0)]
		}
		return in(p.m.byDevice, of)
	case aDoor:
		return in(p.m.byRack, of)
	case aUnit, aSource:
		return there && in(p.m.rooms[r].byUnit, name)
	case anAisle:
		a, is := 0, false
		if there {
			a, is = p.m.rooms[r].byAisle[name]
		}
		return is && a < len(p.rooms[r].own())
	case aCapper:
		return in(p.m.byCapper, of)
	case aProbe:
		return in(p.m.byProbe, of)
	case aJob:
		job, is := p.m.byJob[of]
		return is && slices.ContainsFunc(p.m.devices, func(d device) bool { return d.job == job })
	}
	return false
}

// Things names what is in a pod, each as kind and name, as "device r1/n1".
func (sp *Split) Things(n int) []string {
	p, all := sp.pods[n], []string{}
	for i, h := range p.m.rooms {
		if sp.pods[n].pod == nil && !p.rooms[i].shell {
			all = append(all, "room "+h.name)
		}
		for a := range p.rooms[i].own() {
			all = append(all, "aisle "+h.name+"/"+h.aisles[a].name)
		}
		for _, u := range h.units {
			all = append(all, "airHandler "+h.name+"/"+u.name)
		}
	}
	for _, r := range p.m.racks {
		all = append(all, "rack "+r.name)
	}
	for _, d := range p.m.devices {
		all = append(all, "device "+d.name)
	}
	return all
}

// hide is the other way round of show.
func (p *share) hide(out Output) Output {
	some := Output{Devices: pick(out.Devices, p.devices), Capping: pick(out.Capping, p.cappers)}
	if !p.isPod { // it has none, and those of a loop that stands are not for JSON
		some.Feeds, some.Loops = out.Feeds, out.Loops
	}
	for _, r := range p.rooms {
		was := out.Rooms[r.room[0]]
		was.Aisles, was.Racks, was.Units, was.Machines = pick(was.Aisles, r.aisles), pick(was.Racks, r.racks),
			pick(was.Units, r.units),
			pick(was.Machines, r.machines)
		some.Rooms = append(some.Rooms, was)
	}
	return some
}

// PodRun is a pod that is worked out by itself. It is for one at a time.
type PodRun struct {
	p     *share
	flows room.Flows
	now   PodPart
	try   try
	last  Begin
}

// try is a step that has begun and not ended.
type try struct {
	s      State
	out    Output
	h      float64
	live   []bool
	bodies []inside.State
	air    Air // as it was told
	begun  bool
}

// ErrStep says that a pod was told of a step that is not its next one.
var ErrStep = errors.New("plant: the pod is at another step than its hall")

// Pod returns a pod by its name. It has to Become something first.
func (sp *Split) Pod(name string) (*PodRun, error) {
	for n, p := range sp.pods {
		if sp.whole.pods[n].name == name {
			return &PodRun{p: p}, nil
		}
	}
	return nil, fmt.Errorf("plant: there is no pod %q", name)
}

// Part returns the pod as it is after the last step that has ended.
func (r *PodRun) Part() PodPart { return r.now }

// Seconds returns how much time of the plant has passed for the pod.
func (r *PodRun) Seconds() float64 { return r.p.m.Seconds(r.now.State) }

// Become has the pod go on from a part.
func (r *PodRun) Become(part PodPart) error {
	if err := r.p.m.check(&part.State); err != nil {
		return err
	}
	if len(part.Keeps.Late) != len(r.p.taps) || !r.knows(part.Keeps.Hall) {
		return errOther
	}
	r.now, r.try = part, try{}
	return nil
}

// knows tells whether a reply is for this pod.
func (r *PodRun) knows(hall room.Reply) bool {
	good := bounded(hall.FloorPush, hall.Floor, hall.Took) && bounded(hall.Room...)
	for _, a := range hall.Shared {
		good = good && bounded(a.Enough) && bounded(a.Temperature...)
	}
	return good && (r.p.pod == nil || r.p.pod.Knows(hall))
}

// Begin works out the devices of a step, and their air with what the hall said last.
func (r *PodRun) Begin(b Begin) (Report, error) {
	m, s := r.p.m, r.now.State.copied()
	if b.Steps != s.Steps || b.Into != s.Into {
		return Report{}, ErrStep
	}
	if len(b.Live) != len(r.p.feeds) || len(b.Coolant) != len(r.p.taps) || len(b.Caps) != len(r.p.capped) ||
		!(b.Seconds >= 1e-9 && b.Seconds <= 1e9) || !bounded(b.Caps...) {
		return Report{}, errOther
	}
	for _, c := range b.Coolant {
		if !bounded(c.Temperature, c.Flow) || c.Flow < 0 {
			return Report{}, errOther
		}
	}
	lay(s.On, r.p.feeds, b.Live)
	for i, tap := range r.p.taps {
		l := &s.Loops[tap.loop]
		l.Coolant.Supply = b.Coolant[i].Temperature
		l.Flows = slices.Clone(l.Flows)
		l.Flows[tap.at] = b.Coolant[i].Flow
	}
	for _, a := range b.Acts {
		if err := m.act(&s, a); err != nil {
			return Report{}, err
		}
	}
	for name, out := range b.Told {
		i, err := m.byDevice.find("device", name)
		if err == nil {
			err = m.devices[i].fits(&out)
		}
		if err != nil {
			return Report{}, err
		}
		s.Devices[i].Told = &out
	}
	for i := range s.Devices {
		s.Devices[i].bounds = nil
	}
	for i, c := range r.p.capped {
		if d := &s.Devices[c.device]; b.Caps[i] >= 0 {
			d.bounds = append(d.bounds, bound{c.cords, b.Caps[i]})
		}
	}
	t := try{s: s, h: b.Seconds, out: Output{of: m.digest}, live: m.tree.Live(s.Feeds, s.On), begun: true}
	var err error
	if t.bodies, err = m.runDevices(&t.s, t.live, t.h, &t.out); err != nil {
		return Report{}, err
	}
	turns := m.beginCapping(&t.s, nil, &t.out)
	goes := m.supplyTurns(&t.s, t.live, &t.out, min(turns, t.h))
	rep := Report{Drawn: pick(m.drawn(&t.s, t.live, &t.out), r.p.feeds), Turns: -1, Goes: -1}
	if !math.IsInf(turns, 1) {
		rep.Turns = turns
	}
	if !math.IsInf(goes, 1) {
		rep.Goes = goes
	}
	for _, swing := range m.swings(&t.out) {
		rep.Swings = append(rep.Swings, pick(swing.Amplitude, r.p.feeds))
	}
	for _, c := range r.p.capped {
		rep.Capped = append(rep.Capped, sumOf(t.out.Devices[c.device].Out.Feeds, c.cords))
	}
	rep.Makes = m.makes(&t)
	r.try, r.last = t, b
	r.breathe(r.now.Keeps.Hall)
	rep.Air = r.try.air
	return rep, nil
}

// Reply works out the air of the step again, with what the hall makes of the report.
func (r *PodRun) Reply(hall room.Reply) (Air, error) {
	if !r.try.begun {
		return Air{}, ErrStep
	} else if !r.knows(hall) {
		return Air{}, errOther
	}
	r.breathe(hall)
	return r.try.air, nil
}

// breathe works out the air and the coolant of the step that has begun.
func (r *PodRun) breathe(hall room.Reply) {
	m, t, keeps := r.p.m, &r.try, &r.now.Keeps
	t.out.Rooms, t.air = make([]room.Output, len(m.rooms)), Air{Owed: keeps.Owed}
	for i := range m.rooms { // one or none
		in, was := m.roomInput(&t.s, i, t.live, &t.out), r.now.State.Rooms[i].Air
		if r.p.pod == nil {
			t.s.Rooms[i].Air, t.out.Rooms[i] = m.rooms[i].model.StepOn(was, in, &m.air[i], t.h)
			continue
		}
		var port room.Port
		t.s.Rooms[i].Air, t.out.Rooms[i], port = r.p.pod.Step(was, in, hall, &r.flows, t.h)
		t.air.Port, t.air.OutOfRange = &port, t.out.Rooms[i].OutOfRange
	}
	inputs := m.loopInputs(&t.s, t.live, t.h, &t.out)
	t.air.Branches = []edge.Branch{}
	for _, tap := range r.p.taps {
		t.air.Branches = append(t.air.Branches,
			edge.Branch{Heat: inputs[tap.loop].Heat[tap.at], Passes: inputs[tap.loop].Passes[tap.at]})
	}
	if slices.ContainsFunc(keeps.Late, func(joules float64) bool { return joules != 0 }) {
		t.air.Late = keeps.Late
	}
}

// makes is the heat that comes up in a pod in its step, W: what is drawn there, and what devices outside are said to give.
func (m *Model) makes(t *try) (watts float64) {
	for i := range t.out.Devices {
		out := &t.out.Devices[i].Out
		if m.devices[i].kind.inside == nil {
			watts += out.Exhaust + out.Shed
			for _, b := range out.Coolant {
				watts += b.Heat
			}
			continue
		}
		watts += sum(out.Feeds)
	}
	for i := range m.rooms {
		h, in := &m.rooms[i], m.roomInput(&t.s, i, t.live, &t.out)
		for n, u := range h.units {
			if has(u.feed, t.live) {
				watts += m.fanWatts(&t.s, i, n, t.live)
			}
		}
		for n, r := range h.racks {
			if door := m.racks[r].door; door != nil {
				watts += float64(door.Fans * cube(in.Doors[n].Speed))
			}
		}
	}
	return watts
}

// End takes the step as done, with what the hall is like at its end. What hall and pod reckoned apart goes into the next one.
func (r *PodRun) End(hall room.Reply) (Done, error) {
	if !r.try.begun {
		return Done{}, ErrStep
	} else if !r.knows(hall) {
		return Done{}, errOther
	}
	m, t := r.p.m, &r.try
	told := make([]float64, len(t.air.Branches)) // W
	for i, late := range r.now.Keeps.Late {
		told[i] = t.air.Branches[i].Heat + late/t.h
	}
	r.breathe(hall)
	began := m.Seconds(t.s)
	for i := range t.bodies {
		t.s.Devices[i].Inside = t.bodies[i]
	}
	m.pass(&t.s, t.h)
	m.darken(&t.s, began, &t.out)
	m.settleSupplies(&t.s, t.live, t.h, &t.out)
	m.settleCapping(&t.s, nil, t.h, &t.out)
	m.settleJobs(&t.s, t.h)
	m.hand(&t.s, &t.out)
	m.settleProbes(&t.s, t.h, &t.out)
	if r.p.pod != nil {
		t.out.Rooms[0].OutOfRange = false // the hall tells that of the room, for all
	}
	m.mark(&t.s, &t.out)

	keeps := PodState{Hall: hall, Owed: r.now.Keeps.Owed, Late: slices.Clone(r.now.Keeps.Late)}
	if t.air.Port != nil {
		keeps.Owed += float64((t.air.Port.Gives() - hall.Took) * t.h)
	}
	for i := range keeps.Late {
		keeps.Late[i] += float64((t.air.Branches[i].Heat - told[i]) * t.h)
	}
	t.air.Owed, t.air.Late = 0, nil
	done := Done{Air: t.air, Events: t.out.Events}
	for _, i := range r.p.outside {
		done.Outside = append(done.Outside, t.s.Devices[i].Air)
	}
	if len(r.p.outside) > 0 {
		done.Capping = t.s.Capping
	}
	r.now, r.try = PodPart{t.s, keeps, t.out}, try{}
	return done, nil
}

// Alone lets some seconds pass for a pod that does not hear from its hall: that stays as it was last. What the pod gives it is
// gone.
func (r *PodRun) Alone(seconds float64) (events []Event, err error) {
	if r.last.Seconds == 0 {
		return nil, ErrStep
	}
	m := r.p.m
	for left := seconds; left >= instant; {
		s, b := &r.now.State, r.last
		b.Seconds, b.Steps, b.Into, b.Told, b.Acts = min(left, m.step-s.Into), s.Steps, s.Into, nil, nil
		if m.step-s.Into < instant {
			b.Seconds = min(left, m.step)
		}
		rep, err := r.Begin(b)
		turns := rep.Turns
		if rep.Goes >= 0 && (turns < 0 || rep.Goes < turns) {
			turns = rep.Goes
		}
		if err == nil && turns >= 0 && turns < b.Seconds {
			b.Seconds = max(turns, instant)
			rep, err = r.Begin(b)
		}
		if err != nil {
			return events, err
		}
		hall := r.now.Keeps.Hall
		if port := rep.Air.Port; port != nil {
			hall.Took = port.Gives() + rep.Air.Owed/b.Seconds
		}
		done, err := r.End(hall)
		if err != nil {
			return events, err
		}
		events, left = append(events, done.Events...), left-b.Seconds
	}
	return events, nil
}

// At returns the part as one of another instant, that of a state of the whole plant: a pod that was away goes on from there.
func (p PodPart) At(s State) PodPart {
	at := &p.State
	at.Steps, at.Into, at.Step, at.Since, at.Jobs = s.Steps, s.Into, s.Step, s.Since, slices.Clone(s.Jobs)
	return p
}
