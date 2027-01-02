// SPDX-License-Identifier: Apache-2.0

package room

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/internal/num/numtest"
)

const (
	litre = 1.0 / 60000 // l/min in m3/s
	// sealed and delivered are the leaks of a rack, m3/s at 1 Pa: docs/math/room.md [1].
	sealed, delivered = 0.0047, 0.043
	// need is the air of a rack of 12 kW that warms by 12.5 K, m3/s.
	need = 12000 / 12.5 / edge.AirPerDegree
)

func near(t testing.TB, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

func model(t testing.TB, spec Spec) *Model {
	t.Helper()
	m, err := New(spec)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// face is that of a device of which one passage is known.
func face(full, stops float64) edge.Face {
	p := edge.Passage{Full: full, Stops: stops, Line: 0.6}
	return edge.Face{Intake: p, Total: p}
}

// coil holds any set point.
var coil = exchanger.Exchanger{UA: 1e6, HotFlow: 1, ColdFlow: 1}

// passive is the door of docs/math/room.md [14], and active the same with fans that make up for its drop at the flow of a rack.
var passive = Door{
	Coil: exchanger.Exchanger{UA: 1925, HotFlow: 4000.0 / 3600, ColdFlow: 40 * litre, HotPower: 0.45, ColdPower: 0.8,
		ColdPart: 0.22},
	Stores: 50e3, Drag: Drag{Line: 2.539, Square: 6.766},
}

func active() *Door {
	d := passive
	d.Fans = DoorFans{Push: 2.539*need + 6.766*need*need, Watts: 300}
	return &d
}

// The three ways of an aisle.
const (
	openRow = iota
	coldContained
	hotContained
)

// row is a hall with one row of twenty racks of 12 kW between a cold and a hot aisle. One unit gives a part of what they need, at
// 22 C, through the floor, or into the room if the hot aisle is contained: that then has the only way back.
func row(aisle int, leak, supply float64, door *Door) (Spec, Input) {
	const racks = 20
	spec := Spec{
		Volume: 1000, Structure: Structure{Stores: 15e6, Passes: 10e3}, UnitsPush: 500,
		Units: []Unit{{Flow: racks * need, Coil: coil}},
		Aisles: []Aisle{{Volume: 60, Contained: aisle == coldContained, Opening: 10},
			{Hot: true, Volume: 60, Contained: aisle == hotContained, Opening: 10}},
	}
	if aisle == hotContained {
		spec.Ceiling = &Plenum{Volume: 100}
	} else {
		spec.Floor = &Plenum{Volume: 100}
	}
	in := Input{Units: []UnitInput{{On: true, Speed: supply, Set: 22, Water: exchanger.Fluid{Temperature: 7, Flow: 1}}},
		Opened: make([]bool, 2)}
	for i := range racks {
		spec.Racks = append(spec.Racks, Rack{Cold: 0, Hot: 1, Leak: leak, Door: door})
		spec.Machines = append(spec.Machines, Machine{Rack: i, Face: face(need, 95)})
		in.Machines = append(in.Machines, MachineInput{In: true, Speed: 1, Exhaust: 12000})
		in.Doors = append(in.Doors, DoorInput{Speed: 1, Water: exchanger.Fluid{Temperature: 18, Flow: 40 * litre}})
	}
	return spec, in
}

func rest(t testing.TB, spec Spec, in Input) (State, Output) {
	t.Helper()
	m := model(t, spec)
	s, out, rests := m.Rest(m.Start(22), in)
	if !rests {
		t.Fatal("it does not come to rest")
	}
	return s, out
}

// Two machines of 1 m3/s and 12.06 kW each breathe 20 C and give 30 C. With no pressure anywhere all is told by hand.
func TestAnOpenRowByHand(t *testing.T) {
	spec := Spec{
		Volume: 1000, Units: []Unit{{Flow: 4, Coil: coil, Fan: 4824}}, UnitsPush: 500, Floor: &Plenum{Volume: 10},
		Aisles:   []Aisle{{Volume: 10, Opening: 10}, {Hot: true, Volume: 10}},
		Racks:    []Rack{{Cold: 0, Hot: 1}, {Cold: 0, Hot: 1}},
		Machines: []Machine{{Rack: 0, Face: face(1, 100)}, {Rack: 1, Face: face(1, 100)}},
	}
	in := Input{Units: []UnitInput{{On: true, Speed: 1, Set: 20, Water: exchanger.Fluid{Temperature: 7, Flow: 1}}},
		Opened: make([]bool, 2), Machines: []MachineInput{{In: true, Speed: 1, Exhaust: 12060}, {In: true, Speed: 1,
			Exhaust: 12060}},
		Doors: make([]DoorInput, 2)}
	s, out := rest(t, spec, in)
	near(t, "the inlet", out.Machines[0].Inlet, 20, 1e-6)
	near(t, "the outlet", out.Racks[0].Out, 30, 1e-6)
	near(t, "the flow", out.Racks[0].Flow, 1, 1e-9)
	near(t, "what passes the machines by", out.Aisles[0].FromRoom, -2, 1e-9)
	near(t, "the room, half and half", s.Room, 25, 1e-6)
	near(t, "the heat of the unit with that of its fan", out.Units[0].Heat, 2*12060+4824, 1e-3)
	near(t, "machines by units", out.ReturnIndex, 0.5, 1e-9)
	near(t, "the rise before the machines", out.SupplyHeat, 0, 1e-9)

	// Half of what they need: they breathe half of the room, at 40 C, so 30 C, and give 40.
	in.Units[0].Speed = 0.25
	s, out = rest(t, spec, in)
	near(t, "the room", s.Room, 40, 1e-5)
	near(t, "the inlet with half of the supply", out.Machines[0].Inlet, 30, 1e-5)
	near(t, "machines by units", out.ReturnIndex, 2, 1e-9)
	near(t, "the rise before the machines", out.SupplyHeat, 0.5, 1e-6)

	// A share of 0.4 from the hot aisle: T = 0.4 (T + 10) + 0.6 x 20, so 26.67.
	in.Units[0].Speed = 1
	spec.Racks[0].HotShare, spec.Racks[1].HotShare = 0.4, 0.4
	_, out = rest(t, spec, in)
	near(t, "the inlet with a share of hot air", out.Machines[0].Inlet, 20+0.4*10/0.6, 1e-6)
	near(t, "the rise before the machines", out.SupplyHeat, 0.4, 1e-6)

	// By the mix it has 0.4 / (0.4 + 0.6 x 2) = 0.25 with twice the need.
	spec.Racks[0].ByMix, spec.Racks[1].ByMix = true, true
	_, out = rest(t, spec, in)
	near(t, "the same by the mix", out.Machines[0].Inlet, 20+0.25*10/0.75, 1e-6)
}

// Air of 30 C goes from a room that never changes through a unit without water to a floor of 20 C, by hand: floor and flow are
// two conductances in series before what the floor stores.
func TestWhatTheSupplyPassesStoresHeat(t *testing.T) {
	const flow, passes, stores = 2.0, 3e3, 5e6
	m := model(t, Spec{Volume: 1e12, Floor: &Plenum{Volume: 1e-3, Leak: 10}, UnitsPush: 500,
		Units: []Unit{{Flow: flow, Coil: coil}}, Supply: Structure{Stores: stores, Passes: passes}})
	begin := m.Start(30)
	begin.Supply = 20
	after := func(on bool, seconds int) (s State) {
		s = begin
		for range seconds {
			s, _ = m.Step(s, Input{Units: []UnitInput{{On: on, Speed: 1}}}, 1)
		}
		return s
	}
	carries := flow * edge.AirPerDegree
	both := carries * passes / (carries + passes)
	s := after(true, 1800)
	want := 30 - 10*math.Exp(-1800*both/stores)
	near(t, "what is under the floor", s.Supply, want, 0.01)
	near(t, "the air there", s.Floor, (carries*30+passes*want)/(carries+passes), 0.01)
	near(t, "what is under the floor if no air comes", after(false, 1800).Supply, 20, 0.01)
}

// The room, and a door that holds more than its rack gives.
func TestADoorMayTakeMoreThanItsRackGives(t *testing.T) {
	door := passive
	spec, in := row(openRow, 0, 1, &door)
	for i := range in.Doors {
		in.Doors[i].Water = exchanger.Fluid{Temperature: 10, Flow: 80 * litre}
	}
	m := model(t, spec)
	_, out := m.Step(m.Start(22), in, 60)
	if !(out.Racks[0].Heat > 12000 && out.Racks[0].Out < out.Machines[0].Inlet) {
		t.Errorf("%+v", out.Racks[0])
	}
}

// What a door does in each of its states, with air of 40 C behind the machines.
func TestDoorStates(t *testing.T) {
	d := active()
	air := need
	water := exchanger.Fluid{Temperature: 18, Flow: 40 * litre}
	at := func(in DoorInput, metal, seconds float64) (out, after, heat float64) {
		p := d.pass(in, metal, air, seconds)
		after, heat = p.after(40)
		return p.keeps*40 + p.adds, after, heat
	}
	out, _, heat := at(DoorInput{Water: water}, 30, 1e9)
	near(t, "the heat to the water at rest", heat, (40-out)*air*edge.AirPerDegree, 1e-3)
	near(t, "by the exchanger", heat, 22*d.Coil.Passes(exchanger.Of(air, edge.AirPerDegree), exchanger.Of(40*litre,
		exchanger.Water)), 1e-3)

	out, metal, heat := at(DoorInput{}, 30, 1) // no water: the metal takes heat until it is as warm as the air
	if !(out < 40 && metal > 30 && heat == 0) {
		t.Errorf("without water: out %v, metal %v, heat %v", out, metal, heat)
	}
	near(t, "the heat in the metal", (metal-30)*d.Stores, (40-out)*air*edge.AirPerDegree, 1e-6)
	out, metal, _ = at(DoorInput{}, 30, 1e9)
	near(t, "after long without water", out, 40, 1e-3)
	near(t, "its metal", metal, 40, 1e-9)

	out, metal, _ = at(DoorInput{Open: true, Water: water}, 30, 1e9)
	near(t, "past an open door", out, 40, 0)
	near(t, "the metal of an open door", metal, 18, 1e-6)
	out, metal, _ = at(DoorInput{Open: true}, 30, 1e9)
	near(t, "past an open door without water", out, 40, 0)
	near(t, "its metal", metal, 30, 0)

	d.Bypass = 1 - 1e-9
	out, _, _ = at(DoorInput{Water: water}, 30, 1e9)
	near(t, "with all of it beside the coil", out, 40, 1e-6)
}

func TestDoorFans(t *testing.T) {
	flow := func(change func(*DoorInput)) (float64, RackOutput) {
		spec, in := row(openRow, 0, 1, active())
		for i := range in.Doors {
			change(&in.Doors[i])
		}
		_, out := rest(t, spec, in)
		return out.Racks[0].Flow / need, out.Racks[0]
	}
	on, rack := flow(func(*DoorInput) {})
	near(t, "the flow with its fans", on, 1, 1e-6)
	near(t, "their draw", rack.Fans, 300, 0)
	_, rack = flow(func(in *DoorInput) { in.Speed = 0.5 })
	near(t, "their help at half speed, a quarter", rack.Against, active().Drag.Line*rack.Flow+
		active().Drag.Square*rack.Flow*rack.Flow-active().Fans.Push/4, 1e-6)
	near(t, "their draw at half speed, an eighth", rack.Fans, 300./8, 1e-9)
	off, rack := flow(func(in *DoorInput) { in.Speed = 0 })
	near(t, "their draw at rest", rack.Fans, 0, 0)
	if !(off < 0.98 && rack.Against > 3) {
		t.Errorf("without its fans %v passes, against %v Pa", off, rack.Against)
	}
	open, rack := flow(func(in *DoorInput) { in.Speed, in.Open = 0, true })
	near(t, "the flow past an open door", open, 1, 1e-9)
	near(t, "what an open door sets against it", rack.Against, 0, 0)
}

// Machines that stand let air through both ways, and ones that are out leave a gap.
func TestDarkMachinesLeak(t *testing.T) {
	spec, in := row(coldContained, 0, 0.5, nil)
	_, all := rest(t, spec, in)
	for i := range 5 {
		in.Machines[i].Speed, in.Machines[i].Exhaust = 0, 0
	}
	_, dark := rest(t, spec, in)
	if !(dark.Machines[0].Intake < 0 && dark.Machines[9].Inlet > all.Machines[9].Inlet+2) {
		t.Errorf("a dark machine passes %v, and the inlets go from %v to %v C", dark.Machines[0].Intake, all.Machines[9].Inlet,
			dark.Machines[9].Inlet)
	}
	near(t, "what passes a dark one", dark.Machines[0].Intake, need*math.Copysign(math.Sqrt(-dark.Machines[0].Push/95/0.4), -1),
		1e-9)
	near(t, "and what it breathes", dark.Machines[0].Air.Temperature, dark.Racks[0].Behind, 0)

	for i := range 5 {
		in.Machines[i].In = false
	}
	_, out := rest(t, spec, in)
	near(t, "what passes a rack with no gap", out.Racks[0].Flow, 0, 0)
	for i := range spec.Machines {
		spec.Machines[i].Gap = 0.02
	}
	_, out = rest(t, spec, in)
	near(t, "what passes its gap", out.Racks[0].Flow, -0.02*math.Sqrt(-out.Machines[0].Push), 1e-9)
}

// What a search leaves of a flow where air stands says nothing by its sign: it carries no heat to either side. Air that moves
// backwards takes all of it to the cold side.
func TestNextToNoFlowCarriesNoHeat(t *testing.T) {
	for name, door := range map[string]*Door{"no door": nil, "a door": &passive} {
		spec, in := row(coldContained, 0, 0, door)
		spec.Racks, spec.Machines = spec.Racks[:1], spec.Machines[:1]
		in.Machines, in.Doors = in.Machines[:1], in.Doors[:1]
		in.Machines[0].Speed = 0 // and its exhaust is of the step before
		m := model(t, spec)
		after := func(passes float64) State {
			f := m.flows(in)
			f.machines[0], f.racks[0].total = passes, passes
			s, _ := m.heat(m.Start(22), in, f, 10)
			return s
		}
		stands := after(0)
		const warms = 10. * 12000 / (60 * edge.AirPerDegree)
		near(t, name+": the hot aisle where air stands", stands.Aisles[1], 22+warms, 0.03*warms)
		for _, passes := range []float64{-1e-5, -1e-9, 1e-9, 1e-5} {
			if off := apart(after(passes), stands); off > 0.01 {
				t.Errorf("%s: %v m3/s change a temperature by %v K", name, passes, off)
			}
		}
		near(t, name+": the cold aisle with air that comes back", after(-0.02 * need).Aisles[0], 22+warms, 0.02*warms)
		// A quarter goes with the machine's air, and of the rest a quarter with the air that came behind it.
		near(t, name+": the same with half of the least", after(-0.005 * need).Aisles[0], 22+warms*7/16, 0.02*warms)
	}
}

// An open aisle that no air passes comes to the temperature of the room by itself, in its time, and one that is closed does not.
func TestAnAisleWithoutAir(t *testing.T) {
	spec, in := row(coldContained, 0, 1, nil)
	spec.Racks, spec.Machines = spec.Racks[:1], nil
	in.Machines, in.Doors, in.Units[0].On = nil, in.Doors[:1], false
	m := model(t, spec)
	s := m.Start(22)
	s.Room, s.Structure = 30, 30
	for range 600 {
		s, _ = m.Step(s, in, 1)
	}
	near(t, "an open aisle after the time in which its air changes", s.Aisles[1], 30-8*math.Exp(-1), 0.1)
	near(t, "a closed one", s.Aisles[0], 22, 0)
	if rested, _, rests := m.Rest(s, in); !rests || math.Abs(rested.Aisles[1]-rested.Room) > 1e-6 {
		t.Errorf("at rest the open aisle has %v C, and the room %v", rested.Aisles[1], rested.Room)
	}
}

// The air that lacks in a closed aisle comes through the leaks alone, so the air at the inlets hardly warms and machines get less
// of it. Opening the containment turns that round.
func TestOpeningAContainment(t *testing.T) {
	for _, aisle := range []int{coldContained, hotContained} {
		spec, in := row(aisle, sealed, 0.5, nil)
		_, closed := rest(t, spec, in)
		in.Opened[aisle-coldContained] = true
		_, open := rest(t, spec, in)
		if !(closed.Machines[0].Intake < 0.6*need && closed.Machines[0].Inlet < 25) {
			t.Errorf("closed: %+v", closed.Machines[0])
		}
		near(t, "the flow once it is open", open.Machines[0].Intake, need, 1e-9)
		near(t, "the inlets once it is open", open.Machines[0].Inlet, 22+12.5, 0.1)
	}
}

// The sensor at the inlet reads hot air as the push against a machine grows.
func TestSensor(t *testing.T) {
	spec, in := row(coldContained, sealed, 0.67, nil)
	for i := range spec.Machines {
		spec.Machines[i].Face.Misreads = 0.5
	}
	_, out := rest(t, spec, in)
	one := out.Machines[0]
	near(t, "the sensor", one.Air.Sensor, one.Inlet+0.5*-one.Push/95*(out.Racks[0].Behind-one.Inlet), 1e-6)
	if one.Air.Sensor < one.Inlet+3 {
		t.Errorf("the sensor reads %v with %v C at the inlet", one.Air.Sensor, one.Inlet)
	}
}

// One of three units on a floor stands. Without a damper it lets a part of the others' air back into the room.
func TestAStandingUnit(t *testing.T) {
	spec, in := row(coldContained, sealed, 1, nil)
	third := Unit{Flow: 20 * need / 3, Coil: coil}
	spec.Units = []Unit{third, third, third}
	in.Units = []UnitInput{in.Units[0], in.Units[0], in.Units[0]}
	in.Units[2].On = false
	_, damper := rest(t, spec, in)
	near(t, "what passes a damper", damper.Units[2].Flow, 0, 0)
	near(t, "what the others give", damper.Aisles[0].Supplied, 20*need*2/3, 1e-6)
	spec.Units[2].Standing = 0.16
	_, open := rest(t, spec, in)
	near(t, "what passes without one", open.Units[2].Flow, -0.16*math.Copysign(math.Sqrt(math.Abs(open.FloorPush)),
		open.FloorPush), 1e-9)

	// With all of them standing, the machines draw air from the room through them, over their cold coils.
	in.Units[0].On, in.Units[1].On = false, false
	spec.Units[0].Standing, spec.Units[1].Standing = 0.16, 0.16
	_, out := rest(t, spec, in)
	if !(out.FloorPush < 0 && out.Units[0].Flow > 0.5 && out.Units[0].Supply < 22.1 && out.Units[0].Heat > 0) {
		t.Errorf("with all units standing: floor %v Pa, %+v", out.FloorPush, out.Units[0])
	}
}

// combination is a hall with rows of all three kinds, each with racks of all three doors, and a rack with a chimney.
func combination(leak float64) (Spec, Input) {
	spec := Spec{
		Volume: 3000, Structure: Structure{Stores: 20e6, Passes: 15e3}, Supply: Structure{Stores: 9e6, Passes: 8e3},
		UnitsPush: 400,
		Floor:     &Plenum{Volume: 200, Leak: leak}, Ceiling: &Plenum{Volume: 300, Leak: 1 + leak},
		Aisles: []Aisle{
			{Volume: 40, Opening: 2}, {Hot: true, Volume: 40, Opening: 1}, // an open row
			{Volume: 40, Opening: 2, Contained: true, Leak: leak}, {Hot: true, Volume: 40},
			{Volume: 40, Opening: 2}, {Hot: true, Volume: 40, Opening: 3, Contained: true, Leak: leak},
			{Hot: true, Volume: 1, Opening: 0.2, Contained: true},
		},
	}
	var in Input
	for range 4 {
		spec.Units = append(spec.Units, Unit{Flow: 6, Standing: 0.16, Fan: 4000,
			Coil: exchanger.Exchanger{UA: 15e3, HotFlow: 6, ColdFlow: 5e-3, HotPower: 0.7, ColdPower: 0.7, ColdPart: 0.5}})
		in.Units = append(in.Units, UnitInput{On: true, Speed: 1, Set: 20, Water: exchanger.Fluid{Temperature: 10, Flow: 5e-3}})
	}
	doors := []*Door{nil, &passive, active()}
	for i := range 28 {
		aisle := i / 9
		rack := Rack{Cold: 2 * aisle, Hot: 2*aisle + 1, Leak: leak, Door: doors[i%3], HotShare: 0.3, ByMix: i%2 == 0}
		if aisle == 3 { // it breathes the open room, and blows into a chimney
			rack = Rack{Cold: Open, Hot: 6, Leak: leak, Door: active()}
		}
		spec.Racks = append(spec.Racks, rack)
		in.Doors = append(in.Doors, DoorInput{Speed: 1, Water: exchanger.Fluid{Temperature: 18, Flow: 40 * litre}})
		for k := range 3 {
			spec.Machines = append(spec.Machines, Machine{Rack: i, Face: face(need/3, 60+20*float64(k)), Gap: 0.01})
			in.Machines = append(in.Machines, MachineInput{In: true, Speed: 1, Exhaust: 4000, Shed: 50})
		}
	}
	in.Opened = make([]bool, len(spec.Aisles))
	return spec, in
}

// kept checks that a step kept all heat and all air, and that nothing got colder than what could cool it.
func kept(t testing.TB, m *Model, s State, in Input, seconds float64) (State, Output) {
	t.Helper()
	next, out := m.Step(s, in, seconds)
	turns := turning(in, m.speeds(s, in, seconds))
	gains, moved := in.Heat, 1+math.Abs(in.Heat)
	coldest := min(s.Room, s.Structure, s.Supply, s.Floor, s.Ceiling, slices.Min(s.Doors))
	coldest = slices.Min(slices.Concat([]float64{coldest}, s.Above, s.Aisles))
	add := func(watts float64) { gains, moved = gains+watts, moved+math.Abs(watts) }
	for _, one := range in.Machines {
		if one.In {
			add(one.Exhaust)
			add(one.Shed)
		}
	}
	for i, u := range out.Units {
		add(-u.Heat)
		if s.Metal != nil && m.spec.Units[i].Stores > 0 {
			coldest = min(coldest, s.Metal[i], in.Units[i].Water.Temperature)
		}
		if does := in.Units[i]; does.On {
			speed := turns.Units[i].Speed
			add(m.spec.Units[i].Fan * speed * speed * speed)
			coldest = min(coldest, max(does.Set, does.Water.Temperature))
		} else if u.Flow > 0 {
			coldest = min(coldest, max(does.Set, does.Water.Temperature))
		}
	}
	for r, one := range out.Racks {
		add(one.Fans)
		add(-one.Heat)
		if m.spec.Racks[r].Door != nil {
			coldest = min(coldest, in.Doors[r].Water.Temperature)
		}
	}
	stored, rounding := 0.0, 0.0
	store := func(stores, from, to float64) {
		stored += stores * (to - from)
		rounding += stores * 1e-15 * (math.Abs(from) + math.Abs(to))
		moved += stores * math.Abs(to-from) / seconds
	}
	air := m.stores()
	for i, unit := range m.spec.Units {
		if unit.Stores > 0 {
			store(unit.Stores, s.Metal[i], next.Metal[i])
		}
	}
	store(air[open], s.Room, next.Room)
	store(air[m.floor], s.Floor, next.Floor)
	store(air[m.ceiling], s.Ceiling, next.Ceiling)
	store(m.spec.Structure.Stores/float64(m.layers), s.Structure, next.Structure)
	for l := range m.layers - 1 {
		store(air[l+1], s.Above[l], next.Above[l])
		store(m.spec.Structure.Stores/float64(m.layers), s.StructureAbove[l], next.StructureAbove[l])
	}
	store(m.spec.Supply.Stores, s.Supply, next.Supply)
	for a := range s.Aisles {
		store(air[m.zone(0, 0)+a], s.Aisles[a], next.Aisles[a])
	}
	for r, one := range m.spec.Racks {
		if one.Door != nil {
			store(one.Door.Stores, s.Doors[r], next.Doors[r])
		}
	}
	if off := math.Abs(stored - seconds*gains); !(off <= 1e-9*moved*seconds+rounding) {
		t.Fatalf("a step of %v s is off by %v J of %v that it moved", seconds, off, moved*seconds)
	}
	for _, now := range slices.Concat([]float64{next.Room, next.Structure, next.Supply, next.Floor, next.Ceiling},
		next.Above, next.StructureAbove, next.Aisles, next.Doors) {
		if now < coldest-1e-9 || math.IsInf(now, 0) || math.IsNaN(now) {
			t.Fatalf("something has %v C, and what cools has %v: %+v", now, coldest, next)
		}
	}
	keptAir(t, m, turns, out)
	return next, out
}

// keptAir works out again what passes each thing from the pressures alone, and that it adds up in each aisle and plenum.
func keptAir(t testing.TB, m *Model, in Input, out Output) {
	t.Helper()
	const within = 1e-4 // m3/s: a flow through a gap changes much with a push near 0, and pushes are found to 1e-11 Pa
	hole := func(c, push float64) float64 { return math.Copysign(c*math.Sqrt(math.Abs(push)), push) }
	gets := make([]float64, len(m.spec.Aisles)) // what racks take or give, without what goes round
	for r, rack := range m.spec.Racks {
		sum, push, round := 0.0, 0.0, 0.0
		for _, i := range m.inRack[r] {
			one := out.Machines[i]
			push = one.Push
			if in.Machines[i].In {
				near(t, "an intake", one.Intake, m.spec.Machines[i].Face.Intake.Flow(in.Machines[i].Speed, push), 1e-12)
				sum += one.Intake
				round += out.Racks[r].HotShare * max(one.Intake, 0)
			} else {
				sum += hole(m.spec.Machines[i].Gap, push)
			}
		}
		sum += hole(rack.Leak, push)
		near(t, "what passes a rack", out.Racks[r].Flow, sum, 1e-9)
		if d := rack.Door; d != nil && !in.Doors[r].Open {
			drop := d.Drag.Line*sum + d.Drag.Square*sum*math.Abs(sum) - d.helps(in.Doors[r])
			near(t, "the drop of a door", out.Racks[r].Against, drop, 1e-5)
		}
		across := push + out.Racks[r].Against
		for _, a := range []int{rack.Cold, rack.Hot} {
			if a != Open {
				gets[a] += out.Racks[r].Flow - round
				across -= out.Aisles[a].Push
			}
		}
		near(t, "the push over a rack less that of its aisles", across, 0, 1e-9)
	}
	fromFloor, toCeiling := 0.0, 0.0
	for a, aisle := range m.spec.Aisles {
		one, plenum := out.Aisles[a], out.FloorPush
		if aisle.Hot {
			plenum = out.CeilingPush
			toCeiling += one.Supplied
		} else {
			fromFloor += one.Supplied
		}
		near(t, "what an opening passes", one.Supplied, hole(aisle.Opening, plenum-one.Push), within)
		short := gets[a] - one.Supplied // comes from the room into a cold aisle, and goes there from a hot one
		if aisle.Hot {
			near(t, "what a hot aisle has from the room", one.FromRoom, -short, 1e-9)
		} else {
			near(t, "what a cold aisle has from the room", one.FromRoom, short, 1e-9)
		}
		if aisle.Contained && !in.Opened[a] {
			near(t, "what a containment leaks", -short, hole(aisle.Leak, one.Push), within)
		} else {
			near(t, "the push of an open aisle", one.Push, 0, 0)
		}
	}
	units := 0.0
	for i, u := range out.Units {
		units += u.Flow
		if !in.Units[i].On || in.Units[i].Speed == 0 {
			near(t, "what passes a unit that stands", u.Flow, -hole(m.spec.Units[i].Standing, out.FloorPush+out.CeilingPush),
				within)
		}
	}
	if m.spec.Floor != nil {
		near(t, "the air of the floor", units-fromFloor, hole(m.spec.Floor.Leak, out.FloorPush), within)
	}
	if m.spec.Ceiling != nil {
		near(t, "the air of the ceiling", units-toCeiling, hole(m.spec.Ceiling.Leak, out.CeilingPush), within)
	}
}

// Each of three aisles by each of three doors, in every state of supply and leak, and each with all that can fail failed at once.
func TestAnyAisleWithAnyDoor(t *testing.T) {
	for aisle, aisleName := range []string{"open", "cold contained", "hot contained"} {
		for name, door := range map[string]*Door{"none": nil, "passive": &passive, "active": active()} {
			for _, leak := range []float64{0, sealed, delivered} {
				for _, supply := range []float64{0, 0.001, 0.5, 0.67, 1, 1.5} {
					spec, in := row(aisle, leak, supply, door)
					m := model(t, spec)
					s := m.Start(22)
					t.Run(fmt.Sprintf("%s, door %s, leak %v, supply %v", aisleName, name, leak, supply), func(t *testing.T) {
						for _, h := range []float64{0.01, 1, 100, 1e5} {
							s, _ = kept(t, m, s, in, h)
						}
						for r := range in.Doors {
							in.Doors[r] = DoorInput{Open: r%2 == 0} // no water and no fans
						}
						in.Units[0].On = false
						for i := range in.Machines {
							in.Machines[i].Speed = 0
						}
						for _, h := range []float64{0.01, 1, 100, 1e5} {
							s, _ = kept(t, m, s, in, h)
						}
					})
				}
			}
		}
	}
}

// Everything in one hall, with anything failed, at steps of a hundredth of a second to a day.
func TestAnyHallKeepsHeatAndAir(t *testing.T) {
	const want = "67b22ea7f1a03b54"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(3, 1))
	upTo := func(most float64) float64 { return float64(random.Float64() * most) }
	oneIn := func(n int) bool { return random.IntN(n) == 0 }
	backwards := 0
	for n := range 600 {
		spec, in := combination([]float64{0, sealed, delivered}[random.IntN(3)])
		if oneIn(4) {
			spec.Floor = nil
			for i := range spec.Racks { // a share by the mix needs what comes from one
				spec.Racks[i].ByMix = false
			}
		}
		if oneIn(4) {
			spec.Ceiling = nil
		}
		m := model(t, spec)
		s := m.Start(15 + upTo(20))
		for range 6 {
			for i := range in.Units {
				in.Units[i].On, in.Units[i].Speed = !oneIn(3), upTo(1)*float64(random.IntN(4))/3
				in.Units[i].Water.Flow = 5e-3 * float64(random.IntN(2))
			}
			for i := range in.Machines {
				in.Machines[i] = MachineInput{In: !oneIn(5), Speed: upTo(1) * float64(random.IntN(2)), Exhaust: upTo(4000),
					Shed: upTo(100)}
			}
			for i := range in.Doors {
				in.Doors[i] = DoorInput{Open: oneIn(4), Speed: float64(random.IntN(2)),
					Water: exchanger.Fluid{Temperature: 10 + upTo(20), Flow: float64(random.IntN(2)) * upTo(1e-3)}}
			}
			for i := range in.Opened {
				in.Opened[i] = oneIn(3)
			}
			in.Heat = upTo(5000)
			if n%10 == 0 { // and everything at once
				for i := range in.Units {
					in.Units[i].On = false
				}
				for i := range in.Doors {
					in.Doors[i].Speed, in.Doors[i].Water.Flow = 0, 0
				}
				for i := range in.Machines {
					in.Machines[i].Speed = 0
				}
			}
			var out Output
			s, out = kept(t, m, s, in, []float64{0.01, 0.1, 1, 30, 3600, 86400}[random.IntN(6)])
			bits.Add(s.Room, s.Structure, s.Supply, s.Floor, s.Ceiling)
			bits.Add(out.FloorPush, out.CeilingPush, out.ReturnIndex, out.SupplyHeat)
			bits.Add(s.Aisles...)
			bits.Add(s.Doors...)
			for _, one := range out.Machines {
				bits.Add(one.Intake, one.Air.Temperature, one.Air.Sensor)
				if one.Intake < 0 {
					backwards++
				}
			}
		}
	}
	if backwards < 1000 {
		t.Errorf("only %d machines were blown through backwards", backwards)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}

// More push over a rack never lets less through, whatever stands in it, so there is one root and a bracket finds it.
func TestOneRoot(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 2))
	for range 300 {
		spec, in := combination(delivered * float64(random.IntN(2)))
		for i := range in.Machines {
			in.Machines[i].Speed = random.Float64() * float64(random.IntN(2))
		}
		m := model(t, spec)
		v := m.solver(in)
		r := random.IntN(len(spec.Racks))
		last := math.Inf(-1)
		for push := -200.0; push <= 200; push += 5 {
			now, _ := v.rack(r, push)
			if now < last-1e-9 {
				t.Fatalf("rack %d lets %v through at %v Pa, and %v with less", r, now, push, last)
			}
			last = now
		}
	}
}

