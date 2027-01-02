// SPDX-License-Identifier: Apache-2.0

package edgeapi_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
)

type seated struct {
	*testing.T
	seat  *edgeapi.Seat
	clock *clock.Driven
	told  []string // what Linked was told
	done  int      // steps that the device did
	fails error
}

func sit(t *testing.T) *seated {
	s := &seated{T: t, clock: clock.NewDriven(time.Unix(0, 0))}
	s.seat = edgeapi.NewSeat(s.clock, edgeapi.Lease, func(driver string) { s.told = append(s.told, driver) })
	t.Cleanup(s.seat.Close)
	return s
}

func (s *seated) step(driver string, number uint64) (edgeapi.Stepped, string, uint64) {
	s.Helper()
	in := step(s.T)
	in.Driver, in.Number = driver, number
	a, err := s.seat.Step(device(), in, func() (edgeapi.Stepped, error) {
		if s.fails != nil {
			return edgeapi.Stepped{}, s.fails
		}
		s.done++
		return edgeapi.Stepped{Mode: edgeapi.Free, Out: edgeapi.Out{Exhaust: float64(s.done)}}, nil
	})
	if err == nil {
		return a, "", 0
	}
	no, is := errors.AsType[*edgeapi.Refusal](err)
	if !is {
		return a, err.Error(), 0
	}
	return a, no.Reason, no.Expected
}

// The first step of a driver sets the numbering, and from then on each number is done once.
func TestNumberingBeginsWhereTheDriverDoes(t *testing.T) {
	s := sit(t)
	a, word, _ := s.step("p", 41)
	again, word2, _ := s.step("p", 41)
	if word != "" || word2 != "" || a.Number != 41 || again.Out.Exhaust != 1 || s.done != 1 {
		t.Fatalf("41 twice: %q %q %+v %+v, done %d times", word, word2, a, again, s.done)
	}
	for _, number := range []uint64{1, 40, 43} {
		if _, word, expected := s.step("p", number); word != edgeapi.OutOfStep || expected != 42 {
			t.Errorf("%d: %q %d", number, word, expected)
		}
	}
	if a, word, _ := s.step("p", 42); word != "" || a.Out.Exhaust != 2 {
		t.Errorf("42: %q %+v", word, a)
	}
}

// One driver has the device until it leaves or is not heard for the lease, from its last call.
func TestADriverHasTheDeviceForTheLease(t *testing.T) {
	s := sit(t)
	s.step("p", 1)
	s.clock.Advance(8 * time.Second)
	s.step("p", 2)
	s.clock.Advance(edgeapi.Lease - time.Millisecond)
	if _, word, _ := s.step("q", 1); word != edgeapi.OtherDriver {
		t.Fatalf("a second driver: %q", word)
	}
	s.seat.Leave("q")
	of := device()
	s.seat.Held(&of)
	if of.Driver != "p" || of.Number != 2 || of.Heard != "9.999s" {
		t.Errorf("held by %+v", of)
	}
	s.clock.Advance(time.Millisecond)
	of = device()
	if s.seat.Held(&of); of.Driver != "" || of.Number != 0 || of.Heard != "" {
		t.Errorf("after the lease: %+v", of)
	}
	if _, word, _ := s.step("q", 7); word != "" {
		t.Fatalf("after the lease: %q", word)
	}
	s.seat.Leave("q")
	if _, word, _ := s.step("p", 3); word != "" {
		t.Errorf("after a leave: %q", word)
	}
	if want := []string{"p", "", "q", "", "p"}; !slices.Equal(s.told, want) {
		t.Errorf("linked was told %q", s.told)
	}
}

// Whoever drives is told to the device also when nobody calls any more.
func TestTheLeaseRunsOutByItself(t *testing.T) {
	gone := make(chan string, 2)
	c := clock.NewDriven(time.Unix(0, 0))
	seat := edgeapi.NewSeat(c, edgeapi.Lease, func(driver string) { gone <- driver })
	defer seat.Close()
	in := step(t)
	if _, err := seat.Step(device(), in, func() (edgeapi.Stepped, error) { return edgeapi.Stepped{}, nil }); err != nil {
		t.Fatal(err)
	}
	<-gone
	c.Advance(edgeapi.Lease)
	select {
	case driver := <-gone:
		if driver != "" {
			t.Errorf("linked was told %q", driver)
		}
	case <-t.Context().Done():
		t.Error("linked was not told")
	}
}

// A refused step, by its form or by the device, takes nothing and leaves its number free.
func TestARefusedStepChangesNothing(t *testing.T) {
	s := sit(t)
	s.fails = errors.New("broken")
	if _, word, _ := s.step("p", 5); word != "broken" {
		t.Fatalf("%q", word)
	}
	if _, word, _ := s.step("", 5); word != edgeapi.BadBody {
		t.Fatalf("no driver: %q", word)
	}
	s.fails = nil
	if _, word, _ := s.step("q", 9); word != "" {
		t.Errorf("after one that failed: %q", word)
	}
	if want := []string{"p", "", "q"}; !slices.Equal(s.told, want) {
		t.Errorf("linked was told %q", s.told)
	}
}
