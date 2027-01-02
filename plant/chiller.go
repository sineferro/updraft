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

// rise returns how far up a chiller is after h seconds of cooling, which it comes by in a straight line in ramp seconds.
func rise(up, ramp, h float64) float64 {
	if float64((1-up)*ramp) <= h+instant {
		return 1
	}
	return up + h/ramp
}

// takes returns what part of all that it can a chiller takes over the next h seconds in the mean, up being how far up it is.
func takes(up, ramp, h float64) float64 {
	if ramp == 0 || up == 1 {
		return 1
	}
	left := 1 - up
	if to := float64(left * ramp); h >= to {
		return 1 - float64(left*to)/float64(2*h)
	}
	return up + float64(h/ramp)/2
}

// chilling returns how many chillers' worth of a loop cool in the next h seconds.
func (m *Model) chilling(s *State, i int, live []bool, h float64) (all float64) {
	for _, n := range m.chillers(s, i, live) {
		all += takes(s.Loops[i].Chillers[n].Up, m.loops[i].ramp, h)
	}
	return all
}

// share is by what a chiller that runs takes its part of the draw.
func (m *Model) share(s *State, i, n int) float64 {
	if m.loops[i].ramp == 0 {
		return 1
	}
	return s.Loops[i].Chillers[n].Up
}

// up returns how far up a chiller is, 0 to 1.
func (m *Model) up(s *State, i, n int, live []bool) float64 {
	c := s.Loops[i].Chillers[n]
	switch {
	case !m.powered(s, i, n, live) || c.Wait > 0:
		return 0
	case m.loops[i].ramp == 0:
		return 1
	}
	return c.Up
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

// settleChillers lets some seconds pass for all of them, which with no end is a rest. One without power is down at once and
// has all of its wait before it, and one that has waited comes up.
func (m *Model) settleChillers(s *State, live []bool, h float64, out *Output) {
	for i := range s.Loops {
		ramp := m.loops[i].ramp
		for n := range s.Loops[i].Chillers {
			c := &s.Loops[i].Chillers[n]
			switch {
			case !m.powered(s, i, n, live):
				c.Wait, c.Up = m.loops[i].restart, 0
			case math.IsInf(h, 1):
				c.Wait = 0
				if ramp > 0 {
					c.Up = 1
				}
			case c.Wait > 0:
				c.Wait = less(c.Wait, h)
			case ramp > 0 && c.Up < 1:
				if c.Up = rise(c.Up, ramp, h); c.Up == 1 {
					out.note(m.Seconds(*s), ChillerFull, m.loops[i].name+"/"+strconv.Itoa(n+1))
				}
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
