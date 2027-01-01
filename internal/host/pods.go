// SPDX-License-Identifier: Apache-2.0

package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
	"github.com/sineferro/updraft/room"
)

// PodLost is why a run is not valid while a pod does not answer.
const PodLost = "pod-lost"

// ErrTaken is why a host does not start while another hall has one of its pods, as one that was killed has for a while.
var ErrTaken = errors.New("another hall has it")

// PodServer is what a hall asks of a pod. *podapi.Client is one.
type PodServer interface {
	Load(context.Context, podapi.Load) error
	Round(context.Context, podapi.Round) (podapi.Answer, error)
	Hears(context.Context, podapi.Hears) error
	Pod(context.Context) (podapi.Pod, error)
}

// pods are those of a plant that is split. A host without them is a whole plant, and has nil. What is here requires the lock of
// the host. Only the hall's own state is up to date at any time: collect brings that of the pods.
type pods struct {
	h     *Host
	of    string   // the digest of the plant
	plant string   // as JSON
	parts []string // by name, in the order of all
	split *plant.Split
	hall  *plant.Hall
	all   []*podAway
	stale bool // the pods have gone on since all were collected
	// Of the step that the host is in:
	step  uint64  // its number, which each has of its own, also one that comes to nothing
	moved bool    // pods have gone on in it
	scale float64 // how fast the hall goes once it has ended
	back  func()  // has the hall forget what it learnt in it
}

type podAway struct {
	name   string
	at     PodServer
	whom   podapi.For
	number uint64
	lost   bool
	was    bool      // lost when the step or the load began
	anew   bool      // what it has may be of something that came to nothing, so once back it goes on from what the hall has
	why    error     // that it is lost
	seen   time.Time // the instant of what the hall shows of it
}

// split is a plant cut into those of its parts that the host was given places for, or nil for none.
func (h *Host) split(m *plant.Model, spec *plant.Plant) (*pods, error) {
	at := map[string]PodServer{}
	for _, said := range slices.SortedFunc(maps.Keys(h.c.Pods), plant.Natural) {
		name, err := m.PartName(said)
		if errors.Is(err, plant.ErrNoPart) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if at[name] != nil {
			return nil, fmt.Errorf("the pod %s has two places", name)
		}
		at[name] = h.c.Pods[said]
	}
	if len(at) == 0 {
		return nil, nil
	}
	sp, err := m.Split(slices.Collect(maps.Keys(at))...)
	if err != nil {
		return nil, err
	}
	text, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}
	p := &pods{h: h, of: m.Start(startsAt).Of, plant: string(text), parts: sp.Parts(), split: sp}
	for _, name := range p.parts {
		p.all = append(p.all, &podAway{name: name, at: at[name]})
	}
	p.hall = sp.Hall(p)
	return p, nil
}

// toAll asks all pods that are not lost at once. One that fails is asked once more with the same, and then it is lost.
func (p *pods) toAll(do func(ctx context.Context, n int, one *podAway) error) {
	failed := make([]error, len(p.all))
	var wg sync.WaitGroup
	for n, one := range p.all {
		if one.lost {
			continue
		}
		wg.Go(func() {
			for range 2 {
				ctx, cancel := context.WithTimeout(p.h.life, p.h.c.PodTimeout)
				failed[n] = do(ctx, n, one)
				cancel()
				if _, refusal := errors.AsType[*plantapi.Refusal](failed[n]); failed[n] == nil || refusal {
					return
				}
			}
		})
	}
	wg.Wait()
	for n, one := range p.all {
		if failed[n] != nil {
			p.lose(one, failed[n])
		}
	}
}

// lose has the status say so at once, also in the middle of a step.
func (p *pods) lose(one *podAway, why error) {
	one.lost, one.why = true, why
	if one.was { // it has been told
		p.h.note(func(uint64) { p.h.tells() })
		return
	}
	p.h.note(func(seq uint64) { p.h.why.Raise(seq, PodLost); p.h.tells() },
		plantapi.Change{At: p.h.clock.Now(), Kind: plantapi.ChangePodLost, Of: one.name})
}

