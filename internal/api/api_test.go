// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/libhootl/api/operator"
	"github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/internal/host"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
	"github.com/sineferro/updraft/plantapi"
	"github.com/sineferro/updraft/plantapi/planttest"
)

// Two devices on two feeds: one that updraft works out, and one outside.
const small = `apiVersion: updraft/v1
kind: Plant
kinds:
  devices:
    server:
      from: invented
      parts: {cpu: {idle: 100, busy: 300, stores: 600, within: 0.04, passes: 14, toAir: 1, limit: 90}}
      fans: {fan: {still: 2, turning: 18}}
      air: [{flow: 0.1, stages: [{past: [fan]}, {past: [cpu]}]}]
      stops: 200
    told: {outside: true, cords: 1}
feeds:
  a: {}
  b: {}
devices:
  own: {kind: server, feeds: [a], air: 22}
  ext: {kind: told, feeds: [b], air: 22}
`

type rig struct {
	*plantapi.Client
	base *clock.Driven
	h    *host.Host
	url  string
}

const readers = "reads"

func start(t *testing.T, driven bool) rig {
	t.Helper()
	return startWith(t, spec(t, small), driven)
}

// spec is the built plant that a test writes as YAML.
func spec(t *testing.T, text string) *plant.Plant {
	t.Helper()
	var p struct {
		APIVersion  string `yaml:"apiVersion"`
		Kind        string `yaml:"kind"`
		plant.Plant `yaml:",inline"`
	}
	d := yaml.NewDecoder(strings.NewReader(text))
	d.KnownFields(true)
	if err := d.Decode(&p); err != nil {
		t.Fatal(err)
	}
	return &p.Plant
}

