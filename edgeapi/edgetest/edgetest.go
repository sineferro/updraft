// SPDX-License-Identifier: Apache-2.0

// Package edgetest holds any server of a device's edge to what a plant may rely on. It looks only at what a driver sees, and
// asks for no number that depends on how the device is worked out.
package edgetest

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/updraft/edgeapi"
)

// Server is what the suite asks of a server. *edgeapi.Client is one.
type Server interface {
	Edge(context.Context) (edgeapi.Edge, error)
	Step(context.Context, edgeapi.Step) (edgeapi.Stepped, error)
	Leave(context.Context, string) error
}

// Start gives a server of its own, of a device that nobody drives, and ends it with the test.
type Start func(t testing.TB) Server

// Silences is a server whose own clock, by which a driver is missed, can be moved.
type Silences interface{ Silence(passed time.Duration) }

// Part is one part of the suite.
type Part func(t testing.TB, start Start)

// Parts are the parts by name. Run runs them all.
func Parts() map[string]Part {
	all := map[string]Part{}
	for name, part := range map[string]func(*rig){"about": (*rig).about, "answers": (*rig).answers,
		"numbering": (*rig).numbering, "once": (*rig).once, "second": (*rig).second, "leave": (*rig).leave,
		"silence": (*rig).silence, "refusals": (*rig).refusals, "scale": (*rig).scale} {
		all[name] = func(t testing.TB, start Start) {
			t.Helper()
			s := start(t)
			r := &rig{TB: t, s: s}
			r.of = r.edge()
			part(r)
		}
	}
	return all
}

// Run runs the suite, each part on a server of its own. It gives the parts that it left out, as the server does not have what
// they need from beside its API.
func Run(t *testing.T, start Start) (skipped []string) {
	t.Helper()
	parts := Parts()
	for _, name := range slices.Sorted(maps.Keys(parts)) {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if t.Skipped() {
					skipped = append(skipped, name)
				}
			}()
			parts[name](t, start)
		})
	}
	return skipped
}

type rig struct {
	testing.TB
	s  Server
	of edgeapi.Edge // as it was before the part
}

func (r *rig) edge() edgeapi.Edge {
	r.Helper()
	of, err := r.s.Edge(r.Context())
	if err != nil {
		r.Fatalf("edge: %v", err)
	}
	return of
}

// step is a good step of the device: all cords have power, and its air is at 24 C.
func (r *rig) step(driver string, number uint64) edgeapi.Step {
	in := edgeapi.Step{Driver: driver, Number: number, Seconds: 1, Power: make([]bool, len(r.of.Cords)),
		In: edgeapi.In{Air: edgeapi.Air{Temperature: 24, Sensor: 24, Stream: edgeapi.Stream{Told: true, Flow: 0.05}},
			Coolant: make([]edgeapi.Coolant, r.of.Circuits)}}
	for i := range in.Power {
		in.Power[i] = true
	}
	for i := range in.Coolant {
		in.Coolant[i] = edgeapi.Coolant{Temperature: 32, Stream: edgeapi.Stream{Told: true, Flow: 1e-4}}
	}
	return in
}

// done has a step be done, and holds its answer to its form.
func (r *rig) done(in edgeapi.Step) edgeapi.Stepped {
	r.Helper()
	a, err := r.s.Step(r.Context(), in)
	if err != nil {
		r.Fatalf("step %d of %s: %v", in.Number, in.Driver, err)
	}
	if err := a.Check(in, r.of); err != nil {
		r.Errorf("the answer to step %d: %v", in.Number, err)
	}
	return a
}

// refused has a step be refused with a word, and gives the number that the refusal expects.
func (r *rig) refused(in edgeapi.Step, word string) (expected uint64) {
	r.Helper()
	a, err := r.s.Step(r.Context(), in)
	no, is := errors.AsType[*edgeapi.Refusal](err)
	if !is || no.Reason != word {
		r.Errorf("step %d of %q: %+v %v, not %s", in.Number, in.Driver, a.Out, err, word)
		return 0
	}
	return no.Expected
}

func (r *rig) leaves(driver string) {
	r.Helper()
	if err := r.s.Leave(r.Context(), driver); err != nil {
		r.Errorf("leave of %s: %v", driver, err)
	}
}

// driver holds who the device says to have.
func (r *rig) driver(who string, number uint64) {
	r.Helper()
	if of := r.edge(); of.Driver != who || of.Number != number || (of.Heard == "") != (who == "") {
		r.Errorf("driven by %q at %d, heard %q, not by %q at %d", of.Driver, of.Number, of.Heard, who, number)
	}
}

func (r *rig) about() {
	r.Helper()
	if err := r.of.Check(); err != nil {
		r.Errorf("edge: %v", err)
	}
	if r.of.Run == "" {
		r.Error("edge: no run")
	}
	r.driver("", 0)
}

func (r *rig) answers() {
	r.Helper()
	a := r.done(r.step("a", 1))
	if a.Mode != r.of.Mode {
		r.Errorf("the mode is %q in the answer and %q in the edge", a.Mode, r.of.Mode)
	}
	// A free one answers what its last tick told, which may be from before.
	if r.of.Mode == edgeapi.Driven {
		dark := r.step("a", 2)
		clear(dark.Power)
		for i, watts := range r.done(dark).Out.Feeds {
			if watts != 0 {
				r.Errorf("cord %d is dark, and gives %g W", i, watts)
			}
		}
	}
}

