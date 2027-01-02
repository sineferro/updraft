// SPDX-License-Identifier: Apache-2.0

// Package planttest holds any server of the API of a plant to what a caller may rely on. It looks only at what a caller sees,
// and asks for no number that depends on how the plant is worked out. What comes of an act may come later than the answer to
// it, so it is waited for. A server may have words of its own, and may refuse a scale, a snapshot and a step. A driven one takes
// a line, and a free one refuses it. What a server can be held to only from beside its API it has as Restarts, Silences or Asks.
package planttest

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

// Server is what the suite asks of a server. *plantapi.Client is one.
type Server interface {
	Status(context.Context) (plantapi.Status, error)
	Clock(context.Context) (plantapi.Clock, error)
	Scale(context.Context, float64) (plantapi.Clock, error)
	Line(context.Context, plantapi.Line) (plantapi.Clock, error)
	Plant(context.Context) (plantapi.Plant, error)
	Load(context.Context, plantapi.Load) (plantapi.Loaded, error)
	Step(context.Context, plantapi.Step) (plantapi.Stepped, error)
	Tell(context.Context, map[string]edgeapi.Out) error
	WhatIf(context.Context, ...plantapi.Act) (plantapi.Would, error)
	Do(context.Context, plantapi.Act) (plantapi.Done, error)
	Later(context.Context, time.Duration, plantapi.Act) (int, error)
	Schedule(context.Context) (plantapi.Schedule, error)
	Cancel(context.Context, int) error
	Changes(context.Context, uint64, time.Duration) (plantapi.Changes, error)
	Snapshot(context.Context) (plantapi.Taken, error)
	Restore(context.Context, []byte) error
	Check(context.Context, []byte) error
}

// Start gives a server of its own that runs a plant, free or driven, and ends with the test.
// A server that works a plant out in pods names them as the plant does: hall/p1 and hall/p2. Of a nil plant it is a server that
// waits for its first.
type Start func(t *testing.T, plant *plantfile.Plant, driven bool) Server

// Restarts is a server that can end and begin anew with the same plant. Restart gives the new one.
type Restarts interface{ Restart(t *testing.T) Server }

// Silences is a driven server whose own clock can be moved. Silence lets so much time pass by it that it misses its parent.
type Silences interface{ Silence() }

// Asks is a server that is asked in GraphQL. Ask gives the data of the answer, as JSON.
type Asks interface {
	Ask(ctx context.Context, question string) ([]byte, error)
}

// The names of the two machines of the plant suite, each the one in its rack: one that the server works out, and one outside.
const (
	own = "own/n"
	ext = "ext/n"
)

// rewired has all the names of suite, and a switch where a feed had none.
func rewired(t testing.TB) *plantfile.Plant {
	p := Plant(t, "suite")
	p.Feeds["spare"] = plantfile.Feed{On: "a", From: "invented",
		Transfer: &plantfile.Transfer{Other: "b", Waits: 1, Gap: 1, Returns: 1}}
	return p
}

var (
	offA = plantapi.Act{Do: "feed/off", Of: "a"}
	onA  = plantapi.Act{Do: "feed/on", Of: "a"}
	offB = plantapi.Act{Do: "feed/off", Of: "b"}
	none = plantapi.Act{Do: "feed/off", Of: "none"}
)

// Run runs the suite, each part on a server of its own. It gives what it left out because the server refused a scale, a
// snapshot or a step, or does not have what the part needs from beside its API, by the mode and the part.
func Run(t *testing.T, start Start) (skipped []string) {
	t.Helper()
	for _, mode := range []string{plantapi.Driven, plantapi.Free} {
		driven := mode == plantapi.Driven
		t.Run(mode, func(t *testing.T) {
			parts := map[string]func(*rig){"status": (*rig).status, "acts": (*rig).acts, "schedule": (*rig).schedule,
				"what-if": (*rig).whatIf, "dark": (*rig).dark, "snapshot": (*rig).snapshot, "load": (*rig).load,
				"changes": (*rig).changes, "restart": (*rig).restart, "graph": (*rig).graph}
			if driven {
				parts["numbering"], parts["told"], parts["again"] = (*rig).numbering, (*rig).told, (*rig).again
				parts["heat"], parts["not-free"], parts["line"] = (*rig).heat, (*rig).notFree, (*rig).line
				parts["silence"] = (*rig).silence
			} else {
				parts["told"], parts["scale"], parts["wait"] = (*rig).toldFree, (*rig).scale, (*rig).wait
			}
			for name, part := range parts {
				t.Run(name, func(t *testing.T) {
					left := func() { skipped = append(skipped, mode+"/"+name) }
					r := &rig{T: t, s: start(t, Plant(t, "suite"), driven), driven: driven, left: left}
					r.steps = driven && r.takesSteps()
					if driven && !r.steps && slices.Contains([]string{"numbering", "told", "again", "heat"}, name) {
						r.skips("no step")
					}
					part(r)
				})
			}
		})
	}
	for mode, driven := range map[string]bool{plantapi.Driven: true, plantapi.Free: false} {
		t.Run(mode+"/no-plant", func(t *testing.T) {
			(&rig{T: t, s: start(t, nil, driven), driven: driven}).noPlant()
		})
	}
	slices.Sort(skipped)
	return slices.Compact(skipped)
}

