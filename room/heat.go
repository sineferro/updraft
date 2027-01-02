// SPDX-License-Identifier: Apache-2.0

package room

import (
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
)

// open is the zone of the bottom layer of the open room. The zones that are mixed air, by their row in the balance, are the
// layers of the room, then the floor, the ceiling, and the layers of each aisle.
const open = 0

// zone returns the zone of a layer of an aisle, or of the room for Open.
func (m *Model) zone(aisle, layer int) int {
	if aisle == Open {
		return layer
	}
	return m.ceiling + 1 + aisle*m.layers + layer
}

// zones returns those of all layers beside a rack.
func (m *Model) zones(aisle int) (zones [MostLayers]int) {
	for l := range m.layers {
		zones[l] = m.zone(aisle, l)
	}
	return zones
}

// eliminationOrder lists the zones by how many racks join them to others. The open room, which all of them touch, comes last.
func (m *Model) eliminationOrder() []int {
	byRacks := make([]int, len(m.spec.Aisles))
	for a := range byRacks {
		byRacks[a] = a
	}
	slices.SortStableFunc(byRacks, func(a, b int) int { return len(m.atAisle[a]) - len(m.atAisle[b]) })
	order := make([]int, 0, m.ceiling+1+len(m.spec.Aisles)*m.layers)
	for _, a := range byRacks {
		for l := range m.layers {
			order = append(order, m.zone(a, l))
		}
	}
	order = append(order, m.floor, m.ceiling)
	for l := range m.layers {
		order = append(order, m.zone(Open, l))
	}
	return order
}

// mix is a temperature as a sum of parts of those of the layers on either side of a rack, and a number. Its methods go over the
// layers that there are, and are given their number, as most of a step of a large hall without layers is spent here.
type mix struct {
	cold, hot [MostLayers]float64
	plus      float64
}

func (a *mix) scale(x float64, n int) {
	for l := range n {
		a.cold[l], a.hot[l] = float64(a.cold[l]*x), float64(a.hot[l]*x)
	}
	a.plus = float64(a.plus * x)
}

// add adds x of another mix.
func (a *mix) add(b *mix, x float64, n int) {
	for l := range n {
		a.cold[l] += float64(b.cold[l] * x)
		a.hot[l] += float64(b.hot[l] * x)
	}
	a.plus += float64(b.plus * x)
}

func (a *mix) of(cold, hot []float64) float64 {
	sum := 0.0
	for l, t := range cold {
		sum += float64(a.cold[l] * t)
	}
	for l, t := range hot {
		sum += float64(a.hot[l] * t)
	}
	return sum + a.plus
}

