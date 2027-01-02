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
	Floor    float64 `json:"floor"`    // C that the pod reckoned with
	Aisle    float64 `json:"aisle"`    // C of its bottom layer, of what goes back into the floor if any does
	Room     Beside  `json:"room"`     // what it does to the open room
	// What it does to the aisles that it shares.
	Shared []Beside `json:"shared,omitempty"`
}

// Beside is what a pod does to the open room, or to an aisle that it shares. Its lists are by layer, from the bottom up.
type Beside struct {
	In          []float64 `json:"in"`                 // m3/s that come into it
	Above       []float64 `json:"above"`              // W that come with that, over air of the temperature Temperature
	Temperature []float64 `json:"temperature"`        // C that the pod reckoned with
	Takes       []float64 `json:"takes"`              // m3/s that it takes out
	Still       []float64 `json:"still"`              // m3/s of In that still air changes, which carries none through
	Breathes    float64   `json:"breathes,omitempty"` // m3/s that its machines take in at this aisle, some of it round the rack
}

// Shared is what an aisle that a pod shares is like.
type Shared struct {
	Temperature []float64 `json:"temperature"` // C, by layer
	Enough      float64   `json:"enough"`      // what the floor supplies to it as a part of what machines breathe there
}

// Reply is what a hall is like for a pod.
type Reply struct {
	FloorPush float64   `json:"floorPush"` // Pa
	Floor     float64   `json:"floor"`     // C. That of the bottom of the room where there is no floor
	Room      []float64 `json:"room"`      // C, by layer
	Took      float64   `json:"took"`      // W, the net heat that the hall reckoned to have from the pod
	// The aisles that the pod shares.
	Shared []Shared `json:"shared,omitempty"`
}

// from is the temperature of the air that a pod has through its tiles, or gives back to them, with that of the floor.
func (p Port) from(floor float64) float64 {
	if p.Supplied > 0 {
		return floor
	}
	return p.Aisle
}

// Gives is the net heat that a pod gives its hall, W: of what Took is to be. The air through the tiles is reckoned at the
// bottom layer of the room, and what goes from there to another layer or a shared aisle, or comes from it, at that one.
func (p Port) Gives() float64 {
	const k = edge.AirPerDegree
	bottom := p.Room.Temperature[0]
	heat := p.Room.Above[0] + float64(float64(k*p.Supplied)*(bottom-p.from(p.Floor)))
	add := func(b Beside, l int) {
		heat += b.Above[l] + float64(float64(k*(b.In[l]-b.Takes[l]))*(b.Temperature[l]-bottom))
	}
	for l := 1; l < len(p.Room.In); l++ {
		add(p.Room, l)
	}
	for _, b := range p.Shared {
		for l := range b.In {
			add(b, l)
		}
	}
	return heat
}

// Warmed returns the port with some more heat for the room, W, in all layers alike. Nothing that is given is changed.
func (p Port) Warmed(watts float64) Port {
	p.Room.Above = slices.Clone(p.Room.Above)
	for l := range p.Room.Above {
		p.Room.Above[l] += watts / float64(len(p.Room.Above))
	}
	return p
}

