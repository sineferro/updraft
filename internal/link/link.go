// SPDX-License-Identifier: Apache-2.0

// Package link asks the devices that a plant has in other programs, by package edgeapi. Each device has a goroutine of its own
// with one request at a time, so that none waits for another, and whoever has the plant never waits in Post or Heard.
package link

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
)

// Device is what a link asks, as edgeapi.Client does.
type Device interface {
	Edge(ctx context.Context) (edgeapi.Edge, error)
	Step(ctx context.Context, s edgeapi.Step) (edgeapi.Stepped, error)
	Leave(ctx context.Context, driver string) error
}

// The states of a link.
const (
	Waits  = "waits"  // no answer yet, or somebody else has the device
	Linked = "linked" // it answers
	Lost   = "lost"   // no good answer for the timeout
)

// Why a link is not Linked, beside edgeapi.OtherDriver and edgeapi.NoEdge.
const (
	NoAnswer  = "no-answer"
	BadAnswer = "bad-answer"
	OtherForm = "other-form" // it has other cords or circuits than in the plant
	NoCap     = "no-cap"     // a program of the plant caps it, and it takes no cap
	// SameDevice is of a process that another link has already, by another address.
	SameDevice = "same-device"
	Refused    = "refused"
)

// The kinds of a Change.
const (
	KindLost  = "link-lost"
	KindApart = "apart" // its time goes at another speed than that of the plant
)

const (
	// DefaultTimeout is how long a device may give no good answer before it is lost. Invented.
	DefaultTimeout = 2 * time.Second
	// Alive is how often a device that has nothing new to hear is asked all the same. Invented.
	Alive = 5 * time.Second
	again = time.Second // between the tries of a lost one
)

// Message is what a device is to be given.
type Message struct {
	At      time.Time // of the plant
	Seconds float64   // that have passed since the message before
	Scale   *float64  // of the plant, nil if that is stepped
	Power   []bool
	In      edgeapi.In
	Cap     *float64
}

// Heard is what is known of a device.
type Heard struct {
	State, Why string
	Out        *edgeapi.Out // of the last good answer, nil before the first
	At         time.Time    // of the plant, of the message that Out answers
	Scale      float64      // of the device, then
	Apart      bool
}

// Change is a link that is lost or back, or whose device goes apart in time or no longer does.
type Change struct {
	Name, Kind string
	On         bool
	Any        bool // whether that holds of any link of the set
}

// Config is what the links of a Set share.
type Config struct {
	Clock   clock.Clock // of the computer
	Driver  string      // who drives, another text for each run
	Timeout time.Duration
	// Changed is told in order, while the set is locked: it must not call the set.
	Changed func(Change)
	Log     *slog.Logger
}

// Set is the links of a plant, by the names of its devices. It is safe for concurrent use.
type Set struct {
	c    Config
	mu   sync.Mutex
	cond sync.Cond
	all  map[string]*one
}

type one struct {
	set    *Set
	name   string
	device Device
	life   context.Context
	end    func()
	done   chan struct{}
	news   chan struct{}

	// Guarded by set.mu.
	next    *Message // that has not been sent
	busy    bool     // with a message that was taken from next
	heard   Heard
	overdue bool
	process string      // the run that its device told, "" if another link has that process
	limit   clock.Timer // until it is overdue
	tries   uint64      // which limit that is
}

// New is a set that asks its devices. Close ends it.
func New(c Config, devices map[string]Device) *Set {
	c.Timeout = cmp.Or(c.Timeout, DefaultTimeout)
	s := &Set{c: c, all: map[string]*one{}}
	s.cond.L = &s.mu
	for name, d := range devices {
		o := &one{set: s, name: name, device: d, done: make(chan struct{}), news: make(chan struct{}, 1)}
		o.life, o.end = context.WithCancel(context.Background())
		s.all[name] = o
		go o.run()
	}
	return s
}

// Names are those of the links, sorted.
func (s *Set) Names() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.all))
}

// Post says what devices are to be given from now on. What one of them has not been sent yet is replaced, but for the time
// that has passed, which adds up.
func (s *Set) Post(messages map[string]Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, m := range messages {
		o := s.all[name]
		if o == nil {
			continue
		}
		if o.next != nil {
			m.Seconds = min(m.Seconds+o.next.Seconds, edgeapi.MaxSeconds)
		}
		o.next = &m
		select {
		case o.news <- struct{}{}:
		default:
		}
	}
}

// Wait returns once each device has answered all that was posted, or is lost, or ctx ends.
func (s *Set) Wait(ctx context.Context) {
	defer context.AfterFunc(ctx, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cond.Broadcast()
	})()
	s.mu.Lock()
	defer s.mu.Unlock()
	for ctx.Err() == nil && s.owed() {
		s.cond.Wait()
	}
}