type rig struct {
	*testing.T
	s      Server
	driven bool
	steps  bool   // the server is driven, and does not refuse that
	number uint64 // of the last step
	lines  uint64 // the number of the last line that fast has sent
	marked bool   // whether the spare feed is off
	left   func() // notes that something was left out
}

// fast has the time of a free one go fast, where it does not refuse that.
func (r *rig) fast(scale float64) {
	r.Helper()
	if r.driven {
		r.lines++
		_, err := r.s.Line(r.Context(), plantapi.Line{Epoch: clock.Real().Now(), Site: r.is().Now, Scale: scale, Number: r.lines})
		r.ok(err)
		return
	}
	if _, err := r.s.Scale(r.Context(), scale); err != nil {
		r.refusal("scale", err)
		r.left()
	}
}

// takesSteps asks with a number that is far from its turn.
func (r *rig) takesSteps() bool {
	r.Helper()
	_, err := r.s.Step(r.Context(), plantapi.Step{Number: 1 << 40, Seconds: 1})
	no, is := errors.AsType[*plantapi.Refusal](err)
	if !is {
		r.Fatalf("a step far ahead: %v", err)
	}
	return no.Reason == "out-of-step"
}

// skips leaves the part out.
func (r *rig) skips(why string) {
	r.Helper()
	r.left()
	r.Skip(why)
}

func (r *rig) refusal(what string, err error) {
	r.Helper()
	if _, is := errors.AsType[*plantapi.Refusal](err); !is {
		r.Fatalf("%s: %v", what, err)
	}
}

// eventually has the plant go on until something is so.
func (r *rig) eventually(what string, so func() bool) {
	r.Helper()
	for range 10 {
		if so() {
			return
		}
		r.passes()
	}
	r.Errorf("never so: %s", what)
}

// changed says whether one of the changes after a number is so.
func (r *rig) changed(after uint64, so func(plantapi.Change) bool) bool {
	r.Helper()
	return slices.ContainsFunc(need[plantapi.Changes](r)(r.s.Changes(r.Context(), after, 0)).Changes, so)
}

func (r *rig) off(feed string) func() bool {
	return func() bool {
		f := r.plant().Feeds[feed]
		return f.Off && !f.Live
	}
}

// taken is a snapshot, and skips the part where the server refuses one.
func (r *rig) taken() plantapi.Taken {
	r.Helper()
	taken, err := r.s.Snapshot(r.Context())
	if err != nil {
		r.refusal("snapshot", err)
		r.skips("no snapshot: " + err.Error())
	}
	return taken
}

func need[T any](r *rig) func(T, error) T {
	return func(v T, err error) T {
		r.Helper()
		if err != nil {
			r.Fatal(err)
		}
		return v
	}
}

func (r *rig) ok(err error) {
	r.Helper()
	if err != nil {
		r.Fatal(err)
	}
}

func (r *rig) refused(what string, err error, word string) {
	r.Helper()
	if no, is := errors.AsType[*plantapi.Refusal](err); !is || no.Reason != word {
		r.Errorf("%s: %v, want %s", what, err, word)
	}
}

func (r *rig) is() plantapi.Status {
	r.Helper()
	return need[plantapi.Status](r)(r.s.Status(r.Context()))
}
func (r *rig) plant() plant.Status {
	r.Helper()
	return need[plantapi.Plant](r)(r.s.Plant(r.Context())).Plant
}

func (r *rig) act(a plantapi.Act) {
	r.Helper()
	need[plantapi.Done](r)(r.s.Do(r.Context(), a))
}

func (r *rig) step(seconds float64, in plantapi.Step) plantapi.Stepped {
	r.Helper()
	r.number++
	in.Number, in.Seconds = r.number, seconds
	return need[plantapi.Stepped](r)(r.s.Step(r.Context(), in))
}

func (r *rig) later(after time.Duration, a plantapi.Act) int {
	r.Helper()
	return need[int](r)(r.s.Later(r.Context(), after, a))
}

