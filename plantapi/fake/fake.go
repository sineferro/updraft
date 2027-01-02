// SPDX-License-Identifier: Apache-2.0

// Package fake is a plant that is trivial on purpose, for a test of what asks one: every temperature is 22 C, a feed is on or off
// and never trips, a device has power if a feed of one of its cords is on, and nothing else is worked out. It knows devices and
// racks, feeds that are no outlets, and of the acts feed/off and feed/on. Stretched it uses the room that the API leaves to a
// server.
package fake

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/sineferro/libhootl/api/driven"
	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

const (
	temperature = 22.0
	own         = 100.0 // W that a device draws of which nobody says it

	lag     = 12 * time.Second // by which what comes of something is late, once stretched
	unknown = "unheard-of"     // a word that no client knows
)

// Plant is the fake. It is safe for concurrent use.
type Plant struct {
	scaled *clock.Scaled // of a free one
	driven *driven.Clock // of a driven one
	clock  clock.Clock   // the one of the two that it has
	log    *eventlog.Log[plantapi.Change]
	closed chan struct{}
	close  sync.Once
	timers sync.WaitGroup

	mu      sync.Mutex
	stretch bool
	noSteps bool
	empty   bool      // it waits for its first plant
	coming  []outcome // by due
	layout
	state
	line   uint64
	lined  bool // a driven one goes by its line until the next step
	begun  bool // the parent has said what time it is
	nextID int
	number uint64 // of the last step
	body   []byte
	answer plantapi.Stepped
}

// layout is what there is in a plant.
type layout struct {
	feeds, devices, rooms []string
	cords                 map[string][]string // by device, the feeds
	outside               map[string]bool
	of                    string // what a snapshot has to fit: names and wiring, as plant.State.Of
}

// state is what a snapshot keeps.
type state struct {
	Of      string                 `json:"of"` // layout.of
	Off     map[string]bool        `json:"off"`
	Told    map[string]edgeapi.Out `json:"told"`
	Seconds float64                `json:"seconds"`
	Waiting []waiting              `json:"waiting"`
}

// outcome is an act or what was told, which has not come to anything yet.
type outcome struct {
	due  time.Time
	act  plantapi.Act
	id   int
	told map[string]edgeapi.Out
}

type waiting struct {
	ID   int           `json:"id"`
	Due  time.Time     `json:"due"` // in a snapshot, Left counts
	Left time.Duration `json:"left"`
	Act  plantapi.Act  `json:"act"`
}

// New is the fake of a plant, free or driven, or with nil of a server that waits for its first. Close ends it.
func New(resolved *plantfile.Plant, isDriven bool) (*Plant, error) {
	var l layout
	var err error
	if resolved != nil {
		if l, err = read(resolved); err != nil {
			return nil, err
		}
	}
	p := &Plant{layout: l, state: begin(l), empty: resolved == nil, nextID: 1, closed: make(chan struct{}),
		log: eventlog.New(1000, func(c *plantapi.Change, seq uint64) { c.Seq = seq })}
	if isDriven {
		p.driven = driven.NewClock(nil)
		p.clock = p.driven
		return p, p.driven.Step(0) // it stands until the parent says otherwise
	}
	p.scaled = clock.NewScaled(clock.Real())
	p.clock = p.scaled
	return p, nil
}

// Stretch has what comes of an act or of what was told come late, answers have a word for a kind of change, an event and a
// reason that nobody knows, and snapshot and a scale of 0 refused. It is called before the fake is used.
func (p *Plant) Stretch() { p.stretch = true }

// NoSteps has a driven one refuse each step, as one does whose time cannot be stepped. It is called before the fake is used.
func (p *Plant) NoSteps() { p.noSteps = true }

// Close ends what waits for an act.
func (p *Plant) Close() {
	p.close.Do(func() { close(p.closed) })
	p.timers.Wait()
}

func refused(word string) error { return &plantapi.Refusal{Reason: word} }

