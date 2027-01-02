// SPDX-License-Identifier: Apache-2.0

package room

import (
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
)

// The zones that are mixed air, by their row in the balance. An aisle a has row aisles + a.
const (
	open = iota
	floor
	ceiling
	aisles
)

// zone returns the zone of an aisle, and the room for Open.
func zone(aisle int) int {
	if aisle == Open {
		return open
	}
	return aisles + aisle
}

// eliminationOrder lists the zones by how many racks join them to others. The open room, which all of them touch, is the last.
func (m *Model) eliminationOrder() []int {
	order := make([]int, 0, aisles+len(m.spec.Aisles))
	for a := range m.spec.Aisles {
		order = append(order, zone(a))
	}
	slices.SortStableFunc(order, func(a, b int) int { return len(m.atAisle[a-aisles]) - len(m.atAisle[b-aisles]) })
	return append(order, floor, ceiling, open)
}

// mix is a temperature as a sum of parts of those of the zones on either side of a rack, and a number.
type mix struct{ cold, hot, plus float64 }

func (a mix) times(x float64) mix {
	return mix{cold: float64(a.cold * x), hot: float64(a.hot * x), plus: float64(a.plus * x)}
}

func (a mix) add(b mix) mix {
	return mix{cold: a.cold + b.cold, hot: a.hot + b.hot, plus: a.plus + b.plus}
}

func (a mix) of(cold, hot float64) float64 { return float64(a.cold*cold) + float64(a.hot*hot) + a.plus }

// balance has one line for each zone: what stays or leaves, times its temperature, is what comes in with the air of others,
// times theirs, and heat. Temperatures are those at the end of the step. So all of them are weighted means of temperatures
// before it and of what cools, and none can fall below the coldest of those, at a step of any length.
type balance struct {
	lines [][]float64 // W/K. Diagonal above 0, and the others 0 or below
	heat  []float64   // W
	units []float64   // W/K of the air that comes from running units, whose temperature is found last
	gains []float64   // m3/s that a zone gets and does not give so far
}

func (b *balance) move(from, to int, passes float64) {
	if passes < 0 {
		from, to, passes = to, from, -passes
	}
	heat := float64(passes * edge.AirPerDegree)
	b.lines[to][to] += heat
	b.lines[to][from] -= heat
	b.gains[to] += passes
	b.gains[from] -= passes
}

// touch joins a structure of some temperature to a zone. It touches nothing else, so it is worked in by hand. It returns by which
// part of the way it goes to the temperature that the zone has at the end.
func (b *balance) touch(zone int, structure Structure, temperature, seconds float64) float64 {
	if structure.Stores == 0 || structure.Passes == 0 {
		return 0
	}
	keeps := structure.Stores / seconds
	joined := 1 / (1/keeps + 1/structure.Passes)
	b.lines[zone][zone] += joined
	b.heat[zone] += float64(joined * temperature)
	return joined / keeps
}

// bring adds air that comes to a zone as a mix, and is taken from none here.
func (b *balance) bring(to, cold, hot int, passes float64, m mix) {
	heat := float64(passes * edge.AirPerDegree)
	b.lines[to][to] += heat
	b.lines[to][cold] -= float64(heat * m.cold)
	b.lines[to][hot] -= float64(heat * m.hot)
	b.heat[to] += float64(heat * m.plus)
	b.gains[to] += passes
}

// alone is how long an open aisle through which nothing blows takes to change its air with the room, s.
const alone = 600

// mingle has an open aisle change air with the room, as much as what passes it falls short of what it changes alone.
func (b *balance) mingle(zone int, volume, keeps float64) {
	heat := float64(volume*edge.AirPerDegree)/alone - (b.lines[zone][zone] - keeps)
	if !(heat > 0) {
		return
	}
	b.lines[zone][zone] += heat
	b.lines[zone][open] -= heat
	b.lines[open][open] += heat
	b.lines[open][zone] -= heat
}

// behind has what the balance needs of a rack: its air, as parts of the two zones beside it.
type behind struct {
	share  float64 // of hot air in what the machines breathe
	air    mix     // behind the machines
	passes bool    // any air does
	door   passage
	intoIt mix // what comes to the door
	out    mix // what comes to the hot side
}

