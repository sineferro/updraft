// SPDX-License-Identifier: Apache-2.0

package room

import (
	"errors"
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
)

// A hall may be worked out in parts. A pod is a cold aisle with the racks that breathe from it, or racks alone, and the hall is
// all else: it has the floor, the units, the open room, and the open aisles that a pod shares with others. Within a step they
// tell each other what follows, more than once if need be: see docs/math/room.md.

// Port is what a pod does to its hall. The flow through the tiles is the hall's to find, as it hangs on what all others take,
// so the pod gives a curve for what lies behind them: with a flow Q its aisle has the push Inner Q + Square Q |Q|, and as much
// more as it takes for it to have Push at Supplied.
type Port struct {
	Supplied float64 `json:"supplied"` // m3/s that the pod reckoned with, from the floor
	Opening  float64 `json:"opening"`  // of its tiles, m3/s at 1 Pa
	Push     float64 `json:"push"`     // of its aisle, Pa
	Inner    float64 `json:"inner"`    // Pa/(m3/s). 0, as Square, while the aisle is open to the room
	Square   float64 `json:"square"`   // Pa/(m3/s)2
	Out      float64 `json:"out"`      // m3/s that go into the room. What is more than Supplied has come from it
	Above    float64 `json:"above"`    // W into the room, over air of the temperature Room
	Room     float64 `json:"room"`     // C that the pod reckoned with
	Floor    float64 `json:"floor"`    // the same
	Aisle    float64 `json:"aisle"`    // C, of what goes back into the floor if any does
	// What it does to the aisles that it shares.
	Shared []Beside `json:"shared,omitempty"`
}

// Beside is what a pod does to an aisle that it shares.
type Beside struct {
	In          float64 `json:"in"`          // m3/s that come into it
	Above       float64 `json:"above"`       // W that come with that, over air of the temperature Temperature
	Temperature float64 `json:"temperature"` // C that the pod reckoned with
	Takes       float64 `json:"takes"`       // m3/s that it takes out
	Breathes    float64 `json:"breathes"`    // m3/s that its machines take in at this aisle, some of it round the rack
}

// Shared is what an aisle that a pod shares is like.
type Shared struct {
	Temperature float64 `json:"temperature"` // C
	Enough      float64 `json:"enough"`      // what the floor supplies to it as a part of what machines breathe there
}

// Reply is what a hall is like for a pod.
type Reply struct {
	FloorPush float64 `json:"floorPush"` // Pa
	Floor     float64 `json:"floor"`     // C. That of the room where there is no floor
	Room      float64 `json:"room"`      // C
	Took      float64 `json:"took"`      // W, the net heat that the hall reckoned to have from the pod
	// The aisles that the pod shares.
	Shared []Shared `json:"shared,omitempty"`
}

// Gives is the net heat that a pod gives its hall, W: of what Took is to be.
func (p Port) Gives() float64 {
	from := p.Aisle
	if p.Supplied > 0 {
		from = p.Floor
	}
	const k = edge.AirPerDegree
	heat := p.Above + float64(float64(k*p.Supplied)*(p.Room-from))
	for _, b := range p.Shared { // what it takes there comes back into the room, or the other way round
		heat += b.Above + float64(float64(k*(b.In-b.Takes))*(b.Temperature-p.Room))
	}
	return heat
}

// takes returns what a pod takes from a floor of some push, and how fast that rises: the tiles pass Opening sqrt(push - that of
// the aisle), and that of the aisle goes by the curve.
func (p Port) takes(push float64) (passes, slope float64) {
	if p.Opening == 0 {
		return 0, 0
	}
	d, square := push-p.still(), p.Square+1/float64(p.Opening*p.Opening)
	if d != 0 {
		root := math.Sqrt(float64(p.Inner*p.Inner) + float64(float64(4*math.Abs(d))*square))
		passes = float64(2*d) / (p.Inner + root)
	}
	return passes, 1 / max(p.Inner+float64(float64(2*math.Abs(passes))*square), 1e-9)
}

