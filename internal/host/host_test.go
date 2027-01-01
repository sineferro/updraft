// SPDX-License-Identifier: Apache-2.0

package host

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/libhootl/api/driven"
	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

const tiny = `apiVersion: updraft/v1
kind: Plant
feeds:
  a: {}
`

// freeAt is a free host by a driven clock.
func freeAt(t *testing.T) (*Host, *clock.Driven) {
	t.Helper()
	base := clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	h, err := New(Config{Plant: spec(t, tiny), Base: base, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h, base
}

// runs has a free host go, with its first timer set.
func runs(t *testing.T, h *Host, base *clock.Driven) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); h.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	if err := base.BlockUntil(1, 10*time.Second); err != nil {
		t.Fatal(err)
	}
}

// next waits for the changes after a number. A deadline of the computer's clock ends a wait for what never comes.
func next(t *testing.T, h *Host, after uint64) []plantapi.Change {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	q := eventlog.Query{After: after}
	q.Wait.Duration = time.Minute
	c, err := h.log.Answer(ctx, nil, q)
	if err != nil || len(c.Events) == 0 {
		t.Fatalf("no change after %d: %v", after, err)
	}
	return c.Events
}

func off() plantapi.Act { return plantapi.Act{Do: "feed/off", Of: "a"} }

func TestLate(t *testing.T) {
	h, base := freeAt(t)
	runs(t, h, base)
	base.Advance(10 * time.Second)
	if c := next(t, h, 0); c[0].Kind != plantapi.ChangeLate {
		t.Errorf("changes %+v", c)
	}
	st := h.Status()
	p, err := h.Plant()
	if err != nil || st.Valid || !slices.Equal(st.Why, []string{Late}) || !p.Late || p.Stands {
		t.Errorf("status %+v, late %v: %v", st, p.Late, err)
	}
	// It is told once, and a restore ends it.
	h.pace()
	base.Advance(10 * time.Second)
	h.pace()
	if last := h.log.Last(); last != 1 {
		t.Errorf("%d changes", last)
	}
	taken, err := h.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Restore(taken.Snapshot); err != nil || !h.Status().Valid {
		t.Errorf("status %+v: %v", h.Status(), err)
	}
}

func TestStands(t *testing.T) {
	h, base := freeAt(t)
	// Nothing that a caller sends gets so far that a step fails, so the failure is made here.
	h.told = plant.Told{"none": {}}
	base.Advance(time.Second)
	h.pace()
	p, err := h.Plant()
	if err != nil || !p.Stands || !slices.Equal(h.Status().Why, []string{Stands}) ||
		next(t, h, 0)[0].Kind != plantapi.ChangeStands {
		t.Errorf("stands %v, why %v: %v", p.Stands, h.Status().Why, err)
	}
	h.told = nil
	base.Advance(time.Second)
	h.pace()
	if p, err = h.Plant(); err != nil || p.Stands || !h.Status().Valid {
		t.Errorf("it goes on: stands %v, why %v: %v", p.Stands, h.Status().Why, err)
	}
}

func TestTooMany(t *testing.T) {
	h, base := freeAt(t)
	at := base.Now().Add(time.Hour)
	for range mostWaiting {
		if _, err := h.Later(at, off()); err != nil {
			t.Fatal(err)
		}
	}
	_, err := h.Later(at, off())
	if r, is := err.(*Refused); !is || r.Word != "too-many" {
		t.Errorf("one more: %v", err)
	}
	if n := len(waits(t, h)); n != mostWaiting {
		t.Errorf("%d wait", n)
	}
}

