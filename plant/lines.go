// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"fmt"
	"math"

	"github.com/sineferro/updraft/feeds"
)

// lineNames are the lines as a file names them, by feeds.Line.
var lineNames = []string{"", "L1", "L2", "L3", "L1-L2", "L2-L3", "L3-L1"}

var lineBy = map[string]feeds.Line{"": feeds.AllLines, "L1": feeds.L1, "L2": feeds.L2, "L3": feeds.L3, "L1-L2": feeds.L1L2,
	"L2-L3": feeds.L2L3, "L3-L1": feeds.L3L1}

// Lines is on what lines something is. All of it is left out in a plant that names no line.
type Lines struct {
	// The one that it is on, or the two that it is between, as in `L1` and `L1-L2`. Left out if it has three.
	Line string `json:"line,omitempty"`
	// Of each line, from L1, if it has three.
	Three []LineStatus `json:"lines,omitempty"`
	// Of a PDU that knows its volts: those that it gets, between its line and neutral or between its two lines. Of three lines
	// they are those to neutral. 0 without power.
	Volts *float64 `json:"volts,omitempty"`
	// Between two of its three lines.
	VoltsBetween *float64 `json:"voltsBetween,omitempty"`
	// Of a PDU that knows its volts, on one line or between two.
	Amps *float64 `json:"amps,omitempty"`
}

// LineStatus is what one of three lines carries.
type LineStatus struct {
	Line  string  `json:"line"`
	Watts float64 `json:"watts"` // half of what is between it and another
	// Its current as a part of what the breaker may carry on it. 0 without a breaker.
	Load float64  `json:"load"`
	Amps *float64 `json:"amps,omitempty"` // of a PDU that knows its volts
}

// knowsLines refuses a PDU with volts of which nothing says on what lines its load is.
func (m *Model) knowsLines() error {
	for _, p := range m.pdus {
		named := !m.tree.ThreeLines(p.inlet) && m.tree.LineOf(p.inlet, m.tree.Start()) != feeds.AllLines
		for _, bank := range p.banks {
			named = named || m.tree.LineOf(bank, m.tree.Start()) != feeds.AllLines
		}
		if p.volts > 0 && !named {
			return fmt.Errorf("/pdus/%s: its kind has volts, so it has to name its line, or the kind those of its banks",
				m.feeds[p.inlet].name)
		}
	}
	return nil
}

func (m *Model) lines(i int, s *State, out *Output, live []bool) Lines {
	three, line := m.tree.ThreeLines(i), m.tree.LineOf(i, s.Feeds)
	if !three && line == feeds.AllLines {
		return Lines{}
	}
	now, volts := &out.Feeds[i], 0.0
	if p := m.feeds[i].pdu; p != none {
		volts = m.pdus[p].volts
	}
	known := volts > 0
	gets := func(volts float64) *float64 {
		if !live[i] {
			volts = 0
		}
		return &volts
	}
	var is Lines
	if !three {
		is.Line = lineNames[line]
		if line > feeds.L3 {
			volts = float64(volts * math.Sqrt(3))
		}
		if known {
			is.Volts, is.Amps = gets(volts), new(now.Drawn/volts)
		}
		return is
	}
	for n, pole := range now.Lines {
		one := LineStatus{Line: lineNames[n+1], Watts: pole.Watts, Load: pole.Load}
		if known {
			one.Amps = new(pole.Apparent() / volts)
		}
		is.Three = append(is.Three, one)
	}
	if known {
		is.Volts, is.VoltsBetween = gets(volts), gets(float64(volts*math.Sqrt(3)))
	}
	return is
}