// done waits for the change of a scheduled act.
func (r *rig) done(id int) {
	r.Helper()
	for after := uint64(0); ; {
		c := need[plantapi.Changes](r)(r.s.Changes(r.Context(), after, time.Minute))
		if slices.ContainsFunc(c.Changes, func(one plantapi.Change) bool { return one.ActID == id }) {
			return
		}
		if len(c.Changes) == 0 {
			r.Fatalf("no change of act %d", id)
		}
		after = c.Seq
	}
}

// passes has the plant go on, with all that was told before taken in.
func (r *rig) passes() {
	r.Helper()
	if r.steps {
		r.step(5, plantapi.Step{})
		return
	}
	r.fast(100)
	mark := plantapi.Act{Do: "feed/off", Of: "spare"}
	if r.marked {
		mark.Do = "feed/on"
	}
	r.marked = !r.marked
	r.done(r.later(2*time.Second, mark))
}

func draws(watts, heat float64) map[string]edgeapi.Out {
	return map[string]edgeapi.Out{ext: {Feeds: []float64{watts, watts}, Exhaust: heat, Speed: 1,
		Coolant: []edgeapi.Branch{}}}
}

func nobody() map[string]edgeapi.Out { return map[string]edgeapi.Out{"none": draws(1, 1)[ext]} }

func (r *rig) status() {
	was := r.is()
	mode := plantapi.Free
	if r.driven {
		mode = plantapi.Driven
	}
	if was.Run == "" || was.Mode != mode || was.Valid != (len(was.Why) == 0) || was.Step != 0 {
		r.Errorf("status %+v", was)
	}
	c := need[plantapi.Clock](r)(r.s.Clock(r.Context()))
	if c.Now.Before(was.Now) || (r.driven && (c.Scale != 0 || !c.Now.Equal(was.Now))) || (!r.driven && c.Scale != 1) {
		r.Errorf("clock %+v after %v", c, was.Now)
	}
}

func (r *rig) numbering() {
	ctx := r.Context()
	was := r.is().Now
	in := plantapi.Step{Number: 1, Seconds: 10, Acts: []plantapi.Act{offB}, Told: draws(500, 1000)}
	first := need[plantapi.Stepped](r)(r.s.Step(ctx, in))
	if first.Number != 1 || !first.Now.Equal(was.Add(10*time.Second)) || !first.Feeds["a"] {
		r.Errorf("the first step: %+v", first)
	}
	seq := r.is().Seq
	if again := need[plantapi.Stepped](r)(r.s.Step(ctx, in)); !reflect.DeepEqual(again, first) {
		r.Errorf("the same step again: %+v", again)
	}
	if st := r.is(); st.Seq != seq || st.Step != 1 || !st.Now.Equal(first.Now) {
		r.Errorf("the same step again did something: %+v", st)
	}
	longer, otherActs, gap := in, in, in
	longer.Seconds, otherActs.Acts, gap.Number = 11, []plantapi.Act{offA}, 3
	for what, bad := range map[string]plantapi.Step{"the last number with another time": longer,
		"the last number with other acts": otherActs, "a gap": gap} {
		_, err := r.s.Step(ctx, bad)
		r.refused(what, err, "out-of-step")
		if no, is := errors.AsType[*plantapi.Refusal](err); is && no.Expected != 2 {
			r.Errorf("%s: expected %d", what, no.Expected)
		}
	}
	// A refused step does nothing and keeps its number free.
	_, err := r.s.Step(ctx, plantapi.Step{Number: 2, Seconds: 1, Acts: []plantapi.Act{offA, none}})
	r.refused("a step with a bad act", err, "invalid")
	if st := r.is(); st.Step != 1 || st.Seq != seq || !st.Now.Equal(first.Now) || r.plant().Feeds["a"].Off {
		r.Errorf("a refused step did something: %+v", st)
	}
	// So does one whose acts could be done, and what it tells cannot.
	_, err = r.s.Step(ctx, plantapi.Step{Number: 2, Seconds: 1, Acts: []plantapi.Act{offA}, Told: nobody()})
	r.refused("a step that tells of no device", err, "invalid")
	if st := r.is(); st.Seq != seq || r.plant().Feeds["a"].Off {
		r.Errorf("a refused step left its acts done: %+v", st)
	}
	r.number = 1
	if next := r.step(1, plantapi.Step{}); next.Number != 2 || !next.Now.Equal(first.Now.Add(time.Second)) {
		r.Errorf("the next step: %+v", next)
	}
	r.eventually("the act of the first step", r.off("b"))
}