// still is the push of the floor at which nothing passes the tiles.
func (p Port) still() float64 {
	return p.Push - float64(p.Supplied*p.Inner) - float64(float64(p.Supplied*math.Abs(p.Supplied))*p.Square)
}

// flowsAs tells whether two ports have the same curve.
func (p Port) flowsAs(o Port) bool {
	return p.Supplied == o.Supplied && p.Opening == o.Opening && p.Push == o.Push && p.Inner == o.Inner &&
		p.Square == o.Square
}

// ports brings in what the pods do, and returns for each the flow into the room and the heat over air of its temperature.
func (m *Model) ports(b *balance, in Input, f *flows) []Port {
	const k = edge.AirPerDegree
	all := make([]Port, len(in.Ports))
	for i, p := range in.Ports {
		more, from := f.ports[i]-p.Supplied, p.Floor
		if f.ports[i] < 0 {
			from = p.Aisle
		}
		p.Supplied = f.ports[i]
		p.Above += float64(float64(k*more) * (from - p.Room))
		p.Out = max(p.Out+more, p.Supplied, 0)
		if m.spec.Floor != nil {
			b.gains[m.floor] -= p.Supplied
			if back := -p.Supplied; back > 0 {
				b.lines[m.floor][m.floor] += float64(back * k)
				b.heat[m.floor] += float64(float64(back*k) * p.Aisle)
			}
		}
		b.lines[open][open] += float64(k * p.Out)
		b.heat[open] += float64(float64(k*p.Out)*p.Room) + p.Above
		for n, its := range p.Shared {
			at := m.zone(in.Shares[i][n], 0)
			b.lines[at][at] += float64(k * its.In)
			b.heat[at] += float64(float64(k*its.In)*its.Temperature) + its.Above
			b.gains[at] += its.In - its.Takes
		}
		all[i] = p
	}
	return all
}

// took is the net heat that a hall has from a pod, with the temperatures at the end of the step. aisles are those of a room, and
// shares has which of them the pod shares.
func (p Port) took(room, floor float64, aisles []float64, shares []int) float64 {
	const k = edge.AirPerDegree
	from := p.Aisle
	if p.Supplied > 0 {
		from = floor
	}
	heat := p.Above + float64(float64(k*p.Out)*p.Room) - float64(float64(k*(p.Out-p.Supplied))*room) -
		float64(float64(k*p.Supplied)*from)
	for n, b := range p.Shared {
		heat += b.Above + float64(float64(k*b.In)*b.Temperature) - float64(float64(k*b.Takes)*aisles[shares[n]]) -
			float64(float64(k*(b.In-b.Takes))*room)
	}
	return heat
}

// Pod is some racks, mostly with the cold aisle that they stand at, in a hall that is worked out elsewhere. Like a Model it does
// not change.
type Pod struct {
	m    *Model
	cold bool // aisle 0 is its own cold one
}

// NewPod returns a pod. Its aisle 0 may be a cold one of its own, and it may have hot ones of its own that nothing closes.
// shared are those aisles that are the hall's, as others stand there too or as the hall supplies them: nothing closes these
// either. It has no units, and its floor says only whether there is one.
func NewPod(spec Spec, shared []int) (*Pod, error) {
	if len(spec.Racks) == 0 && len(spec.Aisles) == 0 || len(spec.Units) > 0 || spec.Ceiling != nil ||
		spec.Structure != (Structure{}) || spec.Supply != (Structure{}) {
		return nil, errors.New("room: a pod has racks or a cold aisle, and neither units nor a structure")
	}
	if spec.Layers > 1 {
		return nil, errors.New("room: a pod has one layer")
	}
	cold := false
	for i, a := range spec.Aisles {
		switch {
		case slices.Contains(shared, i):
			if a.Contained {
				return nil, errors.New("room: an aisle that a pod shares is open to the room")
			}
		case i == 0 && !a.Hot:
			cold = true
		case !cold || !a.Hot || a.Contained:
			return nil, errors.New("room: a pod has one cold aisle of its own, and its hot ones are open to the room")
		}
	}
	m, err := New(spec)
	if err != nil {
		return nil, err
	}
	m.pod, m.shared = true, slices.Clone(shared)
	return &Pod{m, cold}, nil
}

