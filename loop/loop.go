// SPDX-License-Identifier: Apache-2.0

// Package loop works out a loop of coolant: pumps push it through trays, side by side in racks, and an exchanger passes its heat
// to the water of the facility. docs/math/loop.md has the equations, what they were compared with, and what speaks against them.
//
// It has no clock, and knows branches by their numbers alone. Temperatures are in C, flows in m3/s, pressures in Pa.
package loop

import (
	"errors"
	"fmt"
	"math"

	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/internal/num"
	"github.com/sineferro/updraft/internal/root"
)

// Direct is the manifold of a branch that hangs on none.
const Direct = -1

// Path is something that coolant passes, by one point of it: the pressure Drop that a Flow costs. The zero value costs nothing.
type Path struct{ Flow, Drop float64 }

// Pump is one of the pumps, which are alike. At full speed it gives Head without a flow, and Falls less at the flow At.
type Pump struct{ Head, Falls, At float64 }

// Spec says what a loop is made of. Input and output go by the same numbers.
type Spec struct {
	Stores    float64 // of the coolant, J/(m3 K)
	Volume    float64 // of the coolant, m3. Half of it is on the way to the branches, and half on the way back
	Exponent  float64 // of the flow in the drop of every path, 1 to 2
	Pump      Pump
	Pumps     int
	InSeries  bool // or side by side, each with a valve that lets nothing back
	Unit      Path // from the pumps to where the pressure is held: the exchanger and a filter
	Common    Path // what all branches share beyond that
	Manifolds []Path
	Branches  []int               // the manifold of each, or Direct. A branch is a tray, a door, or what else is cooled
	Exchanger exchanger.Exchanger // the coolant is its hot side
	Chills    bool                // it has chillers in place of the exchanger, see Input.Chill
}

// Hold is what the control of the pumps holds.
type Hold int

// The pumps hold one of these as long as they can, and run at full speed when they cannot.
const (
	Speed    Hold = iota // a part of the full speed, 0 to 1
	Pressure             // across all that lies beyond Unit
	Flow
)

// Input is what a loop is told for a step. Nothing of it is kept.
type Input struct {
	Running  int // pumps
	Hold     Hold
	Held     float64         // what is held
	Passes   []float64       // of each branch, m3/s at a drop of 1 kPa, as edge.Branch has it. 0 if it is pulled or shut
	Heat     []float64       // that each branch gave to the coolant, W, as edge.Branch has it
	Facility exchanger.Fluid // the water that comes to the exchanger
	Chill    float64         // W that the chillers take out at most, if it has those
	Set      float64         // of what goes to the branches, C
	DewPoint float64         // of the air at the branches, C
}

// State is the temperatures of the two halves of the coolant.
type State struct {
	Supply float64 `json:"supply"`
	Return float64 `json:"return"`
}

// Output is what went on during a step. The temperatures are in the state.
type Output struct {
	Flow     float64   // of all branches together
	Branches []float64 // flow of each
	Speed    float64   // of the pumps that run, 0 to 1
	Push     float64   // of the pumps
	Beyond   float64   // the part of Push that is left beyond Unit
	Heat     float64   // to the facility, or into the chillers, W
	// Cooled is what leaves the chillers or the exchanger, C, and the supply where nothing flows. A saved output has no use for
	// it.
	Cooled    float64         `json:"-"`
	Far       exchanger.Fluid // that took it: the facility's water as it came
	FarReturn float64         // C, of all of that water as it leaves. It says nothing if none flows
	Wet       bool            // the supply is below the dew point, so water forms on what is cold
	// Longest is how long a step may be so that devices that are stepped apart from the loop do not swing with it: in it a
	// quarter of the coolant that goes to them is replaced. +Inf without a flow.
	Longest float64
}

// AboveDew is by how much the supply is held above the dew point, K.
const AboveDew = 2

// Model is a loop. It does not change, and may be used by many at once.
type Model struct {
	spec         Spec
	unit, common float64   // Pa/(m3/s)^Exponent
	manifolds    []float64 // the same
}