func (r *rig) told() {
	// goes waits until a device is told what it draws by each cord, and is seen to draw it.
	goes := func(watts float64) {
		r.Helper()
		r.eventually("it draws what it was told", func() bool {
			got := r.step(5, plantapi.Step{})
			return len(got.Told[ext].Feeds) == 2 && got.Told[ext].Feeds[0] == watts &&
				r.plant().Devices[ext].Watts == watts+watts
		})
	}
	first := r.step(5, plantapi.Step{Told: draws(700, 1000)})
	if _, has := first.Next[own]; has || len(first.Next) != 1 {
		r.Errorf("only a device outside is given something: %+v", first.Next)
	}
	goes(700)
	goes(700) // what was told holds
	last := r.step(5, plantapi.Step{})
	if p := need[plantapi.Plant](r)(r.s.Plant(r.Context())); !reflect.DeepEqual(p.Outside, last.Outside) {
		r.Errorf("the plant has %+v of what is outside, and the step answered %+v", p.Outside, last.Outside)
	}
	r.step(5, plantapi.Step{Told: draws(100, 100)})
	goes(100)
	_, err := r.s.Step(r.Context(), plantapi.Step{Number: r.number + 1, Seconds: 1, Told: nobody()})
	r.refused("told of no device", err, "invalid")
}

func (r *rig) toldFree() {
	draw := func(watts float64) func() bool {
		return func() bool { return r.plant().Devices[ext].Watts == watts }
	}
	r.ok(r.s.Tell(r.Context(), draws(700, 1000)))
	r.refused("told of no device", r.s.Tell(r.Context(), nobody()), "invalid")
	r.eventually("it draws what it was told", draw(1400))
	p := need[plantapi.Plant](r)(r.s.Plant(r.Context()))
	if _, has := p.Next[ext]; !has || len(p.Next) != 1 || !slices.Equal(p.Told[ext].Feeds, []float64{700, 700}) {
		r.Errorf("the plant has of what is outside %+v", p.Outside)
	}
	r.passes()
	if !draw(1400)() {
		r.Error("what was told does not hold")
	}
	r.ok(r.s.Tell(r.Context(), draws(100, 100)))
	r.eventually("it draws what it was told anew", draw(200))
	_, err := r.s.Step(r.Context(), plantapi.Step{Number: 1, Seconds: 1})
	r.refused("a step of a free one", err, "not-driven")
}

func (r *rig) notFree() {
	ctx := r.Context()
	r.refused("told", r.s.Tell(ctx, draws(1, 1)), "driven")
	_, err := r.s.Scale(ctx, 1)
	r.refused("scale", err, "driven")
}

func (r *rig) acts() {
	seq := r.is().Seq
	r.act(offA)
	r.eventually("the act is among the changes", func() bool {
		return r.changed(seq, func(one plantapi.Change) bool {
			return one.Kind == plantapi.ChangeAct && one.Key == "feed/off" && one.Of == "a" && one.ActID == 0 && !one.At.IsZero()
		})
	})
	r.eventually("a is off", r.off("a"))
	if !r.plant().Feeds["b"].Live {
		r.Error("b went with a")
	}
	r.act(onA)
	r.eventually("a is on", func() bool {
		f := r.plant().Feeds["a"]
		return !f.Off && f.Live
	})
	seq = r.is().Seq
	_, err := r.s.Do(r.Context(), none)
	r.refused("no such feed", err, "invalid")
	r.passes()
	if r.changed(seq, func(one plantapi.Change) bool { return one.Kind == plantapi.ChangeAct && one.Of == "none" }) {
		r.Error("a refused act is among the changes")
	}
}

func (r *rig) schedule() {
	ctx := r.Context()
	_, err := r.s.Later(ctx, time.Hour, none)
	r.refused("later, no such feed", err, "invalid")
	far, farther := r.later(2*time.Hour, offB), r.later(3*time.Hour, offA)
	s := need[plantapi.Schedule](r)(r.s.Schedule(ctx))
	if far == farther || len(s.Entries) != 2 || s.Entries[0].ID != far || s.Entries[1].ID != farther ||
		!reflect.DeepEqual(s.Entries[0].Acts, []plantapi.Act{offB}) || s.Entries[0].Due.Before(s.Now.Add(time.Hour)) {
		r.Errorf("the schedule: %+v", s)
	}
	r.ok(r.s.Cancel(ctx, far))
	r.refused("cancel it again", r.s.Cancel(ctx, far), "not-pending")
	r.refused("cancel what was never there", r.s.Cancel(ctx, farther+1000), "no-entry")
	if s := need[plantapi.Schedule](r)(r.s.Schedule(ctx)); len(s.Entries) != 1 || s.Entries[0].ID != farther {
		r.Errorf("after one was taken back: %+v", s.Entries)
	}
	r.ok(r.s.Cancel(ctx, farther))
	soon := r.later(10*time.Second, offA)
	if r.steps {
		r.step(9, plantapi.Step{})
		if r.plant().Feeds["a"].Off {
			r.Error("done before its instant")
		}
		r.step(2, plantapi.Step{})
	} else {
		r.fast(1000)
		r.done(soon)
	}
	r.eventually("done at its instant", r.off("a"))
	if s := need[plantapi.Schedule](r)(r.s.Schedule(ctx)); len(s.Entries) != 0 {
		r.Errorf("what was done still waits: %+v", s.Entries)
	}
	r.refused("cancel what was done", r.s.Cancel(ctx, soon), "not-pending")
}

