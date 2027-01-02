// SPDX-License-Identifier: Apache-2.0

package host

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/sineferro/updraft/device"
	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/internal/link"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

// The reasons of a plant with links, beside edgeapi.Linked which refuses what is said for a device that a link has.
const (
	LinkLost = link.KindLost  // a device that is linked is not heard
	Apart    = link.KindApart // the time of a linked device goes at another speed
)

// links asks the devices that other programs have, and says of each that is in the plant which one it is.
type links struct {
	set *link.Set
	at  map[string]int // by name, the place of the device in the model
	// taken are those whose answer a step has taken in since the plant was loaded. Of the others it knows no flow of air.
	taken map[string]bool
}

// linkDevices starts the links of a host, each to a device that is outside in its plant.
func (h *Host) linkDevices() error {
	if len(h.c.Links) == 0 {
		return nil
	}
	at := map[string]int{}
	if !h.holds(NoPlant) {
		var err error
		if at, err = placesOf(h.model, h.state, slices.Collect(maps.Keys(h.c.Links)), true); err != nil {
			return err
		}
		if err := h.capsKept(at); err != nil {
			return err
		}
	}
	h.links = &links{at: at, taken: map[string]bool{}}
	h.links.set = link.New(link.Config{Clock: h.c.Base, Driver: h.log.Run(), Timeout: h.c.LinkTimeout, Changed: h.linkChanged,
		Log: h.c.Log}, h.c.Links)
	h.post(0)
	return nil
}

// placesOf is where the linked devices are in a model. A link has to be to a device that is outside, and with all to one that
// is there.
func placesOf(m *plant.Model, s plant.State, linked []string, all bool) (map[string]int, error) {
	names, at := m.Devices(), map[string]int{}
	slices.Sort(linked)
	for _, name := range linked {
		i := slices.Index(names, name)
		switch {
		case i < 0 && all:
			return nil, fmt.Errorf("%s is linked, and the plant has no such device", name)
		case i < 0:
		case s.Devices[i].Told == nil:
			return nil, fmt.Errorf("%s is linked, and the plant works it out", name)
		default:
			at[name] = i
		}
	}
	return at, nil
}

// capsKept refuses a program that caps a device which takes no cap, of those that answer now.
func (h *Host) capsKept(at map[string]int) error {
	for _, name := range slices.Sorted(maps.Keys(at)) {
		by := h.model.CappedBy(at[name])
		if by == "" {
			continue
		}
		ctx, cancel := context.WithCancel(h.life)
		timer := h.c.Base.AfterFunc(h.c.LinkTimeout, cancel)
		of, err := h.c.Links[name].Edge(ctx)
		timer.Stop()
		cancel()
		if err == nil && !of.TakesCap {
			return fmt.Errorf("the program %s caps %s, which is linked and takes no cap", by, name)
		}
	}
	return nil
}

func (h *Host) linkChanged(c link.Change) {
	of := plantapi.Change{At: h.clock.Now(), Kind: plantapi.ChangeLinkLost, Of: c.Name}
	switch {
	case c.Kind == link.KindApart:
		of.Kind, of.Key = plantapi.ChangeApart, plantapi.Off
		if c.On {
			of.Key = plantapi.On
		}
	case !c.On:
		of.Kind = plantapi.ChangeLinkBack
	}
	h.note(func(seq uint64) {
		if !c.Any {
			h.why.End(seq, c.Kind)
		} else if c.On {
			h.why.Raise(seq, c.Kind)
		}
	}, of)
}

// post has each linked device told what it is given from now on, after some seconds. It requires h.mu.
func (h *Host) post(seconds float64) {
	if h.links == nil || len(h.links.at) == 0 {
		return
	}
	var scale *float64
	if h.driven == nil || h.lined {
		scale = new(h.scaleNow())
	}
	all := make(map[string]link.Message, len(h.links.at))
	for name, i := range h.links.at {
		m := link.Message{At: h.at, Seconds: seconds, Scale: scale, Power: h.model.Cords(h.state, i),
			In: edgeapi.InOf(h.model.Next(h.state, i))}
		if !h.links.taken[name] {
			m.In.Air.Stream = edgeapi.Stream{} // or the device would go by no air at all
		}
		if watts := h.model.Cap(h.state, i); !math.IsInf(watts, 1) {
			m.Cap = &watts
		}
		all[name] = m
	}
	h.links.set.Post(all)
}

// hear has the next step take in what linked devices were last heard to do. It requires h.mu.
func (h *Host) hear() {
	if h.links == nil {
		return
	}
	heard := plant.Told{}
	for name, one := range h.links.set.Heard() {
		i, here := h.links.at[name]
		if !here || one.Out == nil {
			continue
		}
		// An answer of before a load may be of a machine that had another form here.
		power, circuits := h.model.Cords(h.state, i), len(h.model.Next(h.state, i).Coolant)
		if len(one.Out.Feeds) == len(power) && len(one.Out.Coolant) == circuits {
			heard[name] = device.Dark(one.Out.Edge(), power)
			h.links.taken[name] = true
		}
	}
	h.told = both(h.told, heard)
}

// linked refuses what is said of devices that links have.
func (h *Host) linked(told map[string]edgeapi.Out) error {
	if h.links == nil {
		return nil
	}
	var names []string
	for name := range told {
		if _, is := h.links.at[name]; is {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	return refused(edgeapi.Linked, fmt.Errorf("a link tells what these do: %v", names))
}

// Links are the names of the devices that are linked.
func (h *Host) Links() []string {
	if h.links == nil {
		return nil
	}
	return h.links.set.Names()
}

// relink goes on with the links whose devices a new plant has, and gives those that are let go.
func (h *Host) relink(at map[string]int) (gone []string) {
	for _, name := range h.links.set.Names() {
		if _, here := at[name]; !here {
			gone = append(gone, name)
		}
	}
	h.links.at = at
	clear(h.links.taken)
	return gone
}

// linksNow is what is known of each linked device.
func (h *Host) linksNow() []plantapi.Link {
	if h.links == nil {
		return nil
	}
	var all []plantapi.Link
	heard := h.links.set.Heard()
	for _, name := range slices.Sorted(maps.Keys(heard)) {
		one := heard[name]
		all = append(all, plantapi.Link{Device: name, State: one.State, Why: one.Why, At: one.At, Scale: one.Scale})
	}
	return all
}
