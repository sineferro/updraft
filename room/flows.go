// SPDX-License-Identifier: Apache-2.0

package room

import (
	"math"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/internal/root"
)

// flows has what passes where. Everything that air passes takes more of it the greater the difference of pressure, so there is
// one solution, and each pressure can be searched inside of the one that it depends on: that of a plenum, then those of its
// aisles, then that behind the machines of each rack with a door.
//
// A push is a pressure by the side that helps the machines: of a cold aisle and the floor over the room, and of a hot aisle and
// the ceiling below it. So a closed hot aisle under a ceiling is the same as a closed cold one over a floor.
type flows struct {
	units          []float64
	floor, ceiling float64   // push
	push           []float64 // of each aisle
	supplied       []float64 // of each aisle, between it and its plenum
	racks          []rackFlow
	machines       []float64
	pushes         []float64 // over each machine
	ports          []float64 // that each pod takes from the floor
}

type rackFlow struct {
	total, leak, against float64 // leak is what passes beside the machines
}

// group is some machines of one rack that do alike.
type group struct {
	curve edge.Passage
	speed float64
	count float64
}

// solver has what is constant while pressures are searched.
type solver struct {
	m       *Model
	in      Input
	groups  [][]group // by rack
	leaks   []float64 // by rack, with the gaps of machines that are out
	escapes []bool    // by aisle, whether air can leave it to anywhere but its plenum
	most    float64   // no machine and no door makes a pressure above this

	// What was found last, where the next search begins.
	floor, ceiling float64
	pushes         []float64 // by aisle
	againsts       []float64 // by rack
}

const within = 1e-11 // Pa

func (m *Model) flows(in Input) *flows { return m.solver(in).solve() }

func (m *Model) solver(in Input) *solver {
	v := &solver{m: m, in: in, groups: make([][]group, len(m.spec.Racks)), leaks: make([]float64, len(m.spec.Racks)), most: 1,
		escapes: make([]bool, len(m.spec.Aisles)), pushes: make([]float64, len(m.spec.Aisles)),
		againsts: make([]float64, len(m.spec.Racks))}
	for r, machines := range m.inRack {
		v.leaks[r] = m.spec.Racks[r].Leak
		for _, i := range machines {
			machine, its := m.spec.Machines[i], in.Machines[i]
			if !its.In {
				v.leaks[r] += machine.Gap
				continue
			}
			v.most = max(v.most, float64(machine.Face.Intake.Stops*float64(its.Speed*its.Speed)))
			if n := len(v.groups[r]); n > 0 && v.groups[r][n-1].speed == its.Speed &&
				v.groups[r][n-1].curve == machine.Face.Intake {
				v.groups[r][n-1].count++
			} else {
				v.groups[r] = append(v.groups[r], group{curve: machine.Face.Intake, speed: its.Speed, count: 1})
			}
		}
	}
	doors := 0.0
	for r, rack := range m.spec.Racks {
		if rack.Door != nil {
			doors = max(doors, rack.Door.helps(in.Doors[r]))
		}
	}
	v.most += doors
	for _, p := range in.Ports { // below all of these no pod takes anything
		v.most = max(v.most, -p.still())
	}
	for a, aisle := range m.spec.Aisles {
		v.escapes[a] = aisle.Leak > 0
		for _, r := range m.atAisle[a] {
			v.escapes[a] = v.escapes[a] || v.leaks[r] > 0 || len(v.groups[r]) > 0
		}
	}
	return v
}

