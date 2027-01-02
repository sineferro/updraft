// SPDX-License-Identifier: Apache-2.0

// Package room works out the air of a hall: how much passes each machine, how warm it is when it comes in, and what the air
// handlers and the cooled doors of racks take out. It is a network of zones: the open room, the aisles, the floor that supplies
// air and the ceiling that takes it back. docs/math/room.md has the equations, what they were compared with, and what speaks
// against them.
//
// It has no clock, and knows everything by its number in a list. Temperatures are in C, flows in m3/s, pressures in Pa.
package room

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sync/atomic"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
)

// Open is the side of a rack that stands in no aisle, but in the open room.
const Open = -1

// MostLayers is how many layers the air of an aisle and of the open room may have.
const MostLayers = 8

// Spec says what a hall is made of. Input, state and output go by the same numbers.
type Spec struct {
	// Layers is how many the air of each aisle and of the open room has, one above the other, all as large. 0 is 1.
	Layers int
	// Stack is the part of what a machine sheds past its stream that goes into the air of the one right above it. The rest,
	// and all of it where that one takes next to none, goes to the room.
	Stack     float64
	Volume    float64   // of the open room, m3
	Structure Structure // that the air of the room touches: walls, racks, what stands about
	Supply    Structure // that air passes on its way from the units: coils, floor, tiles. Without a Floor it touches the room
	Floor     *Plenum   // that units blow into. Nil if they blow into the room
	Ceiling   *Plenum   // that units draw from. Nil if they draw from the room
	UnitsPush float64   // the most that units hold between a plenum and the room, Pa. Only with a plenum
	Units     []Unit
	Aisles    []Aisle
	Racks     []Rack
	Machines  []Machine
}

// Structure is something solid that warms and cools with the air of a zone.
type Structure struct {
	Stores float64 // J/K. 0 for none
	Passes float64 // from the air, W/K
}

// Plenum is a closed space that air passes on its way.
type Plenum struct {
	Volume float64 // m3
	Leak   float64 // to the room, by grilles and gaps, m3/s at 1 Pa
}

// Unit is an air handler: a fan and a coil.
type Unit struct {
	Flow     float64 // at full speed. The pressure does not change it, up to UnitsPush
	Standing float64 // what passes it while it stands, m3/s at 1 Pa. 0 if it has a damper
	Fan      float64 // what its fan adds to the air at full speed, W
	Coil     exchanger.Exchanger
	Stores   float64 // of its metal and the water in it, J/K. 0 for a coil that is there at once
	Ramp     float64 // s that its fan takes from standing to full speed, and back. 0 for at once
	// Draws and Blows are the layers of the open room that it takes air from and gives it to, from 0 at the bottom. Draws
	// counts in a hall without a Ceiling, and Blows in one without a Floor.
	Draws, Blows int
}

// Aisle is the space between rows that machines breathe from (cold) or blow into (hot).
type Aisle struct {
	Hot       bool
	Volume    float64 // m3
	Contained bool    // closed off from the room, while nobody opens it
	Leak      float64 // of the containment, to the room, m3/s at 1 Pa
	// Opening is what the tiles of a cold aisle pass from the floor, or the grilles of a hot one to the ceiling, m3/s at 1 Pa.
	Opening float64
}

// Rack stands between two aisles, of which at most one is contained. A chimney is a contained hot aisle of its own.
type Rack struct {
	Cold, Hot int     // aisles, or Open
	Leak      float64 // past its machines, m3/s at 1 Pa
	// HotShare is the part of what its machines breathe that is from its hot aisle, while neither aisle is closed and the cold
	// one gets as much as its machines take.
	HotShare float64
	// ByMix says how that part changes with the supply. False keeps it, and true raises it as the supply falls. The supply is
	// what comes from the floor, so the cold aisle needs an Opening to one.
	ByMix bool
	Door  *Door // nil for none
}

