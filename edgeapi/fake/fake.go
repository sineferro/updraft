// SPDX-License-Identifier: Apache-2.0

// Package fake is a device that is trivial on purpose, for a test of what asks one. It has two cords and one circuit, and draws
// 100 W and one more for each degree of its air, in equal parts over the cords that have power, and no more than its cap. It can
// be gone, late or wrong, and it can have a fault of a server, by which package edgetest is tried.
package fake

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sineferro/libhootl/api/client"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
)

// Fault is a way in which a server can break the contract.
type Fault string

// The faults.
const (
	LosesAnswers   Fault = "it does not have the answer for a repeat"
	DoesTwice      Fault = "it does a repeat again"
	TakesLate      Fault = "it does a step that came late"
	TakesSecond    Fault = "it lets a second driver step"
	KeepsSilent    Fault = "it never lets go of a silent driver"
	TakesAnyLayers Fault = "it takes any layers"
)

// Device is the fake. It is safe for concurrent use.
type Device struct {
	run    string // another for each fake, as for each start of a program
	driven bool
	faults []Fault
	clock  *clock.Driven // its own, which Silence moves
	seat   *edgeapi.Seat

	mu    sync.Mutex
	now   time.Time
	scale float64
	done  int // steps
	gone  bool
	lose  bool
	held  chan struct{}
	spoil func(*edgeapi.Stepped)
}

var made atomic.Uint64

// New is a fake, driven or free. Close ends it.
func New(driven bool, faults ...Fault) *Device {
	epoch := time.Unix(0, 0).UTC()
	d := &Device{run: "fake-" + strconv.FormatUint(made.Add(1), 10), driven: driven, faults: faults,
		clock: clock.NewDriven(epoch), now: epoch}
	if !driven {
		d.scale = 1
	}
	lease := edgeapi.Lease
	if d.has(KeepsSilent) {
		lease = 1<<63 - 1
	}
	d.seat = edgeapi.NewSeat(d.clock, lease, func(string) {})
	return d
}

func (d *Device) has(f Fault) bool { return slices.Contains(d.faults, f) }

// Close ends the fake.
func (d *Device) Close() { d.seat.Close() }

// Silence lets time pass by the clock of the fake, by which a driver is missed.
func (d *Device) Silence(passed time.Duration) { d.clock.Advance(passed) }

// Gone has every call get no answer and do nothing, until it is called with false.
func (d *Device) Gone(gone bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gone = gone
}

// Lose has the next step be done and its answer not arrive.
func (d *Device) Lose() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lose = true
}

// Hold has steps be done and their answers wait until release is called.
func (d *Device) Hold() (release func()) {
	held := make(chan struct{})
	d.mu.Lock()
	defer d.mu.Unlock()
	d.held = held
	return func() { close(held) }
}

// Spoil has every answer to a step be changed on its way.
func (d *Device) Spoil(change func(*edgeapi.Stepped)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.spoil = change
}

func (d *Device) reachable() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.gone {
		return client.ErrNoAnswer
	}
	return nil
}

func (d *Device) about() edgeapi.Edge {
	d.mu.Lock()
	defer d.mu.Unlock()
	mode := edgeapi.Free
	if d.driven {
		mode = edgeapi.Driven
	}
	return edgeapi.Edge{Run: d.run, Mode: mode, Now: d.now, Scale: d.scale, SetsScale: !d.driven,
		Cords: []string{"a", "b"}, Circuits: 1, TakesCap: true}
}

// Edge is what the fake is, and who drives it.
func (d *Device) Edge(context.Context) (edgeapi.Edge, error) {
	if err := d.reachable(); err != nil {
		return edgeapi.Edge{}, err
	}
	of := d.about()
	d.seat.Held(&of)
	return of, nil
}

// Step gives the fake what it is given.
func (d *Device) Step(ctx context.Context, in edgeapi.Step) (edgeapi.Stepped, error) {
	if err := d.reachable(); err != nil {
		return edgeapi.Stepped{}, err
	}
	a, err := d.stepped(in)
	d.mu.Lock()
	held, lose, spoil := d.held, d.lose, d.spoil
	d.lose = false
	d.mu.Unlock()
	if held != nil {
		select {
		case <-held:
		case <-ctx.Done():
			return edgeapi.Stepped{}, ctx.Err()
		}
	}
	if lose {
		return edgeapi.Stepped{}, client.ErrNoAnswer
	}
	if err == nil && spoil != nil {
		a.Out.Feeds, a.Out.Coolant = slices.Clone(a.Out.Feeds), slices.Clone(a.Out.Coolant)
		spoil(&a)
	}
	return a, err
}

// stepped is the step by the seat, with what the faults of the fake make of it.
func (d *Device) stepped(in edgeapi.Step) (edgeapi.Stepped, error) {
	seen := in
	if d.has(TakesAnyLayers) {
		seen.Air.Layers = nil
	}
	did := false
	do := func() (edgeapi.Stepped, error) {
		did = true
		return d.work(in), nil
	}
	a, err := d.seat.Step(d.about(), seen, do)
	no, refused := errors.AsType[*edgeapi.Refusal](err)
	switch {
	case refused && no.Reason == edgeapi.OtherDriver && d.has(TakesSecond),
		refused && no.Reason == edgeapi.OutOfStep && d.has(TakesLate) && in.Number+1 < no.Expected,
		err == nil && !did && d.has(DoesTwice):
		a, err = do()
		a.Number = in.Number
	case err == nil && !did && d.has(LosesAnswers):
		return edgeapi.Stepped{}, edgeapi.Refuse(edgeapi.OutOfStep, "")
	}
	return a, err
}

func (d *Device) work(in edgeapi.Step) edgeapi.Stepped {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.done++
	if d.driven {
		d.now = d.now.Add(time.Duration(float64(in.Seconds * float64(time.Second))))
	} else {
		d.now = d.clock.Now()
		if in.Scale != nil {
			d.scale = *in.Scale
		}
	}
	live := 0
	for _, on := range in.Power {
		if on {
			live++
		}
	}
	out := edgeapi.Out{Feeds: make([]float64, len(in.Power)), Coolant: make([]edgeapi.Branch, len(in.Coolant))}
	if live > 0 {
		watts := max(0, 100+in.Air.Temperature)
		if in.Cap != nil {
			watts = min(watts, *in.Cap)
		}
		for i, on := range in.Power {
			if on {
				out.Feeds[i] = watts / float64(live)
			}
		}
		out.Exhaust, out.Speed = watts, 0.5
	}
	a := edgeapi.Stepped{Now: d.now, Scale: d.scale, Mode: edgeapi.Free, Out: out}
	if d.driven {
		a.Mode = edgeapi.Driven
	}
	return a
}

// Leave lets go of the fake.
func (d *Device) Leave(_ context.Context, driver string) error {
	if err := d.reachable(); err != nil {
		return err
	}
	d.seat.Leave(driver)
	return nil
}
