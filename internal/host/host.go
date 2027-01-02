// SPDX-License-Identifier: Apache-2.0

// Package host holds a plant that runs: it steps it by its own time or by a parent's, does what is done to it, now or later, and
// keeps what changed. It is safe for concurrent use.
package host

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sineferro/libhootl/api/driven"
	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/internal/link"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

const (
	keptChanges = 10000
	mostWaiting = 1000

	startsAt = 22   // C, of a plant that comes to no rest
	brief    = 1e-6 // s, the shortest step of a plant

	// A free plant, and a driven one with a line, takes a step of a second, or longer where its time runs so fast that it would
	// step more than ten times a second. Three steps late is late, and what is over sixty is left out.
	stepTime             = time.Second
	stepEvery            = 100 * time.Millisecond
	lateSteps, mostSteps = 3, 60

	// Late and Stands and NoParent are why a run is not valid.
	Late     = "late"
	Stands   = "stands"
	NoParent = driven.NoParent

	// NoPlant is why a host that waits for its first plant is not valid.
	NoPlant = "no-plant"

	// Invented is the stand-in of a plant with numbers that nobody measured or published.
	Invented = "invented-numbers"
)

// Refused is why something came to nothing: a fixed word, and for some a text that has no more of what was sent than names and
// places.
type Refused struct {
	Word, Detail string
	Expected     uint64 // the number of the next step, for `out-of-step`
}

func (r *Refused) Error() string { return "host: " + r.Word }

func refused(word string, err error) *Refused {
	r := &Refused{Word: word}
	if err != nil {
		r.Detail = err.Error()
		if len(r.Detail) > 300 {
			r.Detail = r.Detail[:300]
		}
	}
	return r
}

// invalid is for what a plant does not take, unless it has a word of its own.
func invalid(err error) error {
	if r, is := errors.AsType[*Refused](err); is {
		return r
	}
	return refused("invalid", err)
}

// Config is what a Host is of.
type Config struct {
	Plant  *plant.Plant   // that it starts with, nil for none until one is loaded
	Filled []plant.Filled // the numbers that nobody states of Plant, nil for those that its model filled in
	Base   clock.Clock    // of the computer
	Driven bool
	// Managed has the host keep what the controllers of its PDUs have come to, for Look.
	Managed bool
	// From is Plant as the roost resolved it, or nil.
	From *plantfile.Plant
	// ParentTimeout is how long a driven host may hear nothing before it says that it has no parent.
	ParentTimeout time.Duration
	Log           *slog.Logger
	// Pods are by name where those of the plant are worked out. Without any it is worked out here, whole.
	Pods map[string]PodServer
	// PodTimeout is how long a pod may take to answer, and PodEvery how often one that has nothing to do is asked if it is there.
	PodTimeout, PodEvery time.Duration
	// Links are the devices of the plant that other programs have, by name. Each is outside in the plant. LinkTimeout is how
	// long one may give no good answer before it is lost, and a default where it is 0. Run lets them go as it ends.
	Links       map[string]link.Device
	LinkTimeout time.Duration
}

// Host is a plant that runs.
type Host struct {
	c      Config
	scaled *clock.Scaled  // of a free one
	driven *driven.Clock  // of a driven one
	clock  clock.Clock    // the one of the two that it has
	again  chan struct{}  // has Run look at the time anew
	parent *driven.Parent // of a driven one
	life   context.Context
	end    func() // of life, and so of what is asked of pods
	ledger
	links    *links     // nil without any
	stepping sync.Mutex // one step of a driven host at a time, which waits for its links without mu

	mu     sync.Mutex
	model  *plant.Model
	filled []plant.Filled
	from   *plantfile.Plant
	pods   *pods // nil for a whole plant
	running
	nextID           int
	steps            driven.Steps[plantapi.Stepped]
	line             atomic.Uint64 // the number of the last line
	lined            bool          // a driven one goes by that until the next step
	begun            bool          // the parent has said what time it is
	loads, steppings uint64        // that pods were told of
}

// running is what a step changes.
type running struct {
	state   plant.State
	out     plant.Output  // of the last step
	told    plant.Told    // what the next step has to take in
	at      time.Time     // the time that state is of
	queue   []entry       // by due, and for one instant by id
	up      []controller  // by the place of their PDU among the model's, copied when it changes
	changed chan struct{} // closed by tellPower, nil where nobody waits
}

