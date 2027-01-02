// SPDX-License-Identifier: Apache-2.0

package host

import (
	"slices"
	"time"

	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

// What those who manage the PDUs of a plant need of a host.

// Timed is an act of several, and how long after them it is to be done, 0 for with them.
type Timed struct {
	After time.Duration
	Act   plantapi.Act
}

// Controller is what of a PDU answers those who manage it.
type Controller struct {
	// Powered says whether it has power, as plant.Model.Controllers has it.
	Powered bool
	// Up is the time of the plant for which it has had power, and Starts how often power has come back to it. A controller that
	// has had none since the plant began, or since a restore, is up since then.
	Up     time.Duration
	Starts uint64
}

// controller is what is kept of one between steps: since is the seconds of the plant at which its power came back.
type controller struct {
	dark   bool
	since  float64
	starts uint64
}

// Mark tells one instant of a plant from another: two Looks with the same mark see the same.
type Mark struct {
	Model *plant.Model
	At    time.Time
	Seq   uint64
}

// Look is a plant at one instant, as those see it who manage its PDUs.
type Look struct {
	Mark
	View View
	// From is the plant as the roost resolved it, nil for one that did not come of a roost.
	From *plantfile.Plant
	// Controllers are by the place of their PDU among the model's. None are kept unless Config.Managed says so.
	Controllers []Controller
}

// Mark is that of the instant that Look would see now.
func (h *Host) Mark() Mark {
	h.mu.Lock()
	defer h.mu.Unlock()
	seq, _ := h.now()
	return Mark{h.model, h.at, seq}
}

// Look gives the plant and what its PDUs' controllers have come to.
func (h *Host) Look() Look {
	h.mu.Lock()
	defer h.mu.Unlock()
	v := h.view()
	l := Look{Mark: Mark{v.Model, v.At, v.Seq}, View: v, From: h.from}
	seconds := h.model.Seconds(h.state)
	for _, c := range h.up {
		up := time.Duration(float64((seconds - c.since) * float64(time.Second)))
		l.Controllers = append(l.Controllers, Controller{Powered: !c.dark, Up: up, Starts: c.starts})
	}
	return l
}

// PowerChanged is closed once a controller has lost its power or has it again, or the PDUs may be others. Ask for it before
// a Look, so that nothing is missed.
func (h *Host) PowerChanged() <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.changed == nil {
		h.changed = make(chan struct{})
	}
	return h.changed
}

// tellPower requires h.mu.
func (h *Host) tellPower() {
	if h.changed != nil {
		close(h.changed)
		h.changed = nil
	}
}

// powers notes which controllers have gone dark, and which have power again. It is called after all that changes the state,
// so that nothing hangs on who looks. It requires h.mu.
func (h *Host) powers() {
	if !h.c.Managed {
		return
	}
	var next []controller // a copy once something changes, as an undone step goes back to h.up
	for i, powered := range h.model.Controllers(h.state) {
		c := h.up[i]
		if powered != c.dark {
			continue
		}
		if c.dark = !powered; powered {
			c.since, c.starts = h.model.Seconds(h.state), c.starts+1
		}
		if next == nil {
			next = slices.Clone(h.up)
		}
		next[i] = c
	}
	if next != nil {
		h.up = next
		h.tellPower()
	}
}

// carried are the controllers of a plant that replaces that of before: those of PDUs that it keeps go on, and what is new
// is up from now, unless all begins anew. It requires h.mu, and h.model and h.state to be those of the new plant.
func (h *Host) carried(before *plant.Model, was []controller, anew bool) {
	if !h.c.Managed {
		return
	}
	old := map[string]controller{}
	for i, name := range before.PDUs() {
		old[name] = was[i]
	}
	h.up = make([]controller, len(h.model.PDUs()))
	for i, name := range h.model.PDUs() {
		if c, kept := old[name]; !anew {
			h.up[i] = c
			if !kept {
				h.up[i].since = h.model.Seconds(h.state)
			}
		}
	}
	h.powers()
	h.tellPower()
}

// restored has all controllers up since the plant began, as a snapshot does not hold since when. It requires h.mu.
func (h *Host) restored() {
	h.up = slices.Clone(h.up)
	for i := range h.up {
		h.up[i].since = 0
	}
	h.powers()
	h.tellPower()
}

// try says what DoAll would refuse, and does nothing. It gives the acts of at once, and those of each later time by their
// delays. It requires h.mu.
func (h *Host) try(all []Timed) (now []plant.Act, later []entry, err error) {
	if err := h.planted(); err != nil {
		return nil, nil, err
	}
	delays, by := []time.Duration{}, map[time.Duration][]plantapi.Act{}
	for _, a := range all {
		if _, is := by[a.After]; !is {
			delays = append(delays, a.After)
		}
		by[a.After] = append(by[a.After], a.Act)
	}
	slices.Sort(delays)
	if err := h.collect(); err != nil {
		return nil, nil, invalid(err)
	}
	state := h.state
	for _, after := range delays {
		acts := plantActs(by[after])
		if state, err = h.model.Act(state, acts...); err != nil {
			return nil, nil, refused("invalid", err)
		}
		if name := h.away(acts); name != "" {
			return nil, nil, lostPod([]string{name})
		}
		if after == 0 {
			now = acts
		} else {
			later = append(later, entry{due: h.at.Add(after), acts: acts, cycle: true})
		}
	}
	if len(h.queue)+len(later) > mostWaiting {
		return nil, nil, refused("too-many", nil)
	}
	return now, later, nil
}

// CheckAll says whether DoAll would do the acts.
func (h *Host) CheckAll(acts []Timed) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, _, err := h.try(acts)
	return err
}

// DoAll does all of the acts or none: those without a delay now, at one instant, and the others once their delay is over, as
// acts of the schedule. It gives the instant of the first.
func (h *Host) DoAll(acts []Timed) (time.Time, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paceAll()
	now, later, err := h.try(acts)
	if err != nil {
		return h.at, err
	}
	changes, err := h.apply(now, h.at, 0)
	if err != nil {
		return h.at, invalid(err)
	}
	h.uncycle(now)
	for _, e := range later {
		e.id = h.nextID
		h.nextID++
		h.wait(e)
	}
	h.note(nil, changes...)
	return h.at, nil
}

// uncycle takes back the "on" that power cycles still have for the outlets that were switched just now. It requires h.mu.
func (h *Host) uncycle(switched []plant.Act) {
	over := func(waits plant.Act) bool {
		return waits.Do == plant.FeedOn && slices.ContainsFunc(switched, func(a plant.Act) bool {
			return (a.Do == plant.FeedOn || a.Do == plant.FeedOff) && h.model.Behind(waits.Of, a.Of)
		})
	}
	queue := slices.Clone(h.queue) // as an undone step goes back to h.queue
	for i := range queue {
		if queue[i].cycle {
			queue[i].acts = slices.DeleteFunc(slices.Clone(queue[i].acts), over)
		}
	}
	h.queue = slices.DeleteFunc(queue, func(e entry) bool { return len(e.acts) == 0 })
}