// Lose is for a pod that answers nonsense.
func (p *pods) Lose(n int) { p.lose(p.all[n], errors.New("its answer does not fit")) }

// tells writes down which pods there are and which are lost. It requires h.mu and that of the ledger.
func (h *Host) tells() {
	h.lost, h.ledger.pods = h.anyLost(), map[PodServer]podNow{}
	if h.pods != nil {
		for _, one := range h.pods.all {
			h.ledger.pods[one.at] = podNow{one.whom, one.lost}
		}
	}
}

func round[A, B any](p *pods, do string, given []*A) ([]*B, error) {
	all := make([]*B, len(given))
	for n, one := range p.all {
		if given[n] != nil && !one.lost {
			one.number++
		}
	}
	p.toAll(func(ctx context.Context, n int, one *podAway) error {
		if given[n] == nil {
			return nil
		}
		b, err := json.Marshal(given[n])
		if err != nil {
			return err
		}
		answer, err := one.at.Round(ctx,
			podapi.Round{For: one.whom, Number: one.number, Step: p.step, Do: do, Scale: p.scale, Said: b})
		if err != nil {
			return err
		}
		got := new(B)
		if err := json.Unmarshal(answer.Said, got); err != nil || answer.Number != one.number {
			return &plantapi.Refusal{Reason: "bad-body"}
		}
		all[n] = got
		return nil
	})
	return all, nil
}

// Begin, Reply and End make the pods a plant.Far.
func (p *pods) Begin(all []*plant.Begin) ([]*plant.Report, error) {
	p.stale = true
	return round[plant.Begin, plant.Report](p, podapi.Begin, all)
}

// Reply is the second message.
func (p *pods) Reply(all []*room.Reply) ([]*plant.Air, error) {
	return round[room.Reply, plant.Air](p, podapi.Reply, all)
}

// End is the last message.
func (p *pods) End(all []*room.Reply) ([]*plant.Done, error) {
	p.moved = true
	return round[room.Reply, plant.Done](p, podapi.End, all)
}

// began is for a step of the host that begins, and scale for how fast it goes once that has ended.
func (p *pods) began(scale float64) {
	if p == nil {
		return
	}
	p.h.steppings++
	p.step, p.moved, p.scale, p.back = p.h.steppings, false, scale, p.hall.Keep()
	for _, one := range p.all {
		one.was = one.lost
	}
}

// collect brings what the pods have into h.state and h.out. That of a pod that is lost is what was seen last.
func (h *Host) collect() error {
	p := h.pods
	if p == nil || !p.stale {
		return nil
	}
	parts := make([]*plant.PodPart, len(p.all))
	p.toAll(func(ctx context.Context, n int, one *podAway) error {
		part, err := p.part(ctx, one)
		if err == nil && p.split.Fits(n, part, h.state) != nil {
			err = &plantapi.Refusal{Reason: OtherPart}
		}
		if err == nil {
			parts[n] = &part
		}
		return err
	})
	s, out, err := p.hall.Collect(h.state, h.out, parts)
	if err != nil {
		return err
	}
	h.state, h.out, p.stale = s, out, false
	for n, one := range p.all {
		if parts[n] != nil {
			one.seen = h.at
		}
	}
	return nil
}

// part is what a pod has, if it is that of this hall and plant. It may be of a load before.
func (p *pods) part(ctx context.Context, one *podAway) (part plant.PodPart, err error) {
	got, err := one.at.Pod(ctx)
	got.Load = one.whom.Load
	if err == nil && (got.For != one.whom || json.Unmarshal(got.Part, &part) != nil) {
		err = &plantapi.Refusal{Reason: OtherPart}
	}
	return part, err
}

