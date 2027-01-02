// SPDX-License-Identifier: Apache-2.0

package link

import (
	"context"
	"log/slog"
	"math"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/edgeapi/fake"
)

// counted is a fake, and what it was asked.
type counted struct {
	*fake.Device
	mu    sync.Mutex
	edges int
	steps []edgeapi.Step
	left  []string
	done  chan struct{} // gets a word after each step
	got   chan struct{} // and before it
}

func newCounted(t *testing.T, driven bool) *counted {
	d := &counted{Device: fake.New(driven), done: make(chan struct{}, 1000), got: make(chan struct{}, 1000)}
	t.Cleanup(d.Close)
	return d
}

func (d *counted) Edge(ctx context.Context) (edgeapi.Edge, error) {
	d.mu.Lock()
	d.edges++
	d.mu.Unlock()
	return d.Device.Edge(ctx)
}

func (d *counted) Step(ctx context.Context, s edgeapi.Step) (edgeapi.Stepped, error) {
	d.mu.Lock()
	d.steps = append(d.steps, s)
	d.mu.Unlock()
	d.got <- struct{}{}
	a, err := d.Device.Step(ctx, s)
	d.done <- struct{}{}
	return a, err
}

func (d *counted) Leave(ctx context.Context, driver string) error {
	d.mu.Lock()
	d.left = append(d.left, driver)
	d.mu.Unlock()
	return d.Device.Leave(ctx, driver)
}

func (d *counted) asked() (int, []edgeapi.Step) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.edges, slices.Clone(d.steps)
}

// pausing is a driven clock that tells of each pause of a link before its next try.
type pausing struct {
	*clock.Driven
	pauses chan time.Duration
	idles  chan struct{} // gets a word when a link waits for news
}

func (c pausing) NewTimer(d time.Duration) clock.Timer {
	timer := c.Driven.NewTimer(d)
	if d != Alive {
		c.pauses <- d
	} else {
		c.idles <- struct{}{}
	}
	return timer
}

// rig is a set of links by a driven clock.
type rig struct {
	*Set
	clock  *clock.Driven
	pauses chan time.Duration
	idles  chan struct{}

	mu      sync.Mutex
	changes []Change
}

var begun = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

func newRig(t *testing.T, devices map[string]Device) *rig {
	r := &rig{clock: clock.NewDriven(begun), pauses: make(chan time.Duration, 1000), idles: make(chan struct{}, 1000)}
	r.Set = New(Config{Clock: pausing{r.clock, r.pauses, r.idles}, Driver: "plant-1", Timeout: 2 * time.Second,
		Log: slog.New(slog.DiscardHandler),
		Changed: func(c Change) {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.changes = append(r.changes, c)
		}}, devices)
	t.Cleanup(r.Close)
	return r
}

func (r *rig) told() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var all []string
	for _, c := range r.changes {
		word := c.Kind
		if !c.On {
			word = "no " + word
		}
		all = append(all, c.Name+" "+word)
	}
	return all
}

// message is a step of a second with air of some degrees, and both cords live.
func message(at int, degrees float64) Message {
	return Message{At: begun.Add(time.Duration(at) * time.Second), Seconds: 1, Power: []bool{true, true},
		In: edgeapi.In{Air: edgeapi.Air{Temperature: degrees, Sensor: degrees}, Coolant: []edgeapi.Coolant{{Temperature: 20}}}}
}

func (r *rig) post(at int, degrees float64, names ...string) {
	all := map[string]Message{}
	for _, name := range names {
		all[name] = message(at, degrees)
	}
	r.Post(all)
}

// until moves the clock on by each pause before a next try, until a thing holds. A link that pauses has no request out.
func (r *rig) until(t *testing.T, holds func() bool) {
	t.Helper()
	gave := time.After(10 * time.Second) // only so that a test cannot hang
	for !holds() {
		select {
		case wait := <-r.pauses:
			r.clock.Advance(wait)
		case <-time.After(time.Millisecond): // only to look again
		case <-gave:
			t.Fatal("it never held")
		}
	}
}

func (r *rig) state(name, is string) func() bool {
	return func() bool { return r.one(name).State == is }
}

// answered waits without moving the clock, for what needs no time.
func (r *rig) answered(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	r.Wait(ctx)
	if ctx.Err() != nil {
		t.Fatal("no answer")
	}
}

func (r *rig) one(name string) Heard { return r.Heard()[name] }

func draw(h Heard) float64 {
	if h.Out == nil {
		return -1
	}
	return h.Out.Feeds[0] + h.Out.Feeds[1]
}