// balance has one line for each zone: what stays or leaves, times its temperature, is what comes in with the air of others,
// times theirs, and heat. Temperatures are those at the end of the step. So all of them are weighted means of temperatures
// before it and of what cools, and none can fall below the coldest of those, at a step of any length.
type balance struct {
	lines [][]float64 // W/K. Diagonal above 0, and the others 0 or below
	heat  []float64   // W
	units []float64   // W/K of the air that comes from running units, whose temperature is found last
	gains []float64   // m3/s that a zone gets and does not give so far
	still []float64   // W/K that still air of a zone changes with others, which is on its diagonal too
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
func (b *balance) bring(to int, cold, hot []int, passes float64, m *mix) {
	heat := float64(passes * edge.AirPerDegree)
	b.lines[to][to] += heat
	for l, zone := range cold {
		b.lines[to][zone] -= float64(heat * m.cold[l])
	}
	for l, zone := range hot {
		b.lines[to][zone] -= float64(heat * m.hot[l])
	}
	b.heat[to] += float64(heat * m.plus)
	b.gains[to] += passes
}

// alone is how long a layer through which nothing passes takes to change its air with the next one, s.
const alone = 600

// mingle has two zones change air, as much heat of it in each degree as is given, and none if that is below 0.
func (b *balance) mingle(zone, other int, heat float64) {
	if !(heat > 0) {
		return
	}
	b.still[zone] += heat
	b.still[other] += heat
	b.lines[zone][zone] += heat
	b.lines[zone][other] -= heat
	b.lines[other][other] += heat
	b.lines[other][zone] -= heat
}

// aisle settles what the layers of an aisle still get or lack. Air passes between it and the room: over the top of an open one,
// but along the floor into a cold one that has no tiles, and through the gaps of a closed one at any height, each from or to the
// layer of the room at the same height. What a layer then has too much goes up. It returns both flows by layer.
func (m *Model) aisle(b *balance, in Input, a int, stores []float64, seconds float64) (fromRoom, up [MostLayers]float64) {
	aisle, n := m.spec.Aisles[a], m.layers
	first, top := m.zone(a, 0), m.zone(a, n-1)
	total := 0.0
	for z := first; z <= top; z++ {
		total -= b.gains[z]
	}
	closed, tiles := m.closed(in, a), aisle.Opening > 0 && m.spec.Floor != nil
	for l := range n {
		switch {
		case closed:
			fromRoom[l] = total / float64(n)
		case !aisle.Hot && !tiles:
			fromRoom[l] = -b.gains[first+l]
		case l == n-1:
			fromRoom[l] = total
		}
		b.move(m.zone(Open, l), first+l, fromRoom[l])
	}
	for l := range n - 1 {
		up[l] = b.gains[first+l]
		b.move(first+l, first+l+1, up[l])
	}
	// Still air: what passes a layer counts toward what it changes alone.
	changes := float64(aisle.Volume/float64(n)*edge.AirPerDegree) / alone
	var passed [MostLayers]float64
	for l := range n {
		passed[l] = b.lines[first+l][first+l] - stores[first+l]/seconds
	}
	for l := range n - 1 {
		b.mingle(first+l, first+l+1, changes-min(passed[l], passed[l+1]))
	}
	if !closed {
		b.mingle(top, m.zone(Open, n-1), changes-passed[n-1])
	}
	return fromRoom, up
}

// room passes up what a layer of the open room has too much, and has still layers change air. arrived is the diagonal of each
// line before any air came.
func (m *Model) room(b *balance, arrived []float64) (up [MostLayers]float64) {
	n := m.layers
	for l := range n - 1 {
		up[l] = b.gains[l]
		b.move(l, l+1, up[l])
	}
	var passed [MostLayers]float64
	for l := range n {
		passed[l] = b.lines[l][l] - arrived[l] - b.still[l]
	}
	changes := float64(m.spec.Volume/float64(n)*edge.AirPerDegree) / alone
	for l := range n - 1 {
		b.mingle(l, l+1, changes-min(passed[l], passed[l+1]))
	}
	return up
}

// behind has what the balance needs of a rack: its air, as parts of the zones beside it.
type behind struct {
	share  float64             // of hot air in what the machines breathe
	hot    [MostLayers]float64 // the same of what they take in each layer
	air    mix                 // behind the machines
	passes bool                // any air does
	door   passage
	intoIt mix // what comes to the door
	out    mix // what comes to the hot side
}

func (m *Model) heat(s State, in Input, f *flows, seconds float64) (State, Output) {
	layers, first := m.layers, m.ceiling+1
	even := 1 / float64(layers)
	n := first + len(m.spec.Aisles)*layers
	before := make([]float64, 0, n)
	before = append(append(before, s.Room), s.Above[:layers-1]...)
	before = append(append(before, s.Floor, s.Ceiling), s.Aisles...)
	stores := m.stores()
	b := balance{lines: make([][]float64, n), heat: make([]float64, n), units: make([]float64, n), gains: make([]float64, n),
		still: make([]float64, n)}
	cells := make([]float64, n*n)
	for i := range n {
		b.lines[i] = cells[i*n : (i+1)*n]
		b.lines[i][i] = stores[i] / seconds
		b.heat[i] = float64(b.lines[i][i] * before[i])
	}
	for l := range layers {
		b.heat[l] += float64(in.Heat * even)
	}
	for i, machine := range in.Machines {
		if machine.In {
			for l, part := range m.parts[i] {
				b.heat[l] += float64(machine.Shed * part)
			}
		}
	}

	var structures, joins [MostLayers]float64
	structures[0] = s.Structure
	copy(structures[1:layers], s.StructureAbove)
	of := Structure{m.spec.Structure.Stores / float64(layers), m.spec.Structure.Passes / float64(layers)}
	for l := range layers {
		joins[l] = b.touch(l, of, structures[l], seconds)
	}
	supply := b.touch(m.given(), m.spec.Supply, s.Supply, seconds)
	var arrived [MostLayers]float64
	for l := range layers {
		arrived[l] = b.lines[l][l]
	}
	speeds := m.speeds(s, in, seconds)
	cooled, coils, draws := m.units(&b, s, in, f, speeds, seconds)
	for a, aisle := range m.spec.Aisles {
		if slices.Contains(m.shared, a) {
			continue // the hall supplies it
		}
		if aisle.Hot {
			b.move(m.zone(a, m.layers-1), m.drawn(), f.supplied[a])
		} else {
			b.move(m.given(), m.zone(a, 0), f.supplied[a])
		}
	}
	toRacks := slices.Clone(b.gains)
	racks := m.racks(&b, s, in, f, seconds)
	for z := range toRacks {
		toRacks[z] -= b.gains[z]
	}
	ports := m.ports(&b, in, f)
	// What a zone still gets or lacks passes between it and the room.
	if !m.pod { // the plenums of a pod are the hall's
		b.move(open, m.floor, -b.gains[m.floor])                       // it leaks near the ground
		b.move(m.zone(Open, layers-1), m.ceiling, -b.gains[m.ceiling]) // and this one at the top
	}
	fromRoom, up := make([][MostLayers]float64, len(m.spec.Aisles)), make([][MostLayers]float64, len(m.spec.Aisles))
	for a := range m.spec.Aisles {
		if !slices.Contains(m.shared, a) {
			fromRoom[a], up[a] = m.aisle(&b, in, a, stores, seconds)
		}
	}
	up0 := m.room(&b, arrived[:])
	var gives []given
	if m.pod {
		gives = m.fix(&b, before)
	}

	still, follows := b.solve(m.order)
	// returns is the temperature that each running unit draws, and given the mean of what they all give.
	returns, given := settle(cooled, draws, still, follows)
	now := still
	for i := range now {
		now[i] += float64(follows[i] * given)
	}

	next := State{Room: now[open], Floor: now[m.floor], Ceiling: now[m.ceiling], Aisles: now[first:],
		Doors:     slices.Clone(s.Doors),
		Structure: s.Structure + float64(joins[0]*(now[open]-s.Structure)),
		Supply:    s.Supply + float64(supply*(now[m.given()]-s.Supply)),
		Metal:     slices.Clone(s.Metal), Speeds: speeds}
	if layers > 1 {
		next.Above = slices.Clone(now[1:layers])
		for l := 1; l < layers; l++ {
			next.StructureAbove = append(next.StructureAbove, structures[l]+float64(joins[l]*(now[l]-structures[l])))
		}
	}
	out := m.output(f)
	for a := range out.Aisles {
		for l := range m.layers {
			out.Aisles[a].FromRoom += fromRoom[a][l]
		}
	}
	running := 0
	for i := range out.Units {
		u := &out.Units[i]
		from, to := m.draws(i), m.blows(i)
		switch {
		case u.Flow > 0:
			c, at := cooled[running], returns[running]
			u.Return, u.Supply = at, c.Out(at)
			metal, heat := coils[running].after(c, at, u.Supply, seconds)
			u.Heat = heat
			if m.spec.Units[i].Stores > 0 {
				next.Metal[i] = metal
			}
			running++
		default: // backwards, as it is
			u.Return, u.Supply = now[from], now[to]
		}
	}
	for r, rack := range racks {
		m.outputRack(r, rack, in, f, now, &next, &out)
	}
	out.ReturnIndex, out.SupplyHeat = m.indices(&out, in, given)
	sum := 0.0
	for _, t := range now[:layers] {
		sum += t
	}
	out.Room = sum / float64(layers)
	if layers > 1 {
		for l, t := range now[:layers] {
			out.Layers = append(out.Layers, LayerOutput{Temperature: t, ToRacks: toRacks[l], Up: up0[l]})
		}
	}
	if m.pod {
		breathed := m.breathed(f)
		for i := range gives {
			if gives[i].settle(now); i > 0 {
				gives[i].Breathes = breathed[m.shared[i-1]]
			}
		}
		out.gives = gives
	}
	under := now[m.floor]
	if m.spec.Floor == nil {
		under = now[open]
	}
	for i, p := range ports {
		var shares []int
		if len(p.Shared) > 0 {
			shares = in.Shares[i]
		}
		out.Took = append(out.Took, p.took(now[open], under, now[first:], shares))
	}
	for a := range out.Aisles {
		layers := next.Aisles[a*m.layers : (a+1)*m.layers]
		sum := 0.0
		for _, t := range layers {
			sum += t
		}
		out.Aisles[a].Temperature = sum / float64(m.layers)
		if m.layers == 1 {
			continue
		}
		for l, t := range layers {
			out.Aisles[a].Layers = append(out.Aisles[a].Layers, LayerOutput{Temperature: t, FromRoom: fromRoom[a][l],
				ToRacks: toRacks[m.zone(a, l)], Up: up[a][l]})
		}
	}
	starved := m.starved(&out, in) // first, as it is so at any temperature
	out.OutOfRange = out.bound() || starved
	return next, out
}

// drawn is the zone that a hot aisle gives its air to, and given the one that a cold one has it from: a plenum, or else the room
// at the top and at the bottom.
func (m *Model) drawn() int {
	if m.spec.Ceiling != nil {
		return m.ceiling
	}
	return m.zone(Open, m.layers-1)
}

func (m *Model) given() int {
	if m.spec.Floor != nil {
		return m.floor
	}
	return open
}

// draws is the zone that a unit draws from, and blows the one that it blows into.
func (m *Model) draws(unit int) int {
	if m.spec.Ceiling != nil {
		return m.ceiling
	}
	return m.zone(Open, m.spec.Units[unit].Draws)
}

func (m *Model) blows(unit int) int {
	if m.spec.Floor != nil {
		return m.floor
	}
	return m.zone(Open, m.spec.Units[unit].Blows)
}

// settle returns the temperature of the zone that each running unit draws from, and the mean of what they all give.
func settle(cooled []exchanger.Cooled, draws []int, still, follows []float64) (returns []float64, given float64) {
	if len(cooled) == 0 {
		return nil, 0
	}
	returns = make([]float64, len(cooled))
	if from := draws[0]; !slices.ContainsFunc(draws, func(z int) bool { return z != from }) {
		at := exchanger.Settle(still[from], follows[from], cooled)
		for i := range returns {
			returns[i] = at
		}
		return returns, exchanger.Mean(cooled, at)
	}
	for i, z := range draws {
		cooled[i].Still, cooled[i].Follows = still[z], follows[z]
	}
	given = exchanger.SettleApart(cooled)
	for i, c := range cooled {
		returns[i] = c.Still + float64(c.Follows*given)
	}
	return returns, given
}

// stores returns the heat that the air of each zone keeps, J/K. A plenum that is not there has some too, and no air.
func (m *Model) stores() []float64 {
	room := float64(m.spec.Volume*edge.AirPerDegree) / float64(m.layers)
	if m.pod { // what comes to the room is the hall's to store
		room = 0
	}
	stores := append(slices.Repeat([]float64{room}, m.layers), 1, 1)
	if m.spec.Floor != nil {
		stores[m.floor] = float64(m.spec.Floor.Volume * edge.AirPerDegree)
	}
	if m.spec.Ceiling != nil {
		stores[m.ceiling] = float64(m.spec.Ceiling.Volume * edge.AirPerDegree)
	}
	for i, a := range m.spec.Aisles {
		of := float64(a.Volume*edge.AirPerDegree) / float64(m.layers)
		if slices.Contains(m.shared, i) {
			of = 0
		}
		stores = append(stores, slices.Repeat([]float64{of}, m.layers)...)
	}
	return stores
}

// units brings in what the units move, and returns those that air passes on its way to the machines, their coils, and the
// zones that they draw from.
func (m *Model) units(b *balance, s State, in Input, f *flows, speeds []float64, seconds float64) (cooled []exchanger.Cooled,
	coils []handling, draws []int) {
	for i, u := range m.spec.Units {
		from, to := m.draws(i), m.blows(i)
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
			if m.spec.Ceiling == nil {
				b.heat[from] += fan
			} else {
				for l := range m.layers {
					b.heat[l] += float64(fan * (1 / float64(m.layers)))
				}
			}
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
		cooled, coils, draws = append(cooled, c), append(coils, h), append(draws, from)
		b.lines[to][to] += air.Heat
		b.units[to] += air.Heat
		b.gains[to] += passes
		b.gains[from] -= passes
	}
	return cooled, coils, draws
}

// racks brings in what passes the racks.
func (m *Model) racks(b *balance, s State, in Input, f *flows, seconds float64) []behind {
	shares := m.hotShares(in, f)
	all := make([]behind, len(m.spec.Racks))
	n := m.layers
	even := 1 / float64(n)
	for r, spec := range m.spec.Racks {
		air := &all[r]
		air.share = shares[r]
		air.hot = m.fromTheTop(r, air.share, f)
		coldZones, hotZones := m.zones(spec.Cold), m.zones(spec.Hot)
		cold, hot := coldZones[:n], hotZones[:n]
		total := f.racks[r].total
		// through is the part of what passes the back of the rack that is in each layer, and stands that of what stays there.
		through, stands := m.heights(r, in, f)

		if spec.Door != nil {
			air.door = spec.Door.pass(in.Doors[r], s.Doors[r], math.Abs(total), seconds)
		}
		throughDoor := func(m mix) mix {
			if spec.Door == nil {
				return m
			}
			m.scale(air.door.keeps, n)
			m.plus += air.door.adds
			return m
		}
		warm := func(watts float64) {
			for l, zone := range hot {
				b.heat[zone] += float64(watts * stands[l])
			}
		}

		// First the air that comes to the space behind the machines, which is mixed and too small to store heat.
		comes, sum := 0.0, mix{}
		take := func(passes float64, m *mix) {
			comes += passes
			sum.add(m, passes, n)
		}
		heat, full := 0.0, 0.0
		for _, i := range m.inRack[r] {
			if passes := f.machines[i]; passes > 0 {
				inlet := mix{}
				for l, part := range m.parts[i] {
					inlet.cold[l] = float64(part * (1 - air.hot[l]))
					inlet.hot[n-1] += float64(part * air.hot[l])
				}
				take(passes, &inlet)
				for l := range n {
					b.gains[cold[l]] -= float64(passes * inlet.cold[l])
					b.gains[hot[l]] -= float64(passes * inlet.hot[l])
				}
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
			beside := mix{}
			for l := range n {
				beside.cold[l] = even
				b.gains[cold[l]] -= float64(leak * even)
			}
			take(leak, &beside)
		}
		if total < 0 {
			air.intoIt = mix{hot: through}
			behindDoor := throughDoor(air.intoIt)
			take(-total, &behindDoor)
			for l, zone := range hot {
				b.gains[zone] += float64(total * through[l])
			}
		}
		fans := 0.0
		if spec.Door != nil {
			fans = spec.Door.watts(in.Doors[r])
		}
		if comes == 0 {
			warm(heat + fans) // nothing carries it but the air at the back
			still := mix{hot: stands}
			air.air, air.intoIt, air.out = still, still, still
			continue
		}
		air.passes = true
		with := carried(heat, comes, full)
		if with != heat {
			warm(heat - with)
		}
		air.air = sum
		air.air.scale(1/comes, n)
		air.air.plus += with / float64(comes*edge.AirPerDegree)

		// And then where it goes.
		for _, i := range m.inRack[r] {
			if passes := -f.machines[i]; passes > 0 {
				for l, part := range m.parts[i] {
					b.bring(cold[l], cold, hot, float64(passes*part), &air.air)
					if in.Machines[i].In {
						b.heat[cold[l]] += float64(m.backwards(i, in, f) * part)
					}
				}
			}
		}
		if leak := -f.racks[r].leak; leak > 0 {
			for _, zone := range cold {
				b.bring(zone, cold, hot, float64(leak*even), &air.air)
			}
		}
		air.out = air.air
		if total > 0 {
			air.intoIt = air.air
			air.out = throughDoor(air.air)
			for l, zone := range hot {
				b.bring(zone, cold, hot, float64(total*through[l]), &air.out)
			}
		}
		warm(fans)
	}
	return all
}

// fromTheTop returns the part of what machines take in each layer of a rack that is from its hot side. In all it is the share of
// the rack, and it falls on the highest layers first.
func (m *Model) fromTheTop(r int, share float64, f *flows) (hot [MostLayers]float64) {
	if m.layers == 1 {
		hot[0] = share
		return hot
	}
	var takes [MostLayers]float64
	left := 0.0
	for _, i := range m.inRack[r] {
		for l, part := range m.parts[i] {
			passes := float64(max(f.machines[i], 0) * part)
			takes[l] += passes
			left += passes
		}
	}
	left = float64(left * share)
	for l := m.layers - 1; l >= 0 && left > 0; l-- {
		hot[l] = 1
		if takes[l] > left {
			hot[l] = left / takes[l]
		}
		left -= takes[l]
	}
	return hot
}

// heights returns by layer the part of what passes the back of a rack, which is what each layer takes in or gives less what goes
// back, and the part of its machines, for the heat that no air carries.
func (m *Model) heights(r int, in Input, f *flows) (through, stands [MostLayers]float64) {
	n := m.layers
	if n == 1 {
		through[0], stands[0] = 1, 1
		return through, stands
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
	way, sum := math.Copysign(1, f.racks[r].total), 0.0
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
	return through, stands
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
	share := Shared{Temperature: s.Aisles[a*m.layers]}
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