// New returns the model of a loop, or an error if its numbers make no sense.
func New(spec Spec) (*Model, error) {
	above := func(x float64) bool { return x > 0 && x < math.Inf(1) }
	switch p := spec.Pump; {
	case !above(spec.Stores) || !above(spec.Volume):
		return nil, errors.New("loop: the coolant stores heat and has a volume, both above 0")
	case !(spec.Exponent >= 1 && spec.Exponent <= 2):
		return nil, errors.New("loop: the exponent of the flow is from 1 to 2")
	case !above(p.Head) || !above(p.At) || !(p.Falls >= 0 && p.Falls <= p.Head) || spec.Pumps < 1:
		return nil, errors.New("loop: there is a pump, with a head above 0 that falls by no more than itself at a flow above 0")
	case len(spec.Branches) == 0:
		return nil, errors.New("loop: a loop has a branch")
	}
	if err := spec.Exchanger.Check(); err != nil && !spec.Chills {
		return nil, fmt.Errorf("loop: %w", err)
	}
	m := &Model{spec: spec, manifolds: make([]float64, len(spec.Manifolds))}
	resists := func(p Path) (float64, bool) {
		if p == (Path{}) {
			return 0, true
		}
		return p.Drop / num.Pow(p.Flow, spec.Exponent), above(p.Drop) && above(p.Flow)
	}
	var good [2]bool
	m.unit, good[0] = resists(spec.Unit)
	m.common, good[1] = resists(spec.Common)
	if !good[0] || !good[1] {
		return nil, errors.New("loop: a path has a drop above 0 at a flow above 0, or is left out")
	}
	for i, p := range spec.Manifolds {
		r, ok := resists(p)
		if !ok {
			return nil, fmt.Errorf("loop: manifold %d has a drop above 0 at a flow above 0, or none", i)
		}
		m.manifolds[i] = r
	}
	for i, manifold := range spec.Branches {
		if manifold < Direct || manifold >= len(spec.Manifolds) {
			return nil, fmt.Errorf("loop: branch %d is on no manifold that there is", i)
		}
	}
	m.spec.Branches = append([]int(nil), spec.Branches...)
	return m, nil
}

// Start returns the state with all coolant at one temperature.
func (m *Model) Start(temperature float64) State {
	return State{Supply: temperature, Return: temperature}
}

// divide returns the part of the flow that each branch gets, and what all beyond Unit resists, +Inf if nothing is open.
//
// With one exponent a for all, paths side by side add their y = r^(-1/a), and paths in a row their r. So the shares do not depend
// on the flow.
func (m *Model) divide(passes []float64) (shares []float64, resists float64) {
	a := m.spec.Exponent
	at1Pa := num.Pow(1000, -1/a)
	in := make([]float64, len(m.manifolds)) // y of the branches of each
	shares = make([]float64, len(passes))
	for i, manifold := range m.spec.Branches {
		shares[i] = float64(passes[i] * at1Pa)
		if manifold != Direct {
			in[manifold] += shares[i]
		}
	}
	whole, all := make([]float64, len(in)), 0.0
	for r, y := range in {
		if y > 0 {
			whole[r] = num.Pow(m.manifolds[r]+num.Pow(y, -a), -1/a)
			all += whole[r]
		}
	}
	for i, manifold := range m.spec.Branches {
		if manifold == Direct {
			all += shares[i]
		}
	}
	if !(all > 0) {
		return make([]float64, len(passes)), math.Inf(1)
	}
	for i, manifold := range m.spec.Branches {
		if manifold != Direct && in[manifold] > 0 {
			shares[i] = float64(shares[i] / in[manifold] * whole[manifold])
		}
		shares[i] /= all
	}
	return shares, m.common + num.Pow(all, -a)
}

// pump returns the flow and the speed of the pumps, for what lies beyond Unit.
func (m *Model) pump(in Input, beyond float64) (passes, speed float64) {
	running := float64(min(in.Running, m.spec.Pumps))
	if !(running > 0) || !(in.Held > 0) || math.IsInf(beyond, 1) {
		return 0, 0
	}
	a, all := m.spec.Exponent, m.unit+beyond
	head, falls := m.spec.Pump.Head, m.spec.Pump.Falls/float64(m.spec.Pump.At*m.spec.Pump.At)
	if m.spec.InSeries {
		head, falls = float64(head*running), float64(falls*running)
	} else {
		falls /= float64(running * running)
	}
	speed = 1
	switch in.Hold {
	case Speed:
		speed = min(in.Held, 1)
	case Pressure:
		passes = num.Pow(in.Held/beyond, 1/a)
	case Flow:
		passes = in.Held
	}
	if passes > 0 {
		speed = math.Sqrt((float64(all*num.Pow(passes, a)) + float64(falls*float64(passes*passes))) / head)
		if speed <= 1 {
			return passes, speed
		}
		speed = 1
	}
	// At a given speed the pumps give less the more flows, and the paths take more.
	head = float64(head * float64(speed*speed))
	most := num.Pow(head/all, 1/a)
	if falls > 0 {
		most = min(most, math.Sqrt(head/falls))
	}
	part := root.Rising(func(part float64) (value, slope float64) {
		paths := float64(all*num.Pow(float64(part*most), a)) / head
		pumps := float64(float64(falls*float64(most*most)) / head * float64(part*part))
		return paths + pumps - 1, (float64(a*paths) + float64(2*pumps)) / part
	}, 0, 1, 1, 1e-15)
	return float64(part * most), speed
}