// n devices and k steps are n*k requests, and each device is asked once what it is.
func TestRequests(t *testing.T) {
	devices := map[string]*counted{"a": newCounted(t, true), "b": newCounted(t, true), "c": newCounted(t, true)}
	r := newRig(t, map[string]Device{"a": devices["a"], "b": devices["b"], "c": devices["c"]})
	const steps = 5
	for i := range steps {
		r.post(i, float64(10+i), "a", "b", "c")
		r.answered(t)
	}
	for name, d := range devices {
		edges, asked := d.asked()
		if edges != 1 || len(asked) != steps {
			t.Fatalf("%s was asked %d times what it is, and for %d steps", name, edges, len(asked))
		}
		for i, s := range asked {
			if s.Number != uint64(i+1) || s.Driver != "plant-1" || s.Seconds != 1 || s.Scale != nil {
				t.Errorf("%s, step %d: %+v", name, i, s)
			}
		}
		if h := r.one(name); h.State != Linked || h.Why != "" || draw(h) != 114 || !h.At.Equal(begun.Add(4*time.Second)) {
			t.Errorf("%s: %+v", name, h)
		}
	}
	if got := r.told(); got != nil {
		t.Errorf("told %v", got)
	}
}

func TestLostAndBack(t *testing.T) {
	d := newCounted(t, true)
	r := newRig(t, map[string]Device{"a": d})
	r.post(0, 10, "a")
	r.answered(t)
	d.Gone(true)
	r.post(1, 20, "a")
	r.until(t, r.state("a", Lost))
	// What was heard last is kept, and is of its own time.
	if h := r.one("a"); h.State != Lost || h.Why != NoAnswer || draw(h) != 110 || !h.At.Equal(begun) {
		t.Fatalf("gone: %+v", h)
	}
	if since := r.clock.Now().Sub(begun); since < 2*time.Second {
		t.Errorf("lost after %v", since)
	}
	r.post(2, 30, "a")
	r.answered(t) // a lost one is not waited for
	d.Gone(false)
	r.until(t, func() bool { return r.one("a").State == Linked && draw(r.one("a")) == 130 })
	if got := r.told(); !slices.Equal(got, []string{"a link-lost", "a no link-lost"}) {
		t.Errorf("told %v", got)
	}
	// The same number and body again, until one is answered.
	_, asked := d.asked()
	var passed float64
	for i, s := range asked {
		if s.Number == 2 && s.Air.Temperature != 20 {
			t.Errorf("number 2 again with other air: %+v", s)
		}
		if i == 0 || s.Number != asked[i-1].Number {
			passed += s.Seconds
		}
	}
	if passed != 3 {
		t.Errorf("the device passed %v s of 3", passed)
	}
}

func TestLostAnswer(t *testing.T) {
	d := newCounted(t, true)
	r := newRig(t, map[string]Device{"a": d})
	r.post(0, 10, "a")
	r.answered(t)
	<-d.done
	d.Lose()
	r.post(1, 20, "a")
	r.until(t, func() bool { _, asked := d.asked(); return len(asked) == 3 })
	r.answered(t)
	_, asked := d.asked()
	if len(asked) != 3 || asked[1].Number != 2 || asked[2].Number != 2 {
		t.Fatalf("asked %+v", asked)
	}
	of, err := d.Device.Edge(t.Context())
	if h := r.one("a"); err != nil || !of.Now.Equal(time.Unix(2, 0).UTC()) || h.State != Linked || draw(h) != 120 {
		t.Errorf("%+v %+v %v", of, h, err)
	}
}

// A device that knows of another number of this driver is asked with that.
func TestOutOfStep(t *testing.T) {
	d := newCounted(t, true)
	s := edgeapi.Step{Driver: "plant-1", Number: 7, Power: []bool{true, true},
		In: edgeapi.In{Coolant: []edgeapi.Coolant{{}}}}
	if _, err := d.Device.Step(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, map[string]Device{"a": d})
	r.post(0, 10, "a")
	r.answered(t)
	if _, asked := d.asked(); len(asked) != 2 || asked[1].Number != 8 || r.one("a").State != Linked {
		t.Errorf("asked %+v: %+v", asked, r.one("a"))
	}
}

func TestOtherDriver(t *testing.T) {
	d := newCounted(t, true)
	s := edgeapi.Step{Driver: "somebody", Number: 1, Power: []bool{true, true}, In: edgeapi.In{Coolant: []edgeapi.Coolant{{}}}}
	if _, err := d.Device.Step(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, map[string]Device{"a": d})
	r.post(0, 10, "a")
	r.until(t, func() bool { return r.told() != nil })
	if h := r.one("a"); h.State != Waits || h.Why != edgeapi.OtherDriver || h.Out != nil {
		t.Fatalf("%+v", h)
	}
	if got := r.told(); !slices.Equal(got, []string{"a link-lost"}) {
		t.Errorf("told %v", got)
	}
	d.Silence(edgeapi.Lease)
	r.until(t, r.state("a", Linked))
}

