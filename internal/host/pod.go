// SPDX-License-Identifier: Apache-2.0

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sineferro/libhootl/api/driven"
	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/api/validity"

	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
	"github.com/sineferro/updraft/room"
)

// Pod is a part of a plant that a hall elsewhere drives. It is empty until that says what it is, and safe for concurrent use.
type Pod struct {
	c     Config // Plant and Driven are not used
	log   *eventlog.Log[plantapi.Change]
	again chan struct{} // has Run look at the time anew

	mu    sync.Mutex
	of    podapi.For    // whose it is
	run   *plant.PodRun // nil before the first load
	step  uint64        // of the hall, that it is in
	was   plant.PodPart // as it was before that
	scale float64       // of the hall
	heard time.Time     // by Base
	why   validity.Reasons
	steps driven.Steps[podapi.Answer] // its rounds
	cut   string                      // the plant and parts that split is of
	split *plant.Split
}

// NewPod is a pod that waits for its hall.
func NewPod(c Config) *Pod {
	return &Pod{c: c, again: make(chan struct{}, 1), heard: c.Base.Now(),
		log: eventlog.New(keptChanges, func(e *plantapi.Change, seq uint64) { e.Seq = seq })}
}

// Run looks after the hall until ctx ends. While that is lost the pod goes on alone as fast as the hall did, and stands if that
// was stepped, as then nobody knows the time.
func (p *Pod) Run(ctx context.Context) {
	for {
		timer := p.c.Base.NewTimer(p.alone())
		select {
		case <-timer.C():
		case <-p.again:
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
			return
		}
	}
}

// alone does what is due while no hall is heard, and returns when to look again.
func (p *Pod) alone() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.c.Base.Now()
	if left := p.c.ParentTimeout - now.Sub(p.heard); left > 0 {
		return left
	}
	lost := slices.Contains(p.why.Now(), NoParent)
	if !lost && p.run != nil {
		p.why.Raise(p.log.Append(plantapi.Change{At: now.UTC(), Kind: plantapi.ChangeHallLost}), NoParent)
	}
	if p.run == nil || p.scale == 0 {
		return p.c.ParentTimeout
	}
	length := every(p.scale)
	if lost {
		events, err := p.run.Alone(length.Seconds())
		if err != nil {
			return p.c.ParentTimeout
		}
		p.tell(now, events)
	}
	return time.Duration(float64(float64(length) / p.scale))
}

// hears requires p.mu.
func (p *Pod) hears() {
	p.heard = p.c.Base.Now()
	if slices.Contains(p.why.Now(), NoParent) {
		p.why.End(p.log.Append(plantapi.Change{At: p.heard.UTC(), Kind: plantapi.ChangeHallBack}), NoParent)
	}
	select {
	case p.again <- struct{}{}:
	default:
	}
}

// tell requires p.mu.
func (p *Pod) tell(now time.Time, events []plant.Event) {
	for _, e := range events {
		p.log.Append(plantapi.Change{At: now.UTC(), Kind: plantapi.ChangeEvent, Key: string(e.What), Of: e.Of,
			Pressure: e.Pressure})
	}
}

// Why a pod refuses a hall, beside what a Host has.
const (
	OtherHall = "other-hall"
	OtherPart = "other-part"
)

// taken refuses another hall as long as that of the pod is heard. It requires p.mu.
func (p *Pod) taken(by podapi.For) error {
	if p.of.Hall != "" && p.of.Hall != by.Hall && p.c.Base.Now().Sub(p.heard) < p.c.ParentTimeout {
		return refused(OtherHall, nil)
	}
	return nil
}

// is refuses what is for another pod. It requires p.mu.
func (p *Pod) is(whom podapi.For) error {
	if p.run == nil {
		return refused("no-pod", nil)
	}
	if err := p.taken(whom); err != nil {
		return err
	}
	if p.of != whom {
		return refused(OtherPart, nil)
	}
	return nil
}

// Hears is a hall that says that it is there, or that it ends. It is there also if it goes by a load of before, as it does while
// another pod is loaded.
func (p *Pod) Hears(h podapi.Hears) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run != nil && p.of.Hall == h.Hall && p.of.Pod == h.Pod {
		p.hears()
	}
	if err := p.is(h.For); err != nil {
		return err
	}
	p.scale = h.Scale
	p.hears()
	if h.Over {
		p.of.Hall, p.heard = "", p.heard.Add(-p.c.ParentTimeout)
	}
	return nil
}

// repeats tells whether a load is the last one again, which does nothing, as the pod may have gone on since. It refuses one that
// is older or of a hall that does not have the pod. It requires p.mu.
func (p *Pod) repeats(l podapi.For) (again bool, err error) {
	if err := p.taken(l); err != nil || p.of.Hall != l.Hall || l.Load > p.of.Load {
		return false, err
	}
	if p.of != l {
		return false, refused(OtherPart, nil)
	}
	return true, nil
}