func (r *rig) whatIf() {
	ctx := r.Context()
	r.passes()
	was, seq := r.plant(), r.is().Seq
	w := need[plantapi.Would](r)(r.s.WhatIf(ctx, offA))
	if w.Feeds["a"] || !w.Feeds["b"] || w.Devices[own] || !w.Devices[ext] {
		r.Errorf("without a: %+v", w)
	}
	if w = need[plantapi.Would](r)(r.s.WhatIf(ctx, offA, offB)); w.Devices[ext] {
		r.Errorf("without a and b: %+v", w)
	}
	_, err := r.s.WhatIf(ctx, none)
	r.refused("what if with no such feed", err, "invalid")
	if st := r.is(); r.steps && (st.Seq != seq || !reflect.DeepEqual(r.plant(), was)) {
		r.Error("asking changed the plant")
	}
	if f := r.plant().Feeds; f["a"].Off || f["b"].Off {
		r.Error("asking switched a feed")
	}
}

func (r *rig) dark() {
	r.passes()
	if d := r.plant().Devices; !d[own].Live || d[own].Watts <= 0 || !d[ext].Live {
		r.Fatalf("at the start: own %+v, ext %+v", d[own], d[ext])
	}
	r.act(offA)
	r.eventually("the device on a is dark", func() bool {
		d := r.plant().Devices[own]
		return !d.Live && d.Watts == 0
	})
	if !r.plant().Devices[ext].Live {
		r.Error("a device with a cord on b is dark")
	}
	r.act(offB)
	r.eventually("the device on a and b is dark", func() bool {
		p := r.plant()
		return !p.Devices[ext].Live && p.Feeds["a"].Watts == 0 && p.Feeds["b"].Watts == 0
	})
}

// warmed runs long steps with a heat, and gives the temperature of the room after them.
func (r *rig) warmed(heat float64) float64 {
	r.Helper()
	for range 10 {
		r.step(60, plantapi.Step{Told: draws(100, heat)})
	}
	return r.plant().Rooms["hall"].Temperature
}

func (r *rig) heat() {
	taken := r.taken()
	little := r.warmed(0)
	r.ok(r.s.Restore(r.Context(), taken.Snapshot))
	if much := r.warmed(500000); much < little-0.01 {
		r.Errorf("with more heat the room is colder: %v and %v", much, little)
	}
}

// again holds that a plant that became a snapshot runs as it ran after it was taken.
func (r *rig) again() {
	ctx := r.Context()
	r.step(5, plantapi.Step{Told: draws(700, 1000)})
	r.later(12*time.Second, offA)
	taken := r.taken()
	run := func() (all []any) {
		for range 4 {
			got := r.step(5, plantapi.Step{})
			p := r.plant()
			all = append(all, got.Seconds, got.Next, got.Caps, got.Told, got.Feeds, got.Pumps, got.Events, p)
		}
		return all
	}
	first := run()
	r.step(60, plantapi.Step{Told: draws(3000, 100000)})
	r.ok(r.s.Restore(ctx, taken.Snapshot))
	for i, got := range run() {
		if !reflect.DeepEqual(got, first[i]) {
			r.Errorf("after the restore %d differs: %+v, was %+v", i, got, first[i])
		}
	}
}

func (r *rig) snapshot() {
	ctx := r.Context()
	id := r.later(time.Hour, offB)
	taken := r.taken()
	r.act(offA)
	r.ok(r.s.Cancel(ctx, id))
	r.later(time.Hour, offA) // which the restore is to forget
	r.eventually("a is off", r.off("a"))
	seq := r.is().Seq
	r.ok(r.s.Check(ctx, taken.Snapshot))
	if r.steps && r.is().Seq != seq || !r.plant().Feeds["a"].Off {
		r.Error("a check changed the plant")
	}
	r.refused("check of rubbish", r.s.Check(ctx, []byte("rubbish")), "not-snapshot")
	r.refused("restore of rubbish", r.s.Restore(ctx, []byte("rubbish")), "not-snapshot")
	now := r.is().Now
	r.ok(r.s.Restore(ctx, taken.Snapshot))
	c := need[plantapi.Changes](r)(r.s.Changes(ctx, seq, 0))
	if !slices.ContainsFunc(c.Changes, func(one plantapi.Change) bool { return one.Kind == plantapi.ChangeRestored }) {
		r.Errorf("the changes of a restore: %+v", c.Changes)
	}
	s := need[plantapi.Schedule](r)(r.s.Schedule(ctx))
	if r.plant().Feeds["a"].Off || len(s.Entries) != 1 || s.Entries[0].ID != id || r.is().Now.Before(now) {
		r.Errorf("restored: %+v, waits %+v", r.plant().Feeds["a"], s.Entries)
	}
	need[plantapi.Loaded](r)(r.s.Load(ctx, plantapi.Load{Plant: Plant(r, "other"), Anew: true}))
	r.refused("a snapshot of another plant", r.s.Restore(ctx, taken.Snapshot), "other-site")
	r.refused("a check of another plant's", r.s.Check(ctx, taken.Snapshot), "other-site")
	need[plantapi.Loaded](r)(r.s.Load(ctx, plantapi.Load{Plant: rewired(r), Anew: true}))
	r.refused("a snapshot of other wiring", r.s.Restore(ctx, taken.Snapshot), "other-site")
	r.refused("a check of other wiring", r.s.Check(ctx, taken.Snapshot), "other-site")
}