func (m *Model) heat(s State, in Input, f *flows, seconds float64) (State, Output) {
	n := aisles + len(m.spec.Aisles)
	before := append([]float64{s.Room, s.Floor, s.Ceiling}, s.Aisles...)
	stores := m.stores()
	b := balance{lines: make([][]float64, n), heat: make([]float64, n), units: make([]float64, n), gains: make([]float64, n)}
	cells := make([]float64, n*n)
	for i := range n {
		b.lines[i] = cells[i*n : (i+1)*n]
		b.lines[i][i] = stores[i] / seconds
		b.heat[i] = float64(b.lines[i][i] * before[i])
	}
	b.heat[open] += in.Heat
	for _, machine := range in.Machines {
		if machine.In {
			b.heat[open] += machine.Shed
		}
	}

	structure := b.touch(open, m.spec.Structure, s.Structure, seconds)
	supply := b.touch(m.given(), m.spec.Supply, s.Supply, seconds)
	speeds := m.speeds(s, in, seconds)
	cooled, coils := m.units(&b, s, in, f, speeds, seconds)
	for a, aisle := range m.spec.Aisles {
		if slices.Contains(m.shared, a) {
			continue // the hall supplies it
		}
		if aisle.Hot {
			b.move(zone(a), m.drawn(), f.supplied[a])
		} else {
			b.move(m.given(), zone(a), f.supplied[a])
		}
	}
	racks := m.racks(&b, s, in, f, seconds)
	ports := m.ports(&b, in, f)
	// What a zone still gets or lacks passes between it and the room: over an open aisle, through the gaps of a closed one.
	fromRoom := make([]float64, n)
	for i := floor; i < n; i++ {
		if m.pod && (i < aisles || slices.Contains(m.shared, i-aisles)) {
			continue // the plenums are the hall's, and what it shares
		}
		fromRoom[i] = -b.gains[i]
		b.move(open, i, fromRoom[i])
		if i >= aisles && !m.closed(in, i-aisles) {
			b.mingle(i, m.spec.Aisles[i-aisles].Volume, stores[i]/seconds)
		}
	}
	var gives []given
	if m.pod {
		gives = m.fix(&b, before)
	}

	still, follows := b.solve(m.order)
	from := m.drawn()
	at := exchanger.Settle(still[from], follows[from], cooled)
	given := 0.0
	if len(cooled) > 0 {
		given = exchanger.Mean(cooled, at)
	}
	now := still
	for i := range now {
		now[i] += float64(follows[i] * given)
	}

	next := State{Room: now[open], Floor: now[floor], Ceiling: now[ceiling], Aisles: now[aisles:], Doors: slices.Clone(s.Doors),
		Structure: s.Structure + float64(structure*(now[open]-s.Structure)),
		Supply:    s.Supply + float64(supply*(now[m.given()]-s.Supply)),
		Metal:     slices.Clone(s.Metal), Speeds: speeds}
	out := m.output(f)
	for a := range out.Aisles {
		out.Aisles[a].FromRoom = fromRoom[zone(a)]
	}
	running := 0
	for i := range out.Units {
		u := &out.Units[i]
		switch {
		case u.Flow > 0:
			c := cooled[running]
			u.Return, u.Supply = at, c.Out(at)
			metal, heat := coils[running].after(c, at, u.Supply, seconds)
			u.Heat = heat
			if m.spec.Units[i].Stores > 0 {
				next.Metal[i] = metal
			}
			running++
		default: // backwards, as it is
			u.Return, u.Supply = now[from], now[m.given()]
		}
	}
	for r, rack := range racks {
		m.outputRack(r, rack, in, f, now, &next, &out)
	}
	out.ReturnIndex, out.SupplyHeat = m.indices(&out, in, given)
	out.Room = next.Room
	if m.pod {
		breathed := m.breathed(f)
		for i := range gives {
			if gives[i].settle(now); i > 0 {
				gives[i].Breathes = breathed[m.shared[i-1]]
			}
		}
		out.gives = gives
	}
	under := now[floor]
	if m.spec.Floor == nil {
		under = now[open]
	}
	for i, p := range ports {
		var shares []int
		if len(p.Shared) > 0 {
			shares = in.Shares[i]
		}
		out.Took = append(out.Took, p.took(now[open], under, now[aisles:], shares))
	}
	for a, temperature := range next.Aisles {
		out.Aisles[a].Temperature = temperature
	}
	starved := m.starved(&out, in) // first, as it is so at any temperature
	out.OutOfRange = out.bound() || starved
	return next, out
}

// drawn is the zone that units draw from, and given the one that they blow into.
func (m *Model) drawn() int {
	if m.spec.Ceiling != nil {
		return ceiling
	}
	return open
}

func (m *Model) given() int {
	if m.spec.Floor != nil {
		return floor
	}
	return open
}