// A plant that stepped every hundred seconds of its time has to step every second again once its time is slow, and not only at
// the instant that it had set before.
func TestTheLineMovesThePace(t *testing.T) {
	for name, driven := range map[string]bool{"scale": false, "line": true} {
		t.Run(name, func(t *testing.T) {
			h, base := hostOf(t, tiny, driven)
			set := func(scale float64, number uint64) error {
				if !driven {
					return h.Scale(scale)
				}
				return h.Line(line(number, base.Now(), h.Now(), scale))
			}
			if err := set(1000, 1); err != nil {
				t.Fatal(err)
			}
			runs(t, h, base)
			if err := set(1, 2); err != nil {
				t.Fatal(err)
			}
			if _, err := h.Later(h.Now().Add(time.Second), off()); err != nil {
				t.Fatal(err)
			}
			base.Advance(time.Second)
			if c := next(t, h, 0); c[0].Kind != plantapi.ChangeAct {
				t.Errorf("changes %+v", c)
			}
		})
	}
}

func line(number uint64, epoch, site time.Time, scale float64) plantapi.Line {
	return plantapi.Line{Number: number, Epoch: epoch, Site: site, Scale: scale}
}

// A driven plant with a line goes by it by itself, is told of devices as a free one is, and a step ends that.
func TestADrivenPlantGoesByItsLine(t *testing.T) {
	h, base := hostOf(t, two, true)
	wantWord(t, "told without a line", h.Tell(map[string]plantapi.Out{"x": draws(100)}), "driven")
	from := h.Now()
	if err := h.Line(line(1, base.Now(), from, 1)); err != nil {
		t.Fatal(err)
	}
	runs(t, h, base)
	if err := h.Tell(map[string]plantapi.Out{"x": draws(100)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Later(from.Add(time.Second), off()); err != nil {
		t.Fatal(err)
	}
	base.Advance(time.Second)
	next(t, h, 0)
	if p, err := h.Plant(); err != nil || !p.At.Equal(from.Add(time.Second)) || h.Status().Scale != 1 || h.Clock().Scale != 1 {
		t.Fatalf("at %v of %v, %+v: %v", p.At, from, h.Status(), err)
	}
	// What the line has brought is worked out before the step goes on from there.
	base.Advance(2 * time.Second)
	got, err := h.Step(plantapi.Step{Number: 1, Seconds: 1})
	if err != nil || !got.Now.Equal(from.Add(4*time.Second)) || got.Seconds != 4 || !h.Now().Equal(got.Now) {
		t.Fatalf("stepped to %v, %v s: %v", got.Now.Sub(from), got.Seconds, err)
	}
	base.Advance(time.Minute)
	h.pace()
	if st := h.Status(); !st.Now.Equal(got.Now) || st.Scale != 0 || h.View().At != got.Now {
		t.Errorf("after a step it goes on: %+v", st)
	}
	wantWord(t, "told after a step", h.Tell(map[string]plantapi.Out{"x": draws(100)}), "driven")
	// The line that was is not a new one.
	if err := h.Line(line(1, base.Now(), from, 1)); err == nil {
		t.Error("the last number with another line was taken")
	}
}

// What was told while the line stood still holds with what the next step tells of others.
func TestAStepKeepsWhatWasToldBefore(t *testing.T) {
	h, base := hostOf(t, two, true)
	if err := h.Line(line(1, base.Now(), h.Now(), 0)); err != nil {
		t.Fatal(err)
	}
	if err := h.Tell(map[string]plantapi.Out{"x": draws(100)}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Step(plantapi.Step{Number: 1, Seconds: 1, Told: map[string]plantapi.Out{"y": draws(200)}}); err != nil {
		t.Fatal(err)
	}
	p, err := h.Plant()
	if err != nil || p.Plant.Feeds["a"].Watts != 100 || p.Plant.Feeds["b"].Watts != 200 {
		t.Errorf("a %+v, b %+v: %v", p.Plant.Feeds["a"], p.Plant.Feeds["b"], err)
	}
}

// The first line says where the time begins, and what waits has as long left as it had.
func TestTheFirstLineSaysWhereTimeBegins(t *testing.T) {
	for name, by := range map[string]time.Duration{"before": -24 * 365 * time.Hour, "after": 48 * time.Hour} {
		h, base := hostOf(t, tiny, true)
		if _, err := h.Later(h.Now().Add(time.Hour), off()); err != nil {
			t.Fatal(err)
		}
		site := h.Now().Add(by)
		if err := h.Line(line(7, base.Now(), site, 0)); err != nil {
			t.Fatal(err)
		}
		h.pace()
		p, err := h.Plant()
		if due := waits(t, h); err != nil || !h.Now().Equal(site) || !p.At.Equal(site) || p.Late || len(due) != 1 ||
			!due[0].Due.Equal(site.Add(time.Hour)) || p.Seq != 0 {
			t.Errorf("%s: at %v, late %v, waits %+v: %v", name, p.At.Sub(site), p.Late, due, err)
		}
		// A later line that is ahead is time that passed, and one behind is waited for.
		if err := h.Line(line(8, base.Now(), site.Add(2*time.Hour), 0)); err != nil {
			t.Fatal(err)
		}
		h.pace()
		if p, err := h.Plant(); err != nil || !p.At.Equal(site.Add(2*time.Hour)) || !p.Late || p.Plant.Feeds["a"].Live {
			t.Errorf("%s: after a line ahead at %v, late %v: %v", name, p.At.Sub(site), p.Late, err)
		}
		if err := h.Line(line(9, base.Now(), site, 0)); err != nil || !h.Now().Equal(site.Add(2*time.Hour)) {
			t.Errorf("%s: a line behind has the time at %v: %v", name, h.Now().Sub(site), err)
		}
	}
}

// stepOf sends the step of a number.
func stepOf(number uint64) func(*Host, time.Time) error {
	return func(h *Host, _ time.Time) error {
		_, err := h.Step(plantapi.Step{Number: number, Seconds: 1})
		return err
	}
}

func drivenParent(base *clock.Driven) *driven.Parent { return driven.NewParent(base, 10*time.Second) }

// What a parent sends says that it is there, also if it cannot be done. What has a wrong number does not, as the parent knows of
// another run then.
func TestWhatIsTakenIsHeard(t *testing.T) {
	for name, c := range map[string]struct {
		send  func(*Host, time.Time) error
		heard bool
	}{
		"a step":              {stepOf(1), true},
		"a line":              {func(h *Host, now time.Time) error { return h.Line(line(2, now, now, 1)) }, true},
		"the last line again": {nil, true},
		"told":                {func(h *Host, _ time.Time) error { return h.Tell(nil) }, true},
		"a step out of turn":  {stepOf(5), false},
		"a step with a bad act": {func(h *Host, _ time.Time) error {
			_, err := h.Step(plantapi.Step{Number: 1, Seconds: 1, Acts: []plantapi.Act{{Do: "feed/off", Of: "z"}}})
			return err
		}, true},
		"an older line": {func(h *Host, now time.Time) error { return h.Line(line(1, now, now, 1)) }, false},
		"a snapshot":    {func(h *Host, _ time.Time) error { _, err := h.Snapshot(); return err }, true},
		"a load":        {func(h *Host, _ time.Time) error { _, err := h.Load(*spec(t, two), false); return err }, true},
		"an act": {func(h *Host, _ time.Time) error {
			_, err := h.Do(plantapi.Act{Do: "feed/off", Of: "a"})
			return err
		}, false},
		"told of nobody": {func(h *Host, _ time.Time) error { return h.Tell(map[string]plantapi.Out{"z": {}}) }, true},
	} {
		h, base := hostOf(t, two, true)
		h.parent = drivenParent(base)
		first := line(2, base.Now(), h.Now(), 1)
		if name != "a line" {
			if err := h.Line(first); err != nil {
				t.Fatal(err)
			}
		}
		if c.send == nil {
			c.send = func(h *Host, _ time.Time) error { return h.Line(first) }
		}
		base.Advance(10 * time.Second)
		err := c.send(h, base.Now())
		if silent := slices.Contains(h.Status().Why, NoParent); silent == c.heard {
			t.Errorf("%s: silent %v: %v", name, silent, err)
		}
	}
}

func TestAFreePlantTakesNoLine(t *testing.T) {
	h, base := freeAt(t)
	wantWord(t, "a line", h.Line(line(1, base.Now(), base.Now(), 1)), "free")
}

// Two devices outside, each on a feed of its own.
const two = `apiVersion: updraft/v1
kind: Plant
kinds:
  devices:
    told: {outside: true, cords: 1}
feeds:
  a: {}
  b: {}
devices:
  x: {kind: told, feeds: [a], air: 22}
  y: {kind: told, feeds: [b], air: 22}
`

func hostOf(t *testing.T, file string, driven bool) (*Host, *clock.Driven) {
	t.Helper()
	base := clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	h, err := New(Config{Plant: spec(t, file), Base: base, Driven: driven, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h, base
}

func draws(watts float64) plantapi.Out { return plantapi.Out{Feeds: []float64{watts}, Speed: 1} }

// What one was told holds where another is told before the next step.
func TestToldOfOneAfterAnother(t *testing.T) {
	h, base := hostOf(t, two, false)
	for name, watts := range map[string]float64{"x": 100, "y": 200} {
		if err := h.Tell(map[string]plantapi.Out{name: draws(watts)}); err != nil {
			t.Fatal(err)
		}
	}
	base.Advance(time.Second)
	h.pace()
	p, err := h.Plant()
	if err != nil || p.Plant.Feeds["a"].Watts != 100 || p.Plant.Feeds["b"].Watts != 200 {
		t.Errorf("a %+v, b %+v: %v", p.Plant.Feeds["a"], p.Plant.Feeds["b"], err)
	}
}

// What was told and what waits for the plant before does not go to one that has other things.
func TestLoadDropsWhatDoesNotFit(t *testing.T) {
	h, base := hostOf(t, two, false)
	if err := h.Tell(map[string]plantapi.Out{"x": draws(100)}); err != nil {
		t.Fatal(err)
	}
	for _, feed := range []string{"a", "b"} {
		if _, err := h.Later(base.Now().Add(time.Hour), plantapi.Act{Do: "feed/off", Of: feed}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Load(*spec(t, tiny), true); err != nil {
		t.Fatal(err)
	}
	if s := waits(t, h); len(s) != 1 || s[0].Acts[0].Of != "a" {
		t.Errorf("what waits: %+v", s)
	}
	base.Advance(time.Second)
	h.pace()
	if st := h.Status(); slices.Contains(st.Why, Stands) {
		t.Errorf("it stands: %v", st.Why)
	}
}

// A host that takes a snapshot of another run gives no number that one of its acts has.
func TestRestoreIntoAnotherRun(t *testing.T) {
	first, base := hostOf(t, tiny, false)
	var last int
	for range 3 {
		var err error
		if last, err = first.Later(base.Now().Add(time.Hour), off()); err != nil {
			t.Fatal(err)
		}
	}
	taken, err := first.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	second, base := hostOf(t, tiny, false)
	if _, err := second.Restore(taken.Snapshot); err != nil {
		t.Fatal(err)
	}
	if id, err := second.Later(base.Now().Add(time.Hour), off()); err != nil || id != last+1 {
		t.Errorf("act %d after %d: %v", id, last, err)
	}
}

// The API's schema refuses these too. A host that a program holds without it has to.
func TestStepOfNoLength(t *testing.T) {
	h, _ := hostOf(t, tiny, true)
	for _, seconds := range []float64{0, -1, brief / 2, 86401} {
		_, err := h.Step(plantapi.Step{Number: 1, Seconds: seconds})
		if r, is := err.(*Refused); !is || r.Word != "bad-body" {
			t.Errorf("%v s: %v", seconds, err)
		}
	}
	if h.Status().Step != 0 {
		t.Error("a refused step counted")
	}
}

func wantWord(t *testing.T, what string, err error, word string) {
	t.Helper()
	if r, is := errors.AsType[*Refused](err); !is || r.Word != word {
		t.Errorf("%s: %v, want %s", what, err, word)
	}
}

func waits(t *testing.T, h *Host) []plantapi.Entry {
	t.Helper()
	s, err := h.Schedule()
	if err != nil {
		t.Fatal(err)
	}
	return s.Entries
}