func (r *rig) load() {
	ctx := r.Context()
	r.act(offB)
	r.eventually("b is off", r.off("b"))
	load := func(p *plantfile.Plant, anew bool) plantapi.Loaded {
		r.Helper()
		return need[plantapi.Loaded](r)(r.s.Load(ctx, plantapi.Load{Plant: p, Anew: anew}))
	}
	file := func() *plantfile.Plant { return Plant(r, "suite") }
	if l := load(file(), false); !l.Carried || !r.plant().Feeds["b"].Off || !slices.Contains(l.Kept, "feed b") ||
		len(l.New)+len(l.Gone) != 0 {
		r.Errorf("the same plant goes on: %+v", l)
	}
	grown := file()
	grown.Feeds["more"] = plantfile.Feed{}
	if l := load(grown, false); !l.Carried || !r.plant().Feeds["b"].Off || r.plant().Feeds["more"].Off ||
		!slices.Equal(l.New, []string{"feed more"}) || len(l.Gone) != 0 || !slices.Contains(l.Kept, "device "+ext) {
		r.Errorf("a plant with one more: %+v", l)
	}
	if l := load(file(), false); !slices.Equal(l.Gone, []string{"feed more"}) || r.plant().Feeds["more"] != nil {
		r.Errorf("and without it again: %+v", l)
	}
	seq := r.is().Seq
	broken := file()
	broken.APIVersion = "roost/v0"
	_, err := r.s.Load(ctx, plantapi.Load{Plant: broken})
	r.refused("a broken plant", err, "bad-plant")
	if r.steps && r.is().Seq != seq || !r.plant().Feeds["b"].Off {
		r.Error("a refused load changed the plant")
	}
	l := load(Plant(r, "other"), true)
	if l.Carried || len(l.Kept) != 0 || !slices.Equal(l.Feeds, []string{"z"}) || !slices.Equal(l.Devices, []string{"box"}) ||
		!slices.Equal(l.Outside, []string{"box"}) || len(l.Rooms) != 0 || r.plant().Feeds["a"] != nil {
		r.Errorf("another plant: %+v", l)
	}
	c := need[plantapi.Changes](r)(r.s.Changes(ctx, seq, 0))
	if !slices.ContainsFunc(c.Changes, func(one plantapi.Change) bool { return one.Kind == plantapi.ChangeLoaded }) {
		r.Errorf("the changes of a load: %+v", c.Changes)
	}
}

func (r *rig) changes() {
	ctx := r.Context()
	for range 3 {
		r.act(offA)
		r.eventually("a is off", r.off("a"))
		r.act(onA)
		r.eventually("a is on", func() bool { return r.plant().Feeds["a"].Live })
	}
	all := need[plantapi.Changes](r)(r.s.Changes(ctx, 0, 0))
	if len(all.Changes) < 6 || !all.Whole || all.Run != r.is().Run || all.Seq != uint64(len(all.Changes)) {
		r.Fatalf("changes %+v", all)
	}
	for i, one := range all.Changes {
		if one.Seq != uint64(i+1) {
			r.Errorf("change %d is %+v", i+1, one)
		}
	}
	part := need[plantapi.Changes](r)(r.s.Changes(ctx, 2, 0))
	if len(part.Changes) < len(all.Changes)-2 || !reflect.DeepEqual(part.Changes[:len(all.Changes)-2], all.Changes[2:]) {
		r.Errorf("after 2: %+v", part.Changes)
	}
	if past := need[plantapi.Changes](r)(r.s.Changes(ctx, all.Seq+1000, 0)); past.Whole || len(past.Changes) != 0 {
		r.Errorf("past the last: %+v", past)
	}
}