// startWith is a server of a built plant, or of none for nil.
func startWith(t *testing.T, p *plant.Plant, driven bool) rig {
	t.Helper()
	base := clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	h, err := host.New(host.Config{Plant: p, Base: base, Driven: driven, ParentTimeout: time.Minute,
		Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(h, slog.New(slog.DiscardHandler), true)
	srv := httptest.NewServer(s.handler(operator.Tokens{Admin: func() string { return "all" },
		Readers: func() []string { return []string{readers} }}))
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	c, err := plantapi.Dial(srv.URL, func() string { return "all" }, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return rig{c, base, h, srv.URL}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func wantRefused(t *testing.T, err error, status int, word string) *plantapi.Refusal {
	t.Helper()
	r, is := errors.AsType[*plantapi.Refusal](err)
	if !is || r.Status != status || r.Reason != word {
		t.Fatalf("got %v, want %d %s", err, status, word)
	}
	return r
}

var feedOff = plantapi.Act{Do: "feed/off", Of: "a"}

func told(watts float64) map[string]edgeapi.Out {
	return map[string]edgeapi.Out{"ext": {Feeds: []float64{watts}, Exhaust: watts, Speed: 1, Coolant: []edgeapi.Branch{}}}
}

func TestDrivenSteps(t *testing.T) {
	r, ctx := start(t, true), t.Context()
	was := must[plantapi.Status](t)(r.Status(ctx))
	if was.Mode != plantapi.Driven || was.Scale != 0 || !was.Valid {
		t.Fatalf("status %+v", was)
	}
	in := plantapi.Step{Number: 1, Seconds: 10, Told: told(500)}
	first := must[plantapi.Stepped](t)(r.Step(ctx, in))
	if first.Told["ext"].Feeds[0] != 500 || !first.Feeds["a"] || first.Next["ext"].Air.Temperature != 22 ||
		!first.Now.Equal(was.Now.Add(10*time.Second)) {
		t.Fatalf("step %+v", first)
	}
	if _, has := first.Next["own"]; has {
		t.Error("a device that updraft works out is given nothing from outside")
	}
	if got := must[plantapi.Plant](t)(r.Plant(ctx)); got.Plant.Feeds["b"].Watts != 500 {
		t.Errorf("b draws %v", got.Plant.Feeds["b"].Watts)
	}
	again := must[plantapi.Stepped](t)(r.Step(ctx, in))
	if !reflect.DeepEqual(again, first) {
		t.Errorf("the same step gave %+v", again)
	}
	other := in
	other.Seconds = 11
	_, err := r.Step(ctx, other)
	if e := wantRefused(t, err, http.StatusConflict, "out-of-step"); e.Expected != 2 {
		t.Errorf("expected %d", e.Expected)
	}
	_, err = r.Step(ctx, plantapi.Step{Number: 3, Seconds: 1})
	wantRefused(t, err, http.StatusConflict, "out-of-step")

	// A step that is refused changes nothing and uses no number.
	_, err = r.Step(ctx, plantapi.Step{Number: 2, Seconds: 1, Acts: []plantapi.Act{feedOff, {Do: "feed/off", Of: "none"}}})
	wantRefused(t, err, http.StatusBadRequest, "invalid")
	second := must[plantapi.Stepped](t)(r.Step(ctx, plantapi.Step{Number: 2, Seconds: 1}))
	if !second.Feeds["a"] || second.Told["ext"].Feeds[0] != 500 {
		t.Errorf("after a refused step: %+v", second)
	}
	third := must[plantapi.Stepped](t)(r.Step(ctx, plantapi.Step{Number: 3, Seconds: 1, Acts: []plantapi.Act{feedOff}}))
	if third.Feeds["a"] || !slices.ContainsFunc(third.Events, func(e plant.Event) bool { return e.Of == "own" }) {
		t.Errorf("after feed a was lost: %+v", third)
	}
}

func TestModes(t *testing.T) {
	ctx := t.Context()
	driven, free := start(t, true), start(t, false)
	_, err := driven.Scale(ctx, 2)
	wantRefused(t, err, http.StatusConflict, "driven")
	wantRefused(t, driven.Tell(ctx, told(1)), http.StatusConflict, "driven")
	_, err = free.Line(ctx, plantapi.Line{Scale: 1, Number: 1})
	wantRefused(t, err, http.StatusConflict, "free")
	_, err = free.Step(ctx, plantapi.Step{Number: 1, Seconds: 1})
	wantRefused(t, err, http.StatusConflict, "not-driven")
}

func TestNoParent(t *testing.T) {
	r, ctx := start(t, true), t.Context()
	r.base.Advance(time.Minute)
	if st := must[plantapi.Status](t)(r.Status(ctx)); st.Valid || !slices.Equal(st.Why, []string{"no-parent"}) {
		t.Fatalf("status %+v", st)
	}
	must[plantapi.Stepped](t)(r.Step(ctx, plantapi.Step{Number: 1, Seconds: 1}))
	if st := must[plantapi.Status](t)(r.Status(ctx)); !st.Valid {
		t.Errorf("why %v", st.Why)
	}
}

// pass moves the computer's clock once the plant waits on it, and returns once it has stepped and waits again.
func (r rig) pass(t *testing.T, d time.Duration) {
	t.Helper()
	if err := r.base.BlockUntil(1, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	r.base.Advance(d)
	if err := r.base.BlockUntil(1, 10*time.Second); err != nil {
		t.Fatal(err)
	}
}

func seconds(t *testing.T, r rig) float64 {
	t.Helper()
	v := r.h.View()
	return v.Model.Seconds(v.State)
}

func TestFreeGoesByItsClock(t *testing.T) {
	r, ctx := start(t, false), t.Context()
	must[plantapi.Clock](t)(r.Scale(ctx, 1))
	from := must[plantapi.Plant](t)(r.Plant(ctx))
	if err := r.Tell(ctx, told(700)); err != nil {
		t.Fatal(err)
	}
	id := must[int](t)(r.Later(ctx, 500*time.Millisecond, feedOff))
	if s := must[plantapi.Schedule](t)(r.Schedule(ctx)); len(s.Entries) != 1 || s.Entries[0].ID != id {
		t.Fatalf("schedule %+v", s)
	}
	r.pass(t, time.Second)
	got := must[plantapi.Plant](t)(r.Plant(ctx))
	if !got.At.Equal(from.At.Add(time.Second)) || got.Plant.Feeds["a"].Live || got.Plant.Feeds["b"].Watts != 700 {
		t.Fatalf("after a second: %v %+v %+v", got.At.Sub(from.At), got.Plant.Feeds["a"], got.Plant.Feeds["b"])
	}
	changes := must[plantapi.Changes](t)(r.Changes(ctx, 0, 0))
	i := slices.IndexFunc(changes.Changes, func(c plantapi.Change) bool { return c.Kind == plantapi.ChangeAct })
	if i < 0 || changes.Changes[i].ActID != id || !changes.Changes[i].At.Equal(from.At.Add(500*time.Millisecond)) {
		t.Fatalf("changes %+v", changes.Changes)
	}
	wantRefused(t, r.Cancel(ctx, id), http.StatusConflict, "not-pending")
	wantRefused(t, r.Cancel(ctx, id+1), http.StatusBadRequest, "no-entry")

	must[plantapi.Clock](t)(r.Scale(ctx, 0))
	at := seconds(t, r)
	r.base.Advance(time.Hour)
	if now := seconds(t, r); now != at {
		t.Errorf("a plant whose clock stands moved from %v to %v", at, now)
	}
}

// The schema's limits of a line are those of the clock, and the numbers of lines begin at 1.
func TestLine(t *testing.T) {
	r, ctx := start(t, true), t.Context()
	now := r.base.Now()
	c := must[plantapi.Clock](t)(r.Line(ctx, plantapi.Line{Epoch: now, Site: now.Add(time.Hour), Scale: 0, Number: 5}))
	if c.Scale != 0 || !c.Now.Equal(now.Add(time.Hour)) {
		t.Fatalf("clock %+v", c)
	}
	_, err := r.Line(ctx, plantapi.Line{Epoch: now, Site: now, Scale: 1})
	wantRefused(t, err, http.StatusBadRequest, "bad-body")
}

func TestActsAndWhatIf(t *testing.T) {
	r, ctx := start(t, true), t.Context()
	would := must[plantapi.Would](t)(r.WhatIf(ctx, feedOff))
	if would.Feeds["a"] || would.Devices["own"] || !would.Devices["ext"] {
		t.Fatalf("would %+v", would)
	}
	if p := must[plantapi.Plant](t)(r.Plant(ctx)); !p.Plant.Feeds["a"].Live || p.Seq != 0 {
		t.Fatalf("what-if changed the plant: %+v", p)
	}
	must[plantapi.Done](t)(r.Do(ctx, feedOff))
	must[plantapi.Done](t)(r.Do(ctx, feedOff))
	if p := must[plantapi.Plant](t)(r.Plant(ctx)); !p.Plant.Feeds["a"].Off || p.Seq != 1 {
		t.Fatalf("a repeat is no change: seq %d", p.Seq)
	}
	load := 0.5
	must[plantapi.Done](t)(r.Do(ctx, plantapi.Act{Do: "load", Of: "own", To: &load}))
	_, err := r.Do(ctx, plantapi.Act{Do: "load", Of: "own"})
	wantRefused(t, err, http.StatusBadRequest, "bad-body")
	_, err = r.Do(ctx, plantapi.Act{Do: "feed/off", Of: "none"})
	wantRefused(t, err, http.StatusBadRequest, "invalid")
	_, err = r.Later(ctx, time.Second, plantapi.Act{Do: "feed/off", Of: "none"})
	wantRefused(t, err, http.StatusBadRequest, "invalid")
}

// resolved is the plant small of the suite's roost, which has the names of `small`, with more feeds.
func resolved(t *testing.T, more ...string) *plantfile.Plant {
	p := planttest.Plant(t, "small")
	for _, name := range more {
		p.Feeds[name] = plantfile.Feed{}
	}
	return p
}

func TestLoad(t *testing.T) {
	r, ctx := start(t, true), t.Context()
	load := func(p *plantfile.Plant, anew bool) plantapi.Loaded {
		t.Helper()
		return must[plantapi.Loaded](t)(r.Load(ctx, plantapi.Load{Plant: p, Anew: anew}))
	}
	load(resolved(t), true)
	must[plantapi.Done](t)(r.Do(ctx, feedOff))
	busier := resolved(t)
	busier.Devices["server"].Parts[0].Busy = 400
	same := load(busier, false)
	if !same.Carried || !slices.Equal(same.Outside, []string{"ext"}) || !slices.Equal(same.Feeds, []string{"a", "b"}) {
		t.Fatalf("loaded %+v", same)
	}
	if p := must[plantapi.Plant](t)(r.Plant(ctx)); !p.Plant.Feeds["a"].Off {
		t.Error("the feed that was off is on after a load that carries")
	}
	if !slices.Contains(same.Kept, "feed a") || len(same.New)+len(same.Gone) != 0 {
		t.Errorf("of the same it tells %+v", same)
	}
	grown := load(resolved(t, "c"), false)
	if !grown.Carried || grown.Rests || !slices.Equal(grown.New, []string{"feed c"}) ||
		!slices.Contains(grown.Kept, "device own") {
		t.Fatalf("grown %+v", grown)
	}
	if p := must[plantapi.Plant](t)(r.Plant(ctx)); !p.Plant.Feeds["a"].Off || p.Plant.Feeds["c"].Off {
		t.Error("the feed that was off is not, after a plant with one more")
	}
	if back := load(resolved(t), false); !slices.Equal(back.Gone, []string{"feed c"}) {
		t.Errorf("back %+v", back)
	}
	// What the files leave out is named with its file and key, once, beside what the plant leaves out.
	was := load(resolved(t), false)
	for _, place := range []string{"/devices/server/parts/cpu/clockExponent", "/devices/box/supplies/psu1/within"} {
		n := 0
		for _, f := range was.Invented {
			if f.Place == place {
				n++
			}
		}
		has := must[plantapi.Plant](t)(r.Plant(ctx))
		if n != 1 || !slices.ContainsFunc(has.Invented, func(f plant.Filled) bool { return f.Place == place }) {
			t.Errorf("%s is listed %d times in %+v", place, n, was.Invented)
		}
	}
	step := 0.25
	for _, bad := range []struct {
		plant *plantfile.Plant
		step  *float64
	}{
		{plant: &plantfile.Plant{Kind: "secret-word"}},
		{plant: resolved(t), step: new(-1.0)},
	} {
		_, err := r.Load(ctx, plantapi.Load{Plant: bad.plant, Step: bad.step})
		if e := wantRefused(t, err, http.StatusBadRequest, "bad-plant"); e.Detail == "" {
			t.Errorf("%+v: no place", bad)
		} else if strings.Contains(e.Detail, "secret-word") {
			t.Errorf("the refusal has what was sent: %q", e.Detail)
		}
	}
	_, err := r.Load(ctx, plantapi.Load{})
	wantRefused(t, err, http.StatusBadRequest, "bad-body")
	stepped := must[plantapi.Loaded](t)(r.Load(ctx, plantapi.Load{Plant: resolved(t), Step: &step}))
	if slices.ContainsFunc(stepped.Invented, func(f plant.Filled) bool { return f.Place == "/step" }) ||
		!slices.ContainsFunc(was.Invented, func(f plant.Filled) bool { return f.Place == "/step" }) {
		t.Errorf("a step of the caller is not one that was filled in: %+v", stepped.Invented)
	}
	anew := load(resolved(t, "c"), true)
	if anew.Carried || !anew.Rests || len(anew.Feeds) != 3 || len(anew.Kept)+len(anew.New)+len(anew.Gone) != 0 {
		t.Fatalf("anew %+v", anew)
	}
	if p := must[plantapi.Plant](t)(r.Plant(ctx)); p.Plant.Feeds["a"].Off {
		t.Error("it did not begin anew")
	}
}

// A host without a plant says so, and what it is sent is as if the program had built the same plant itself.
func TestNoPlant(t *testing.T) {
	ctx := t.Context()
	for _, name := range []string{"suite", "small", "other"} {
		r := startWith(t, nil, true)
		st := must[plantapi.Status](t)(r.Status(ctx))
		if st.Valid || !slices.Equal(st.Why, []string{host.NoPlant}) || len(st.StandIns) != 0 {
			t.Fatalf("without a plant: %+v", st)
		}
		if p := must[plantapi.Plant](t)(r.Plant(ctx)); len(p.Plant.Feeds)+len(p.Invented) != 0 {
			t.Errorf("without a plant there is %+v", p)
		}
		_, err := r.Load(ctx, plantapi.Load{Plant: &plantfile.Plant{}})
		wantRefused(t, err, http.StatusBadRequest, "bad-plant")
		l := must[plantapi.Loaded](t)(r.Load(ctx, plantapi.Load{Plant: planttest.Plant(t, name)}))
		if l.Carried {
			t.Errorf("the first plant goes on from nothing: %+v", l)
		}
		st = must[plantapi.Status](t)(r.Status(ctx))
		if !st.Valid || !slices.Equal(st.StandIns, []string{host.Invented}) {
			t.Errorf("loaded: %+v", st)
		}
		b, err := fromroost.Build(planttest.Plant(t, name))
		if err != nil {
			t.Fatal(err)
		}
		own := startWith(t, &b.Plant, true)
		for i := range 2 {
			sent, built := must[plantapi.Taken](t)(r.Snapshot(ctx)), must[plantapi.Taken](t)(own.Snapshot(ctx))
			if !bytes.Equal(sent.Snapshot, built.Snapshot) {
				t.Errorf("%s, after %d steps: %s, built %s", name, i, sent.Snapshot, built.Snapshot)
			}
			in := plantapi.Step{Number: uint64(i + 1), Seconds: 60}
			must[plantapi.Stepped](t)(r.Step(ctx, in))
			must[plantapi.Stepped](t)(own.Step(ctx, in))
		}
	}
}

// The answer to a load names what has no `stops`, and so the air of the room and not that of its aisle.
func TestLoadSaysWhatStandsAside(t *testing.T) {
	r := startWith(t, nil, true)
	p := planttest.Plant(t, "suite")
	if l := must[plantapi.Loaded](t)(r.Load(t.Context(), plantapi.Load{Plant: p})); l.Aside == nil || len(l.Aside) != 0 {
		t.Errorf("of a plant whose devices all have it: %q", l.Aside)
	}
	for name, is := range p.Devices {
		is.Air.Face = nil
		p.Devices[name] = is
	}
	if l := must[plantapi.Loaded](t)(r.Load(t.Context(), plantapi.Load{Plant: p})); len(l.Aside) != 1 {
		t.Errorf("it says %q", l.Aside)
	}
}

// A plant of 4096 machines is well within what a call takes, and its answer within what a client takes.
func TestLoadLarge(t *testing.T) {
	r := startWith(t, nil, true)
	p := planttest.Plant(t, "small")
	one := p.Units["own"]
	for i := range 4094 {
		p.Units[fmt.Sprintf("own%d", i)] = one
	}
	text, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	l := must[plantapi.Loaded](t)(r.Load(t.Context(), plantapi.Load{Plant: p}))
	answer, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes are sent and %d answered", len(text), len(answer))
	if len(l.Devices) != 4096 || len(text) > mostPlant/4 || len(answer) > plantapi.MaxAnswer/4 {
		t.Errorf("%d devices, %d bytes of %d, %d of %d", len(l.Devices), len(text), mostPlant, len(answer), plantapi.MaxAnswer)
	}
}

func TestSnapshot(t *testing.T) {
	r, ctx := start(t, true), t.Context()
	must[plantapi.Stepped](t)(r.Step(ctx, plantapi.Step{Number: 1, Seconds: 10, Told: told(300)}))
	must[int](t)(r.Later(ctx, 20*time.Second, feedOff))
	taken := must[plantapi.Taken](t)(r.Snapshot(ctx))
	saved := must[plantapi.Plant](t)(r.Plant(ctx))
	must[plantapi.Stepped](t)(r.Step(ctx, plantapi.Step{Number: 2, Seconds: 30, Told: told(900)}))

	if err := r.Check(ctx, taken.Snapshot); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, r.Check(ctx, []byte("{}")), http.StatusBadRequest, "not-snapshot")
	wantRefused(t, r.Restore(ctx, []byte(`{"version":2}`)), http.StatusBadRequest, "other-version")
	other := start(t, true)
	must[plantapi.Loaded](t)(other.Load(ctx, plantapi.Load{Plant: resolved(t, "c"), Anew: true}))
	wantRefused(t, other.Restore(ctx, taken.Snapshot), http.StatusConflict, "other-site")

	if err := r.Restore(ctx, taken.Snapshot); err != nil {
		t.Fatal(err)
	}
	back := must[plantapi.Plant](t)(r.Plant(ctx))
	if !reflect.DeepEqual(back.Plant, saved.Plant) {
		t.Errorf("restored %+v, saved %+v", back.Plant, saved.Plant)
	}
	s := must[plantapi.Schedule](t)(r.Schedule(ctx))
	if len(s.Entries) != 1 || s.Entries[0].Due.Sub(s.Now) != 20*time.Second {
		t.Errorf("the act that waited has %+v", s)
	}
}

func TestAReaderOnlyReads(t *testing.T) {
	r := start(t, true)
	c := must[*plantapi.Client](t)(plantapi.Dial(r.url, func() string { return readers }, nil))
	must[plantapi.Plant](t)(c.Plant(t.Context()))
	_, err := c.Do(t.Context(), feedOff)
	wantRefused(t, err, http.StatusForbidden, operator.ReadOnly)
}
