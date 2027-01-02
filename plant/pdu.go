// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
)

// pdu is where the feeds of a PDU are.
type pdu struct {
	inlet   int
	banks   []int
	outlets []outlet
	volts   float64 // between a line and neutral, or 0
}

type outlet struct {
	feed, bank int
	of         string // what is plugged in, "" for nothing
}

// plug is a cord that gets an outlet once all that name theirs have it.
type plug struct {
	pdu int
	of  string
	to  *int // the feed of the cord
}

func (k *PDUKind) check() error {
	if (k.Outlets > 0) == (len(k.Banks) > 0) || k.Outlets < 0 {
		return errors.New("it has either outlets or banks of them")
	}
	sum := k.Outlets
	for i, b := range k.Banks {
		if b.Outlets < 1 || b.Outlets > most {
			return fmt.Errorf("banks/%d/outlets: 1 or more", i)
		}
		if err := guards(b.Breaker, b.Rating); err != nil {
			return fmt.Errorf("banks/%d/%w", i, err)
		}
		sum += b.Outlets
	}
	if sum > 1000 {
		return errors.New("it has more than 1000 outlets")
	}
	if !(k.Volts >= 0 && k.Volts <= 1e6) {
		return errors.New("volts: from 0 to 1e6")
	}
	return guards(k.Breaker, k.Rating)
}

// guards tells what is wrong with a breaker and its rating.
func guards(breaker string, rating float64) error {
	if breaker != "" && !(rating > 0) {
		return errors.New("rating: a breaker has a rating above 0")
	}
	if breaker == "" && rating != 0 {
		return errors.New("rating: it is that of a breaker, and there is none")
	}
	return nil
}

// pdus adds the feeds that PDUs are made of to those of the file, and remembers where they are.
func (c *compiler) pdus(all []entry[Feed]) ([]entry[Feed], error) {
	pdus, err := each("/pdus", c.plant.PDUs)
	if err != nil {
		return nil, err
	}
	written := indexOf(all)
	for _, p := range pdus {
		kind, ok := c.plant.Kinds.PDUs[p.spec.Kind]
		if !ok {
			return nil, fmt.Errorf("/pdus/%s/kind: there is no kind of PDU %q", p.written, p.spec.Kind)
		}
		if _, ok := written[p.name]; ok {
			return nil, fmt.Errorf("/pdus/%s: there is a feed %s as well", p.written, p.name)
		}
		add := func(name string, f Feed) int {
			all = append(all, entry[Feed]{name: name, number: p.number, spec: f})
			return len(all) - 1
		}
		made := pdu{volts: kind.Volts, inlet: add(p.name, Feed{On: p.spec.On, Line: p.spec.Line, Breaker: kind.Breaker,
			Rating: kind.Rating})}
		outlets := func(n, bank int) {
			on := all[len(all)-1].name
			for range n {
				made.outlets = append(made.outlets, outlet{bank: bank,
					feed: add(p.name+"/"+strconv.Itoa(len(made.outlets)+1), Feed{On: on})})
			}
		}
		outlets(kind.Outlets, 0)
		for i, b := range kind.Banks {
			made.banks = append(made.banks, add(p.name+"/bank"+strconv.Itoa(i+1), Feed{On: p.name, Line: b.Line,
				Breaker: b.Breaker, Rating: b.Rating}))
			outlets(b.Outlets, i)
		}
		if len(all) > most {
			return nil, fmt.Errorf("/pdus: with their outlets there are more than %d feeds", most)
		}
		c.m.pdus = append(c.m.pdus, made)
	}
	return all, nil
}