func (v *solver) solve() *flows {
	spec := &v.m.spec
	f := &flows{
		units: make([]float64, len(spec.Units)), push: make([]float64, len(spec.Aisles)),
		supplied: make([]float64, len(spec.Aisles)),
		racks:    make([]rackFlow, len(spec.Racks)), machines: make([]float64, len(spec.Machines)),
		pushes: make([]float64, len(spec.Machines)),
	}
	wanted, standing := 0.0, 0.0
	for i, u := range spec.Units {
		if in := v.in.Units[i]; in.On && in.Speed > 0 {
			f.units[i] = float64(u.Flow * in.Speed)
			wanted += f.units[i]
		} else {
			standing += u.Standing
		}
	}
	var moved, passed float64
	if f.floor = v.in.floorPush; !v.m.pod {
		f.floor, f.ceiling, moved = v.plenums(wanted, standing)
	}
	for _, p := range v.in.Ports {
		takes, _ := p.takes(f.floor)
		f.ports = append(f.ports, takes)
	}
	if standing > 0 {
		passed, _ = gap(1, f.floor+f.ceiling)
	}
	for i, u := range spec.Units {
		if f.units[i] > 0 {
			f.units[i] = float64(f.units[i] * (moved / wanted))
		} else {
			f.units[i] = -float64(u.Standing * passed)
		}
	}
	for a, aisle := range spec.Aisles {
		f.supplied[a], _ = v.aisle(a, v.over(aisle, f.floor, f.ceiling))
		f.push[a] = v.pushes[a]
	}
	for r, rack := range spec.Racks {
		push := 0.0
		for _, a := range []int{rack.Cold, rack.Hot} {
			if a != Open {
				push += f.push[a]
			}
		}
		against := v.against(r, push)
		push -= against
		f.racks[r].against = against
		f.racks[r].leak, _ = gap(v.leaks[r], push)
		f.racks[r].total = f.racks[r].leak
		for _, i := range v.m.inRack[r] {
			f.pushes[i] = push
			if v.in.Machines[i].In {
				f.machines[i] = spec.Machines[i].Face.Intake.Flow(v.in.Machines[i].Speed, push)
				f.racks[r].total += f.machines[i]
			}
		}
	}
	return f
}

// over returns the push of the plenum that an aisle opens to.
func (v *solver) over(a Aisle, floor, ceiling float64) float64 {
	if a.Hot {
		return ceiling
	}
	return floor
}

// plenums returns the push of floor and ceiling, and how much of what units want to move finds its way.
func (v *solver) plenums(wanted, standing float64) (floor, ceiling, moved float64) {
	floors, ceilings, most := v.m.spec.Floor, v.m.spec.Ceiling, v.m.spec.UnitsPush
	switch {
	case floors == nil && ceilings == nil:
		return 0, 0, wanted
	case ceilings == nil:
		way, _ := v.takes(false, standing, most)
		moved = min(wanted, way)
		floor, _ = v.settle(false, standing, moved, way)
		return floor, 0, moved
	case floors == nil:
		way, _ := v.takes(true, standing, most)
		moved = min(wanted, way)
		ceiling, _ = v.settle(true, standing, moved, way)
		return 0, ceiling, moved
	}
	// What goes back through units that stand joins the two. More of it leaves less of a pressure to drive it.
	floorWay, _ := v.takes(false, 0, most)
	ceilingWay, _ := v.takes(true, 0, most)
	both := func(back float64) (through, slope float64) {
		moved = max(min(wanted, floorWay+back, ceilingWay+back), 0)
		var byFloor, byCeiling float64
		floor, byFloor = v.settle(false, 0, moved-back, floorWay)
		ceiling, byCeiling = v.settle(true, 0, moved-back, ceilingWay)
		through, slope = gap(standing, floor+ceiling)
		return through, float64(slope * (1/byFloor + 1/byCeiling))
	}
	if end, _ := both(0); end != 0 {
		both(root.Rising(func(back float64) (value, slope float64) {
			through, slope := both(back)
			return back - through, 1 + slope
		}, min(end, 0), max(end, 0), 0, within))
	}
	return floor, ceiling, moved
}

// takes returns what leaves a plenum at a push: to its aisles, through its leak and through extra gaps.
func (v *solver) takes(hot bool, extra, push float64) (sum, slope float64) {
	leak := extra
	if hot {
		leak += v.m.spec.Ceiling.Leak
	} else {
		leak += v.m.spec.Floor.Leak
	}
	sum, slope = gap(leak, push)
	if !hot {
		for _, p := range v.in.Ports {
			takes, by := p.takes(push)
			sum, slope = sum+takes, slope+by
		}
	}
	for a, aisle := range v.m.spec.Aisles {
		if aisle.Hot == hot && aisle.Opening > 0 {
			supplied, by := v.aisle(a, push)
			sum, slope = sum+supplied, slope+by
		}
	}
	return sum, slope
}

