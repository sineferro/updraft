// SPDX-License-Identifier: Apache-2.0

package host

import (
	"slices"
	"sync"

	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/api/validity"

	"github.com/sineferro/updraft/internal/podapi"
	"github.com/sineferro/updraft/plantapi"
)

// ledger is what is told of a host beside its plant. A step can hold the lock of the host for long where a pod hangs. That of the
// ledger is held for moments only and may be taken under the other. So the status is told at any time, pods hear that their hall
// is there, and who has seen a change sees in the status what came of it.
type ledger struct {
	log *eventlog.Log[plantapi.Change]

	mu       sync.Mutex
	why      validity.Reasons
	number   uint64   // the number of the last step that was done
	invented bool     // some numbers of the plant
	lost     []string // pods
	pods     map[PodServer]podNow
}

// podNow is what to say to a pod when it is to hear of its hall.
type podNow struct {
	whom podapi.For
	lost bool
}

// note appends changes, and has then write down what comes of them. then may be nil.
func (l *ledger) note(then func(seq uint64), changes ...plantapi.Change) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if seq := l.log.Append(changes...); then != nil {
		then(seq)
	}
}

// now is the number of the newest change, and why the run is not valid.
func (l *ledger) now() (seq uint64, why []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.log.Last(), l.why.Now()
}

func (l *ledger) holds(word string) bool {
	_, why := l.now()
	return slices.Contains(why, word)
}

// begins tells of a reason once.
func (l *ledger) begins(word string, c plantapi.Change) {
	if !l.holds(word) {
		l.note(func(seq uint64) { l.why.Raise(seq, word) }, c)
	}
}

// ends tells that a reason is over, if it was there.
func (l *ledger) ends(word string, c plantapi.Change) {
	if l.holds(word) {
		l.note(func(seq uint64) { l.why.End(seq, word) }, c)
	}
}