// Machine is a device that moves air from the cold to the hot side of its rack.
type Machine struct {
	Rack int
	Face edge.Face
	Gap  float64 // that it leaves in the rack while it is out, m3/s at 1 Pa
	// Layers is the part of it that is in each layer, from the bottom up. Nil for all alike, as for one of no known place.
	Layers []float64
	// Above is the machine right above it in its rack, as 1 more than its number. 0 for none.
	Above int
}

// Input is what a hall is told for a step. Nothing of it is kept.
type Input struct {
	Units    []UnitInput
	Opened   []bool // of each aisle: its containment is open
	Machines []MachineInput
	Doors    []DoorInput // by rack
	Heat     float64     // that goes into the room by no machine's stream, W
	Ports    []Port      // what the pods of the hall do that are worked out elsewhere

	Shares [][]int // by port, the aisles that the pod shares, as Port.Shared goes

	floorPush float64  // of a pod: what its hall says
	shared    []Shared // the same, of the aisles that it shares
}

// UnitInput is what an air handler does.
type UnitInput struct {
	On    bool
	Speed float64         // 0 to 1
	Set   float64         // of the air that it gives, C
	Water exchanger.Fluid // that comes to its coil
}

// MachineInput is what a machine does, as the edge.Out of its last step has it.
type MachineInput struct {
	In      bool    // it is in its place. What follows counts only then
	Speed   float64 // 0 if it is dark
	Exhaust float64 // W
	Shed    float64 // W. It goes into the room
}

// State is the temperatures that a hall remembers.
type State struct {
	Room      float64 `json:"room"` // of the bottom layer of the open room
	Structure float64 `json:"structure"`
	Supply    float64 `json:"supply"`
	Floor     float64 `json:"floor"`
	Ceiling   float64 `json:"ceiling"`
	// Aisles is by aisle, and of each by layer from the bottom up.
	Aisles []float64 `json:"aisles"`
	Doors  []float64 `json:"doors"` // by rack, of the metal and the water in it
	// Metal is by unit, of the metal and the water in its coil, and Speeds that of its fan now. Each is nil where no unit of
	// the hall has Stores, or a Ramp.
	Metal  []float64 `json:"metal,omitempty"`
	Speeds []float64 `json:"speeds,omitempty"`
	// Above has the layers of the open room over the bottom one, and StructureAbove the structure that each of them touches.
	// Both are nil in a hall of one layer.
	Above          []float64 `json:"above,omitempty"`
	StructureAbove []float64 `json:"structureAbove,omitempty"`
}

// Output is what went on during a step.
type Output struct {
	Units    []UnitOutput
	Aisles   []AisleOutput
	Racks    []RackOutput
	Machines []MachineOutput
	// FloorPush and CeilingPush are the pressures of floor above and of ceiling below that of the room.
	FloorPush, CeilingPush float64
	// ReturnIndex is what machines take in as a part of what units give (RTI, here not in percent), and SupplyHeat the part of
	// the rise of the air that it has before it comes to the machines (SHI). Outlets count before the door. Both are 0 without a
	// running unit or machine.
	ReturnIndex, SupplyHeat float64
	Room                    float64   // temperature of the open room, the mean of its layers
	Took                    []float64 `json:",omitempty"` // by port, the net heat that came from the pod, W
	// Layers is those of the open room, from the bottom up, and nil in a hall of one. Their FromRoom is 0.
	Layers []LayerOutput `json:",omitempty"`
	// OutOfRange says that there is no answer here. Either air is outside of -40 to 100 C, and then the temperatures here stop at
	// those, while State goes on. Or a closed aisle has machines that run, and less than half of what they move comes from
	// or goes to anything but their own racks: how warm they get then hangs on leaks that hardly anybody knows.
	OutOfRange bool

	gives []Beside // of a pod: to the room, and to the aisles that it shares
}