// owed requires s.mu.
func (s *Set) owed() bool {
	for _, o := range s.all {
		if !o.overdue && (o.busy || o.next != nil) {
			return true
		}
	}
	return false
}

// Heard is what is known of each device.
func (s *Set) Heard() map[string]Heard {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := make(map[string]Heard, len(s.all))
	for name, o := range s.all {
		h := o.heard
		switch {
		case h.Why == edgeapi.OtherDriver:
			h.State = Waits
		case o.overdue:
			h.State = Lost
		case h.Out == nil:
			h.State = Waits
		default:
			h.State, h.Why = Linked, ""
		}
		all[name] = h
	}
	return all
}

// Drop lets go of links, and of their devices.
func (s *Set) Drop(names ...string) {
	s.mu.Lock()
	var gone []*one
	for _, name := range names {
		if o := s.all[name]; o != nil {
			gone = append(gone, o)
			delete(s.all, name)
			o.stop()
			if o.overdue {
				s.changed(o, KindLost, false)
			}
			if o.heard.Apart {
				s.changed(o, KindApart, false)
			}
		}
	}
	s.cond.Broadcast()
	s.mu.Unlock()
	var wg sync.WaitGroup
	for _, o := range gone {
		wg.Go(o.leave)
	}
	wg.Wait()
}

// Close drops all links.
func (s *Set) Close() { s.Drop(s.Names()...) }

// changed requires s.mu. o may be gone from the set.
func (s *Set) changed(o *one, kind string, on bool) {
	c := Change{Name: o.name, Kind: kind, On: on}
	for _, other := range s.all {
		c.Any = c.Any || kind == KindLost && other.overdue || kind == KindApart && other.heard.Apart
	}
	if s.c.Changed != nil {
		s.c.Changed(c)
	}
}

// stop requires s.mu.
func (o *one) stop() {
	o.end()
	o.tries++
	if o.limit != nil {
		o.limit.Stop()
		o.limit = nil
	}
}

// leave lets go of a device that has a message of ours.
func (o *one) leave() {
	<-o.done
	if o.heard.Out == nil {
		return
	}
	ctx, cancel := o.within(context.Background())
	defer cancel()
	if err := o.device.Leave(ctx, o.set.c.Driver); err != nil {
		o.set.c.Log.Warn("a device was not let go", "device", o.name, "error", err)
	}
}

// within ends a request that takes the timeout.
func (o *one) within(of context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(of)
	timer := o.set.c.Clock.AfterFunc(o.set.c.Timeout, cancel)
	return ctx, func() { timer.Stop(); cancel() }
}

// asking is what the goroutine of a link has in hand.
type asking struct {
	edge   *edgeapi.Edge // nil until it is asked, and again after what does not fit it
	number uint64        // of the next step
	sent   *edgeapi.Step // that has no good answer, and is sent again as it is
	of     Message       // that sent is of
	last   *Message      // that was answered
}

func (o *one) run() {
	defer close(o.done)
	a := asking{number: 1}
	for o.life.Err() == nil {
		if a.sent == nil && !o.take(&a) {
			o.idle(&a)
			continue
		}
		if why, atOnce := o.ask(&a); why != "" {
			a.edge = nil // it may be another process by now, which another link has
			o.failed(why, atOnce)
			o.pause()
		}
	}
}

// take has the next message in hand, if there is one.
func (o *one) take(a *asking) bool {
	o.set.mu.Lock()
	defer o.set.mu.Unlock()
	if o.next == nil {
		return false
	}
	a.of, o.next, o.busy = *o.next, nil, true
	a.sent = &edgeapi.Step{Driver: o.set.c.Driver, Seconds: a.of.Seconds, Scale: a.of.Scale, Power: a.of.Power, In: a.of.In,
		Cap: a.of.Cap}
	return true
}

// idle waits for news, and asks after some time with what was said last.
func (o *one) idle(a *asking) {
	timer := o.set.c.Clock.NewTimer(Alive)
	defer timer.Stop()
	select {
	case <-o.news:
	case <-o.life.Done():
	case <-timer.C():
		o.set.mu.Lock()
		defer o.set.mu.Unlock()
		if a.last != nil && o.next == nil {
			m := *a.last
			m.Seconds = 0
			o.next = &m
		}
	}
}

// pause waits before the next try: a short time while the device may still answer in time.
func (o *one) pause() {
	o.set.mu.Lock()
	wait := o.set.c.Timeout / 8
	if o.overdue {
		wait = again
	}
	o.set.mu.Unlock()
	timer := o.set.c.Clock.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C():
	case <-o.life.Done():
	}
}