type entry struct {
	id    int
	due   time.Time
	acts  []plant.Act
	cycle bool // its "on" are those of a power cycle, which a later switch of the outlet takes back
}

// New is the plant of a file, at rest.
func New(c Config) (*Host, error) {
	c.podDefaults()
	c.LinkTimeout = cmp.Or(c.LinkTimeout, link.DefaultTimeout)
	h := &Host{c: c, again: make(chan struct{}, 1), nextID: 1}
	h.life, h.end = context.WithCancel(context.Background())
	h.log = eventlog.New(keptChanges, func(e *plantapi.Change, seq uint64) { e.Seq = seq })
	if c.Driven {
		h.driven = driven.NewClock(c.Base)
		if err := h.driven.Step(0); err != nil { // it stands until the parent says otherwise
			return nil, err
		}
		h.clock = h.driven
	} else {
		h.scaled = clock.NewScaled(c.Base)
		h.clock = h.scaled
	}
	h.parent = driven.NewParent(c.Base, c.ParentTimeout)
	m, err := first(c.Plant)
	if err != nil {
		return nil, err
	}
	s, out, _, err := begin(m)
	if err != nil {
		return nil, err
	}
	h.model, h.state, h.out, h.at, h.from = m, s, out, h.clock.Now(), c.From
	if c.Managed {
		h.up = make([]controller, len(m.PDUs()))
		h.powers()
	}
	if c.Plant == nil {
		h.why.Raise(0, NoPlant)
		return h, h.linkDevices()
	}
	if h.filled = c.Filled; h.filled == nil {
		h.filled = m.Filled()
	}
	h.invented = hasInvented(m, h.filled)
	if err := h.unknownPods(m); err != nil {
		return nil, err
	}
	if h.pods, err = h.split(m, c.Plant); err != nil {
		return nil, err
	}
	if err := h.spread(); err != nil {
		return nil, h.notStarted(err)
	}
	if err := h.linkDevices(); err != nil {
		return nil, err
	}
	return h, nil
}

// notStarted says which pods a host cannot start without.
func (h *Host) notStarted(err error) error {
	lost := h.anyLost()
	if len(lost) == 0 {
		return err
	}
	err = fmt.Errorf("these pods do not answer, or refuse the plant: %v", lost)
	for _, one := range h.pods.all {
		if no, is := errors.AsType[*plantapi.Refusal](one.why); is && no.Reason == OtherHall {
			return fmt.Errorf("%w: %s: %w", err, one.name, ErrTaken)
		}
	}
	return err
}

// first is the model of the plant that a host starts with, an empty one for none.
func first(p *plant.Plant) (*plant.Model, error) {
	if p == nil {
		p = &plant.Plant{}
	}
	return plant.New(*p)
}

// begin is a plant at rest, or as it starts where it comes to none.
func begin(m *plant.Model) (s plant.State, out plant.Output, rests bool, err error) {
	s, out, err = m.Rest(m.Start(startsAt), nil)
	if rests = !errors.Is(err, plant.ErrNoRest); !rests {
		s = m.Start(startsAt)
		_, out, err = m.Step(s, nil, brief)
	}
	return s, out, rests, err
}

// Run steps a free host by its time until ctx ends, and a driven one while it has a line. It looks after its pods.
func (h *Host) Run(ctx context.Context) {
	var wg sync.WaitGroup
	if h.links != nil {
		defer h.links.set.Close()
	}
	defer wg.Wait()
	defer context.AfterFunc(ctx, h.end)()
	if len(h.c.Pods) > 0 {
		wg.Go(func() { h.watch(ctx) })
	}
	if h.driven != nil {
		wg.Go(func() { h.parent.Follow(ctx, h.missed) })
	}
	for ctx.Err() == nil {
		h.mu.Lock()
		goes, next := h.goes(), h.at.Add(every(h.scaleNow()))
		h.mu.Unlock()
		if !goes {
			select {
			case <-h.again:
			case <-ctx.Done():
			}
			continue
		}
		timer := h.clock.NewTimerAt(next)
		select {
		case <-timer.C():
			h.pace()
		case <-h.again:
			timer.Stop()
		case <-ctx.Done():
			timer.Stop()
		}
	}
}