// UnitOutput is what an air handler does.
type UnitOutput struct {
	Flow   float64 // below 0 it goes back through one that stands
	Return float64 // as it comes to the unit
	Supply float64 // as it leaves
	Heat   float64 // to the water, W
}

// AisleOutput is the state of an aisle.
type AisleOutput struct {
	Temperature float64 // the mean of its layers
	Push        float64 // by how much its pressure helps the machines: of a cold aisle over the room, of a hot one below it
	Supplied    float64 // from the floor, or taken by the ceiling
	FromRoom    float64 // what comes from the room to make up. Below 0 for what goes there
	// Layers is from the bottom up, and nil in a hall of one.
	Layers []LayerOutput `json:",omitempty"`
}

// LayerOutput is one layer of an aisle or of the open room. Flows are in m3/s.
type LayerOutput struct {
	Temperature float64
	FromRoom    float64 // below 0 for what goes there
	ToRacks     float64 // out of the layer into its racks. Below 0 from them
	Up          float64 // into the layer above. Below 0 from it
}

// RackOutput is what passes a rack.
type RackOutput struct {
	Flow float64 // from its cold to its hot side, all in all
	// HotShare is the part of what its machines breathe that comes round or over the row from the hot aisle now.
	HotShare float64
	Behind   float64 // temperature behind the machines and before the door
	Out      float64 // temperature of what leaves to the hot side
	Against  float64 // what the door sets against the machines, below 0 if its fans help
	Heat     float64 // to the water of the door, W
	Fans     float64 // draw of the door's fans, W
	// Layers is from the bottom up, and nil in a hall of one. Behind and Out above are their means by flow.
	Layers []RackLayerOutput `json:",omitempty"`
}

// RackLayerOutput is one layer of a rack. Flows are in m3/s.
type RackLayerOutput struct {
	Inlet    float64 // of what its machines breathe
	Takes    float64 // that they take from the cold side
	HotShare float64 // of it that is from the hot side
	Behind   float64 // temperature behind the machines and before the door
	Out      float64 // temperature of what leaves to the hot side
	Gives    float64 // to the hot side, below 0 from it
}

// MachineOutput is what a machine gets.
type MachineOutput struct {
	Air    edge.Air // what to tell it
	Inlet  float64  // temperature of the air at its cold side
	Intake float64  // flow from the cold side. Below 0 it goes backwards
	Push   float64  // over it, from the cold to the hot side
}

// Model is a hall. It does not change, and may be used by many at once.
type Model struct {
	spec    Spec
	layers  int
	parts   [][]float64 // of each machine, that is in each layer
	inRack  [][]int     // machines
	atAisle [][]int     // racks
	floor   int         // the zone of it, after those of the room. The ceiling and the aisles follow
	ceiling int
	order   []int // of the zones, those with the fewest neighbours first
	pod     bool  // room and floor are as they are told
	shared  []int // and these aisles too
}

func finite(least float64, numbers ...float64) bool {
	for _, x := range numbers {
		if !(x >= least && x < math.Inf(1)) {
			return false
		}
	}
	return true
}

func part(x float64) bool { return x >= 0 && x <= 1 }