// Load has the pod become one of a plant. The next message has the number 1.
func (p *Pod) Load(l podapi.Load) error {
	p.mu.Lock()
	again, err := p.repeats(l.For)
	p.mu.Unlock()
	if again || err != nil {
		return err
	}
	split, err := p.splitOf(l.Plant, l.Parts)
	if err != nil {
		return refused("bad-plant", err)
	}
	run, err := split.Pod(l.Pod)
	if err != nil {
		return refused("bad-plant", err)
	}
	var part plant.PodPart
	if json.Unmarshal(l.Part, &part) != nil || run.Become(part) != nil {
		return refused("not-snapshot", nil)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if again, err = p.repeats(l.For); again || err != nil { // another was faster
		return err
	}
	p.of, p.run, p.scale, p.steps, p.step = l.For, run, l.Scale, driven.Steps[podapi.Answer]{}, 0
	p.hears()
	p.log.Append(plantapi.Change{At: p.heard.UTC(), Kind: plantapi.ChangeLoaded, Of: l.Pod})
	return nil
}

// splitOf keeps the last one, as a pod becomes another part of the same plant with each restore, and when it is back.
func (p *Pod) splitOf(text string, parts []string) (*plant.Split, error) {
	cut := fmt.Sprintf("%q %s", parts, text)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.split != nil && p.cut == cut {
		return p.split, nil
	}
	var spec plant.Plant
	d := json.NewDecoder(strings.NewReader(text))
	d.DisallowUnknownFields()
	if err := d.Decode(&spec); err != nil {
		return nil, fmt.Errorf("not a plant: %w", err)
	}
	m, err := plant.New(spec)
	if err != nil {
		return nil, err
	}
	split, err := m.Split(parts...)
	if err == nil {
		p.cut, p.split = cut, split
	}
	return split, err
}

// Round is a message within a step. Numbers and repeats are as those of Host.Step. One that is for this pod and has a right
// number is a sign of the hall, whatever comes of it.
func (p *Pod) Round(in podapi.Round) (podapi.Answer, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.is(in.For); err != nil {
		return podapi.Answer{}, err
	}
	if p.steps.Fits(in.Number) {
		p.scale = in.Scale
		p.hears() // before what this brings
	}
	ran := false
	body := struct {
		Step uint64
		Do   string
		Said json.RawMessage
	}{in.Step, in.Do, in.Said}
	a, err := p.steps.Do(in.Number, body, func() (podapi.Answer, error) {
		ran = true
		return p.round(in)
	})
	if no, is := errors.AsType[driven.WrongNumber](err); is {
		return a, &Refused{Word: driven.OutOfStep, Expected: no.Expected}
	}
	if err != nil && !ran {
		return a, refused("bad-body", nil) // what is said is not JSON
	}
	p.heard = p.c.Base.Now()
	return a, err
}

// round requires p.mu.
func (p *Pod) round(in podapi.Round) (podapi.Answer, error) {
	var answer any
	var err error
	if p.step != in.Step && in.Do != podapi.Undo {
		p.step, p.was = in.Step, p.run.Part()
	}
	switch in.Do {
	case podapi.Begin:
		answer, err = said(in.Said, p.run.Begin)
	case podapi.Reply:
		answer, err = said(in.Said, p.run.Reply)
	case podapi.End:
		answer, err = said(in.Said, func(r room.Reply) (plant.Done, error) {
			done, err := p.run.End(r)
			if err == nil {
				p.tell(p.heard, done.Events)
			}
			return done, err
		})
	case podapi.Undo:
		if p.step == in.Step { // else it has not begun that one
			err = p.run.Become(p.was)
		}
	default:
		return podapi.Answer{}, refused("bad-body", nil)
	}
	if err != nil {
		return podapi.Answer{}, refused("invalid", err)
	}
	b, err := json.Marshal(answer)
	if err != nil {
		return podapi.Answer{}, err
	}
	return podapi.Answer{Number: in.Number, Said: b}, nil
}

func said[A, B any](text []byte, do func(A) (B, error)) (any, error) {
	var a A
	d := json.NewDecoder(bytes.NewReader(text))
	d.DisallowUnknownFields()
	if err := d.Decode(&a); err != nil {
		return nil, plant.ErrStep
	}
	return do(a)
}

// Part is what the pod has.
func (p *Pod) Part() (podapi.Pod, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run == nil {
		return podapi.Pod{}, nil
	}
	b, err := json.Marshal(p.run.Part())
	return podapi.Pod{For: p.of, Seconds: p.run.Seconds(), Part: b}, err
}

// Status is the service. It is a driven one.
func (p *Pod) Status() plantapi.Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	st := plantapi.Status{Run: p.log.Run(), Mode: plantapi.Driven, Now: p.c.Base.Now().UTC(), Seq: p.log.Last(),
		Why: append([]string{}, p.why.Now()...), WhyBefore: p.why.Ended(), StandIns: []string{}, Step: p.steps.Last()}
	if st.Valid = len(st.Why) == 0; !st.Valid {
		st.Scale = p.scale // it goes on alone
	}
	return st
}

// Changes is what happened, for who follows it.
func (p *Pod) Changes(ctx context.Context, q eventlog.Query) (eventlog.Changes[plantapi.Change], error) {
	return p.log.Answer(ctx, p.c.Base, q)
}