// missed tells that the parent is silent, or is back. That it is silent now the status asks itself.
func (h *Host) missed(silent bool) {
	c := plantapi.Change{At: h.clock.Now(), Kind: plantapi.ChangeNoParent, Key: plantapi.Off}
	if silent {
		c.Key = plantapi.On
	}
	h.note(func(uint64) {
		if !silent {
			h.why.AddEnded(NoParent)
		}
	}, c)
}

// goes is whether time passes by itself. It requires h.mu.
func (h *Host) goes() bool { return h.driven == nil || h.lined }

func every(scale float64) time.Duration {
	return max(stepTime, time.Duration(float64(scale*float64(stepEvery))))
}

func (h *Host) kick() {
	select {
	case h.again <- struct{}{}:
	default:
	}
}

// pace has a plant that goes by itself go on until now.
func (h *Host) pace() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paceTo(h.clock.Now())
}

// paceTo goes on towards an instant that has come, and says whether some of the way is left. It requires h.mu.
func (h *Host) paceTo(now time.Time) bool {
	if !h.goes() {
		return false
	}
	each := every(h.scaleNow())
	passed := now.Sub(h.at)
	if passed < time.Microsecond {
		return false
	}
	if passed >= lateSteps*each {
		h.begins(Late, plantapi.Change{At: now, Kind: plantapi.ChangeLate})
	}
	if passed > mostSteps*each {
		h.at = now.Add(-mostSteps * each)
	}
	was := h.running
	h.pods.began(h.scaleNow())
	to := now
	if h.pods != nil && h.at.Add(each).Before(now) { // Run comes back for the rest at once
		to = h.at.Add(each)
	}
	h.hear()
	seconds := to.Sub(h.at).Seconds()
	changes, _, err := h.advance(to, seconds)
	if err != nil {
		h.undo(was)
		h.at = now
		if !h.holds(Stands) {
			h.c.Log.Error("the plant stands still", "error", err)
		}
		h.begins(Stands, plantapi.Change{At: now, Kind: plantapi.ChangeStands, Key: plantapi.On})
		return false
	}
	h.goesOn()
	h.post(seconds)
	h.note(nil, changes...)
	return to.Before(now)
}

// goesOn requires h.mu.
func (h *Host) goesOn() {
	h.ends(Stands, plantapi.Change{At: h.at, Kind: plantapi.ChangeStands, Key: plantapi.Off})
}

// advance takes the plant to a time, which is seconds after h.at, and does each act that waits at its instant. It requires h.mu.
// It changes nothing outside h.running, and gives what is to be told and what happened.
func (h *Host) advance(to time.Time, seconds float64) (changes []plantapi.Change, events []plant.Event, err error) {
	for {
		next, first := to, h.due(to)
		if first >= 0 {
			if next = h.queue[first].due; next.Before(h.at) {
				next = h.at
			}
		}
		if next.Sub(h.at) >= time.Microsecond {
			length := seconds // as given, where nothing cuts the step, as a time has fewer bits
			if !next.Equal(to) || length == 0 {
				length = next.Sub(h.at).Seconds()
			}
			s, out, err := h.step(length)
			if err != nil {
				return nil, nil, err
			}
			h.state, h.out, h.told, h.at, seconds = s, out, nil, next, 0
			h.powers()
			for _, e := range out.Events {
				ago := time.Duration(float64((h.model.Seconds(s) - e.At) * float64(time.Second)))
				changes = append(changes,
					plantapi.Change{At: next.Add(-ago), Kind: plantapi.ChangeEvent, Key: string(e.What), Of: e.Of,
						Pressure: e.Pressure})
			}
			events = append(events, out.Events...)
		}
		if first < 0 {
			return changes, events, nil
		}
		if first = h.due(next); first < 0 {
			continue // its pod was lost on the way
		}
		e := h.queue[first]
		done, err := h.apply(e.acts, h.at, e.id)
		no, is := errors.AsType[*Refused](err)
		if is && no.Word == PodLost {
			continue
		}
		if err != nil {
			done = []plantapi.Change{{At: h.at, Kind: plantapi.ChangeRefused, ActID: e.id, Reason: "invalid"}}
		}
		h.queue = slices.Delete(slices.Clone(h.queue), first, first+1)
		changes = append(changes, done...)
	}
}