// New returns the model of a hall, or an error if its numbers make no sense.
func New(spec Spec) (*Model, error) {
	if !(spec.Volume > 0) || !finite(0, spec.Volume, spec.Structure.Stores, spec.Structure.Passes, spec.Supply.Stores,
		spec.Supply.Passes) {
		return nil, errors.New("room: a room has a volume above 0, and its structure stores and passes 0 or more")
	}
	for _, p := range []*Plenum{spec.Floor, spec.Ceiling} {
		if p != nil && (!(p.Volume > 0) || !finite(0, p.Volume, p.Leak) || !(spec.UnitsPush > 0) || !finite(0, spec.UnitsPush)) {
			return nil, errors.New("room: a plenum has a volume, and units a pressure that they hold, above 0")
		}
	}
	if spec.Layers < 0 || spec.Layers > MostLayers {
		return nil, fmt.Errorf("room: air has 1 to %d layers", MostLayers)
	}
	if !part(spec.Stack) {
		return nil, errors.New("room: a stack passes up a part of the heat, from 0 to 1")
	}
	m := &Model{spec: spec, layers: max(spec.Layers, 1), inRack: make([][]int, len(spec.Racks)),
		atAisle: make([][]int, len(spec.Aisles))}
	m.floor, m.ceiling = m.layers, m.layers+1
	for i, u := range spec.Units {
		if !(u.Flow > 0) || !finite(0, u.Flow, u.Standing, u.Fan, u.Stores, u.Ramp) {
			return nil, fmt.Errorf("room: unit %d has to move air, and a leak, a fan, a heat store and a ramp of 0 or more", i)
		}
		if err := u.Coil.Check(); err != nil {
			return nil, fmt.Errorf("room: unit %d: %w", i, err)
		}
		if u.Draws < 0 || u.Draws >= m.layers || u.Blows < 0 || u.Blows >= m.layers {
			return nil, fmt.Errorf("room: unit %d draws from and blows into a layer that there is", i)
		}
	}
	for i, a := range spec.Aisles {
		if !(a.Volume > 0) || !finite(0, a.Volume, a.Leak, a.Opening) {
			return nil, fmt.Errorf("room: aisle %d has to have a volume above 0, and gaps of 0 or more", i)
		}
	}
	for i, r := range spec.Racks {
		if err := m.place(i, r); err != nil {
			return nil, err
		}
	}
	for i, machine := range spec.Machines {
		if machine.Rack < 0 || machine.Rack >= len(spec.Racks) {
			return nil, fmt.Errorf("room: machine %d is in no rack that there is", i)
		}
		for _, p := range []edge.Passage{machine.Face.Intake, machine.Face.Total} {
			if !(p.Full > 0 && p.Stops > 0) || !finite(0, p.Full, p.Stops) || !(p.Line >= 0 && p.Line <= 0.95) {
				return nil, fmt.Errorf("room: machine %d has two passages, with a flow and a pressure above 0", i)
			}
		}
		if !part(machine.Face.Misreads) || !finite(0, machine.Gap) {
			return nil, fmt.Errorf("room: machine %d has a sensor that misreads by 0 to 1, and a gap of 0 or more", i)
		}
		part, err := m.parted(machine.Layers)
		if err != nil {
			return nil, fmt.Errorf("room: machine %d: %w", i, err)
		}
		m.parts = append(m.parts, part)
		if over := machine.Above - 1; over != -1 &&
			(over < 0 || over >= len(spec.Machines) || over == i || spec.Machines[over].Rack != machine.Rack) {
			return nil, fmt.Errorf("room: machine %d has another of its rack right above it, or none", i)
		}
		m.inRack[machine.Rack] = append(m.inRack[machine.Rack], i)
	}
	m.spec.Units = append([]Unit(nil), spec.Units...)
	m.spec.Aisles = append([]Aisle(nil), spec.Aisles...)
	m.spec.Racks = append([]Rack(nil), spec.Racks...)
	m.spec.Machines = append([]Machine(nil), spec.Machines...)
	m.order = m.eliminationOrder()
	return m, nil
}

// parted returns the part of a machine in each layer.
func (m *Model) parted(told []float64) ([]float64, error) {
	if told == nil {
		return slices.Repeat([]float64{1 / float64(m.layers)}, m.layers), nil
	}
	sum := 0.0
	for _, x := range told {
		if !part(x) {
			return nil, errors.New("a part of it in a layer is from 0 to 1")
		}
		sum += x
	}
	if len(told) != m.layers || !(math.Abs(sum-1) <= 1e-9) {
		return nil, errors.New("it has a part in each layer, and they make all of it")
	}
	if m.layers == 1 {
		return []float64{1}, nil
	}
	return slices.Clone(told), nil
}