// spread has the pods go on from h.state, which has all of the plant. An error says which do not. These are lost.
func (h *Host) spread() error {
	p := h.pods
	if p == nil {
		return nil
	}
	parts, err := p.hall.Start(h.state, h.out)
	if err != nil {
		return err
	}
	h.loads++
	p.toAll(func(ctx context.Context, n int, one *podAway) error { return p.load(ctx, one, parts[n]) })
	p.stale = false
	for _, one := range p.all {
		if one.anew, one.was = one.lost, one.lost; !one.lost { // one that is may still do it, and the hall may go back
			one.seen = h.at
		}
	}
	h.note(func(uint64) { h.tells() })
	if lost := h.anyLost(); len(lost) > 0 {
		return lostPod(lost)
	}
	return nil
}

// load has a pod go on from a part, by the number that h.loads has come to.
func (p *pods) load(ctx context.Context, one *podAway, part plant.PodPart) error {
	b, err := json.Marshal(part)
	if err != nil {
		return err
	}
	one.number, one.whom = 0, podapi.For{Of: p.of, Hall: p.h.log.Run(), Pod: one.name, Load: p.h.loads}
	return one.at.Load(ctx, podapi.Load{For: one.whom, Plant: p.plant, Parts: p.parts, Part: b, Scale: p.h.scaleNow()})
}

// scaleNow is how fast the time goes by itself, 0 for a driven host that is stepped.
func (h *Host) scaleNow() float64 {
	if h.scaled == nil {
		return h.driven.Scale()
	}
	return h.scaled.Scale()
}

// anyLost names the pods that are.
func (h *Host) anyLost() (names []string) {
	if h.pods != nil {
		for _, one := range h.pods.all {
			if one.lost {
				names = append(names, one.name)
			}
		}
	}
	return names
}

func lostPod(names []string) error {
	return refused(PodLost, fmt.Errorf("without an answer: %v", names))
}

// away tells which pod that is lost has something that acts change, "" for none. An act on a job is none of them, as such a pod
// takes over the jobs once it is back.
func (h *Host) away(acts []plant.Act) string {
	if h.pods == nil || len(h.anyLost()) == 0 {
		return ""
	}
	acts = slices.DeleteFunc(slices.Clone(acts), func(a plant.Act) bool {
		return a.Do == plant.JobStop || a.Do == plant.JobStart
	})
	touched := h.pods.split.Touches(acts...)
	for n, one := range h.pods.all {
		if one.lost && touched[n] {
			return one.name
		}
	}
	return ""
}

// watch says to the pods that the hall is there until ctx ends, finds out which are not, and takes those back that are again.
// Each has a loop of its own, so that one that hangs is not in the way of the others. At the end it lets go of them.
func (h *Host) watch(ctx context.Context) {
	var all sync.WaitGroup
	for _, at := range h.c.Pods {
		all.Go(func() {
			for {
				timer := h.c.Base.NewTimer(h.c.PodEvery)
				select {
				case <-timer.C():
					h.lookAt(ctx, at)
				case <-ctx.Done():
					timer.Stop()
					h.leave(at)
					return
				}
			}
		})
	}
	all.Wait()
}

func (h *Host) known(at PodServer) (now podNow, is bool) {
	h.ledger.mu.Lock()
	defer h.ledger.mu.Unlock()
	now, is = h.ledger.pods[at]
	return now, is
}

// leave has another hall be free to take a pod at once.
func (h *Host) leave(at PodServer) {
	if now, is := h.known(at); is && !now.lost {
		h.over(at, now.whom)
	}
}

// letGo does the same for the pods of was that now has no place for. Both are either in use no more or do not change.
func (h *Host) letGo(was, now *pods) {
	if was == nil {
		return
	}
	for _, one := range was.all {
		if !one.lost && (now == nil || !slices.ContainsFunc(now.all, func(other *podAway) bool { return other.at == one.at })) {
			h.over(one.at, one.whom)
		}
	}
}

func (h *Host) over(at PodServer, whom podapi.For) {
	ctx, cancel := context.WithTimeout(context.Background(), min(time.Second, h.c.PodTimeout))
	defer cancel()
	if err := at.Hears(ctx, podapi.Hears{For: whom, Scale: h.scaleNow(), Over: true}); err != nil {
		h.c.Log.Warn("a pod does not hear that its hall ends", "pod", whom.Pod, "error", err)
	}
}