// due is the place in h.queue of the first act that is due by an instant, or -1. One for a pod that is lost waits until that is
// back. It requires h.mu.
func (h *Host) due(by time.Time) int {
	for i, e := range h.queue {
		if e.due.After(by) {
			break
		}
		if h.away(e.acts) == "" {
			return i
		}
	}
	return -1
}

// apply does acts to h.state, all or none, and gives what is to be told: nothing where they change nothing, unless somebody may
// wait for what comes of the number id. Pods hear of them in the next step. It requires h.mu.
func (h *Host) apply(acts []plant.Act, at time.Time, id int) (changes []plantapi.Change, err error) {
	if len(acts) == 0 {
		return nil, nil
	}
	if slices.ContainsFunc(acts, func(a plant.Act) bool { return a.Do == plant.SupplyReset }) {
		if err := h.collect(); err != nil { // whether that does anything hangs on what the pods have come to
			return nil, err
		}
	}
	next, err := h.model.Act(h.state, acts...)
	if err != nil {
		return nil, err
	}
	if name := h.away(acts); name != "" {
		return nil, lostPod([]string{name})
	}
	if !reflect.DeepEqual(next, h.state) {
		if h.state = next; h.pods != nil {
			h.pods.hall.Tell(acts...)
		}
		h.powers()
	} else if id == 0 {
		return nil, nil
	}
	for _, a := range acts {
		changes = append(changes,
			plantapi.Change{At: at, Kind: plantapi.ChangeAct, Key: string(a.Do), Of: a.Of, To: a.To, ActID: id})
	}
	return changes, nil
}

func plantActs(acts []plantapi.Act) []plant.Act {
	all := make([]plant.Act, len(acts))
	for i, a := range acts {
		all[i] = plant.Act{Do: plant.Verb(a.Do), Of: a.Of, To: a.To}
	}
	return all
}

// planted refuses what needs a plant while there is none. It requires h.mu.
func (h *Host) planted() error {
	if h.holds(NoPlant) {
		return refused(NoPlant, nil)
	}
	return nil
}

// Do does an act now.
func (h *Host) Do(a plantapi.Act) (time.Time, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paceAll()
	if err := h.planted(); err != nil {
		return h.at, err
	}
	changes, err := h.apply(plantActs([]plantapi.Act{a}), h.at, 0)
	if err != nil {
		return h.at, invalid(err)
	}
	h.note(nil, changes...)
	return h.at, nil
}

// Later has an act done at an instant, and gives its number.
func (h *Host) Later(at time.Time, a plantapi.Act) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.planted(); err != nil {
		return 0, err
	}
	acts := plantActs([]plantapi.Act{a})
	if _, err := h.model.Act(h.state, acts...); err != nil {
		return 0, refused("invalid", err)
	}
	if len(h.queue) >= mostWaiting {
		return 0, refused("too-many", nil)
	}
	id := h.nextID
	h.nextID++
	h.wait(entry{id: id, due: at, acts: acts})
	return id, nil
}

// wait requires h.mu.
func (h *Host) wait(e entry) {
	i := 0
	for i < len(h.queue) && !h.queue[i].due.After(e.due) {
		i++
	}
	h.queue = slices.Insert(slices.Clone(h.queue), i, e)
}

// Schedule gives the acts that wait.
func (h *Host) Schedule() (plantapi.Schedule, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.planted(); err != nil {
		return plantapi.Schedule{}, err
	}
	s := plantapi.Schedule{Now: h.clock.Now(), Entries: []plantapi.Entry{}}
	for _, e := range h.queue {
		of := plantapi.Entry{ID: e.id, Due: e.due}
		for _, a := range e.acts {
			of.Acts = append(of.Acts, plantapi.Act{Do: string(a.Do), Of: a.Of, To: a.To})
		}
		s.Entries = append(s.Entries, of)
	}
	return s, nil
}