// supplying returns the port with another flow through the tiles than the pod reckoned with. The difference goes to the room:
// over the top of an open aisle, and through the gaps of a closed one at any height.
func (p Port) supplying(supplied float64) Port {
	const k = edge.AirPerDegree
	more, from := supplied-p.Supplied, p.Floor
	if supplied < 0 {
		from = p.Aisle
	}
	p.Supplied = supplied
	room := p.Room
	room.In, room.Takes, room.Above = slices.Clone(room.In), slices.Clone(room.Takes), slices.Clone(room.Above)
	n := len(room.In)
	for l := range n {
		d := more / float64(n)
		if p.Inner == 0 && p.Square == 0 {
			if l < n-1 {
				continue
			}
			d = more
		}
		if room.In[l] += d; room.In[l] < 0 {
			room.Takes[l] -= room.In[l]
			room.In[l] = 0
		}
		room.Above[l] += float64(float64(k*d) * (from - room.Temperature[l]))
	}
	if n == 1 { // a hall of one layer counts no less as coming into its room than comes through the tiles
		room.In[0] = max(room.In[0], supplied)
	}
	p.Room = room
	return p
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

// ports brings in what the pods do, and returns each with the flow through its tiles that the hall found.
func (m *Model) ports(b *balance, in Input, f *flows) []Port {
	const k = edge.AirPerDegree
	all := make([]Port, len(in.Ports))
	for i, p := range in.Ports {
		p = p.supplying(f.ports[i])
		if m.spec.Floor != nil {
			b.gains[m.floor] -= p.Supplied
			if back := -p.Supplied; back > 0 {
				b.lines[m.floor][m.floor] += float64(back * k)
				b.heat[m.floor] += float64(float64(back*k) * p.Aisle)
			}
		}
		m.beside(b, Open, p.Room)
		for n, its := range p.Shared {
			m.beside(b, in.Shares[i][n], its)
		}
		all[i] = p
	}
	return all
}

// beside brings in what a pod does to the room, or to an aisle.
func (m *Model) beside(b *balance, aisle int, its Beside) {
	const k = edge.AirPerDegree
	for l := range m.layers {
		at := m.zone(aisle, l)
		b.lines[at][at] += float64(k * its.In[l])
		b.heat[at] += float64(float64(k*its.In[l])*its.Temperature[l]) + its.Above[l]
		b.gains[at] += its.In[l] - its.Takes[l]
		b.still[at] += float64(k * its.Still[l])
	}
}

// took is the net heat that a hall has from a pod, reckoned as Gives is, with the temperatures at the end of the step. room and
// aisles are those of the hall, by layer, and shares has which aisles the pod shares.
func (p Port) took(room []float64, floor float64, aisles []float64, shares []int) float64 {
	const k = edge.AirPerDegree
	its, n := p.Room, len(room)
	heat := its.Above[0] + float64(float64(k*its.In[0])*its.Temperature[0]) - float64(float64(k*(its.In[0]-p.Supplied))*room[0]) -
		float64(float64(k*p.Supplied)*p.from(floor))
	add := func(b Beside, l int, at float64) {
		heat += b.Above[l] + float64(float64(k*b.In[l])*b.Temperature[l]) - float64(float64(k*b.Takes[l])*at) -
			float64(float64(k*(b.In[l]-b.Takes[l]))*room[0])
	}
	for l := 1; l < n; l++ {
		add(its, l, room[l])
	}
	for i, b := range p.Shared {
		for l := range n {
			add(b, l, aisles[shares[i]*n+l])
		}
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
// step may be tried again with another reply. The reply has to be one that the pod knows.
func (p *Pod) Step(s State, in Input, hall Reply, last *Flows, seconds float64) (State, Output, Port) {
	n := p.m.layers
	s.Room, s.Floor, in.floorPush = hall.Room[0], hall.Floor, hall.FloorPush
	if n > 1 {
		s.Above = slices.Clone(hall.Room[1:])
	}
	s.Aisles, in.shared = slices.Clone(s.Aisles), hall.Shared
	for i, a := range p.m.shared {
		copy(s.Aisles[a*n:(a+1)*n], hall.Shared[i].Temperature)
	}
	next, out := p.m.StepOn(s, in, last, seconds)
	port := Port{Room: out.gives[0], Floor: hall.Floor, Aisle: hall.Room[0], Shared: out.gives[1:]}
	if len(port.Shared) == 0 {
		port.Shared = nil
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

// Knows tells whether a reply has the lists of this pod: a temperature for each layer of the room, and of each aisle that it
// shares.
func (p *Pod) Knows(hall Reply) bool {
	n := p.m.layers
	return len(hall.Room) == n && len(hall.Shared) == len(p.m.shared) &&
		!slices.ContainsFunc(hall.Shared, func(s Shared) bool { return len(s.Temperature) != n })
}

// Makes tells whether a port has the lists of this pod.
func (p *Pod) Makes(port Port) bool {
	other := func(b Beside) bool {
		n := p.m.layers
		return len(b.In) != n || len(b.Above) != n || len(b.Temperature) != n || len(b.Takes) != n || len(b.Still) != n
	}
	return len(port.Shared) == len(p.m.shared) && !other(port.Room) && !slices.ContainsFunc(port.Shared, other)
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

// given is what the lines of a place in a balance say that a pod gives to it, which is the hall's. It is taken before the
// lines are fixed, and ends once the temperatures of the other zones are known.
type given struct {
	Beside
	zones []int
	lines [][]float64
	heat  []float64
}

// fix has the zones of a hall keep the temperatures that a pod was told. What it gives is that of the room, and of the aisles
// that it shares.
func (m *Model) fix(b *balance, before []float64) []given {
	places := append([]int{Open}, m.shared...)
	all, fixed := make([]given, len(places)), []int{m.floor}
	n := m.layers
	for i, place := range places {
		cells := make([]float64, 6*n)
		g := &all[i]
		g.Beside = Beside{In: cells[:n:n], Above: cells[n : 2*n : 2*n], Temperature: cells[2*n : 3*n : 3*n],
			Takes: cells[3*n : 4*n : 4*n], Still: cells[4*n : 5*n : 5*n]}
		g.heat = cells[5*n:]
		for l := range n {
			z := m.zone(place, l)
			g.zones, g.lines, g.heat[l] = append(g.zones, z), append(g.lines, slices.Clone(b.lines[z])), b.heat[z]
			g.In[l] = b.lines[z][z] / edge.AirPerDegree
			g.Takes[l] = g.In[l] - b.gains[z]
			g.Still[l] = b.still[z] / edge.AirPerDegree
		}
		fixed = append(fixed, g.zones...)
	}
	for _, z := range fixed {
		clear(b.lines[z])
		b.lines[z][z], b.heat[z] = 1, before[z]
	}
	return all
}

func (g *given) settle(now []float64) Beside {
	for l, z := range g.zones {
		g.Temperature[l], g.Above[l] = now[z], g.heat[l]
		for zone, by := range g.lines[l] {
			g.Above[l] -= float64(by * now[zone])
		}
	}
	return g.Beside
}