// lookAt takes the lock of the host only where something is to change, as a step may have it for long.
func (h *Host) lookAt(ctx context.Context, at PodServer) {
	was, is := h.known(at)
	if !is {
		return // the plant has nothing for it
	}
	short, cancel := context.WithTimeout(ctx, h.c.PodTimeout)
	err := at.Hears(short, podapi.Hears{For: was.whom, Scale: h.scaleNow()})
	cancel()
	_, refuses := errors.AsType[*plantapi.Refusal](err)
	if answers := err == nil || refuses; was.lost && !answers || !was.lost && err == nil {
		return
	}
	if !was.lost && refuses {
		// It may go by a load that is under way, which has the lock for as long as another pod hangs in it.
		if !h.mu.TryLock() {
			return
		}
	} else {
		h.mu.Lock()
	}
	defer h.mu.Unlock()
	if now, _ := h.known(at); now != was || ctx.Err() != nil {
		return
	}
	for n, one := range h.pods.all {
		if one.at != at {
			continue
		}
		if !one.lost {
			h.pods.lose(one, err)
		}
		if err == nil || refuses {
			h.pods.takeBack(ctx, n, one)
		}
	}
}

// takeBack has a pod go on with the hall: from what it has, or from what the hall has, and with what it missed.
func (p *pods) takeBack(ctx context.Context, n int, one *podAway) {
	h := p.h
	ctx, cancel := context.WithTimeout(ctx, h.c.PodTimeout)
	defer cancel()
	var own *plant.PodPart
	if !one.anew {
		if part, err := p.part(ctx, one); err == nil {
			own = &part
		}
	}
	part, err := p.hall.Back(n, own, h.state, h.out)
	if err != nil && own != nil {
		part, err = p.hall.Back(n, nil, h.state, h.out)
	}
	if err != nil {
		h.c.Log.Error("a pod cannot be taken back", "pod", one.name, "error", err)
		return
	}
	h.loads++
	if one.why = p.load(ctx, one, part); one.why != nil {
		h.note(func(uint64) { h.tells() })
		return
	}
	p.hall.IsBack(n, part)
	one.lost, one.was, one.anew, p.stale = false, false, false, true
	h.note(func(seq uint64) {
		if h.tells(); len(h.lost) == 0 {
			h.why.End(seq, PodLost)
		}
	}, plantapi.Change{At: h.clock.Now(), Kind: plantapi.ChangePodBack, Of: one.name})
}

// step lets time pass for the plant, whole or in parts.
func (h *Host) step(seconds float64) (plant.State, plant.Output, error) {
	if h.pods != nil {
		return h.pods.hall.Step(h.state, h.told, seconds)
	}
	return h.model.Step(h.state, h.told, seconds)
}

// undo has all be as it was before a step that came to nothing. A pod that cannot be told that goes on from what the hall has,
// once it is back.
func (h *Host) undo(was running) {
	h.running = was
	p := h.pods
	if p == nil {
		return
	}
	p.back()
	p.stale = true
	if !p.moved {
		return
	}
	all := make([]*struct{}, len(p.all))
	for n := range all {
		all[n] = &struct{}{}
	}
	round[struct{}, struct{}](p, podapi.Undo, all) //nolint:errcheck,gosec // who does not answer is lost
	for _, one := range p.all {
		one.anew = one.anew || one.lost && !one.was
	}
}

// podDefaults fills in what a config leaves out.
func (c *Config) podDefaults() {
	if c.PodTimeout <= 0 {
		c.PodTimeout = 5 * time.Second
	}
	if c.PodEvery <= 0 {
		c.PodEvery = 2 * time.Second
	}
}

// unknownPods refuses a place for what the plant that a host starts with does not have.
func (h *Host) unknownPods(m *plant.Model) error {
	for _, name := range slices.SortedFunc(maps.Keys(h.c.Pods), plant.Natural) {
		if _, err := m.PartName(name); err != nil {
			return err
		}
	}
	return nil
}
