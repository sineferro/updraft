// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"strconv"
)

// powered tells whether a chiller could run but for its wait.
func (m *Model) powered(s *State, i, n int, live []bool) bool {
	on := m.loops[i].chillOn
	return !s.Loops[i].Chillers[n].Off && (len(on) == 0 || live[on[n]])
}

// chillers returns those of a loop that cool.
func (m *Model) chillers(s *State, i int, live []bool) (run []int) {
	for n, c := range s.Loops[i].Chillers {
		if m.powered(s, i, n, live) && c.Wait == 0 {
			run = append(run, n)
		}
	}
	return run
}

// chillerTurns returns the seconds until one has waited long enough.
func (m *Model) chillerTurns(s *State, live []bool) float64 {
	first := math.Inf(1)
	for i := range s.Loops {
		for n, c := range s.Loops[i].Chillers {
			if c.Wait > 0 && m.powered(s, i, n, live) {
				first = min(first, c.Wait)
			}
		}
	}
	return first
}

// settleChillers lets some seconds pass for all of them. One without power has all of its wait before it.
func (m *Model) settleChillers(s *State, live []bool, h float64) {
	for i := range s.Loops {
		for n := range s.Loops[i].Chillers {
			c := &s.Loops[i].Chillers[n]
			if m.powered(s, i, n, live) {
				c.Wait = less(c.Wait, h)
			} else {
				c.Wait = m.loops[i].restart
			}
		}
	}
}

// stopChillers notes which of them cool no more, or again, as a step begins.
func (m *Model) stopChillers(s *State, live []bool, began float64, out *Output) {
	for i := range s.Loops {
		for n := range s.Loops[i].Chillers {
			c := &s.Loops[i].Chillers[n]
			stopped := !m.powered(s, i, n, live) || c.Wait > 0
			if stopped != c.Stopped {
				c.Stopped = stopped
				out.note(began, map[bool]What{true: ChillerStopped, false: ChillerRuns}[stopped],
					m.loops[i].name+"/"+strconv.Itoa(n+1))
			}
		}
	}
}
