// SPDX-License-Identifier: Apache-2.0

package host

import (
	"context"
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/edgeapi/fake"
	"github.com/sineferro/updraft/internal/link"
	"github.com/sineferro/updraft/plantapi"
)

// shaped is a fake, which has two cords and one circuit, as a device with fewer.
type shaped struct {
	*fake.Device
	cords  int
	takes  bool // a cap
	counts chan string
	airs   chan edgeapi.Air // of the steps
}

func dev(t *testing.T, cords int) *shaped {
	d := &shaped{Device: fake.New(true), cords: cords, takes: true, counts: make(chan string, 1000),
		airs: make(chan edgeapi.Air, 1000)}
	t.Cleanup(d.Close)
	return d
}

func (d *shaped) Edge(ctx context.Context) (edgeapi.Edge, error) {
	d.counts <- "edge"
	of, err := d.Device.Edge(ctx)
	if err == nil {
		of.Cords, of.Circuits, of.TakesCap = of.Cords[:d.cords], 0, d.takes
	}
	return of, err
}

func (d *shaped) Step(ctx context.Context, in edgeapi.Step) (edgeapi.Stepped, error) {
	d.counts <- "step"
	select {
	case d.airs <- in.Air:
	default: // only the first are looked at
	}
	in.Power = append(slices.Clone(in.Power), make([]bool, 2-d.cords)...)
	in.Coolant = []edgeapi.Coolant{{}}
	a, err := d.Device.Step(ctx, in)
	if err == nil {
		a.Out.Feeds, a.Out.Coolant = slices.Clone(a.Out.Feeds[:d.cords]), []edgeapi.Branch{}
	}
	return a, err
}

const outsiders = `apiVersion: updraft/v1
kind: Plant
kinds: {devices: {told: {outside: true, cords: 2}, box: {parts: {all: {idle: 100, busy: 100}}}}}
feeds:
  a: {}
  b: {}
devices:
  x: {kind: told, feeds: [a, b], air: 22}
  y: {kind: told, feeds: [a, b], air: 30}
  z: {kind: box, feeds: [a], air: 22}
`

// pausing is a driven clock that tells of each pause of a link before its next try.
type pausing struct {
	*clock.Driven
	pauses chan time.Duration
}

func (c pausing) NewTimer(d time.Duration) clock.Timer {
	timer := c.Driven.NewTimer(d)
	if d < link.Alive {
		c.pauses <- d
	}
	return timer
}

type linkRig struct {
	*Host
	base pausing
}

func linked(t *testing.T, driven bool, text string, devices map[string]link.Device, more ...func(*Config)) (linkRig, error) {
	t.Helper()
	base := pausing{clock.NewDriven(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), make(chan time.Duration, 1000)}
	c := Config{Plant: spec(t, text), Base: base, Driven: driven, ParentTimeout: time.Hour, Links: devices,
		Log: slog.New(slog.DiscardHandler)}
	for _, change := range more {
		change(&c)
	}
	h, err := New(c)
	if err != nil {
		return linkRig{}, err
	}
	t.Cleanup(func() {
		if h.links != nil {
			h.links.set.Close()
		}
	})
	return linkRig{h, base}, nil
}

// twoLinked is a stepped plant with x and y linked.
func twoLinked(t *testing.T) (linkRig, *shaped, *shaped) {
	t.Helper()
	x, y := dev(t, 2), dev(t, 2)
	r, err := linked(t, true, outsiders, map[string]link.Device{"x": x, "y": y})
	if err != nil {
		t.Fatal(err)
	}
	return r, x, y
}