// claim takes the run of a device for a link, unless another has it and is not lost.
func (o *one) claim(run string) bool {
	o.set.mu.Lock()
	defer o.set.mu.Unlock()
	o.process = ""
	for _, other := range o.set.all {
		if run != "" && other.process == run && !other.overdue {
			return false
		}
	}
	o.process = run
	return true
}

// ask sends what is in hand, and gives why that came to nothing, and whether the device is lost by that at once.
func (o *one) ask(a *asking) (why string, atOnce bool) {
	o.arm()
	if a.edge == nil {
		ctx, cancel := o.within(o.life)
		defer cancel()
		of, err := o.device.Edge(ctx)
		if err != nil {
			return whyOf(err), false
		}
		if of.Check() != nil {
			return BadAnswer, true
		}
		if !o.claim(of.Run) {
			return SameDevice, true
		}
		a.edge = &of
	}
	for first := true; ; first = false {
		a.sent.Number = a.number
		if a.sent.Cap != nil && !a.edge.TakesCap {
			o.putBack(a, a.of.Seconds)
			return NoCap, true
		}
		if a.sent.Check(*a.edge) != nil {
			o.putBack(a, a.of.Seconds)
			return OtherForm, true
		}
		ctx, cancel := o.within(o.life)
		got, err := o.device.Step(ctx, *a.sent)
		cancel()
		no, refused := errors.AsType[*edgeapi.Refusal](err)
		switch {
		case refused && no.Reason == edgeapi.OutOfStep && first:
			a.number = no.Expected
			continue
		case refused && no.Reason != edgeapi.OtherDriver && no.Reason != edgeapi.OutOfStep:
			o.putBack(a, a.of.Seconds)
			return whyOf(err), false
		case err != nil:
			return whyOf(err), false
		case got.Check(*a.sent, *a.edge) != nil:
			a.number++
			o.putBack(a, 0) // it has passed that time
			return BadAnswer, true
		}
		o.answered(a, got)
		return "", false
	}
}

func whyOf(err error) string {
	no, refused := errors.AsType[*edgeapi.Refusal](err)
	switch {
	case !refused:
		return NoAnswer
	case no.Reason == edgeapi.OtherDriver || no.Reason == edgeapi.NoEdge:
		return no.Reason
	}
	return Refused
}

// putBack has a message that cannot be sent as it is wait for the next try, with what has come since in its place.
func (o *one) putBack(a *asking, seconds float64) {
	o.set.mu.Lock()
	defer o.set.mu.Unlock()
	m := a.of
	if o.next != nil {
		m = *o.next
		seconds += m.Seconds
	}
	m.Seconds = min(seconds, edgeapi.MaxSeconds)
	o.next, o.busy = &m, false
	a.sent, a.edge = nil, nil
}

// arm starts the time in which there has to be a good answer, if it does not run.
func (o *one) arm() {
	o.set.mu.Lock()
	defer o.set.mu.Unlock()
	if o.limit != nil || o.overdue || o.life.Err() != nil {
		return
	}
	tries := o.tries
	o.limit = o.set.c.Clock.AfterFunc(o.set.c.Timeout, func() {
		o.set.mu.Lock()
		defer o.set.mu.Unlock()
		if tries == o.tries {
			o.lapse()
		}
	})
}

// lapse requires set.mu.
func (o *one) lapse() {
	if !o.overdue && o.life.Err() == nil {
		o.overdue = true
		o.set.changed(o, KindLost, true)
		o.set.cond.Broadcast()
	}
}

func (o *one) failed(why string, atOnce bool) {
	o.set.mu.Lock()
	defer o.set.mu.Unlock()
	o.heard.Why = why
	if atOnce {
		o.lapse()
	}
}

func (o *one) answered(a *asking, got edgeapi.Stepped) {
	o.set.mu.Lock()
	defer o.set.mu.Unlock()
	m := a.of
	a.number, a.sent, a.last = a.number+1, nil, &m
	if o.life.Err() != nil {
		return
	}
	o.tries++
	if o.limit != nil {
		o.limit.Stop()
		o.limit = nil
	}
	apart := got.Mode == edgeapi.Free && (m.Scale == nil || got.Scale != *m.Scale)
	was, wasApart := o.overdue, o.heard.Apart
	o.busy, o.overdue = false, false
	o.heard = Heard{Out: &got.Out, At: m.At, Scale: got.Scale, Apart: apart}
	if was {
		o.set.changed(o, KindLost, false)
	}
	if apart != wasApart {
		o.set.changed(o, KindApart, apart)
	}
	o.set.cond.Broadcast()
}