// place notes where a rack stands.
func (m *Model) place(i int, r Rack) error {
	contained := 0
	for _, side := range []struct {
		aisle int
		hot   bool
	}{{r.Cold, false}, {r.Hot, true}} {
		if side.aisle == Open {
			continue
		}
		if side.aisle < 0 || side.aisle >= len(m.spec.Aisles) || m.spec.Aisles[side.aisle].Hot != side.hot {
			return fmt.Errorf("room: rack %d has to breathe from a cold aisle and blow into a hot one, or stand in the open", i)
		}
		if m.spec.Aisles[side.aisle].Contained {
			contained++
		}
		m.atAisle[side.aisle] = append(m.atAisle[side.aisle], i)
	}
	if contained > 1 {
		return fmt.Errorf("room: rack %d stands between two contained aisles, and one of them has to be open", i)
	}
	if !finite(0, r.Leak) || !part(r.HotShare) {
		return fmt.Errorf("room: rack %d has to have a leak of 0 or more, and a share of hot air from 0 to 1", i)
	}
	if r.ByMix && r.HotShare > 0 && r.Cold != Open && (m.spec.Floor == nil || m.spec.Aisles[r.Cold].Opening == 0) {
		return fmt.Errorf("room: rack %d takes its share of hot air by the mix, and nothing supplies "+
			"its cold aisle from a floor", i)
	}
	if r.Door != nil {
		if err := r.Door.check(); err != nil {
			return fmt.Errorf("room: the door of rack %d: %w", i, err)
		}
	}
	return nil
}

// Layers returns the temperatures of the layers of the open room, from the bottom up.
func (s State) Layers() []float64 { return append([]float64{s.Room}, s.Above...) }

// Start returns the state with everything at one temperature.
func (m *Model) Start(temperature float64) State {
	s := State{Room: temperature, Structure: temperature, Supply: temperature, Floor: temperature,
		Ceiling: temperature, Aisles: make([]float64, len(m.spec.Aisles)*m.layers), Doors: make([]float64, len(m.spec.Racks))}
	for i := range s.Aisles {
		s.Aisles[i] = temperature
	}
	for i := range s.Doors {
		s.Doors[i] = temperature
	}
	if m.layers > 1 {
		s.Above = slices.Repeat([]float64{temperature}, m.layers-1)
		s.StructureAbove = slices.Clone(s.Above)
	}
	// The fans of units with a ramp stand, and start with the first step.
	if slices.ContainsFunc(m.spec.Units, func(u Unit) bool { return u.Stores > 0 }) {
		s.Metal = slices.Repeat([]float64{temperature}, len(m.spec.Units))
	}
	if slices.ContainsFunc(m.spec.Units, ramps) {
		s.Speeds = make([]float64, len(m.spec.Units))
	}
	return s
}

func ramps(u Unit) bool { return u.Ramp > 0 }

// speeds returns how fast the fans of the units turn at the end of a step, and nil if all do at once as they are told.
func (m *Model) speeds(s State, in Input, seconds float64) []float64 {
	if !slices.ContainsFunc(m.spec.Units, ramps) {
		return nil
	}
	speeds := make([]float64, len(m.spec.Units))
	for i, u := range m.spec.Units {
		to := 0.0
		if in.Units[i].On {
			to = in.Units[i].Speed
		}
		speeds[i] = to
		if u.Ramp > 0 {
			by := seconds / u.Ramp
			speeds[i] = min(max(to, s.Speeds[i]-by), s.Speeds[i]+by)
		}
	}
	return speeds
}

// turning returns the input with units as the flows have them: what turns moves air, with power or without.
func turning(in Input, speeds []float64) Input {
	if speeds == nil {
		return in
	}
	in.Units = slices.Clone(in.Units)
	for i, speed := range speeds {
		in.Units[i].On, in.Units[i].Speed = speed > 0, speed
	}
	return in
}