func (r *rig) wait() {
	ctx := r.Context()
	r.fast(10)
	seq := r.is().Seq
	id := r.later(time.Second, offA)
	if c := need[plantapi.Changes](r)(r.s.Changes(ctx, seq, time.Minute)); len(c.Changes) == 0 {
		r.Error("a wait gave nothing")
	}
	r.done(id)
}

func (r *rig) scale() {
	ctx := r.Context()
	c, err := r.s.Scale(ctx, 0)
	was := need[plantapi.Clock](r)(r.s.Clock(ctx)).Now
	if err != nil {
		r.refusal("scale", err)
		r.left()
	} else if now := need[plantapi.Clock](r)(r.s.Clock(ctx)).Now; c.Scale != 0 || !now.Equal(was) {
		r.Errorf("at scale %v the time went from %v to %v", c.Scale, was, now)
	}
	_, err = r.s.Scale(ctx, 2000)
	r.refusal("a scale out of range", err)
	_, err = r.s.Line(ctx, plantapi.Line{Epoch: was, Site: was, Scale: 1, Number: 1})
	r.refused("a line of a free one", err, "free")
}

// line holds that a driven one goes by a line until its next step.
func (r *rig) line() {
	ctx := r.Context()
	was := r.is().Now
	off, on := plantapi.Act{Do: "feed/off", Of: "spare"}, plantapi.Act{Do: "feed/on", Of: "spare"}
	r.later(10*time.Second, off)
	// The first line says where the time begins, and what waits has as long left. A line of scale 0 says the time whatever the
	// computer's clock shows.
	before := was.Add(-time.Hour)
	first := plantapi.Line{Epoch: was, Site: before, Number: 5}
	c := need[plantapi.Clock](r)(r.s.Line(ctx, first))
	s := need[plantapi.Schedule](r)(r.s.Schedule(ctx))
	if c.Scale != 0 || !c.Now.Equal(before) || len(s.Entries) != 1 || !s.Entries[0].Due.Equal(before.Add(10*time.Second)) {
		r.Errorf("by the first line: %+v, waits %+v", c, s.Entries)
	}
	if again := need[plantapi.Clock](r)(r.s.Line(ctx, first)); !again.Now.Equal(before) {
		r.Errorf("the same line again: %+v", again)
	}
	other := first
	other.Site = was
	_, err := r.s.Line(ctx, other)
	r.refused("the last number with another line", err, "conflict")
	other.Number = 4
	_, err = r.s.Line(ctx, other)
	r.refused("an older line", err, "conflict")
	_, err = r.s.Line(ctx, plantapi.Line{Epoch: was, Site: was, Scale: 2000, Number: 6})
	r.refused("a scale out of range", err, "bad-body")
	ahead := before.Add(time.Minute)
	if c = need[plantapi.Clock](r)(r.s.Line(ctx, plantapi.Line{Epoch: was, Site: ahead, Number: 6})); !c.Now.Equal(ahead) {
		r.Errorf("by a line ahead: %v, want %v", c.Now, ahead)
	}
	if c = need[plantapi.Clock](r)(r.s.Line(ctx, plantapi.Line{Epoch: was, Site: before, Number: 7})); !c.Now.Equal(ahead) {
		r.Errorf("by a line behind: %+v", c)
	}
	// It goes by itself, and is told of devices as a free one is.
	r.ok(r.s.Tell(ctx, draws(700, 1000)))
	c = need[plantapi.Clock](r)(r.s.Line(ctx, plantapi.Line{Epoch: was, Site: ahead, Scale: 100, Number: 8}))
	if c.Scale != 100 || c.Now.Before(ahead) {
		r.Errorf("by a line that runs: %+v", c)
	}
	r.done(r.later(2*time.Second, on))
	if p := r.plant(); p.Devices[ext].Watts != 1400 || p.Feeds["spare"].Off {
		r.Errorf("without a step: ext %+v, spare %+v", p.Devices[ext], p.Feeds["spare"])
	}
	if !r.steps {
		return
	}
	// A step ends that.
	got := r.step(5, plantapi.Step{})
	if c = need[plantapi.Clock](r)(r.s.Clock(ctx)); c.Scale != 0 || c.Now.Before(got.Now) || r.is().Step != 1 {
		r.Errorf("after a step: %+v, stepped to %v", c, got.Now)
	}
	r.refused("told after a step", r.s.Tell(ctx, draws(1, 1)), "driven")
}