const noPlant = "no-plant"

// planted refuses what needs a plant while there is none. It requires p.mu.
func (p *Plant) planted() error {
	if p.empty {
		return refused(noPlant)
	}
	return nil
}

// read takes the names and the wiring of a plant from the file, as any server could.
func read(resolved *plantfile.Plant) (l layout, err error) {
	if resolved == nil || resolved.APIVersion != "roost/v1" {
		return l, refused("bad-plant")
	}
	l = layout{feeds: slices.Sorted(maps.Keys(resolved.Feeds)), devices: slices.Sorted(maps.Keys(resolved.Units)),
		rooms: slices.Sorted(maps.Keys(resolved.Halls)), cords: map[string][]string{}, outside: map[string]bool{}}
	for name, unit := range resolved.Units {
		l.cords[name] = unit.Feeds
		is := resolved.Physics(unit)
		l.outside[name] = resolved.Outside && is != nil && !is.Silent
		for _, feed := range unit.Feeds {
			if _, is := resolved.Feeds[feed]; !is {
				return l, refused("bad-plant")
			}
		}
	}
	b, err := json.Marshal([]any{l.devices, l.rooms, l.cords, l.outside, resolved.Feeds})
	l.of = fmt.Sprintf("%x", sha256.Sum256(b))
	return l, err
}

func begin(l layout) state {
	s := state{Of: l.of, Off: map[string]bool{}, Told: map[string]edgeapi.Out{}}
	for name, outside := range l.outside {
		if outside {
			s.Told[name] = edgeapi.Out{Feeds: make([]float64, len(l.cords[name])), Coolant: []edgeapi.Branch{}}
		}
	}
	return s
}

func (p *Plant) now() time.Time { return p.clock.Now() }

// scale is how fast the time goes by itself, 0 for a driven one that is stepped.
func (p *Plant) scale() float64 {
	if p.driven != nil {
		return p.driven.Scale()
	}
	return p.scaled.Scale()
}

// Status is the fake as a service.
func (p *Plant) Status(context.Context) (plantapi.Status, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := plantapi.Status{Run: p.log.Run(), Mode: plantapi.Free, Now: p.now(), Seq: p.log.Last(), Valid: true, Why: []string{},
		StandIns: []string{}, Step: p.number, Scale: p.scale()}
	if p.driven != nil {
		s.Mode = plantapi.Driven
	}
	if p.empty {
		s.Valid, s.Why = false, []string{noPlant}
	}
	if p.stretch {
		s.Valid, s.Why = false, append(s.Why, unknown)
	}
	return s, nil
}

// Clock is the time and how fast it goes.
func (p *Plant) Clock(context.Context) (plantapi.Clock, error) {
	return plantapi.Clock{Now: p.now(), Scale: p.scale()}, nil
}

// Scale sets how fast the time of a free one goes.
func (p *Plant) Scale(ctx context.Context, scale float64) (plantapi.Clock, error) {
	if p.scaled == nil {
		return plantapi.Clock{}, refused("driven")
	}
	if p.stretch && scale == 0 {
		return plantapi.Clock{}, refused(unknown)
	}
	if scale > 1000 || p.scaled.SetScale(scale) != nil {
		return plantapi.Clock{}, refused("bad-body")
	}
	return p.Clock(ctx)
}

