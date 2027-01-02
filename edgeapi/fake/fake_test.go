// SPDX-License-Identifier: Apache-2.0

package fake_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sineferro/libhootl/api/client"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/edgeapi/edgetest"
	"github.com/sineferro/updraft/edgeapi/fake"
)

func start(driven bool) edgetest.Start {
	return func(t testing.TB) edgetest.Server {
		f := fake.New(driven)
		t.Cleanup(f.Close)
		return f
	}
}

func TestTheFakeKeepsTheContract(t *testing.T) {
	for name, driven := range map[string]bool{"driven": true, "free": false} {
		t.Run(name, func(t *testing.T) {
			if skipped := edgetest.Run(t, start(driven)); len(skipped) != 0 {
				t.Errorf("left out %q", skipped)
			}
		})
	}
}

func step(number uint64) edgeapi.Step {
	return edgeapi.Step{Driver: "p", Number: number, Seconds: 1, Power: []bool{true, true},
		In: edgeapi.In{Air: edgeapi.Air{Temperature: 20, Sensor: 20}, Coolant: []edgeapi.Coolant{{Temperature: 30}}}}
}

// What the fake draws goes by what it is told, so that a test of a link sees what arrived.
func TestTheFakeDrawsByWhatItIsTold(t *testing.T) {
	f := fake.New(true)
	defer f.Close()
	limit := 90.0
	in := step(1)
	a, err := f.Step(t.Context(), in)
	if err != nil || a.Out.Feeds[0] != 60 || a.Out.Feeds[1] != 60 || a.Out.Exhaust != 120 {
		t.Fatalf("%+v %v", a, err)
	}
	in = step(2)
	in.Power, in.Cap = []bool{false, true}, &limit
	if a, err = f.Step(t.Context(), in); err != nil || a.Out.Feeds[0] != 0 || a.Out.Feeds[1] != 90 {
		t.Errorf("one cord, capped: %+v %v", a, err)
	}
}

// A device that is gone does nothing, a lost answer is of a step that was done, and a spoiled one is not what was done.
func TestTheFakeIsGoneLostOrWrong(t *testing.T) {
	f := fake.New(true)
	defer f.Close()
	f.Gone(true)
	if _, err := f.Step(t.Context(), step(1)); !errors.Is(err, client.ErrNoAnswer) {
		t.Errorf("gone: %v", err)
	}
	if _, err := f.Edge(t.Context()); !errors.Is(err, client.ErrNoAnswer) {
		t.Errorf("gone: %v", err)
	}
	f.Gone(false)
	f.Lose()
	if _, err := f.Step(t.Context(), step(1)); !errors.Is(err, client.ErrNoAnswer) {
		t.Errorf("lost: %v", err)
	}
	if of, err := f.Edge(t.Context()); err != nil || of.Number != 1 || !of.Now.Equal(time.Unix(1, 0)) {
		t.Errorf("after a lost answer: %+v %v", of, err)
	}
	f.Spoil(func(a *edgeapi.Stepped) { a.Out.Feeds = nil })
	if a, err := f.Step(t.Context(), step(1)); err != nil || a.Out.Feeds != nil {
		t.Errorf("spoiled: %+v %v", a, err)
	}
}

// An answer that is held comes once it is let go, and not before its caller gives up.
func TestTheFakeIsLate(t *testing.T) {
	f := fake.New(true)
	defer f.Close()
	release := f.Hold()
	gaveUp, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.Step(gaveUp, step(1)); !errors.Is(err, context.Canceled) {
		t.Errorf("given up: %v", err)
	}
	came := make(chan error, 1)
	go func() {
		_, err := f.Step(t.Context(), step(1))
		came <- err
	}()
	release()
	if err := <-came; err != nil {
		t.Errorf("let go: %v", err)
	}
}
