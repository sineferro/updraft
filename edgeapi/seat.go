// SPDX-License-Identifier: Apache-2.0

package edgeapi

import (
	"cmp"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/sineferro/libhootl/api/client"
	"github.com/sineferro/libhootl/api/driven"
	"github.com/sineferro/libhootl/clock"
)

// Refusal is a call that a server did not do.
type Refusal = client.Refusal

// The words of the refusals.
const (
	BadBody     = "bad-body"     // a wrong form, another count of cords or circuits, a number out of range
	OtherDriver = "other-driver" // somebody else drives the device, and was heard within the lease
	OutOfStep   = driven.OutOfStep
	NoEdge      = "no-edge" // the machine does not tell what a plant has to know
	// Linked is the word of any other call of a server that its driver keeps off, and of a plant for what its link says.
	Linked = "linked"
)

// Lease is how long a driver that is not heard keeps its device, by real time.
const Lease = 10 * time.Second

// Refuse is the refusal with a word, as a client would get it.
func Refuse(word, detail string) *Refusal {
	status := http.StatusConflict
	if word == BadBody {
		status = http.StatusBadRequest
	}
	return &Refusal{Status: status, Reason: word, Detail: detail}
}

// Seat is the place of the one driver that a device has: it says who may step it, does each number once, and lets go of a
// driver that leaves or falls silent. It is safe for concurrent use.
type Seat struct {
	clock  clock.Clock
	lease  time.Duration
	linked func(driver string)

	mu     sync.Mutex // held while a step is done, so that a repeat waits for it
	before uint64     // the number before the driver's first, which steps has as 0
	steps  *driven.Steps[Stepped]
	timer  clock.Timer

	who    sync.Mutex // guards what Held reads while a step is done
	driver string     // "" if nobody drives
	number uint64
	heard  time.Time
	busy   bool
}

// NewSeat is a free seat. linked is told who drives from now on, "" for nobody, one call at a time and before the first step of
// a driver is done. A nil clock is the real one.
func NewSeat(c clock.Clock, lease time.Duration, linked func(driver string)) *Seat {
	return &Seat{clock: cmp.Or(c, clock.Real()), lease: lease, linked: linked}
}

// Step does a step of the device of: it calls do, whose answer gets the number of the step, unless in is the last one again.
// The first step of a driver takes the seat, whatever its number. The error is a *Refusal, or that of do, which must have
// changed nothing then.
func (s *Seat) Step(of Edge, in Step, do func() (Stepped, error)) (Stepped, error) {
	if err := in.Check(of); err != nil {
		return Stepped{}, Refuse(BadBody, err.Error())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire()
	took := s.driver == ""
	switch {
	case took:
		s.before, s.steps = in.Number-1, &driven.Steps[Stepped]{}
		s.sit(in.Driver)
	case s.driver != in.Driver:
		return Stepped{}, Refuse(OtherDriver, "")
	}
	s.mark(true, s.number)
	a, err := Stepped{}, error(driven.WrongNumber{Expected: s.steps.Last() + 1})
	if in.Number > s.before {
		a, err = s.steps.Do(in.Number-s.before, in, func() (Stepped, error) {
			a, err := do()
			a.Number = in.Number
			return a, err
		})
	}
	if no, is := errors.AsType[driven.WrongNumber](err); is {
		// Whoever has another number knows of another run, and is not heard by it.
		s.mark(false, s.number)
		refusal := Refuse(OutOfStep, "")
		refusal.Expected = s.before + no.Expected
		return Stepped{}, refusal
	}
	if err != nil && took {
		s.release()
		return Stepped{}, err
	}
	s.hear(err, in.Number)
	return a, err
}

// hear requires s.mu.
func (s *Seat) hear(failed error, number uint64) {
	s.who.Lock()
	s.heard, s.busy = s.clock.Now(), false
	if failed == nil {
		s.number = number
	}
	s.who.Unlock()
	s.stop()
	s.timer = s.clock.AfterFunc(s.lease, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.expire()
	})
}

func (s *Seat) mark(busy bool, number uint64) {
	s.who.Lock()
	defer s.who.Unlock()
	s.busy, s.number = busy, number
}

// sit requires s.mu.
func (s *Seat) sit(driver string) {
	s.who.Lock()
	s.driver, s.number, s.heard = driver, 0, s.clock.Now()
	s.who.Unlock()
	s.linked(driver)
}

// expire requires s.mu.
func (s *Seat) expire() {
	if s.driver != "" && s.clock.Now().Sub(s.heard) >= s.lease {
		s.release()
	}
}

// release requires s.mu.
func (s *Seat) release() {
	s.stop()
	s.who.Lock()
	s.driver, s.number, s.busy = "", 0, false
	s.who.Unlock()
	s.linked("")
}

// stop requires s.mu.
func (s *Seat) stop() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// Leave lets go of the seat if driver has it.
func (s *Seat) Leave(driver string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if driver != "" && s.driver == driver {
		s.release()
	}
}

// Held puts into of who drives, its last number and how long ago it was heard. It does not wait for a step.
func (s *Seat) Held(of *Edge) {
	s.who.Lock()
	defer s.who.Unlock()
	var ago time.Duration
	if !s.busy {
		ago = s.clock.Now().Sub(s.heard)
	}
	of.Driver, of.Number, of.Heard = "", 0, ""
	if s.driver != "" && ago < s.lease {
		of.Driver, of.Number, of.Heard = s.driver, s.number, ago.Round(time.Millisecond).String()
	}
}

// Close ends the wait for the lease.
func (s *Seat) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop()
}