// stores returns the heat that the air of each zone keeps, J/K. A plenum that is not there has some too, and no air.
func (m *Model) stores() []float64 {
	stores := []float64{float64(m.spec.Volume * edge.AirPerDegree), 1, 1}
	if m.pod { // what comes to the room is the hall's to store
		stores[open] = 0
	}
	if m.spec.Floor != nil {
		stores[floor] = float64(m.spec.Floor.Volume * edge.AirPerDegree)
	}
	if m.spec.Ceiling != nil {
		stores[ceiling] = float64(m.spec.Ceiling.Volume * edge.AirPerDegree)
	}
	for i, a := range m.spec.Aisles {
		if slices.Contains(m.shared, i) {
			stores = append(stores, 0)
			continue
		}
		stores = append(stores, float64(a.Volume*edge.AirPerDegree))
	}
	return stores
}

// units brings in what the units move, and returns those that air passes on its way to the machines, and their coils.
func (m *Model) units(b *balance, s State, in Input, f *flows, speeds []float64, seconds float64) (cooled []exchanger.Cooled,
	coils []handling) {
	from, to := m.drawn(), m.given()
	for i, u := range m.spec.Units {
		passes, its := f.units[i], in.Units[i]
		fan := 0.0
		if its.On {
			speed := its.Speed
			if speeds != nil {
				speed = speeds[i]
			}
			fan = float64(u.Fan * float64(speed*float64(speed*speed)))
		}
		if passes <= 0 {
			b.move(to, from, -passes)
			b.heat[open] += fan
			continue
		}
		air, water := exchanger.Of(passes, edge.AirPerDegree), exchanger.Of(its.Water.Flow, exchanger.Water)
		c := exchanger.Cooled{Heat: air.Heat, Warmer: fan / air.Heat, Set: its.Set}
		var h handling
		if u.Stores > 0 {
			metal := core{u.Coil, u.Stores}
			h = handling{full: metal.pass(passes, passes, its.Water, s.Metal[i], seconds),
				shut: metal.pass(passes, passes, exchanger.Fluid{}, s.Metal[i], seconds), metal: s.Metal[i], stores: u.Stores}
			c.Full, c.Shut = h.full.line(), h.shut.line()
		} else {
			c.Full = exchanger.Line{Part: u.Coil.Passes(air, water) / air.Heat, To: its.Water.Temperature}
		}
		cooled, coils = append(cooled, c), append(coils, h)
		b.lines[to][to] += air.Heat
		b.units[to] += air.Heat
		b.gains[to] += passes
		b.gains[from] -= passes
	}
	return cooled, coils
}

// racks brings in what passes the racks.
func (m *Model) racks(b *balance, s State, in Input, f *flows, seconds float64) []behind {
	shares := m.hotShares(in, f)
	all := make([]behind, len(m.spec.Racks))
	for r, spec := range m.spec.Racks {
		air := &all[r]
		air.share = shares[r]
		cold, hot := zone(spec.Cold), zone(spec.Hot)
		inlet := mix{cold: 1 - air.share, hot: air.share}
		total := f.racks[r].total

		if spec.Door != nil {
			air.door = spec.Door.pass(in.Doors[r], s.Doors[r], math.Abs(total), seconds)
		}
		throughDoor := func(m mix) mix {
			if spec.Door == nil {
				return m
			}
			m = m.times(air.door.keeps)
			m.plus += air.door.adds
			return m
		}

		// First the air that comes to the space behind the machines, which is mixed and too small to store heat.
		comes, sum := 0.0, mix{}
		take := func(passes float64, m mix) { comes, sum = comes+passes, sum.add(m.times(passes)) }
		heat, full := 0.0, 0.0
		for _, i := range m.inRack[r] {
			if passes := f.machines[i]; passes > 0 {
				take(passes, inlet)
				b.gains[cold] -= float64(passes * inlet.cold)
				b.gains[hot] -= float64(passes * inlet.hot)
			}
			if its := in.Machines[i]; its.In {
				full += m.spec.Machines[i].Face.Intake.Full
				if f.machines[i] >= 0 {
					heat += its.Exhaust
				} else {
					heat += its.Exhaust - m.backwards(i, in, f)
				}
			}
		}
		if leak := f.racks[r].leak; leak > 0 {
			take(leak, mix{cold: 1})
			b.gains[cold] -= leak
		}
		if total < 0 {
			air.intoIt = mix{hot: 1}
			take(-total, throughDoor(air.intoIt))
			b.gains[hot] += total
		}
		fans := 0.0
		if spec.Door != nil {
			fans = spec.Door.watts(in.Doors[r])
		}
		if comes == 0 {
			b.heat[hot] += heat + fans // nothing carries it but the air at the back
			air.air, air.intoIt, air.out = mix{hot: 1}, mix{hot: 1}, mix{hot: 1}
			continue
		}
		air.passes = true
		with := carried(heat, comes, full)
		if with != heat {
			b.heat[hot] += heat - with
		}
		air.air = sum.times(1 / comes)
		air.air.plus += with / float64(comes*edge.AirPerDegree)

		// And then where it goes.
		for _, i := range m.inRack[r] {
			if passes := -f.machines[i]; passes > 0 {
				b.bring(cold, cold, hot, passes, air.air)
				if in.Machines[i].In {
					b.heat[cold] += m.backwards(i, in, f)
				}
			}
		}
		if leak := -f.racks[r].leak; leak > 0 {
			b.bring(cold, cold, hot, leak, air.air)
		}
		air.out = air.air
		if total > 0 {
			air.intoIt = air.air
			air.out = throughDoor(air.air)
			b.bring(hot, cold, hot, total, air.out)
		}
		b.heat[hot] += fans
	}
	return all
}