// Units that blow into a closed space give no more than finds its way.
func TestUnitsThatHaveNoWay(t *testing.T) {
	spec, in := row(coldContained, 0, 1, nil)
	spec.Units[0].Fan = 5000 // which stays in the room
	for i := range in.Machines {
		in.Machines[i].In = false
	}
	m := model(t, spec)
	_, out := kept(t, m, m.Start(22), in, 1)
	near(t, "the flow", out.Units[0].Flow, 0, 0)
	near(t, "the push of the floor", out.FloorPush, 500, 0)
}

// One half of the units is lost, by steps of 1 and 10 s against those of 0.1 s.
func TestShorterStepsAgree(t *testing.T) {
	spec, in := combination(delivered)
	m := model(t, spec)
	begin, _, _ := m.Rest(m.Start(22), in)
	in.Units[0].On, in.Units[1].On = false, false
	in.Doors[1].Water.Flow = 0
	after := func(h, seconds float64) State {
		s := begin
		for range int(math.Round(seconds / h)) {
			s, _ = m.Step(s, in, h)
		}
		return s
	}
	for _, c := range []struct{ seconds, h, within float64 }{{20, 1, 0.25}, {200, 1, 0.1}, {200, 10, 1}} {
		if off := apart(after(c.h, c.seconds), after(0.1, c.seconds)); off > c.within {
			t.Errorf("after %v s steps of %v s are off by %v K", c.seconds, c.h, off)
		}
	}
}