// plugs refuses what draws from a PDU without an outlet of its own, and otherwise remembers what is in that.
func (c *compiler) plugs(feed int, of string) error {
	if feed == none || c.m.feeds[feed].pdu == none {
		return nil
	}
	p := &c.m.pdus[c.m.feeds[feed].pdu]
	for i := range p.outlets {
		if o := &p.outlets[i]; o.feed == feed {
			if o.of != "" && c.together(o.of, of) {
				if _, loop := c.pumpsIn[o.of]; loop { // it is the device that is plugged in
					o.of = of
				}
				return nil
			}
			if o.of != "" {
				return fmt.Errorf("%s is plugged into %s already", o.of, c.m.feeds[feed].name)
			}
			o.of = of
			return nil
		}
	}
	return fmt.Errorf("%s is no outlet: it has to name one, as %s/1", c.m.feeds[feed].name, c.m.feeds[p.inlet].name)
}

// together tells whether two are in one device, as its pumps are: these have no cord of their own.
func (c *compiler) together(a, b string) bool {
	in := func(name string) []string {
		if devices, loop := c.pumpsIn[name]; loop {
			return devices
		}
		return []string{name}
	}
	if c.pumpsIn[a] == nil && c.pumpsIn[b] == nil {
		return false
	}
	return slices.ContainsFunc(in(a), func(device string) bool { return slices.Contains(in(b), device) })
}

// plugIn gives an outlet to each cord that names none.
func (c *compiler) plugIn() error {
	for _, cord := range c.cords {
		p := &c.m.pdus[cord.pdu]
		free := make([]int, max(len(p.banks), 1))
		for _, o := range p.outlets {
			if o.of == "" {
				free[o.bank]++
			}
		}
		best := -1
		for i, o := range p.outlets {
			if o.of == "" && (best < 0 || free[o.bank] > free[p.outlets[best].bank]) {
				best = i
			}
		}
		if best < 0 {
			return fmt.Errorf("/pdus/%s: it has no outlet left for %s", c.m.feeds[p.inlet].name, cord.of)
		}
		p.outlets[best].of, *cord.to = cord.of, p.outlets[best].feed
	}
	return nil
}

// PDUStatus is what a PDU gives and what is plugged into it. What all of it draws is in the status of the feed of its name.
type PDUStatus struct {
	Banks   []*FeedStatus  `json:"banks,omitempty"`
	Outlets []OutletStatus `json:"outlets"` // from the one with the number 1
	Probes  []string       `json:"probes,omitempty"`
}

// OutletStatus is what one outlet gives.
type OutletStatus struct {
	On    bool    `json:"on"`   // it is not switched off
	Live  bool    `json:"live"` // it has power, and gives it
	Watts float64 `json:"watts"`
	Lines
	Of   string `json:"of,omitempty"`   // what is plugged in, by its name
	Bank int    `json:"bank,omitempty"` // that it is in, from 1. Left out if it is in none
}

func (m *Model) pduStatus(p *pdu, s *State, out *Output, live []bool) *PDUStatus {
	status := &PDUStatus{Outlets: make([]OutletStatus, len(p.outlets))}
	for _, bank := range p.banks {
		status.Banks = append(status.Banks, m.feedStatus(bank, s, out, live))
	}
	for i, o := range p.outlets {
		status.Outlets[i] = OutletStatus{On: s.On[o.feed], Live: live[o.feed], Watts: out.Feeds[o.feed].Drawn, Of: o.of,
			Lines: m.lines(o.feed, s, out, live)}
		if len(p.banks) > 0 {
			status.Outlets[i].Bank = o.bank + 1
		}
	}
	for _, probe := range m.probes {
		if probe.feed == p.inlet {
			status.Probes = append(status.Probes, probe.name)
		}
	}
	return status
}

// Controllers says of each PDU, in the order of PDUs, whether its controller has power. That hangs before the PDU's own
// breaker: on the feed that the PDU is on, and not where the PDU itself is switched off.
func (m *Model) Controllers(s State) []bool {
	live, all := m.Live(s), make([]bool, len(m.pdus))
	for i, p := range m.pdus {
		on := m.feeds[p.inlet].on
		all[i] = s.On[p.inlet] && (on == none || live[on])
	}
	return all
}