// Step returns the state after some seconds in which the input stays as it is, and what went on in them. The flows are settled
// at once, and the temperatures of the output are those at the end. The length of the step is above 0; a shorter one is more
// exact, and none is unstable. Nothing that is given is changed.
func (m *Model) Step(s State, in Input, seconds float64) (State, Output) {
	return m.StepOn(s, in, new(Flows), seconds)
}

// Flows is what a hall's air did for the last input that was given with it, and nothing at first. It is of one model, and many
// may use it at once.
type Flows struct {
	last   atomic.Pointer[solved]
	solved atomic.Int64
}

// solved is the flows of some input. Neither changes once it is kept: in is a copy of its own.
type solved struct {
	in    Input
	flows *flows
}

// Solved returns how often the flows had to be worked out.
func (f *Flows) Solved() int64 { return f.solved.Load() }

// StepOn is Step, with the same bits, for one of many steps. To work out the flows takes most of a step, and they hang on no
// temperature: while fans, doors, aisles and what is in its place stay as they were, those of the last step are taken. The
// flows are a function of the model and of these parts of the input, and all of them are compared, so what is taken is what
// would be worked out.
func (m *Model) StepOn(s State, in Input, last *Flows, seconds float64) (State, Output) {
	blows := turning(in, m.speeds(s, in, seconds))
	was := last.last.Load()
	if was == nil || !blows.blowsAs(was.in) {
		was = &solved{Input{Units: slices.Clone(blows.Units), Opened: slices.Clone(in.Opened),
			Machines: slices.Clone(in.Machines), Doors: slices.Clone(in.Doors), Ports: slices.Clone(in.Ports),
			floorPush: in.floorPush}, m.flows(blows)}
		last.solved.Add(1)
		last.last.Store(was)
	}
	return m.heat(s, in, was.flows, seconds)
}

// blowsAs tells whether two inputs have the same flows. It names all that flows reads.
func (in Input) blowsAs(other Input) bool {
	return in.floorPush == other.floorPush && slices.EqualFunc(in.Ports, other.Ports, Port.flowsAs) &&
		slices.Equal(in.Opened, other.Opened) &&
		slices.EqualFunc(in.Units, other.Units, func(a, b UnitInput) bool { return a.On == b.On && a.Speed == b.Speed }) &&
		slices.EqualFunc(in.Machines, other.Machines, func(a, b MachineInput) bool {
			return a.In == b.In && a.Speed == b.Speed
		}) &&
		slices.EqualFunc(in.Doors, other.Doors, func(a, b DoorInput) bool { return a.Open == b.Open && a.Speed == b.Speed })
}

// Rest returns the state and the output after a long time with an input, and false if there is none, as nothing cools the hall.
// It begins at a state, as what no air passes keeps its temperature.
func (m *Model) Rest(s State, in Input) (State, Output, bool) {
	const long, still = 1e9, 1e-6 // s, K
	flows := m.flows(turning(in, m.speeds(s, in, long)))
	var out Output
	for range 4 {
		before := s
		if s, out = m.heat(s, in, flows, long); apart(before, s) < still {
			return s, out, true
		}
	}
	return s, out, false
}

func apart(a, b State) float64 {
	most := max(math.Abs(a.Room-b.Room), math.Abs(a.Structure-b.Structure), math.Abs(a.Supply-b.Supply),
		math.Abs(a.Floor-b.Floor), math.Abs(a.Ceiling-b.Ceiling))
	for i := range a.Aisles {
		most = max(most, math.Abs(a.Aisles[i]-b.Aisles[i]))
	}
	for i := range a.Doors {
		most = max(most, math.Abs(a.Doors[i]-b.Doors[i]))
	}
	for i := range a.Metal {
		most = max(most, math.Abs(a.Metal[i]-b.Metal[i]))
	}
	for i := range a.Above {
		most = max(most, math.Abs(a.Above[i]-b.Above[i]), math.Abs(a.StructureAbove[i]-b.StructureAbove[i]))
	}
	return most
}