// Step is StepOn for a pod, by what its hall said, and says what the pod does to that. Nothing that is given is changed, so a
// step may be tried again with another reply.
func (p *Pod) Step(s State, in Input, hall Reply, last *Flows, seconds float64) (State, Output, Port) {
	s.Room, s.Floor, in.floorPush = hall.Room, hall.Floor, hall.FloorPush
	s.Aisles, in.shared = slices.Clone(s.Aisles), hall.Shared
	for n, a := range p.m.shared {
		s.Aisles[a] = hall.Shared[n].Temperature
	}
	next, out := p.m.StepOn(s, in, last, seconds)
	port := Port{Out: out.gives[0].In, Above: out.gives[0].Above, Room: hall.Room, Floor: hall.Floor, Aisle: hall.Room}
	for _, gives := range out.gives[1:] {
		port.Shared = append(port.Shared, gives.Beside)
	}
	if !p.cold {
		return next, out, port
	}
	aisle, at := p.m.spec.Aisles[0], out.Aisles[0]
	port.Supplied, port.Opening, port.Push, port.Aisle = at.Supplied, aisle.Opening, at.Push, next.Aisles[0]
	if p.m.closed(in, 0) {
		v := p.m.solver(in)
		if _, rises := v.leaves(0, at.Push); v.escapes[0] {
			alone, _ := v.leaves(0, 0)
			port.Inner, port.Square = bent(at.Supplied, at.Push, 1/rises, alone)
		} else {
			port.Opening = 0
		}
	}
	return next, out, port
}

// leaves returns what leaves a closed aisle at a push, to its racks and through its gaps, and how fast that rises.
func (v *solver) leaves(a int, push float64) (sum, slope float64) {
	sum, slope = gap(v.m.spec.Aisles[a].Leak, push)
	for _, r := range v.m.atAisle[a] {
		passes, more := v.rack(r, push)
		sum, slope = sum+passes, slope+more
	}
	return sum, slope
}

// bent returns the two numbers of the curve that has a push at a flow, rises there as it should, and has no push at the flow
// that the machines move alone. Gaps alone make a square, which it meets, and a line falls short of near 0. It always rises.
func bent(flow, push, rises, alone float64) (inner, square float64) {
	far := flow - alone
	under := float64(flow*math.Abs(flow)) - float64(alone*math.Abs(alone)) - float64(float64(2*math.Abs(flow))*far)
	if under != 0 {
		square = (push - float64(rises*far)) / under
	}
	if !(square > 0 && square < 1e12) {
		return rises, 0
	}
	if inner = rises - float64(float64(2*square)*math.Abs(flow)); inner < 0 {
		return 0, rises / float64(2*math.Abs(flow))
	}
	return inner, square
}

// given is what the line of a zone in a balance says that a pod gives to it, which is the hall's: how much air comes into it, and
// the heat over air of its temperature. It is taken before the line is fixed, and ends once the temperatures of the other zones
// are known.
type given struct {
	Beside
	zone int
	line []float64
	heat float64
}

// fix has the zones of a hall keep the temperatures that a pod was told. What it gives is that of the room, and of the aisles
// that it shares.
func (m *Model) fix(b *balance, before []float64) []given {
	zones := []int{open}
	for _, a := range m.shared {
		zones = append(zones, m.zone(a, 0))
	}
	all := make([]given, len(zones))
	for n, z := range zones {
		all[n] = given{zone: z, line: slices.Clone(b.lines[z]), heat: b.heat[z]}
		all[n].In = b.lines[z][z] / edge.AirPerDegree
		all[n].Takes = all[n].In - b.gains[z]
	}
	for _, z := range append(zones, m.floor) {
		clear(b.lines[z])
		b.lines[z][z], b.heat[z] = 1, before[z]
	}
	return all
}

func (g *given) settle(now []float64) {
	g.Temperature, g.Above = now[g.zone], g.heat
	for zone, by := range g.line {
		g.Above -= float64(by * now[zone])
	}
}