// The first step of a driver sets the numbering, and after that only the last again and the next are answered.
func (r *rig) numbering() {
	r.Helper()
	r.done(r.step("a", 7))
	second := r.step("a", 8)
	answer := r.done(second)
	if again := r.done(second); !reflect.DeepEqual(again, answer) {
		r.Errorf("the same step again is answered %+v, then %+v", answer, again)
	}
	other := second
	other.Seconds = 2
	for _, in := range []edgeapi.Step{other, r.step("a", 7), r.step("a", 10), r.step("a", 1)} {
		if expected := r.refused(in, edgeapi.OutOfStep); expected != 9 {
			r.Errorf("step %d: %d is expected, not 9", in.Number, expected)
		}
	}
	r.driver("a", 8)
	r.done(r.step("a", 9))
}

// A repeat is not done again: the time of a driven device passes once for each number.
func (r *rig) once() {
	r.Helper()
	first := r.done(r.step("a", 1))
	long := r.step("a", 2)
	long.Seconds = 5
	r.done(long)
	r.done(long)
	sign := r.step("a", 3)
	sign.Seconds = 0
	if now := r.done(sign).Now; r.of.Mode == edgeapi.Driven && now.Sub(first.Now) != 5*time.Second {
		r.Errorf("a step of 5 s, sent twice, passed %v", now.Sub(first.Now))
	}
}

func (r *rig) second() {
	r.Helper()
	r.done(r.step("a", 1))
	r.refused(r.step("b", 2), edgeapi.OtherDriver)
	r.refused(r.step("b", 40), edgeapi.OtherDriver)
	r.leaves("b")
	r.driver("a", 1)
	r.done(r.step("a", 2))
}

func (r *rig) leave() {
	r.Helper()
	r.done(r.step("a", 1))
	r.leaves("a")
	r.driver("", 0)
	r.done(r.step("b", 99))
	r.driver("b", 99)
}

// A driver keeps the device for the lease from its last call, and then another may take it.
func (r *rig) silence() {
	r.Helper()
	s, can := r.s.(Silences)
	if !can {
		r.Skip("the server cannot be silent")
	}
	r.done(r.step("a", 1))
	s.Silence(edgeapi.Lease * 8 / 10)
	sign := r.step("a", 2)
	sign.Seconds = 0
	r.done(sign)
	s.Silence(edgeapi.Lease * 8 / 10)
	r.refused(r.step("b", 1), edgeapi.OtherDriver)
	s.Silence(edgeapi.Lease)
	r.driver("", 0)
	r.done(r.step("b", 1))
	r.refused(r.step("a", 3), edgeapi.OtherDriver)
}

// bad are steps that no device takes.
func (r *rig) bad(number uint64) map[string]edgeapi.Step {
	all := map[string]edgeapi.Step{}
	add := func(name string, change func(*edgeapi.Step)) {
		in := r.step("a", number)
		change(&in)
		all[name] = in
	}
	add("no driver", func(s *edgeapi.Step) { s.Driver = "" })
	add("a cord too many", func(s *edgeapi.Step) { s.Power = append(s.Power, true) })
	add("a circuit too many", func(s *edgeapi.Step) { s.Coolant = append(s.Coolant, edgeapi.Coolant{}) })
	add("hot air", func(s *edgeapi.Step) { s.Air.Temperature = 2000 })
	add("a long step", func(s *edgeapi.Step) { s.Seconds = edgeapi.MaxSeconds + 1 })
	add("too many layers", func(s *edgeapi.Step) {
		for range edgeapi.MaxLayers + 1 {
			s.Air.Layers = append(s.Air.Layers, edgeapi.Layer{Temperature: 20, Share: 1.0 / (edgeapi.MaxLayers + 1)})
		}
	})
	add("layers that make half", func(s *edgeapi.Step) { s.Air.Layers = []edgeapi.Layer{{Temperature: 20, Share: 0.5}} })
	if !r.of.TakesCap {
		add("a cap", func(s *edgeapi.Step) { s.Cap = new(100.0) })
	}
	return all
}

// A step that is refused takes no seat and no number.
func (r *rig) refusals() {
	r.Helper()
	for _, in := range r.bad(1) {
		r.refused(in, edgeapi.BadBody)
	}
	r.driver("", 0)
	r.done(r.step("a", 1))
	for _, in := range r.bad(2) {
		r.refused(in, edgeapi.BadBody)
	}
	r.done(r.step("a", 2))
}

func (r *rig) scale() {
	r.Helper()
	number := uint64(0)
	for _, scale := range []*float64{new(2.0), nil, new(0.0), new(1.0)} {
		number++
		in := r.step("a", number)
		in.Scale = scale
		want := r.edge().Scale
		if r.of.SetsScale && scale != nil {
			want = *scale
		}
		if got := r.done(in).Scale; got != want || r.edge().Scale != want {
			r.Errorf("step %d: the scale is %g, and %g in the edge, not %g", number, got, r.edge().Scale, want)
		}
	}
}
