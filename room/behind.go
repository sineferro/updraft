// SPDX-License-Identifier: Apache-2.0

package room

import (
	"math"

	"github.com/sineferro/updraft/edge"
)

// The space behind the machines of a rack has the layers of the aisles. Each is mixed air that stores nothing, and what one
// gets too much goes to the next: docs/math/room.md, R12.

// mix is a temperature as a sum of parts of those of the layers on either side of a rack, and a number: the cold layers, the
// hot ones, and the number. It is as long as the hall has layers need, as most of a step of a large hall is spent on these.
type mix []float64

// blank clears a mix.
func (a mix) blank() mix {
	clear(a)
	return a
}

func (a mix) scale(x float64) {
	for i := range a {
		a[i] = float64(a[i] * x)
	}
}

// add adds x of another mix.
func (a mix) add(b mix, x float64) {
	b = b[:len(a)]
	for i := range a {
		a[i] += float64(b[i] * x)
	}
}

func (a mix) of(cold, hot []float64) float64 {
	sum := 0.0
	for l, t := range cold {
		sum += float64(a[l] * t)
	}
	for l, t := range hot {
		sum += float64(a[len(cold)+l] * t)
	}
	return sum + a[2*len(cold)]
}

// behind has what the balance needs of a rack: its air, as parts of the zones beside it.
type behind struct {
	share  float64   // of hot air in what the machines breathe
	hot    []float64 // the same of what they take in each layer
	air    mix       // behind the machines, the mean by what leaves each layer
	door   passage
	intoIt mix // what comes to the door
	out    mix // what comes to the hot side
	layers mix // behind the machines, one mix after the other
	spare  mix // to work one out in, which all racks share
}

// layer is the mix of a layer behind the machines.
func (b *behind) layer(l int) mix {
	width := len(b.air)
	return b.layers[l*width : (l+1)*width]
}

// blank returns the racks with their mixes all 0, in one piece of memory.
func (m *Model) blank() []behind {
	n := m.layers
	width := 2*n + 1
	all := make([]behind, len(m.spec.Racks))
	cells := make([]float64, len(all)*((n+3)*width+n)+width)
	next := func(mixes int) mix {
		a := mix(cells[: mixes*width : mixes*width])
		cells = cells[mixes*width:]
		return a
	}
	spare := next(1)
	for r := range all {
		all[r] = behind{air: next(1), intoIt: next(1), out: next(1), layers: next(n), spare: spare, hot: cells[:n:n]}
		cells = cells[n:]
	}
	return all
}

// throughDoor returns what leaves a door, if there is one, for air that comes to it. It takes the same from all layers, as the
// coil sees their mean. What it returns is in the spare mix, which a may be.
func (b *behind) throughDoor(doored bool, a mix) mix {
	if !doored {
		return a
	}
	copy(b.spare, a)
	b.spare.scale(b.door.keeps)
	b.spare[len(a)-1] += b.door.adds
	return b.spare
}