// Line has a driven one go by a line until the next step or line.
func (p *Plant) Line(ctx context.Context, l plantapi.Line) (plantapi.Clock, error) {
	if p.driven == nil {
		return plantapi.Clock{}, refused("free")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	before := p.now()
	if err := p.driven.Set(l); err != nil {
		if _, is := errors.AsType[driven.WrongNumber](err); is {
			return plantapi.Clock{}, refused("conflict")
		}
		return plantapi.Clock{}, refused("bad-body")
	}
	if l.Number != p.line {
		p.line, p.lined = l.Number, true
		if !p.begun {
			p.begun = true
			p.shift(p.now().Sub(before))
		}
	}
	return p.Clock(ctx)
}

// shift moves what waits by the jump of the first line. It requires p.mu.
func (p *Plant) shift(by time.Duration) {
	for i := range p.Waiting {
		p.Waiting[i].Due = p.Waiting[i].Due.Add(by)
		p.wake(p.Waiting[i].Due)
	}
	for i := range p.coming {
		p.coming[i].due = p.coming[i].due.Add(by)
		p.wake(p.coming[i].due)
	}
}

// live requires p.mu.
func (p *Plant) live(device string, off map[string]bool) bool {
	return slices.ContainsFunc(p.cords[device], func(feed string) bool { return !off[feed] })
}

// watts is what a device draws by cord. It requires p.mu.
func (p *Plant) watts(device string) []float64 {
	all := make([]float64, len(p.cords[device]))
	for i, feed := range p.cords[device] {
		switch {
		case p.Off[feed]:
		case !p.outside[device]:
			all[i] = own / float64(len(all))
		case i < len(p.Told[device].Feeds):
			all[i] = p.Told[device].Feeds[i]
		}
	}
	return all
}

// Plant is all that goes on.
func (p *Plant) Plant(context.Context) (plantapi.Plant, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := plant.Status{Seconds: p.Seconds, Feeds: map[string]*plant.FeedStatus{}, Devices: map[string]*plant.DeviceStatus{},
		Rooms: map[string]*plant.RoomStatus{}}
	for _, name := range p.feeds {
		s.Feeds[name] = &plant.FeedStatus{Live: !p.Off[name], Off: p.Off[name]}
	}
	for _, name := range p.rooms {
		s.Rooms[name] = &plant.RoomStatus{Temperature: temperature}
	}
	for _, name := range p.devices {
		d := &plant.DeviceStatus{Live: p.live(name, p.Off), Inlet: temperature, InletSensor: temperature}
		for i, w := range p.watts(name) {
			d.Watts += w
			s.Feeds[p.cords[name][i]].Watts += w
		}
		s.Devices[name] = d
	}
	why := []string{}
	if p.stretch {
		why = append(why, unknown)
	}
	return plantapi.Plant{At: p.now(), Seq: p.log.Last(), Why: why, Old: []plantapi.Old{}, Plant: s, Outside: p.beside(),
		Wanted: map[string]int{}}, nil
}

// beside requires p.mu.
func (p *Plant) beside() plantapi.Outside {
	a := plantapi.Outside{Next: map[string]edgeapi.In{}, Caps: map[string]float64{}, Told: maps.Clone(p.Told)}
	air := edgeapi.Air{Temperature: temperature, Sensor: temperature}
	for name := range p.Told {
		a.Next[name] = edgeapi.In{Air: air, Coolant: []edgeapi.Coolant{}}
	}
	return a
}

// apply does an act to a set of feeds that are off, and says whether that changes it. It requires p.mu.
func (p *Plant) apply(off map[string]bool, a plantapi.Act) (bool, error) {
	if a.Do != "feed/off" && a.Do != "feed/on" || a.To != nil || !slices.Contains(p.feeds, a.Of) {
		return false, refused("invalid")
	}
	was := off[a.Of]
	if a.Do == "feed/off" {
		off[a.Of] = true
	} else {
		delete(off, a.Of)
	}
	return was != off[a.Of], nil
}

// do has an act, which apply takes, come to something: now, or late. It requires p.mu.
func (p *Plant) do(at time.Time, a plantapi.Act, id int) {
	p.bring(outcome{due: at, act: a, id: id})
}

// bring requires p.mu.
func (p *Plant) bring(o outcome) {
	if !p.stretch {
		p.come(o)
		return
	}
	o.due = o.due.Add(lag)
	i := slices.IndexFunc(p.coming, func(other outcome) bool { return other.due.After(o.due) })
	if i < 0 {
		i = len(p.coming)
	}
	p.coming = slices.Insert(p.coming, i, o)
	p.wake(o.due)
}

// come requires p.mu.
func (p *Plant) come(o outcome) {
	if o.told != nil {
		maps.Copy(p.Told, o.told)
		return
	}
	if changed, _ := p.apply(p.Off, o.act); !changed {
		return
	}
	all := []plantapi.Change{{At: o.due, Kind: plantapi.ChangeAct, Key: o.act.Do, Of: o.act.Of, ActID: o.id}}
	if p.stretch {
		all = append(all, plantapi.Change{At: o.due, Kind: unknown, Key: unknown, Reason: unknown})
	}
	p.log.Append(all...)
}

// Do does an act now.
func (p *Plant) Do(_ context.Context, a plantapi.Act) (plantapi.Done, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return plantapi.Done{}, err
	}
	if _, err := p.apply(map[string]bool{}, a); err != nil {
		return plantapi.Done{}, err
	}
	now := p.now()
	p.do(now, a, 0)
	return plantapi.Done{At: now}, nil
}