// Cancel takes back the act of a number.
func (h *Host) Cancel(id int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.planted(); err != nil {
		return err
	}
	if i := slices.IndexFunc(h.queue, func(e entry) bool { return e.id == id }); i >= 0 {
		h.queue = slices.Delete(slices.Clone(h.queue), i, i+1)
		return nil
	}
	if id > 0 && id < h.nextID {
		return refused("not-pending", nil)
	}
	return refused("no-entry", nil)
}

// Clear takes back all acts that wait.
func (h *Host) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queue = nil
}

// Now is the time of the host.
func (h *Host) Now() time.Time { return h.clock.Now() }

// Changes is what happened, for who follows it. A wait goes by the clock of the computer.
func (h *Host) Changes(ctx context.Context, q eventlog.Query) (eventlog.Changes[plantapi.Change], error) {
	return h.log.Answer(ctx, h.c.Base, q)
}

func hasInvented(m *plant.Model, filled []plant.Filled) bool {
	return len(filled) > 0 || m.Origins()[plant.Invented] > 0
}

// Status is the service.
func (h *Host) Status() plantapi.Status {
	h.ledger.mu.Lock()
	st := plantapi.Status{Run: h.log.Run(), Mode: plantapi.Free, Now: h.clock.Now(), Seq: h.log.Last(),
		Why: append([]string{}, h.why.Now()...), WhyBefore: h.why.Ended(), LostPods: h.lost, StandIns: []string{}, Step: h.number,
		Scale: h.scaleNow()}
	if h.invented {
		st.StandIns = []string{Invented}
	}
	h.ledger.mu.Unlock()
	if h.driven != nil {
		st.Mode = plantapi.Driven
		if h.parent.Silent() {
			st.Why = append(st.Why, NoParent)
			slices.Sort(st.Why)
		}
	}
	st.Valid = len(st.Why) == 0
	return st
}

// Clock is the time and how fast it goes.
func (h *Host) Clock() plantapi.Clock {
	return plantapi.Clock{Now: h.clock.Now(), Scale: h.scaleNow()}
}

// Scale sets how fast the time of a free host goes. What has passed is worked out first.
func (h *Host) Scale(scale float64) error {
	if h.scaled == nil {
		return refused("driven", nil)
	}
	h.pace()
	if err := h.scaled.SetScale(scale); err != nil {
		return refused("bad-body", err)
	}
	h.mu.Lock()
	h.post(0) // so that a device stands at once where the plant does
	h.mu.Unlock()
	h.kick()
	return nil
}