func TestRefused(t *testing.T) {
	for _, c := range []struct {
		name  string
		spoil func(*edgeapi.Stepped)
		send  func(*Message)
		why   string
		steps int // that reach the device
	}{
		{"no number", func(a *edgeapi.Stepped) { a.Out.Feeds[0] = math.NaN() }, nil, BadAnswer, 1},
		{"too much", func(a *edgeapi.Stepped) { a.Out.Exhaust = 1e12 }, nil, BadAnswer, 1},
		{"another count of cords", func(a *edgeapi.Stepped) { a.Out.Feeds = a.Out.Feeds[:1] }, nil, BadAnswer, 1},
		{"cords of the plant", nil, func(m *Message) { m.Power = []bool{true} }, OtherForm, 0},
		{"circuits of the plant", nil, func(m *Message) { m.In.Coolant = nil }, OtherForm, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newCounted(t, true)
			if c.spoil != nil {
				d.Spoil(c.spoil)
			}
			r := newRig(t, map[string]Device{"a": d})
			m := message(0, 10)
			if c.send != nil {
				c.send(&m)
			}
			r.Post(map[string]Message{"a": m})
			r.answered(t) // lost at once, and not waited for
			if h := r.one("a"); h.State != Lost || h.Why != c.why || h.Out != nil {
				t.Errorf("%+v", h)
			}
			if _, asked := d.asked(); len(asked) != c.steps {
				t.Errorf("%d steps", len(asked))
			}
		})
	}
}

// A device that takes no cap is not sent one.
func TestNoCap(t *testing.T) {
	d := newCounted(t, true)
	r := newRig(t, map[string]Device{"a": noCap{d}})
	m := message(0, 10)
	m.Cap = new(float64(50))
	r.Post(map[string]Message{"a": m})
	r.answered(t)
	if _, asked := d.asked(); len(asked) != 0 || r.one("a").Why != NoCap {
		t.Errorf("%d steps, %+v", len(asked), r.one("a"))
	}
}

type noCap struct{ *counted }

func (d noCap) Edge(ctx context.Context) (edgeapi.Edge, error) {
	of, err := d.counted.Edge(ctx)
	of.TakesCap = false
	return of, err
}

func TestSignOfLife(t *testing.T) {
	d := newCounted(t, true)
	r := newRig(t, map[string]Device{"a": d})
	r.post(0, 10, "a")
	r.answered(t)
	<-d.done
	// Each time that the link waits for news, the time for a sign of life passes.
	for asked := false; !asked; {
		select {
		case <-r.idles:
			r.clock.Advance(Alive)
		case <-d.done:
			asked = true
		}
	}
	if _, asked := d.asked(); len(asked) != 2 || asked[1].Number != 2 || asked[1].Seconds != 0 ||
		asked[1].Air.Temperature != 10 {
		t.Errorf("asked %+v", asked)
	}
}

// Posting and looking never wait for a device, and what was not sent yet passes with the next step.
func TestNeverWaits(t *testing.T) {
	d := newCounted(t, true)
	r := newRig(t, map[string]Device{"a": d})
	release := d.Hold()
	r.post(0, 10, "a")
	<-d.got
	for i := range 4 {
		r.post(i+1, float64(11+i), "a")
		if h := r.one("a"); h.Out != nil || h.State != Waits {
			t.Fatalf("%+v", h)
		}
	}
	release()
	r.answered(t)
	_, asked := d.asked()
	if len(asked) != 2 || asked[1].Seconds != 4 || asked[1].Air.Temperature != 14 {
		t.Errorf("asked %+v", asked)
	}
}

func TestApart(t *testing.T) {
	for _, c := range []struct {
		name  string
		scale *float64
		apart bool
	}{
		{"a stepped plant", nil, true},
		{"the same speed", new(float64(10)), false},
	} {
		d := newCounted(t, false)
		r := newRig(t, map[string]Device{"a": d})
		m := message(0, 10)
		m.Scale = c.scale
		r.Post(map[string]Message{"a": m})
		r.answered(t)
		if h := r.one("a"); h.Apart != c.apart {
			t.Errorf("%s: %+v", c.name, h)
		}
		if got := r.told(); (got != nil) != c.apart {
			t.Errorf("%s: told %v", c.name, got)
		}
	}
}

func TestLeaves(t *testing.T) {
	a, b := newCounted(t, true), newCounted(t, true)
	r := newRig(t, map[string]Device{"a": a, "b": b})
	r.post(0, 10, "a", "b")
	r.answered(t)
	r.Drop("a")
	if !slices.Equal(a.left, []string{"plant-1"}) || len(b.left) != 0 || len(r.Heard()) != 1 {
		t.Fatalf("%v %v %v", a.left, b.left, r.Heard())
	}
	r.Close()
	if of, err := b.Device.Edge(t.Context()); err != nil || of.Driver != "" || !slices.Equal(b.left, []string{"plant-1"}) {
		t.Errorf("%+v %v %v", of, err, b.left)
	}
}

// A process is one device, whatever addresses lead to it: the run that it tells says so. The second link has it once the first
// is gone.
func TestOneProcessTwice(t *testing.T) {
	d := newCounted(t, true)
	r := newRig(t, map[string]Device{"a": d, "b": d})
	r.post(0, 10, "a")
	r.answered(t)
	r.post(0, 30, "b")
	r.until(t, r.state("b", Lost))
	if h := r.one("b"); h.Why != SameDevice || h.Out != nil || r.one("a").State != Linked {
		t.Fatalf("%+v, and a %+v", h, r.one("a"))
	}
	if _, asked := d.asked(); len(asked) != 1 {
		t.Fatalf("stepped %d times", len(asked))
	}
	r.Drop("a")
	r.until(t, r.state("b", Linked))
	if got := draw(r.one("b")); got != 130 {
		t.Errorf("b draws %v", got)
	}
}