// carried returns what air takes along of some heat, W. The heat is of air that passed before, and the flow of now may be next
// to none, where a search leaves its sign and its size to chance. So with the flow it fades out to nothing, without a jump.
func carried(heat, passes, full float64) float64 {
	part := passes / float64(edge.Still*full)
	if !(part < 1) {
		return heat
	}
	return float64(heat * float64(part*part))
}

// backwards returns the part of its exhaust that a machine through which air is pushed back gives to its cold side, W.
func (m *Model) backwards(i int, in Input, f *flows) float64 {
	return carried(in.Machines[i].Exhaust, -f.machines[i], m.spec.Machines[i].Face.Intake.Full)
}

// hotShares returns for each rack the part of what its machines breathe that is from its hot aisle.
func (m *Model) hotShares(in Input, f *flows) []float64 {
	takes := m.breathed(f)
	for i, p := range in.Ports {
		for n, b := range p.Shared {
			takes[in.Shares[i][n]] += b.Breathes
		}
	}
	shares := make([]float64, len(m.spec.Racks))
	for r, rack := range m.spec.Racks {
		if m.closed(in, rack.Cold) || m.closed(in, rack.Hot) {
			continue
		}
		shares[r] = rack.HotShare
		if rack.ByMix && rack.Cold != Open && rack.HotShare > 0 && takes[rack.Cold] > 0 {
			enough := max(f.supplied[rack.Cold], 0) / takes[rack.Cold]
			if n := slices.Index(m.shared, rack.Cold); n >= 0 {
				enough = in.shared[n].Enough
			}
			shares[r] = rack.HotShare / (rack.HotShare + float64((1-rack.HotShare)*enough))
		}
	}
	return shares
}

// breathed returns for each aisle what machines take in at its side.
func (m *Model) breathed(f *flows) []float64 {
	takes := make([]float64, len(m.spec.Aisles))
	for i, machine := range m.spec.Machines {
		if a := m.spec.Racks[machine.Rack].Cold; a != Open {
			takes[a] += max(f.machines[i], 0)
		}
	}
	return takes
}

// Share says what an aisle is like for a pod that shares it, by what the hall told its machines last.
func (m *Model) Share(in Input, s State, out Output, a int) Shared {
	breathed := 0.0
	for i, machine := range m.spec.Machines {
		if m.spec.Racks[machine.Rack].Cold == a {
			breathed += max(out.Machines[i].Intake, 0)
		}
	}
	for i, p := range in.Ports {
		for n, b := range p.Shared {
			if in.Shares[i][n] == a {
				breathed += b.Breathes
			}
		}
	}
	share := Shared{Temperature: s.Aisles[a]}
	if breathed > 0 {
		share.Enough = max(out.Aisles[a].Supplied, 0) / breathed
	}
	return share
}

// solve returns the temperatures of the zones as still + follows t, where t is that of the air that running units give. The lines
// need no exchange for it, as none has more beside its diagonal than in it.
func (b *balance) solve(order []int) (still, follows []float64) {
	for k, p := range order {
		line := b.lines[p]
		for _, i := range order[k+1:] {
			if b.lines[i][p] == 0 {
				continue
			}
			times := b.lines[i][p] / line[p]
			for _, j := range order[k+1:] {
				if line[j] != 0 {
					b.lines[i][j] -= float64(times * line[j])
				}
			}
			b.heat[i] -= float64(times * b.heat[p])
			b.units[i] -= float64(times * b.units[p])
		}
	}
	for k := len(order) - 1; k >= 0; k-- {
		p := order[k]
		for _, j := range order[k+1:] {
			b.heat[p] -= float64(b.lines[p][j] * b.heat[j])
			b.units[p] -= float64(b.lines[p][j] * b.units[j])
		}
		b.heat[p] /= b.lines[p][p]
		b.units[p] /= b.lines[p][p]
	}
	return b.heat, b.units
}