// restart holds that a new run has a name of its own and counts from 1, and goes on from a snapshot of the one before.
func (r *rig) restart() {
	ctx := r.Context()
	can, is := r.s.(Restarts)
	if !is {
		r.skips("no restart")
	}
	r.act(offB)
	r.eventually("b is off", r.off("b"))
	taken, was := r.taken(), r.is().Run
	r.s, r.number, r.lines = can.Restart(r.T), 0, 0
	if st := r.is(); st.Run == was || st.Step != 0 || r.plant().Feeds["b"].Off {
		r.Errorf("the new run: %+v, and the one before was %s", st, was)
	}
	if r.steps {
		_, err := r.s.Step(ctx, plantapi.Step{Number: 7, Seconds: 1})
		r.refused("the next step of the last run", err, "out-of-step")
		if no, is := errors.AsType[*plantapi.Refusal](err); is && no.Expected != 1 {
			r.Errorf("a new run expects %d", no.Expected)
		}
	}
	r.ok(r.s.Restore(ctx, taken.Snapshot))
	if !r.plant().Feeds["b"].Off {
		r.Error("it does not go on from the snapshot")
	}
	r.passes()
}

// silence holds that a parent that is not heard is missed until it is heard, and that both are told.
func (r *rig) silence() {
	can, is := r.s.(Silences)
	if !is {
		r.skips("no silence")
	}
	const word = "no-parent"
	told := func(after uint64, key string) func() bool {
		return func() bool {
			return r.changed(after, func(c plantapi.Change) bool { return c.Kind == plantapi.ChangeNoParent && c.Key == key })
		}
	}
	r.passes()
	seq := r.is().Seq
	can.Silence()
	c := need[plantapi.Changes](r)(r.s.Changes(r.Context(), seq, time.Minute))
	if st := r.is(); len(c.Changes) == 0 || !told(seq, plantapi.On)() || st.Valid || !slices.Contains(st.Why, word) {
		r.Errorf("without a parent: %+v, changes %+v", st, c.Changes)
	}
	seq = c.Seq
	r.passes()
	need[plantapi.Changes](r)(r.s.Changes(r.Context(), seq, time.Minute))
	if st := r.is(); !told(seq, plantapi.Off)() || slices.Contains(st.Why, word) || !slices.Contains(st.WhyBefore, word) {
		r.Errorf("with its parent again: %+v", st)
	}
}

// graph holds that a question is answered with what the plant has.
func (r *rig) graph() {
	can, is := r.s.(Asks)
	if !is {
		r.skips("no graph")
	}
	r.act(offA)
	r.eventually("a is off", r.off("a"))
	data, err := can.Ask(r.Context(), `{why feed(name: "a") {off devices {name asOf}} none: device(name: "none") {name}}`)
	r.ok(err)
	var got struct {
		Why  []string
		Feed struct {
			Off     bool
			Devices []struct{ Name string }
		}
		None *struct{}
	}
	r.ok(json.Unmarshal(data, &got))
	if !got.Feed.Off || len(got.Feed.Devices) != 2 || got.None != nil || len(got.Why) != len(r.is().Why) {
		r.Errorf("the graph has %s", data)
	}
}

// noPlant holds that without a plant what needs one is refused, and that a refused step does not use up its number.
func (r *rig) noPlant() {
	r.Helper()
	ctx := r.Context()
	st := need[plantapi.Status](r)(r.s.Status(ctx))
	if st.Valid || !slices.Contains(st.Why, "no-plant") || st.Step != 0 {
		r.Errorf("without a plant the status is %+v", st)
	}
	need[plantapi.Clock](r)(r.s.Clock(ctx))
	need[plantapi.Changes](r)(r.s.Changes(ctx, 0, 0))
	no := func(what string, err error) { r.Helper(); r.refused(what, err, "no-plant") }
	if r.driven {
		_, err := r.s.Step(ctx, plantapi.Step{Number: 1, Seconds: 1})
		r.refusal("a step", err)
	}
	_, err := r.s.Do(ctx, offA)
	no("an act", err)
	_, err = r.s.Later(ctx, time.Hour, offA)
	no("an act for later", err)
	_, err = r.s.Schedule(ctx)
	no("the schedule", err)
	no("a cancel", r.s.Cancel(ctx, 1))
	_, err = r.s.WhatIf(ctx, offA)
	no("a what-if", err)
	_, err = r.s.Snapshot(ctx)
	no("a snapshot", err)
	no("a restore", r.s.Restore(ctx, []byte("{}")))
	no("a check", r.s.Check(ctx, []byte("{}")))
	need[plantapi.Loaded](r)(r.s.Load(ctx, plantapi.Load{Plant: Plant(r, "suite")}))
	if st = need[plantapi.Status](r)(r.s.Status(ctx)); slices.Contains(st.Why, "no-plant") {
		r.Errorf("with a plant the status is %+v", st)
	}
	if r.driven && r.takesSteps() {
		if a := need[plantapi.Stepped](r)(r.s.Step(ctx, plantapi.Step{Number: 1, Seconds: 1})); a.Number != 1 {
			r.Errorf("the first step is %+v", a)
		}
	}
}