func (r linkRig) step(t *testing.T, acts ...plantapi.Act) plantapi.Stepped {
	t.Helper()
	a, err := r.Step(plantapi.Step{Number: r.steps.Last() + 1, Seconds: 1, Acts: acts})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// until moves the clock on by each pause of a link, until a thing holds.
func (r linkRig) until(t *testing.T, holds func() bool) {
	t.Helper()
	gave := time.After(10 * time.Second) // only so that a test cannot hang
	for !holds() {
		select {
		case wait := <-r.base.pauses:
			r.base.Advance(wait)
		case <-time.After(time.Millisecond): // only to look again
		case <-gave:
			t.Fatal("it never held")
		}
	}
}

func (r linkRig) link(t *testing.T, name string) plantapi.Link {
	t.Helper()
	p, err := r.Plant()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range p.Links {
		if l.Device == name {
			return l
		}
	}
	t.Fatalf("no link %s in %+v", name, p.Links)
	return plantapi.Link{}
}

func drawn(a plantapi.Stepped, name string) float64 {
	sum := 0.0
	for _, w := range a.Outside.Told[name].Feeds {
		sum += w
	}
	return sum
}

// A step takes in what each device does with what the step before left it, asks each once, and two runs have the same bits.
func TestAStepAsksTheLinks(t *testing.T) {
	var runs [2]string
	for run := range runs {
		r, x, y := twoLinked(t)
		var last plantapi.Stepped
		for range 5 {
			last = r.step(t)
		}
		if drawn(last, "x") != 122 || drawn(last, "y") != 130 {
			t.Fatalf("x draws %v and y %v", drawn(last, "x"), drawn(last, "y"))
		}
		r.links.set.Wait(t.Context())
		for _, d := range []*shaped{x, y} {
			var asked []string
			for len(d.counts) > 0 {
				asked = append(asked, <-d.counts)
			}
			if !slices.Equal(asked, []string{"edge", "step", "step", "step", "step", "step", "step"}) {
				t.Errorf("asked %v", asked)
			}
		}
		taken, err := r.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		runs[run] = string(taken.Snapshot)
	}
	if runs[0] != runs[1] {
		t.Errorf("two runs differ:\n%s\n%s", runs[0], runs[1])
	}
}

// A device that was never heard moves no air that the plant knows of. It is not told that none passes, as it would go by that.
func TestTheAirOfADeviceNotHeardYet(t *testing.T) {
	x := dev(t, 2)
	r, err := linked(t, true, `apiVersion: updraft/v1
kind: Plant
kinds: {devices: {told: {outside: true, cords: 2, flow: 0.1, stops: 100}}}
feeds: {a: {}, b: {}}
rooms: {hall: {volume: 100}}
racks: {r: {room: hall, devices: {x: {kind: told, feeds: [a, b]}}}}
`, map[string]link.Device{"r/x": x})
	if err != nil {
		t.Fatal(err)
	}
	r.step(t)
	r.step(t)
	r.step(t)
	var all []edgeapi.Air
	for len(x.airs) > 0 {
		all = append(all, <-x.airs)
	}
	for i, air := range all {
		// What is told of a flow is what the machine's own speed gives, and none before its first answer.
		if air.Told && !(air.Flow > 0) {
			t.Errorf("step %d of %d: told that no air passes: %+v", i, len(all), air)
		}
	}
	if last := all[len(all)-1]; all[0].Told || !last.Told {
		t.Errorf("told first %+v, last %+v", all[0], last)
	}
}

func TestADarkCordOfALink(t *testing.T) {
	r, x, _ := twoLinked(t)
	r.step(t)
	off := r.step(t, plantapi.Act{Do: "feed/off", Of: "a"})
	if got := off.Outside.Told["x"].Feeds; got[0] != 0 || got[1] == 0 {
		t.Errorf("with a dark, before it has heard: %v", got)
	}
	r.step(t, plantapi.Act{Do: "feed/on", Of: "a"})
	r.step(t)
	// A lost device goes on as told last, but nothing of it is on a dark cord.
	r.links.set.Wait(t.Context())
	x.Gone(true)
	r.step(t)
	r.until(t, func() bool { return r.link(t, "x").State == link.Lost })
	for _, c := range []struct {
		name    string
		act     plantapi.Act
		a, b    float64
		exhaust float64
	}{
		{"a dark", plantapi.Act{Do: "feed/off", Of: "a"}, 0, 61, 122},
		{"a again", plantapi.Act{Do: "feed/on", Of: "a"}, 61, 61, 122},
		{"a dark anew", plantapi.Act{Do: "feed/off", Of: "a"}, 0, 61, 122},
		{"all dark", plantapi.Act{Do: "feed/off", Of: "b"}, 0, 0, 0},
	} {
		got := r.step(t, c.act).Told["x"]
		if got.Feeds[0] != c.a || got.Feeds[1] != c.b || got.Exhaust != c.exhaust {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestALostLinkInThePlant(t *testing.T) {
	r, x, _ := twoLinked(t)
	r.step(t)
	r.links.set.Wait(t.Context()) // so that it is the next message that gets no answer
	x.Gone(true)
	r.step(t)
	r.until(t, func() bool { return r.link(t, "x").State == link.Lost })
	at := r.link(t, "x")
	if at.State != link.Lost || at.Why != link.NoAnswer || at.At.IsZero() || !slices.Equal(r.Status().Why, []string{LinkLost}) {
		t.Fatalf("%+v, %v", at, r.Status().Why)
	}
	a := r.step(t) // the plant goes on, and does not wait
	if drawn(a, "x") != 122 || !has(t, r.Host, plantapi.Change{Kind: plantapi.ChangeLinkLost, Of: "x"}) {
		t.Errorf("x draws %v, changes %v", drawn(a, "x"), changesOf(t, r.Host))
	}
	x.Gone(false)
	r.until(t, func() bool { return r.link(t, "x").State == link.Linked })
	st := r.Status()
	if !st.Valid || !slices.Equal(st.WhyBefore, []string{LinkLost}) ||
		!has(t, r.Host, plantapi.Change{Kind: plantapi.ChangeLinkBack, Of: "x"}) {
		t.Errorf("back: %+v, %v", st, changesOf(t, r.Host))
	}
}

// A bad answer loses the device and leaves the plant as it is.
func TestABadAnswer(t *testing.T) {
	r, x, _ := twoLinked(t)
	r.step(t)
	x.Spoil(func(a *edgeapi.Stepped) { a.Out.Exhaust = math.NaN() })
	r.step(t)
	a := r.step(t)
	if at := r.link(t, "x"); at.State != link.Lost || at.Why != link.BadAnswer || drawn(a, "x") != 122 ||
		slices.Contains(r.Status().Why, Stands) {
		t.Errorf("%+v, %v, %v", at, drawn(a, "x"), r.Status().Why)
	}
}

func TestWhatIsSaidOfALinkedDevice(t *testing.T) {
	r, _, _ := twoLinked(t)
	told := map[string]edgeapi.Out{"x": {Feeds: []float64{1, 1}}}
	_, err := r.Step(plantapi.Step{Number: 1, Seconds: 1, Told: told})
	wantWord(t, "a step", err, edgeapi.Linked)
	free, err := linked(t, false, outsiders, map[string]link.Device{"x": dev(t, 2)})
	if err != nil {
		t.Fatal(err)
	}
	wantWord(t, "plant/told", free.Tell(told), edgeapi.Linked)
	if err := free.Tell(map[string]edgeapi.Out{"y": {Feeds: []float64{1, 1}}}); err != nil {
		t.Errorf("of one that has no link: %v", err)
	}
}

// A free plant goes on while a device holds its answer.
func TestAFreePlantNeverWaits(t *testing.T) {
	x := dev(t, 2)
	release := x.Hold()
	defer release()
	r, err := linked(t, false, outsiders, map[string]link.Device{"x": x})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		r.base.Advance(time.Second)
		r.pace()
	}
	if err := r.Scale(0); err != nil {
		t.Fatal(err)
	}
	if at := r.link(t, "x"); at.State == link.Linked || !at.At.IsZero() {
		t.Errorf("%+v", at)
	}
}

// The speed of a free plant goes with each message, and a hold at once. A device that cannot follow is apart.
func TestTheSpeedOfALink(t *testing.T) {
	free := fake.New(false)
	t.Cleanup(free.Close)
	r, err := linked(t, false, outsiders, map[string]link.Device{
		"x": &shaped{Device: free, cords: 2, counts: make(chan string, 99)}})
	if err != nil {
		t.Fatal(err)
	}
	r.links.set.Wait(t.Context())
	if err := r.Scale(0); err != nil {
		t.Fatal(err)
	}
	r.links.set.Wait(t.Context())
	if of, err := free.Edge(t.Context()); err != nil || of.Scale != 0 || !r.Status().Valid {
		t.Errorf("held: %+v %v %v", of, err, r.Status().Why)
	}
	stepped, err := linked(t, true, outsiders, map[string]link.Device{"x": &shaped{Device: free, cords: 2,
		counts: make(chan string, 99)}})
	if err != nil {
		t.Fatal(err)
	}
	free.Silence(edgeapi.Lease) // the first plant is gone
	stepped.until(t, func() bool { return slices.Contains(stepped.Status().Why, Apart) })
	if !has(t, stepped.Host, plantapi.Change{Kind: plantapi.ChangeApart, Key: plantapi.On, Of: "x"}) {
		t.Errorf("changes %v", changesOf(t, stepped.Host))
	}
}

func TestLinksThatCannotBe(t *testing.T) {
	withCap := strings.Replace(outsiders, "kinds: {", "kinds: {capping: {c: {delay: 1}}, ", 1) +
		"capping: {hold: {kind: c, feed: a, limit: 500, of: [x], most: 900}}\n"
	for _, c := range []struct {
		name, text, to, says string
	}{
		{"no such device", outsiders, "w", "no such device"},
		{"one that is worked out", outsiders, "z", "the plant works it out"},
		{"a program caps it", withCap, "x", "caps x, which is linked and takes no cap"},
	} {
		d := dev(t, 2)
		d.takes = false
		_, err := linked(t, true, c.text, map[string]link.Device{c.to: d})
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// A load keeps the links by name, and lets go of those whose device is gone.
func TestLoadKeepsLinks(t *testing.T) {
	r, x, y := twoLinked(t)
	r.step(t)
	works := strings.Replace(outsiders, "y: {kind: told", "y: {kind: box", 1)
	if _, err := r.Load(*spec(t, works), false); err == nil {
		t.Fatal("a plant that works out a linked device is taken")
	}
	without := strings.Replace(outsiders, "  y: {kind: told, feeds: [a, b], air: 30}\n", "", 1)
	l, err := r.Load(*spec(t, without), false)
	if err != nil || !slices.Equal(l.Unlinked, []string{"y"}) || !slices.Equal(r.Links(), []string{"x"}) {
		t.Fatalf("%v, unlinked %v, links %v", err, l.Unlinked, r.Links())
	}
	for name, d := range map[string]*shaped{"x": x, "y": y} {
		of, err := d.Device.Edge(t.Context())
		if err != nil || (of.Driver == "") != (name == "y") {
			t.Errorf("%s is driven by %q", name, of.Driver)
		}
	}
	if a := r.step(t); drawn(a, "x") != 122 {
		t.Errorf("x draws %v", drawn(a, "x"))
	}
}

// With pods the hall has the links, and what devices do goes to the pods.
func TestALinkInAPod(t *testing.T) {
	c := Config{Plant: spec(t, withOutside), Base: clock.NewDriven(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)), Driven: true,
		ParentTimeout: time.Hour, Log: slog.New(slog.DiscardHandler)}
	c.Pods = map[string]PodServer{"p1": &beside{pod: NewPod(c)}, "p2": &beside{pod: NewPod(c)}}
	c.Links = map[string]link.Device{"r1/x": dev(t, 1)}
	h, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.links.set.Close)
	steps(t, h, 3)
	if got := watts(t, h, "r1/x"); got < 100 || got > 200 || !h.Status().Valid {
		t.Errorf("draws %v W, %+v", got, h.Status())
	}
}