// Line has a driven host go by a line until the next step or line. The last line again changes nothing. The first says where the
// time begins, and what waits has as long left as it had. From then on the time never goes back: where a line is behind, the
// time stands until the line has reached it.
func (h *Host) Line(l plantapi.Line) error {
	if h.driven == nil {
		return refused("free", nil)
	}
	if l.Number > h.line.Load() {
		defer h.parent.Call()()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if l.Number > h.line.Load() {
		h.paceAll() // what the line before has brought
	}
	if err := h.driven.Set(l); err != nil {
		if _, is := errors.AsType[driven.WrongNumber](err); is {
			return refused("conflict", nil)
		}
		return refused("bad-body", err)
	}
	h.parent.Hear()
	if l.Number == h.line.Load() {
		return nil
	}
	h.line.Store(l.Number)
	h.lined = true
	if !h.begun {
		h.begun = true
		h.shift(h.clock.Now().Sub(h.at))
	}
	h.kick()
	return nil
}

// paceAll requires h.mu.
func (h *Host) paceAll() {
	for now := h.clock.Now(); h.paceTo(now); {
	}
}

// shift moves the time of the state and of what waits. It requires h.mu.
func (h *Host) shift(by time.Duration) {
	h.at, h.queue = h.at.Add(by), slices.Clone(h.queue)
	if h.pods != nil {
		for _, one := range h.pods.all {
			one.seen = one.seen.Add(by)
		}
	}
	for i := range h.queue {
		h.queue[i].due = h.queue[i].due.Add(by)
	}
}

// Step is a step of a driven host, from where its line has brought it if it has one. The number of the last step with the same
// body is answered as then, and nothing is done.
func (h *Host) Step(in plantapi.Step) (plantapi.Stepped, error) {
	if h.driven == nil {
		return plantapi.Stepped{}, refused("not-driven", nil)
	}
	if h.steps.Fits(in.Number) { // whatever comes of it
		defer h.parent.Call()()
	}
	h.stepping.Lock()
	defer h.stepping.Unlock()
	if h.links != nil {
		h.links.set.Wait(h.life)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.planted(); err != nil { // before the number is looked at, which is not used up
		return plantapi.Stepped{}, err
	}
	ran := false
	a, err := h.steps.Do(in.Number, in, func() (plantapi.Stepped, error) {
		ran = true
		return h.stepBy(in)
	})
	if no, is := errors.AsType[driven.WrongNumber](err); is {
		return a, &Refused{Word: driven.OutOfStep, Expected: no.Expected}
	}
	if err != nil && !ran {
		return a, refused("bad-body", nil) // a number that JSON does not have
	}
	return a, err
}

// stepBy requires h.mu.
func (h *Host) stepBy(in plantapi.Step) (plantapi.Stepped, error) {
	length := time.Duration(float64(in.Seconds * float64(time.Second)))
	if !(in.Seconds >= brief && in.Seconds <= 86400) {
		return plantapi.Stepped{}, refused("bad-body", nil)
	}
	if err := h.linked(in.Told); err != nil {
		return plantapi.Stepped{}, err
	}
	h.paceAll()
	h.pods.began(0) // so they hear by the step itself that it ends a line
	was := h.running
	fail := func(err error) (plantapi.Stepped, error) {
		h.undo(was)
		return plantapi.Stepped{}, invalid(err)
	}
	changes, err := h.apply(plantActs(in.Acts), h.at, 0)
	if err != nil {
		return fail(err)
	}
	h.told = both(h.told, edges(in.Told))
	h.hear()
	later, events, err := h.advance(h.at.Add(length), in.Seconds)
	if err != nil {
		return fail(err)
	}
	if err := h.driven.Step(max(0, h.at.Sub(h.clock.Now()))); err != nil {
		return fail(err)
	}
	h.lined, h.begun = false, true
	h.goesOn()
	h.post(in.Seconds)
	h.note(func(uint64) { h.number = in.Number }, append(changes, later...)...)
	return h.stepped(in.Number, events), nil
}

// both is what was told, with what is told now in place of what was said of the same device.
func both(told, now plant.Told) plant.Told {
	all := plant.Told{}
	maps.Copy(all, told)
	maps.Copy(all, now)
	return all
}

func edges(told map[string]edgeapi.Out) plant.Told {
	all := plant.Told{}
	for name, out := range told {
		all[name] = out.Edge()
	}
	return all
}

// stepped requires h.mu.
func (h *Host) stepped(number uint64, events []plant.Event) plantapi.Stepped {
	m, s := h.model, h.state
	return plantapi.Stepped{Number: number, Now: h.at, Seconds: m.Seconds(s), Seq: h.log.Last(), Outside: outside(m, s),
		Feeds: byName(m.Feeds(), m.Live(s)), Pumps: byName(m.Loops(), m.Pumps(s)), Events: append([]plant.Event{}, events...)}
}

func outside(m *plant.Model, s plant.State) plantapi.Outside {
	a := plantapi.Outside{Next: map[string]edgeapi.In{}, Caps: map[string]float64{}, Told: map[string]edgeapi.Out{}}
	for i, name := range m.Devices() {
		told := s.Devices[i].Told
		if told == nil {
			continue
		}
		a.Next[name], a.Told[name] = edgeapi.InOf(m.Next(s, i)), edgeapi.OutOf(*told)
		if watts := m.Cap(s, i); !math.IsInf(watts, 1) {
			a.Caps[name] = watts
		}
	}
	return a
}

func byName[V any](names []string, values []V) map[string]V {
	all := make(map[string]V, len(names))
	for i, name := range names {
		all[name] = values[i]
	}
	return all
}

// Tell says what devices outside do, from the next step on, of a plant that goes by itself. One that is stepped is told by its
// steps.
func (h *Host) Tell(told map[string]edgeapi.Out) error {
	defer h.called()()
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.goes() {
		return refused("driven", nil)
	}
	if err := h.linked(told); err != nil {
		return err
	}
	h.paceAll()
	next := edges(told)
	// A short step of its own says whether they fit, and is dropped.
	if _, _, err := h.model.Step(h.state, next, brief); err != nil {
		return refused("invalid", err)
	}
	h.told = both(h.told, next)
	return nil
}

// called is for a call without a number that only the parent of a driven host makes. It is not missed until over is called.
func (h *Host) called() (over func()) {
	if h.driven == nil {
		return func() {}
	}
	return h.parent.Call()
}

// WhatIf says what would have power after some acts. It changes nothing.
func (h *Host) WhatIf(acts []plantapi.Act) (plantapi.Would, error) {
	v := h.View()
	if slices.Contains(v.Why, NoPlant) {
		return plantapi.Would{}, refused(NoPlant, nil)
	}
	m, s := v.Model, v.State
	next, err := m.Act(s, plantActs(acts)...)
	if err != nil {
		return plantapi.Would{}, refused("invalid", err)
	}
	_, out, err := m.Step(next, nil, brief)
	if err != nil {
		return plantapi.Would{}, refused("invalid", err)
	}
	w := plantapi.Would{Feeds: byName(m.Feeds(), m.Live(next)), Devices: map[string]bool{},
		Pumps: byName(m.Loops(), m.Pumps(next))}
	for i, name := range m.Devices() {
		w.Devices[name] = out.Devices[i].Live
	}
	return w, nil
}

// View is the plant at one instant. Nothing of it changes afterwards.
type View struct {
	Model  *plant.Model
	State  plant.State
	Output plant.Output   // of the last step
	Seq    uint64         // of the newest change that is in it
	At     time.Time      // that the state is of
	Why    []string       // why the run is not valid
	Filled []plant.Filled // the numbers of the plant that nobody states
	Old    []plantapi.Old // what of it is of an earlier instant
	Links  []plantapi.Link
}

// View gives the plant as it is.
func (h *Host) View() View {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.view()
}

// view requires h.mu.
func (h *Host) view() View {
	if err := h.collect(); err != nil {
		h.c.Log.Error("what the pods have cannot be shown", "error", err)
	}
	old := []plantapi.Old{}
	if h.pods != nil {
		for n, one := range h.pods.all {
			if one.lost {
				old = append(old, plantapi.Old{Pod: one.name, At: one.seen, Things: h.pods.split.Things(n)})
			}
		}
	}
	seq, why := h.now()
	return View{h.model, h.state, h.out, seq, h.at, why, h.filled, old, h.linksNow()}
}

// Plant is all that goes on in the plant.
func (h *Host) Plant() (plantapi.Plant, error) {
	v := h.View()
	st, err := v.Model.Status(v.State, v.Output)
	if err != nil {
		return plantapi.Plant{}, fmt.Errorf("host: %w", err)
	}
	p := plantapi.Plant{At: v.At, Seq: v.Seq, Late: slices.Contains(v.Why, Late), Stands: slices.Contains(v.Why, Stands),
		Why: append([]string{}, v.Why...), Old: v.Old, Plant: st, Links: v.Links,
		Outside: outside(v.Model, v.State), Wanted: map[string]int{}, From: v.Model.Origins(), Invented: v.Filled}
	for i, name := range v.Model.Loops() {
		p.Wanted[name] = v.State.Loops[i].Running
	}
	return p, nil
}

// Load replaces the plant. Unless it is to begin anew, what the new one has in common with the old one goes on as it was.
func (h *Host) Load(p plant.Plant, anew bool) (plantapi.Loaded, error) {
	m, err := plant.New(p)
	if err != nil {
		return plantapi.Loaded{}, refused("bad-plant", err)
	}
	return h.load(m, &p, nil, m.Filled(), anew)
}

// load replaces the plant by m, which is the model of p, which came of from.
func (h *Host) load(m *plant.Model, p *plant.Plant, from *plantfile.Plant, filled []plant.Filled,
	anew bool) (plantapi.Loaded, error) {
	s, out, rests, err := begin(m)
	if err != nil {
		return plantapi.Loaded{}, refused("bad-plant", err)
	}
	defer h.called()()
	var gone []string // links
	defer func() {
		if gone != nil {
			h.links.set.Drop(gone...) // without the lock, as it asks their devices
		}
	}()
	var unused, kept *pods // of the pods of the one, those that the other does not have are let go, without the lock
	defer func() { h.letGo(unused, kept) }()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paceAll()
	var linked map[string]int
	if h.links != nil {
		var err error
		if linked, err = placesOf(m, s, h.links.set.Names(), false); err != nil {
			return plantapi.Loaded{}, refused("bad-plant", err)
		}
	}
	away, err := h.split(m, p)
	if err == nil {
		err = h.collect()
	}
	if err != nil {
		return plantapi.Loaded{}, refused("bad-plant", err)
	}
	var c plant.Carried
	if anew = anew || h.holds(NoPlant); !anew {
		rests = false
		now, err := h.model.Tell(h.state, h.told)
		if err == nil {
			s, c, err = m.Carry(s, h.model.Names(), m.Names(), now)
		}
		if err == nil {
			_, out, err = m.Step(s, nil, brief)
		}
		if err != nil {
			return plantapi.Loaded{}, refused("bad-plant", err)
		}
	}
	lost := h.anyLost()
	if away != nil {
		for _, one := range away.all {
			now, _ := h.known(one.at)
			one.was = now.lost
		}
	}
	was, before, at := h.running, h.model, h.pods
	h.model, h.pods, h.state, h.out, h.told = m, away, s, out, nil
	if err := h.spread(); err != nil {
		h.model, h.pods, h.running = before, at, was
		h.goBack(away)
		unused, kept = away, at
		return plantapi.Loaded{}, err
	}
	unused, kept = at, away
	h.filled, h.from = filled, from
	h.carried(before, was.up, anew)
	h.goesOn()
	if h.links != nil {
		gone = h.relink(linked)
		h.post(0)
	}
	changes := []plantapi.Change{{At: h.at, Kind: plantapi.ChangeLoaded}}
	for _, name := range lost {
		changes = append(changes, plantapi.Change{At: h.at, Kind: plantapi.ChangePodBack, Of: name})
	}
	h.queue = slices.DeleteFunc(slices.Clone(h.queue), func(e entry) bool {
		_, err := m.Act(s, e.acts...)
		if err != nil {
			changes = append(changes, plantapi.Change{At: h.at, Kind: plantapi.ChangeRefused, ActID: e.id, Reason: "invalid"})
		}
		return err != nil
	})
	h.note(func(seq uint64) {
		h.invented = hasInvented(m, filled)
		h.why.End(seq, PodLost, NoPlant)
		h.tells()
	}, changes...)
	st, err := m.Status(s, out)
	if err != nil {
		return plantapi.Loaded{}, fmt.Errorf("host: %w", err)
	}
	l := plantapi.Loaded{Feeds: m.Feeds(), PDUs: m.PDUs(), Devices: m.Devices(), Outside: []string{}, Rooms: m.Rooms(),
		Loops: m.Loops(), Capping: names(st.Capping), Jobs: names(st.Jobs), Probes: names(st.Probes), Unused: m.Unused(),
		Unmoving: m.Unmoving(), Aside: []string{}, From: m.Origins(), Stated: m.Stated(), Invented: filled,
		Carried: !anew, Rests: rests, Unlinked: gone,
		Kept: list(c.Kept), New: list(c.New), Gone: list(c.Gone), Other: list(c.Other)}
	for i, name := range l.Devices {
		if s.Devices[i].Told != nil {
			l.Outside = append(l.Outside, name)
		}
	}
	return l, nil
}

// goBack has the pods go on from the plant that they had before one that not all of them took. What is lost of that is lost of
// this one too. It requires h.mu.
func (h *Host) goBack(from *pods) {
	if h.pods != nil {
		for _, one := range h.pods.all {
			for _, other := range from.all {
				if other.at == one.at && other.lost {
					one.lost, one.why = true, other.why
				}
			}
		}
		if err := h.spread(); err != nil {
			h.c.Log.Error("not all pods can go back", "error", err)
		}
	}
	h.note(func(seq uint64) {
		if h.tells(); len(h.lost) == 0 {
			h.why.End(seq, PodLost)
		}
	})
}

// list is never null in a body.
func list(all []string) []string { return append([]string{}, all...) }

func names[V any](of map[string]V) []string {
	all := []string{}
	for name := range of {
		all = append(all, name)
	}
	slices.SortFunc(all, plant.Natural)
	return all
}