// Step returns the state after some seconds in which the input stays as it is, and what went on in them. The flow is settled at
// once. The branches had the heat to say, so a branch is given the supply of the state before, and the loop adds just what it
// reports. A step of any length keeps the balance of heat; see Longest for how long it may be. Nothing that is given is changed.
func (m *Model) Step(s State, in Input, seconds float64) (State, Output) {
	shares, beyond := m.divide(in.Passes)
	out := Output{Branches: shares, Longest: math.Inf(1)}
	out.Flow, out.Speed = m.pump(in, beyond)
	for i := range shares {
		shares[i] = float64(shares[i] * out.Flow)
	}
	if out.Flow > 0 {
		power := num.Pow(out.Flow, m.spec.Exponent)
		out.Push, out.Beyond = float64((m.unit+beyond)*power), float64(beyond*power)
		out.Longest = float64(m.spec.Volume/8) / out.Flow
	}
	heat := 0.0
	for _, watts := range in.Heat {
		heat += watts
	}
	hot := exchanger.Of(out.Flow, m.spec.Stores)
	keeps := float64(float64(m.spec.Volume/2)*m.spec.Stores) / seconds
	// Both halves are mixed, and the temperatures are those at the end of the step:
	//	keeps (return - before) = heat + hot (supply - return)
	//	keeps (supply - before) = hot (cooled - supply)
	ofCooled := hot.Heat / (keeps + hot.Heat)
	supplyStill := float64(keeps / (keeps + hot.Heat) * s.Supply)
	still := (float64(keeps*s.Return) + heat + float64(hot.Heat*supplyStill)) / (keeps + hot.Heat)
	next := State{Supply: s.Supply, Return: still}
	out.Cooled = s.Supply
	if hot.Heat > 0 {
		set, follows := max(in.Set, in.DewPoint+AboveDew), float64(ofCooled*ofCooled)
		var leaves float64
		if m.spec.Chills {
			next.Return, leaves = chilled(still, follows, set, in.Chill/hot.Heat)
		} else {
			water := exchanger.Of(in.Facility.Flow, exchanger.Water)
			cooled := exchanger.Cooled{Heat: hot.Heat, Set: set,
				Full: exchanger.Line{Part: m.spec.Exchanger.Passes(hot, water) / hot.Heat, To: in.Facility.Temperature}}
			next.Return = exchanger.Settle(still, follows, []exchanger.Cooled{cooled})
			leaves = cooled.Out(next.Return)
		}
		next.Supply, out.Cooled = supplyStill+float64(ofCooled*leaves), leaves
		out.Heat = float64(hot.Heat * (next.Return - leaves))
	}
	out.Wet, out.Far = next.Supply < in.DewPoint, in.Facility
	if in.Facility.Flow > 0 {
		out.FarReturn = in.Facility.Temperature + out.Heat/float64(in.Facility.Flow*exchanger.Water)
	}
	return next, out
}

// chilled returns the temperature t = still + follows leaves that comes back to chillers, and what leaves them: set, or what they
// can do if they cool the flow by no more than most, in K.
func chilled(still, follows, set, most float64) (comes, leaves float64) {
	if comes = (still - float64(follows*most)) / (1 - follows); comes-most > set {
		return comes, comes - most
	}
	if comes = still + float64(follows*set); comes > set {
		return comes, set
	}
	comes = still / (1 - follows) // it is colder than set already
	return comes, comes
}

// Rest returns the state and the output after a long time with an input, and false if there is none, as nothing cools the loop.
func (m *Model) Rest(s State, in Input) (State, Output, bool) {
	const long, still = 1e9, 1e-6 // s, K
	var out Output
	for range 4 {
		before := s
		s, out = m.Step(s, in, long)
		if math.Abs(s.Supply-before.Supply) < still && math.Abs(s.Return-before.Return) < still {
			return s, out, true
		}
	}
	return s, out, false
}

// DewPoint returns the temperature at which water forms from air of a relative humidity in percent, above 0. It holds from -40
// to 50 C.
func DewPoint(temperature, humidity float64) float64 {
	g := num.Log(humidity/100) + float64(17.625*temperature)/(243.04+temperature)
	return float64(243.04*g) / (17.625 - g)
}