// racks brings in what passes the racks, and returns them.
func (m *Model) racks(b *balance, s State, in Input, f *flows, risen []float64, seconds float64) []behind {
	shares := m.hotShares(in, f)
	all := m.blank()
	n := m.layers
	even := 1 / float64(n)
	for r, spec := range m.spec.Racks {
		rack := &all[r]
		rack.share = shares[r]
		hotter := m.fromTheTop(r, rack.share, f)
		copy(rack.hot, hotter[:n])
		coldZones, hotZones := m.zones(spec.Cold), m.zones(spec.Hot)
		cold, hot := coldZones[:n], hotZones[:n]
		total := f.racks[r].total
		// through is the part of what passes the back of the rack that is in each layer, stands that of what stays there, and up
		// what goes from a layer behind the machines to the next.
		through, stands, up := m.heights(r, in, f)
		doored := spec.Door != nil
		if doored {
			rack.door = spec.Door.pass(in.Doors[r], s.Doors[r], math.Abs(total), seconds)
		}

		// First what comes into each layer from outside of the space behind the machines.
		var comes, heat, full [MostLayers]float64
		take := func(l int, passes float64, of mix) {
			comes[l] += passes
			rack.layer(l).add(of, passes)
		}
		for _, i := range m.inRack[r] {
			if passes := f.machines[i]; passes > 0 {
				inlet := rack.spare.blank()
				for l, part := range m.parts[i] {
					inlet[l] = float64(part * (1 - rack.hot[l]))
					inlet[2*n-1] += float64(part * rack.hot[l])
				}
				for l, part := range m.parts[i] {
					take(l, float64(passes*part), inlet)
					b.gains[cold[l]] -= float64(passes * inlet[l])
					b.gains[hot[l]] -= float64(passes * inlet[n+l])
				}
			}
			if its := in.Machines[i]; its.In {
				exhaust := its.Exhaust
				if f.machines[i] < 0 {
					exhaust -= m.backwards(i, in, f)
				}
				if risen != nil {
					exhaust += risen[i]
				}
				for l, part := range m.parts[i] {
					full[l] += float64(m.spec.Machines[i].Face.Intake.Full * part)
					heat[l] += float64(exhaust * part)
				}
			}
		}
		if leak := f.racks[r].leak; leak > 0 {
			for l := range n {
				beside := rack.spare.blank()
				beside[l] = 1
				take(l, float64(leak*even), beside)
				b.gains[cold[l]] -= float64(leak * even)
			}
		}
		if total < 0 {
			copy(rack.intoIt[n:], through[:n])
			for l, zone := range hot {
				of := rack.spare.blank()
				of[n+l] = 1
				take(l, float64(-total*through[l]), rack.throughDoor(doored, of))
				b.gains[zone] += float64(total * through[l])
			}
		}
		fans := 0.0
		if doored {
			fans = spec.Door.watts(in.Doors[r])
		}
		any := false
		for l := range n {
			if l > 0 {
				comes[l] += max(up[l-1], 0)
			}
			comes[l] += max(-up[l], 0)
			any = any || comes[l] > 0
		}
		if !any { // nothing carries it but the air at the back
			for l, zone := range hot {
				b.heat[zone] += float64(heat[l] + float64(fans*stands[l]))
				rack.layer(l).blank()[n+l] = 1
			}
			copy(rack.air[n:], stands[:n])
			rack.intoIt, rack.out = rack.air, rack.air
			continue
		}

		// Then the layers, each after the one that it has air of. Each pair has air one way only.
		var done [MostLayers]bool
		for left := n; left > 0; {
			for l := range n {
				below, above := l > 0 && up[l-1] > 0, l < n-1 && up[l] < 0
				if done[l] || below && !done[l-1] || above && !done[l+1] {
					continue
				}
				done[l], left = true, left-1
				if comes[l] == 0 { // it has the temperature of its layer on the hot side
					b.heat[hot[l]] += heat[l]
					rack.layer(l).blank()[n+l] = 1
					continue
				}
				if below {
					rack.layer(l).add(rack.layer(l-1), up[l-1])
				}
				if above {
					rack.layer(l).add(rack.layer(l+1), -up[l])
				}
				with := carried(heat[l], comes[l], full[l])
				if with != heat[l] {
					b.heat[hot[l]] += heat[l] - with
				}
				rack.layer(l).scale(1 / comes[l])
				rack.layer(l)[2*n] += with / float64(comes[l]*edge.AirPerDegree)
			}
		}
		for l := range n {
			rack.air.add(rack.layer(l), through[l])
		}

		// And then where it goes.
		for _, i := range m.inRack[r] {
			if passes := -f.machines[i]; passes > 0 {
				for l, part := range m.parts[i] {
					b.bring(cold[l], cold, hot, float64(passes*part), rack.layer(l))
					if in.Machines[i].In {
						b.heat[cold[l]] += float64(m.backwards(i, in, f) * part)
					}
				}
			}
		}
		if leak := -f.racks[r].leak; leak > 0 {
			for l, zone := range cold {
				b.bring(zone, cold, hot, float64(leak*even), rack.layer(l))
			}
		}
		if !doored || total <= 0 {
			rack.out = rack.air
		} else {
			copy(rack.out, rack.throughDoor(doored, rack.air))
		}
		if total > 0 {
			rack.intoIt = rack.air
			for l, zone := range hot {
				b.bring(zone, cold, hot, float64(total*through[l]), rack.throughDoor(doored, rack.layer(l)))
			}
		}
		for l, zone := range hot {
			b.heat[zone] += float64(fans * stands[l])
		}
	}
	return all
}

// heights returns by layer the part of what passes the back of a rack, which is what each layer takes in or gives less what goes
// back, the part of its machines, for the heat that no air carries, and the air that goes from each layer behind the machines to
// the one above, below 0 from it.
func (m *Model) heights(r int, in Input, f *flows) (through, stands, up [MostLayers]float64) {
	n := m.layers
	if n == 1 {
		through[0], stands[0] = 1, 1
		return through, stands, up
	}
	var net [MostLayers]float64
	there := 0.0
	for l := range n {
		net[l] = f.racks[r].leak / float64(n)
	}
	for _, i := range m.inRack[r] {
		for l, part := range m.parts[i] {
			net[l] += float64(f.machines[i] * part)
			if in.Machines[i].In {
				stands[l] += part
				there += part
			}
		}
	}
	total := f.racks[r].total
	way, sum := math.Copysign(1, total), 0.0
	for l := range n {
		through[l] = max(float64(net[l]*way), 0)
		sum += through[l]
	}
	for l := range n {
		if sum > 0 {
			through[l] /= sum
		} else {
			through[l] = 1 / float64(n)
		}
		if there > 0 {
			stands[l] /= there
		} else {
			stands[l] = 1 / float64(n)
		}
	}
	below := 0.0
	for l := range n - 1 {
		below += net[l] - float64(total*through[l])
		if math.Abs(below) > rounding {
			up[l] = below
		}
	}
	return through, stands, up
}

// rounding is what a flow that is all but 0 comes to by the sums of it, m3/s.
const rounding = 1e-12