// A run that is saved and read back goes on with the same bits.
func TestStateGoesThroughJSON(t *testing.T) {
	spec, in := combination(sealed)
	m := model(t, spec)
	s := m.Start(20.1)
	for range 5 {
		s, _ = m.Step(s, in, 0.7)
	}
	text, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back State
	if err := json.Unmarshal(text, &back); err != nil {
		t.Fatal(err)
	}
	a, _ := m.Step(s, in, 1)
	b, _ := m.Step(back, in, 1)
	if !reflect.DeepEqual(a, b) {
		t.Error("the runs part")
	}
}

func TestNothingGivenIsChanged(t *testing.T) {
	spec, in := combination(sealed)
	_, same := combination(sealed)
	m := model(t, spec)
	s := m.Start(20)
	m.Step(s, in, 1)
	if !reflect.DeepEqual(in, same) || !reflect.DeepEqual(s, m.Start(20)) {
		t.Error("the input or the state was changed")
	}
}

func TestRestNeedsCooling(t *testing.T) {
	spec, in := row(openRow, 0, 1, nil)
	in.Units[0].Water.Flow = 0
	m := model(t, spec)
	if _, _, rests := m.Rest(m.Start(22), in); rests {
		t.Error("a hall that nothing cools comes to rest")
	}
}