// settle returns the push at which a plenum passes on what it gets, and how fast that rises there. Way is what it passes on at
// the highest push.
func (v *solver) settle(hot bool, extra, gets, way float64) (push, slope float64) {
	start := &v.floor
	if hot {
		start = &v.ceiling
	}
	if gets >= way {
		*start = v.m.spec.UnitsPush
	} else {
		*start = root.Rising(func(push float64) (value, by float64) {
			takes, by := v.takes(hot, extra, push)
			slope = by
			return takes - gets, by
		}, -v.most, v.m.spec.UnitsPush, *start, within)
	}
	return *start, max(slope, 1e-9)
}

func (v *solver) closed(a int) bool {
	return v.m.closed(v.in, a)
}

// aisle returns what an aisle gets from a plenum of some push, and finds its own push.
func (v *solver) aisle(a int, plenum float64) (supplied, slope float64) {
	aisle := v.m.spec.Aisles[a]
	switch {
	case !v.closed(a):
		return gap(aisle.Opening, plenum)
	case !v.escapes[a]: // any push would do that lets nothing come from the plenum
		if aisle.Opening > 0 {
			v.pushes[a] = plenum
		}
		return 0, 0
	}
	low, high := min(plenum, -v.most), max(plenum, 0)
	if aisle.Opening == 0 {
		low, high = -v.most, 0
	}
	v.pushes[a] = root.Rising(func(push float64) (value, by float64) {
		leaves, by := gap(aisle.Leak, push)
		for _, r := range v.m.atAisle[a] {
			passes, more := v.rack(r, push)
			leaves, by = leaves+passes, by+more
		}
		comes, more := gap(aisle.Opening, plenum-push)
		slope = 0
		if more > 0 {
			slope = 1 / (1/by + 1/more)
		}
		return leaves - comes, by + more
	}, low, high, v.pushes[a], within)
	supplied, _ = gap(aisle.Opening, plenum-v.pushes[a])
	return supplied, slope
}

// rack returns what passes a rack at a push over it and its door.
func (v *solver) rack(r int, push float64) (passes, slope float64) {
	against := v.against(r, push)
	passes, slope = v.machines(r, push-against)
	if door := v.m.spec.Racks[r].Door; door != nil && !v.in.Doors[r].Open && slope > 0 {
		slope = 1 / (1/slope + door.Drag.slope(passes))
	}
	return passes, slope
}

// machines returns what passes the machines of a rack and beside them.
func (v *solver) machines(r int, push float64) (sum, slope float64) {
	sum, slope = gap(v.leaks[r], push)
	for _, k := range v.groups[r] {
		flow := k.curve.Flow(k.speed, push)
		sum += float64(k.count * flow)
		// The derivative of (1 - Line) u |u| + Line speed u = speed^2 + push / Stops.
		steep := float64(2*float64((1-k.curve.Line)*math.Abs(flow/k.curve.Full))) + float64(k.curve.Line*k.speed)
		slope += float64(k.count * (k.curve.Full / float64(k.curve.Stops*max(steep, 1e-6))))
	}
	return sum, slope
}

// against returns the pressure that the door of a rack sets against its machines.
func (v *solver) against(r int, push float64) float64 {
	door := v.m.spec.Racks[r].Door
	if door == nil || v.in.Doors[r].Open {
		return 0
	}
	helps := door.helps(v.in.Doors[r])
	v.againsts[r] = root.Rising(func(against float64) (value, slope float64) {
		leaves := door.Drag.flow(against + helps)
		comes, by := v.machines(r, push-against)
		return leaves - comes, by + 1/max(door.Drag.slope(leaves), 1e-9)
	}, min(-helps, push), max(-helps, push+v.most), v.againsts[r], within)
	return v.againsts[r]
}

// gap returns the flow through a hole or a crack that passes c m3/s at 1 Pa, and how fast it rises with the push.
func gap(c, push float64) (passes, slope float64) {
	by := math.Sqrt(math.Abs(push))
	return math.Copysign(float64(c*by), push), c / float64(2*max(by, 1e-6))
}