// Later has an act done after a time.
func (p *Plant) Later(_ context.Context, after time.Duration, a plantapi.Act) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return 0, err
	}
	if _, err := p.apply(map[string]bool{}, a); err != nil {
		return 0, err
	}
	id := p.nextID
	p.nextID++
	p.wait(waiting{ID: id, Due: p.now().Add(after), Act: a})
	return id, nil
}

// wait requires p.mu.
func (p *Plant) wait(w waiting) {
	i := slices.IndexFunc(p.Waiting, func(other waiting) bool { return other.Due.After(w.Due) })
	if i < 0 {
		i = len(p.Waiting)
	}
	p.Waiting = slices.Insert(p.Waiting, i, w)
	p.wake(w.Due)
}

// wake has the fake look at an instant at what is due. It requires p.mu.
func (p *Plant) wake(at time.Time) {
	timer := p.clock.NewTimerAt(at)
	p.timers.Go(func() {
		defer timer.Stop()
		select {
		case <-timer.C():
			p.mu.Lock()
			defer p.mu.Unlock()
			p.reach(p.now())
		case <-p.closed:
		}
	})
}

// reach does what is due by an instant. It requires p.mu.
func (p *Plant) reach(at time.Time) {
	for len(p.Waiting) > 0 && !p.Waiting[0].Due.After(at) {
		w := p.Waiting[0]
		p.Waiting = p.Waiting[1:]
		p.do(w.Due, w.Act, w.ID)
	}
	for len(p.coming) > 0 && !p.coming[0].due.After(at) {
		o := p.coming[0]
		p.coming = p.coming[1:]
		p.come(o)
	}
}

// Schedule is the acts that wait.
func (p *Plant) Schedule(context.Context) (plantapi.Schedule, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return plantapi.Schedule{}, err
	}
	s := plantapi.Schedule{Now: p.now(), Entries: []plantapi.Entry{}}
	for _, w := range p.Waiting {
		s.Entries = append(s.Entries, plantapi.Entry{ID: w.ID, Due: w.Due, Acts: []plantapi.Act{w.Act}})
	}
	return s, nil
}

// Cancel takes back an act that waits.
func (p *Plant) Cancel(_ context.Context, id int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return err
	}
	if i := slices.IndexFunc(p.Waiting, func(w waiting) bool { return w.ID == id }); i >= 0 {
		p.Waiting = slices.Delete(p.Waiting, i, i+1)
		return nil
	}
	if id > 0 && id < p.nextID {
		return refused("not-pending")
	}
	return refused("no-entry")
}

// Changes is what happened after a number.
func (p *Plant) Changes(ctx context.Context, after uint64, wait time.Duration) (plantapi.Changes, error) {
	q := eventlog.Query{After: after}
	q.Wait.Duration = wait
	c, err := p.log.Answer(ctx, nil, q)
	if err != nil {
		return plantapi.Changes{}, refused("bad-body")
	}
	return plantapi.Changes{Run: c.Run, Changes: c.Events, Seq: c.Next, Whole: c.Whole}, nil
}