func TestRefused(t *testing.T) {
	for name, wrong := range map[string]func(*Spec){
		"no volume":                      func(s *Spec) { s.Volume = 0 },
		"a structure below 0":            func(s *Spec) { s.Structure.Stores = -1 },
		"a supply that passes NaN":       func(s *Spec) { s.Supply.Passes = math.NaN() },
		"a floor without volume":         func(s *Spec) { s.Floor.Volume = 0 },
		"units that hold no pressure":    func(s *Spec) { s.UnitsPush = 0 },
		"a unit without flow":            func(s *Spec) { s.Units[1].Flow = 0 },
		"a unit without coil":            func(s *Spec) { s.Units[1].Coil = exchanger.Exchanger{} },
		"an aisle without volume":        func(s *Spec) { s.Aisles[1].Volume = math.NaN() },
		"a leak below 0":                 func(s *Spec) { s.Racks[1].Leak = -1 },
		"a share above 1":                func(s *Spec) { s.Racks[1].HotShare = 1.1 },
		"a rack in no aisle":             func(s *Spec) { s.Racks[1].Cold = 99 },
		"a rack that breathes a hot one": func(s *Spec) { s.Racks[1].Cold = 1 },
		"between two contained":          func(s *Spec) { s.Racks[10].Hot = 5 },
		"a door that costs no pressure":  func(s *Spec) { s.Racks[1].Door = &Door{Coil: passive.Coil, Stores: 1} },
		"a door that stores nothing":     func(s *Spec) { s.Racks[1].Door = &Door{Coil: passive.Coil, Drag: passive.Drag} },
		"a machine in no rack":           func(s *Spec) { s.Machines[1].Rack = 99 },
		"a machine without flow":         func(s *Spec) { s.Machines[1].Face.Intake.Full = 0 },
		"a curve that is all line":       func(s *Spec) { s.Machines[1].Face.Total.Line = 1 },
		"a sensor that misreads by 2":    func(s *Spec) { s.Machines[1].Face.Misreads = 2 },
		"a mix without a floor":          func(s *Spec) { s.Floor = nil },
		"a mix without tiles":            func(s *Spec) { s.Aisles[0].Opening = 0 },
		"a gap that is not a number":     func(s *Spec) { s.Machines[1].Gap = math.NaN() },
	} {
		spec, _ := combination(sealed)
		wrong(&spec)
		if _, err := New(spec); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// Where no supply comes from a floor only a share that goes by it is refused, and it says which rack has it.
func TestAShareByTheMixNeedsASupply(t *testing.T) {
	spec := Spec{Volume: 1000, Units: []Unit{{Flow: 4, Coil: coil}}, UnitsPush: 500, Floor: &Plenum{Volume: 10},
		Aisles: []Aisle{{Volume: 10, Opening: 10}, {Hot: true, Volume: 10}},
		Racks:  []Rack{{Cold: 0, Hot: 1, HotShare: 0.4}, {Cold: 0, Hot: 1, HotShare: 0.4, ByMix: true}}}
	model(t, spec)
	spec.Floor = nil
	if _, err := New(spec); err == nil || !strings.HasPrefix(err.Error(), "room: rack 1 ") {
		t.Errorf("without a floor: %v", err)
	}
	spec.Racks[1].HotShare = 0 // no hot air, whatever is supplied
	model(t, spec)
	// The open room has no supply to go by, and keeps its share.
	spec.Racks[1] = Rack{Cold: Open, Hot: 1, HotShare: 0.4, ByMix: true}
	model(t, spec)
}

// A hall of 480 racks in 24 rows, by its kind of aisle and door.
func BenchmarkStep(b *testing.B) {
	for aisle, name := range []string{"open", "cold", "hot"} {
		for doorName, door := range map[string]*Door{"none": nil, "passive": &passive} {
			b.Run(name+"/"+doorName, func(b *testing.B) {
				spec, in := halls(24, aisle, door)
				m := model(b, spec)
				s := m.Start(22)
				b.ResetTimer()
				for range b.N {
					s, _ = m.Step(s, in, 1)
				}
			})
		}
	}
}

// Steps that share their flows end with the bits of steps that do not. The flows are worked out once while only heat and
// temperatures change, and again when any of what they hang on does, also if the caller changes his lists in place.
func TestStepsShareTheirFlows(t *testing.T) {
	spec, in := combination(sealed)
	m := model(t, spec)
	door := slices.IndexFunc(spec.Racks, func(r Rack) bool { return r.Door != nil })
	if door < 0 {
		t.Fatal("no rack has a door")
	}
	var last Flows
	s := m.Start(20)
	for _, c := range []struct {
		name   string
		change func()
		again  bool
	}{
		{"at first", func() {}, true},
		{"nothing", func() {}, false},
		{"heat and temperatures", func() {
			in.Machines[0].Exhaust, in.Machines[0].Shed, in.Heat = in.Machines[0].Exhaust+500, 30, 100
			in.Units[0].Set, in.Units[0].Water.Temperature, in.Doors[door].Water.Temperature = 17, 9, 15
		}, false},
		{"the speed of a machine", func() { in.Machines[0].Speed *= 0.5 }, true},
		{"a machine that is out", func() { in.Machines[0].In = false }, true},
		{"the speed of a unit", func() { in.Units[0].Speed *= 0.5 }, true},
		{"a unit that is off", func() { in.Units[0].On = false }, true},
		{"an aisle", func() { in.Opened[0] = !in.Opened[0] }, true},
		{"a speed in the list that was given", func() { in.Machines[1].Speed *= 0.5 }, true},
		{"a door", func() { in.Doors[door].Open = !in.Doors[door].Open }, true},
		{"the fans of a door", func() { in.Doors[door].Speed += 0.25 }, true},
	} {
		if c.name != "a speed in the list that was given" {
			in.Machines, in.Units, in.Doors = slices.Clone(in.Machines), slices.Clone(in.Units), slices.Clone(in.Doors)
		}
		c.change()
		was := last.Solved()
		want, wantOut := m.Step(s, in, 5)
		got, out := m.StepOn(s, in, &last, 5)
		if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(out, wantOut) {
			t.Errorf("%s: it ends otherwise", c.name)
		}
		if again := last.Solved() != was; again != c.again {
			t.Errorf("%s: the flows were worked out again: %v", c.name, again)
		}
		s = got
	}
}

// Flows that many use at once give each the bits that it has alone.
func TestFlowsMayBeSharedAtOnce(t *testing.T) {
	spec, in := combination(sealed)
	m := model(t, spec)
	var last Flows
	var all sync.WaitGroup
	for n := range 8 {
		its := in
		its.Units = slices.Clone(in.Units)
		its.Units[0].Speed = []float64{1, 0.5}[n%2]
		_, want := m.Step(m.Start(20), its, 5)
		all.Go(func() {
			for range 20 {
				if _, got := m.StepOn(m.Start(20), its, &last, 5); !reflect.DeepEqual(got, want) {
					t.Errorf("%d: it ends otherwise", n)
					return
				}
			}
		})
	}
	all.Wait()
}

// halls puts some rows into one hall, with eight machines in a rack that all turn a bit differently.
func halls(rows, aisle int, door *Door) (Spec, Input) {
	whole, all := row(aisle, sealed, 0.8, door)
	one, in := row(aisle, sealed, 0.8, door)
	whole.Aisles, whole.Racks, whole.Machines, all.Machines, all.Doors, all.Opened = nil, nil, nil, nil, nil, nil
	whole.Units[0].Flow *= float64(rows)
	for n := range rows {
		whole.Aisles = append(whole.Aisles, one.Aisles...)
		all.Opened = append(all.Opened, in.Opened...)
		all.Doors = append(all.Doors, in.Doors...)
		for i, rack := range one.Racks {
			rack.Cold, rack.Hot = 2*n, 2*n+1
			whole.Racks = append(whole.Racks, rack)
			for k := range 8 {
				whole.Machines = append(whole.Machines, Machine{Rack: 20*n + i, Face: face(need/8, 95)})
				all.Machines = append(all.Machines, MachineInput{In: true, Speed: 0.9 + 0.01*float64(k), Exhaust: 1500})
			}
		}
	}
	return whole, all
}

// A closed aisle that gets no air has no answer, and no wrong one is told: neither at once, when all is still cool, nor later.
func TestNoAnswerIsMarked(t *testing.T) {
	warmest := func(out Output) float64 {
		all := []float64{out.Room}
		for _, u := range out.Units {
			all = append(all, u.Return, u.Supply)
		}
		for _, a := range out.Aisles {
			all = append(all, a.Temperature)
		}
		for _, r := range out.Racks {
			all = append(all, r.Behind, r.Out)
		}
		for _, one := range out.Machines {
			all = append(all, one.Inlet, one.Air.Temperature, one.Air.Sensor)
		}
		return slices.Max(all)
	}
	for _, c := range []struct {
		name          string
		aisle         int
		leak, supply  float64
		change        func(*Spec, *Input)
		first, marked bool // after a second, and after an hour
	}{
		{"cold aisle, a third lost", coldContained, 0.016, 2. / 3, nil, false, false},
		{"hot aisle, a third lost", hotContained, 0.016, 2. / 3, nil, false, false},
		{"cold aisle, all lost", coldContained, 0.016, 0, nil, true, true},
		{"hot aisle, all lost", hotContained, 0.016, 0, nil, true, true},
		{"cold aisle with no leak at all, all lost", coldContained, 0, 0, nil, true, true},
		{"cold aisle, all lost and the doors open", coldContained, 0.016, 0, func(_ *Spec, in *Input) { in.Opened[0] = true },
			false, true}, // as the hall itself is above 100 C at the end
		{"cold aisle, all lost, with a containment that is known to leak, and little heat", coldContained, 0.016, 0,
			func(spec *Spec, in *Input) {
				spec.Aisles[0].Leak = 10
				for i := range in.Machines {
					in.Machines[i].Exhaust = 500
				}
			}, false, false},
		{"cold aisle, all lost, and all machines dark", coldContained, 0.016, 0, func(_ *Spec, in *Input) {
			for i := range in.Machines {
				in.Machines[i].Speed, in.Machines[i].Exhaust = 0, 0
			}
		}, false, false},
	} {
		spec, in := row(c.aisle, c.leak, 1, nil)
		m := model(t, spec)
		s, _, _ := m.Rest(m.Start(22), in)
		in.Units[0].Speed = c.supply
		if c.supply == 0 {
			in.Units[0].On = false
		}
		if c.change != nil {
			c.change(&spec, &in)
			m = model(t, spec)
		}
		s, out := m.Step(s, in, 1)
		if out.OutOfRange != c.first {
			t.Errorf("%s: after a second it is marked: %v", c.name, out.OutOfRange)
		}
		for range 3600 {
			s, out = m.Step(s, in, 1)
		}
		if out.OutOfRange != c.marked || warmest(out) > 100 {
			t.Errorf("%s: after an hour it is marked: %v, and up to %v C are told", c.name, out.OutOfRange, warmest(out))
		}
		if !c.marked && (out.Room != s.Room || out.Aisles[0].Temperature != s.Aisles[0]) {
			t.Errorf("%s: %v and %v C are told, and it has %+v", c.name, out.Room, out.Aisles[0].Temperature, s)
		}
	}

	spec, in := row(openRow, 0, 1, nil) // and an open row in air that is too cold
	m := model(t, spec)
	if _, out := m.Step(m.Start(-60), in, 0.01); !out.OutOfRange || out.Room != -40 {
		t.Errorf("a room of -60 C is told as %v, and marked: %v", out.Room, out.OutOfRange)
	}
}
