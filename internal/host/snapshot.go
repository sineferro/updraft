// SPDX-License-Identifier: Apache-2.0

package host

import (
	"encoding/json"
	"time"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

const version = 1

// kept is what is in a snapshot.
type kept struct {
	Version int         `json:"version"`
	State   plant.State `json:"state"`
	Told    plant.Told  `json:"told,omitempty"`
	Waiting []waiting   `json:"waiting,omitempty"`
}

// waiting is an act with the time that it has left, as a restore may be much later.
type waiting struct {
	ID   int           `json:"id"`
	Left time.Duration `json:"left"`
	Acts []plant.Act   `json:"acts"`
	// Cycle says that the acts are those of a power cycle.
	Cycle bool `json:"cycle,omitzero"`
}

// Snapshot is all of the plant at one instant.
func (h *Host) Snapshot() (plantapi.Taken, error) {
	defer h.called()()
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.planted(); err != nil {
		return plantapi.Taken{}, err
	}
	h.paceAll()
	if err := h.collect(); err != nil {
		return plantapi.Taken{}, err
	}
	if lost := h.anyLost(); len(lost) > 0 {
		return plantapi.Taken{}, lostPod(lost)
	}
	k := kept{Version: version, State: h.state, Told: h.told}
	for _, e := range h.queue {
		k.Waiting = append(k.Waiting, waiting{e.id, max(0, e.due.Sub(h.at)), e.acts, e.cycle})
	}
	b, err := json.Marshal(k)
	if err != nil {
		return plantapi.Taken{}, err
	}
	return plantapi.Taken{Snapshot: b, At: h.at, Seq: h.log.Last()}, nil
}

// take reads a snapshot and says whether this plant would take it now. It requires h.mu.
func (h *Host) take(b []byte) (k kept, out plant.Output, err error) {
	if err := h.planted(); err != nil {
		return k, out, err
	}
	if json.Unmarshal(b, &k) != nil || k.Version == 0 {
		return k, out, refused("not-snapshot", nil)
	}
	if k.Version != version {
		return k, out, refused("other-version", nil)
	}
	if k.State.Of != h.model.Start(startsAt).Of {
		return k, out, refused("other-site", nil)
	}
	if _, out, err = h.model.Step(k.State, k.Told, brief); err != nil {
		return k, out, refused("not-snapshot", nil)
	}
	if lost := h.anyLost(); len(lost) > 0 {
		return k, out, lostPod(lost)
	}
	return k, out, nil
}

// Check says whether Restore would take a snapshot.
func (h *Host) Check(b []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, _, err := h.take(b)
	return err
}

// Restore has the plant be as in a snapshot. The time goes on from where it is.
func (h *Host) Restore(b []byte) (time.Time, error) {
	defer h.called()()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paceAll()
	err := h.collect() // as it may have to go back to what there is
	if err != nil {
		return h.at, err
	}
	k, out, err := h.take(b)
	if err != nil {
		return h.at, err
	}
	was := h.running
	h.state, h.out, h.told, h.queue = k.State, out, k.Told, nil
	if err := h.spread(); err != nil {
		h.running = was
		h.goBack(h.pods)
		return h.at, err
	}
	h.restored()
	for _, w := range k.Waiting {
		h.wait(entry{w.ID, h.at.Add(w.Left), w.Acts, w.Cycle})
		h.nextID = max(h.nextID, w.ID+1)
	}
	h.post(0) // so that the next step waits for what they do with the plant as it is now
	h.note(func(seq uint64) { h.why.EndAll(seq) }, plantapi.Change{At: h.at, Kind: plantapi.ChangeRestored})
	h.kick()
	return h.at, nil
}