// Load replaces the plant.
func (p *Plant) Load(_ context.Context, in plantapi.Load) (plantapi.Loaded, error) {
	l, err := read(in.Plant)
	if err != nil {
		return plantapi.Loaded{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	of := plantapi.Loaded{Feeds: l.feeds, Devices: l.devices, Rooms: l.rooms, Outside: []string{}, Carried: !in.Anew && !p.empty,
		Kept: []string{}, New: []string{}, Gone: []string{}, Other: []string{}}
	if in.Anew || p.empty {
		p.state, p.coming = begin(l), nil
	} else {
		was, is := p.things(), l.things()
		for _, thing := range is {
			if slices.Contains(was, thing) {
				of.Kept = append(of.Kept, thing)
			} else {
				of.New = append(of.New, thing)
			}
		}
		for _, thing := range was {
			if !slices.Contains(is, thing) {
				of.Gone = append(of.Gone, thing)
			}
		}
		p.carry(l)
	}
	p.layout, p.empty = l, false
	p.log.Append(plantapi.Change{At: p.now(), Kind: plantapi.ChangeLoaded})
	for _, name := range l.devices {
		if l.outside[name] {
			of.Outside = append(of.Outside, name)
		}
	}
	return of, nil
}

// things is all that there is, each as kind and name.
func (l layout) things() (all []string) {
	for kind, names := range map[string][]string{"feed": l.feeds, "device": l.devices, "room": l.rooms} {
		for _, name := range names {
			all = append(all, kind+" "+name)
		}
	}
	slices.Sort(all)
	return all
}

// carry takes what is off, what was told and what waits over to a plant, as far as it has the things. It requires p.mu.
func (p *Plant) carry(l layout) {
	s := begin(l)
	s.Seconds = p.Seconds
	gone := func(feed string) bool { return !slices.Contains(l.feeds, feed) }
	for feed := range p.Off {
		if !gone(feed) {
			s.Off[feed] = true
		}
	}
	for name, out := range p.Told {
		if l.outside[name] && len(out.Feeds) == len(l.cords[name]) {
			s.Told[name] = out
		}
	}
	s.Waiting = slices.DeleteFunc(p.Waiting, func(w waiting) bool { return gone(w.Act.Of) })
	p.coming = slices.DeleteFunc(p.coming, func(o outcome) bool { return o.told != nil || gone(o.act.Of) })
	p.state = s
}

// tell says whether devices outside can do as told. It requires p.mu.
func (p *Plant) tell(told map[string]edgeapi.Out) error {
	for name, out := range told {
		if !p.outside[name] || len(out.Feeds) != len(p.cords[name]) {
			return refused("invalid")
		}
	}
	return nil
}

// Tell says what devices outside do, of one that goes by itself.
func (p *Plant) Tell(_ context.Context, told map[string]edgeapi.Out) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.driven != nil && !p.lined {
		return refused("driven")
	}
	if err := p.tell(told); err != nil {
		return err
	}
	p.bring(outcome{due: p.now(), told: told})
	return nil
}

// Step is a step of a driven one.
func (p *Plant) Step(_ context.Context, in plantapi.Step) (plantapi.Stepped, error) {
	if p.driven == nil {
		return plantapi.Stepped{}, refused("not-driven")
	}
	if p.noSteps {
		return plantapi.Stepped{}, refused(unknown)
	}
	body, err := json.Marshal(in)
	if err != nil {
		return plantapi.Stepped{}, refused("bad-body")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return plantapi.Stepped{}, err
	}
	if in.Number == p.number && p.number > 0 && bytes.Equal(body, p.body) {
		return p.answer, nil
	}
	if in.Number != p.number+1 {
		return plantapi.Stepped{}, &plantapi.Refusal{Reason: "out-of-step", Expected: p.number + 1}
	}
	if err := p.tell(in.Told); err != nil {
		return plantapi.Stepped{}, err
	}
	off := map[string]bool{}
	for _, a := range in.Acts {
		if _, err := p.apply(off, a); err != nil {
			return plantapi.Stepped{}, err
		}
	}
	if err := p.driven.Step(0); err != nil { // which ends a line
		return plantapi.Stepped{}, err
	}
	p.lined, p.begun = false, true
	for _, a := range in.Acts {
		p.do(p.now(), a, 0)
	}
	if len(in.Told) > 0 {
		p.bring(outcome{due: p.now(), told: in.Told})
	}
	length := time.Duration(float64(in.Seconds * float64(time.Second)))
	p.reach(p.now().Add(length))
	if err := p.driven.Step(length); err != nil {
		return plantapi.Stepped{}, refused("bad-body")
	}
	p.Seconds += in.Seconds
	a := plantapi.Stepped{Number: in.Number, Now: p.now(), Seconds: p.Seconds, Seq: p.log.Last(), Outside: p.beside(),
		Feeds: map[string]bool{}, Pumps: map[string]int{}, Events: []plant.Event{}}
	if p.stretch {
		a.Events = append(a.Events, plant.Event{At: p.Seconds, What: unknown, Of: unknown})
	}
	for _, name := range p.feeds {
		a.Feeds[name] = !p.Off[name]
	}
	p.number, p.body, p.answer = in.Number, body, a
	return a, nil
}

// WhatIf says what would have power after some acts.
func (p *Plant) WhatIf(_ context.Context, acts ...plantapi.Act) (plantapi.Would, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return plantapi.Would{}, err
	}
	off := maps.Clone(p.Off)
	for _, a := range acts {
		if _, err := p.apply(off, a); err != nil {
			return plantapi.Would{}, err
		}
	}
	w := plantapi.Would{Feeds: map[string]bool{}, Devices: map[string]bool{}, Pumps: map[string]int{}}
	for _, name := range p.feeds {
		w.Feeds[name] = !off[name]
	}
	for _, name := range p.devices {
		w.Devices[name] = p.live(name, off)
	}
	return w, nil
}

// Snapshot is all of the plant at one instant.
func (p *Plant) Snapshot(context.Context) (plantapi.Taken, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return plantapi.Taken{}, err
	}
	if p.stretch {
		return plantapi.Taken{}, refused(unknown)
	}
	now, s := p.now(), p.state
	s.Waiting = slices.Clone(s.Waiting)
	for i := range s.Waiting {
		s.Waiting[i].Left = max(0, s.Waiting[i].Due.Sub(now))
	}
	b, err := json.Marshal(s)
	return plantapi.Taken{Snapshot: b, At: now, Seq: p.log.Last()}, err
}

// take requires p.mu.
func (p *Plant) take(b []byte) (s state, err error) {
	if p.stretch {
		return s, refused(unknown)
	}
	if json.Unmarshal(b, &s) != nil || s.Of == "" {
		return s, refused("not-snapshot")
	}
	if s.Of != p.Of {
		return s, refused("other-site")
	}
	return s, nil
}

// Check refuses what Restore would refuse.
func (p *Plant) Check(_ context.Context, b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return err
	}
	_, err := p.take(b)
	return err
}

// Restore has the plant be as in a snapshot.
func (p *Plant) Restore(_ context.Context, b []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.planted(); err != nil {
		return err
	}
	s, err := p.take(b)
	if err != nil {
		return err
	}
	now, waits := p.now(), s.Waiting
	s.Waiting = nil
	p.state = s
	for _, w := range waits {
		w.Due = now.Add(w.Left)
		p.wait(w)
		p.nextID = max(p.nextID, w.ID+1)
	}
	p.log.Append(plantapi.Change{At: now, Kind: plantapi.ChangeRestored})
	return nil
}
