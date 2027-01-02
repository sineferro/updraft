// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/loop"
	"github.com/sineferro/updraft/room"
)

// pod is a Pod with its things by their numbers.
type pod struct {
	name    string
	room    int  // or none
	aisle   int  // in the room, or none
	all     bool // it has all of the room
	racks   []int
	devices []int // those of its racks too
}

// pods finds what each pod has. Nothing of a plant that is worked out whole goes by them.
func (c *compiler) pods() error {
	all, err := eachWithout("{} ", "/pods", c.plant.Pods) // a name may say its hall, as hall/p1
	if err != nil {
		return err
	}
	racks, devices, rooms := map[int]string{}, map[int]string{}, map[[2]int]string{}
	for _, e := range all {
		p, err := c.m.pod(e)
		if err != nil {
			return fmt.Errorf("/pods/%s%w", e.name, err)
		}
		at := [2]int{p.room, p.aisle}
		if other, taken := rooms[at]; taken && p.aisle != none {
			return fmt.Errorf("/pods/%s/aisle: it is that of %s too, and an aisle cannot lie in two pods", e.name, other)
		}
		rooms[at] = e.name
		for _, i := range p.racks {
			if other, taken := racks[i]; taken {
				return fmt.Errorf("/pods/%s/of: %s is in %s too", e.name, c.m.racks[i].name, other)
			}
			racks[i] = e.name
		}
		for _, i := range p.devices {
			if other, taken := devices[i]; taken {
				return fmt.Errorf("/pods/%s/of: %s is in %s too", e.name, c.m.devices[i].name, other)
			}
			devices[i] = e.name
		}
		c.m.pods = append(c.m.pods, p)
	}
	return nil
}

func (m *Model) pod(e entry[Pod]) (p pod, err error) {
	p = pod{name: e.name, room: none, aisle: none, all: e.spec.Room != ""}
	open := e.spec.Aisle == "" && !p.all
	switch {
	case e.spec.Aisle != "" && p.all:
		return p, errors.New(": it has either an aisle or a room")
	case open:
	case p.all:
		if p.room, err = m.byRoom.find("room", numbered(e.spec.Room, e.number)); err != nil {
			return p, fmt.Errorf("/room: %w", err)
		}
	default:
		var name string
		if p.room, name, err = m.inRoom(numbered(e.spec.Aisle, e.number)); err == nil {
			p.aisle, err = m.rooms[p.room].byAisle.find("aisle", name)
		}
		if err == nil && m.rooms[p.room].spec.Aisles[p.aisle].Hot {
			err = errors.New("a pod stands around a cold aisle, and this one is hot")
		}
		if err != nil {
			return p, fmt.Errorf("/aisle: %w", err)
		}
	}
	names, err := expandEach(e.spec.Of, e.number)
	if err != nil {
		return p, fmt.Errorf("/of: %w", err)
	}
	for n, name := range names {
		var in int // the room
		if i, is := m.byRack[name]; is {
			p.racks, in = append(p.racks, i), m.racks[i].room
		} else if i, is := m.byDevice[name]; is && m.devices[i].rack == none && (open || m.devices[i].room == p.room) {
			p.devices, in = append(p.devices, i), m.devices[i].room
		} else {
			return p, fmt.Errorf("/of: %q is no rack, nor a device that stands in the room of the pod without one", name)
		}
		if open && n == 0 {
			p.room = in
		} else if open && in != p.room {
			return p, fmt.Errorf("/of: %s and %s stand in two rooms", names[0], name)
		}
	}
	for i := range m.racks {
		r, has := &m.racks[i], slices.Contains(p.racks, i)
		switch at := r.room == p.room && (p.all || open && has || !open && r.kind.Cold == p.aisle); {
		case has && !at:
			return p, fmt.Errorf("/of: %s does not stand at the aisle of the pod", r.name)
		case at && !has:
			return p, fmt.Errorf("/of: %s breathes from the air of the pod, and is not in it", r.name)
		}
	}
	for i := range m.devices {
		d := &m.devices[i]
		switch {
		case d.rack != none && slices.Contains(p.racks, d.rack):
			p.devices = append(p.devices, i)
		case d.rack == none && d.room == p.room && p.all && !slices.Contains(p.devices, i):
			return p, fmt.Errorf("/of: %s breathes from the air of the pod, and is not in it", d.name)
		}
	}
	slices.Sort(p.devices)
	if len(p.devices) == 0 || len(slices.Compact(slices.Clone(p.devices))) < len(p.devices) {
		return p, errors.New("/of: it has devices, each once")
	}
	return p, nil
}

// Split is a plant in parts that may be worked out apart: a hall, and its pods. The parts tell each other within each step what
// crosses between them, which Hall and PodRun do. It does not change.
type Split struct {
	whole *Model
	hall  *share
	pods  []*share
	fars  []farMember
}

// farMember is a device in a pod that a program of the hall caps.
type farMember struct {
	pod, capper, member int
	device              int // of the plant
	cords               []int
}

// share is a model of some of a plant. Its feeds, loops and jobs have the numbers that they have in the plant, and the lists
// here say that of all else.
type share struct {
	m                       *Model
	devices, cappers, probe []int
	rooms                   []roomPart // one of a pod, or none for devices that stand in none
	// Of a pod:
	isPod   bool
	pod     *room.Pod // nil for one that has all of its room, or none
	shared  []int     // aisles of the hall where its racks stand, by the numbers in the room of the hall
	feeds   []int     // that it draws from
	taps    []branch  // where its devices, doors and air handlers hang on loops
	capped  []borrowed
	outside []int // its devices that are, by its own numbers
}

type borrowed struct {
	device int // of the pod
	cords  []int
}

// roomPart has the numbers in a room of the plant of what is in that of a part.
type roomPart struct {
	room, aisles, units, racks []int
	machines                   []int // in the order of those of the part
	shell                      bool  // its air is that of a pod
	lent                       int   // so many of the aisles, the last ones, are of the hall
}

func (r *roomPart) own() []int { return r.aisles[:len(r.aisles)-r.lent] }

// Pods returns the names of the pods.
func (m *Model) Pods() []string { return namesBy(m.pods, func(p pod) string { return p.name }) }

// ErrNoPart means that a plant has no part of a name.
var ErrNoPart = errors.New("plant: it has no such pod or room")

// PartName returns the name of the part that a caller means: a pod by its name, or without its hall where no two halls have a
// pod of that name, or a room, which is a part with all in it.
func (m *Model) PartName(name string) (string, error) {
	var short []string
	for _, p := range m.pods {
		if p.name == name {
			return name, nil
		}
		if _, last, in := strings.Cut(p.name, "/"); in && last == name {
			short = append(short, p.name)
		}
	}
	if _, is := m.byRoom[name]; is {
		short = append(short, name)
	}
	switch len(short) {
	case 0:
		return "", fmt.Errorf("%w: %q", ErrNoPart, name)
	case 1:
		return short[0], nil
	}
	return "", fmt.Errorf("plant: %q may be any of %s: say which", name, strings.Join(short, ", "))
}

// parts are the pods of a split: those named, as pods and rooms, in the order that the plant has them.
func (m *Model) parts(names []string) ([]pod, error) {
	named := map[string]bool{}
	for _, said := range names {
		name, err := m.PartName(said)
		if err != nil {
			return nil, err
		}
		named[name] = true
	}
	var all []pod
	for _, p := range m.pods {
		if len(names) == 0 || named[p.name] {
			all = append(all, p)
			delete(named, p.name)
		}
	}
	for i, r := range m.rooms {
		if !named[r.name] {
			continue
		}
		p := pod{name: r.name, room: i, aisle: none, all: true, racks: r.racks}
		for n, d := range m.devices {
			if d.room == i {
				p.devices = append(p.devices, n)
			}
		}
		if len(p.devices) == 0 {
			return nil, fmt.Errorf("plant: the room %s has no devices", r.name)
		}
		all = append(all, p)
	}
	if len(all) == 0 {
		return nil, errors.New("plant: it names no pods")
	}
	taken := map[int]string{}
	for _, p := range all {
		for _, d := range p.devices {
			if other, is := taken[d]; is {
				return nil, fmt.Errorf("plant: %s and %s both have %s", other, p.name, m.devices[d].name)
			}
			taken[d] = p.name
		}
	}
	return all, nil
}

// Parts returns the names of the parts that are not the hall's, in the order that Hall and Cut have them.
func (sp *Split) Parts() []string {
	return namesBy(sp.whole.pods, func(p pod) string { return p.name })
}

// Split cuts a plant into parts and a hall, which has the rest. The parts are those named, as PartName has them, or all pods of
// the plant if none is. An error says what ties two parts so that they cannot be worked out apart.
func (m *Model) Split(names ...string) (*Split, error) {
	all, err := m.parts(names)
	if err != nil {
		return nil, err
	}
	cut := *m
	cut.pods, m = all, &cut
	of, rackOf := slices.Repeat([]int{none}, len(m.devices)), slices.Repeat([]int{none}, len(m.racks))
	for i, p := range m.pods {
		for _, d := range p.devices {
			of[d] = i
		}
		for _, r := range p.racks {
			rackOf[r] = i
		}
	}
	sp := &Split{whole: m}
	for at := none; at < len(m.pods); at++ {
		p, err := sp.part(at, of, rackOf)
		if err != nil {
			return nil, err
		}
		if at == none {
			sp.hall = p
		} else {
			sp.pods = append(sp.pods, p)
		}
	}
	for _, far := range sp.fars {
		p := sp.pods[far.pod]
		p.capped = append(p.capped, borrowed{slices.Index(p.devices, far.device), far.cords})
	}
	return sp, nil
}

// part makes one part: that of a pod, or the hall for none. The hall has to be the first.
func (sp *Split) part(at int, of, rackOf []int) (*share, error) {
	m := sp.whole
	name := "hall"
	if at != none {
		name = m.pods[at].name
	}
	p := &share{m: &Model{step: m.step, tree: m.tree, feeds: m.feeds, loops: m.loops, coolest: m.coolest, jobs: m.jobs,
		byFeed: m.byFeed, byLoop: m.byLoop, byJob: m.byJob, byDevice: index{}, byRack: index{}, byRoom: index{},
		byCapper: index{}, byProbe: index{},
		digest: m.digest + "/" + name}}
	newRoom, newRack := map[int]int{}, map[int]int{}
	for i := range m.rooms {
		if at != none && m.pods[at].room != i {
			continue
		}
		newRoom[i] = len(p.m.rooms)
		if err := sp.room(p, at, i, rackOf, newRack); err != nil {
			return nil, fmt.Errorf("plant: %s: %w", name, err)
		}
	}
	for i := range m.devices {
		if of[i] != at {
			continue
		}
		d := m.devices[i]
		if d.capped = nil; d.room != none {
			h := &p.m.rooms[newRoom[d.room]]
			if d.room = newRoom[d.room]; d.machine == none {
				h.loose = append(h.loose, len(p.devices))
			} else {
				h.spec.Machines = append(h.spec.Machines, m.rooms[m.devices[i].room].spec.Machines[d.machine])
				p.rooms[d.room].machines = append(p.rooms[d.room].machines, m.devices[i].machine)
				d.machine = len(h.machines)
				h.machines = append(h.machines, len(p.devices))
			}
		}
		if d.rack != none {
			d.rack = newRack[d.rack]
			if d.machine != none {
				h := &p.m.rooms[d.room]
				h.spec.Machines[d.machine].Rack = p.m.racks[d.rack].inRoom
			}
		}
		if d.kind.inside == nil {
			p.outside = append(p.outside, len(p.devices))
		}
		p.m.byDevice[d.name] = len(p.devices)
		p.m.devices, p.devices = append(p.m.devices, d), append(p.devices, i)
	}
	if err := sp.air(p, at); err != nil {
		return nil, fmt.Errorf("plant: %s: %w", name, err)
	}
	sp.programs(p, at, of)
	if err := sp.probes(p, at, of, rackOf); err != nil {
		return nil, fmt.Errorf("plant: %s: %w", name, err)
	}
	if at != none {
		p.borders()
	}
	return p, nil
}

// room puts the part of a room into a part of the plant, but for its devices.
func (sp *Split) room(p *share, at, i int, rackOf []int, newRack map[int]int) error {
	m, was := sp.whole, &sp.whole.rooms[i]
	h := hall{name: was.name, dewPoint: was.dewPoint, byAisle: index{}, byUnit: index{}, spec: was.spec}
	h.spec.Aisles, h.spec.Units, h.spec.Racks, h.spec.Machines = nil, nil, nil, nil
	from := roomPart{room: []int{i}}
	owner, err := sp.aisles(i, rackOf)
	if err != nil {
		return err
	}
	beside := func(a int) bool { // racks of this part stand at it
		return slices.ContainsFunc(was.racks, func(n int) bool {
			return rackOf[n] == at && (m.racks[n].kind.Cold == a || m.racks[n].kind.Hot == a)
		})
	}
	units := none // whose they are
	for n, pod := range m.pods {
		if pod.room == i && pod.all {
			units = n
		}
	}
	if units != at && at != none { // the floor and the open room are the hall's
		h.spec.Ceiling, h.spec.Structure, h.spec.Supply = nil, room.Structure{}, room.Structure{}
		if own := m.pods[at].aisle; own != none {
			from.aisles = []int{own}
		}
	} else if units != at {
		h.spec.Floor, h.spec.Ceiling, from.shell = nil, nil, true
	}
	for a := range was.aisles {
		if owner[a] == at && !slices.Contains(from.aisles, a) {
			from.aisles = append(from.aisles, a)
		}
	}
	for a := range was.aisles {
		if at != none && owner[a] == none && beside(a) {
			p.shared = append(p.shared, slices.Index(sp.hall.rooms[i].aisles, a))
			from.aisles, from.lent = append(from.aisles, a), from.lent+1
		}
	}
	newAisle := map[int]int{room.Open: room.Open}
	for n, a := range from.aisles {
		newAisle[a], h.byAisle[was.aisles[a].name] = n, n
		h.aisles, h.spec.Aisles = append(h.aisles, was.aisles[a]), append(h.spec.Aisles, was.spec.Aisles[a])
		h.holds = append(h.holds, was.holds[a])
	}
	if units == at {
		for n, u := range was.units {
			h.byUnit[u.name] = n
			from.units = append(from.units, n)
		}
		h.units, h.spec.Units = was.units, was.spec.Units
	}
	for n, number := range was.racks {
		if rackOf[number] != at {
			continue
		}
		r := m.racks[number]
		newRack[number], p.m.byRack[r.name] = len(p.m.racks), len(p.m.racks)
		r.room, r.inRoom = len(p.m.rooms), len(h.racks)
		r.kind.Cold, r.kind.Hot = newAisle[r.kind.Cold], newAisle[r.kind.Hot]
		h.racks, from.racks = append(h.racks, len(p.m.racks)), append(from.racks, n)
		h.spec.Racks = append(h.spec.Racks, r.kind)
		p.m.racks = append(p.m.racks, r)
	}
	p.m.byRoom[h.name] = len(p.m.rooms)
	p.m.rooms, p.rooms = append(p.m.rooms, h), append(p.rooms, from)
	return nil
}

// aisles returns for each aisle of a room the pod whose it is, or none for the hall. A hot one goes with the racks of a pod, if
// that has a cold one too and all that stand there. Any other at which racks of a pod stand is the hall's.
func (sp *Split) aisles(i int, rackOf []int) ([]int, error) {
	m, h := sp.whole, &sp.whole.rooms[i]
	owner := slices.Repeat([]int{none}, len(h.aisles))
	for n, p := range m.pods {
		if p.room == i && p.all {
			return slices.Repeat([]int{n}, len(h.aisles)), nil
		} else if p.room == i && p.aisle != none {
			owner[p.aisle] = n
		}
	}
	for a, aisle := range h.spec.Aisles {
		if owner[a] != none {
			continue
		}
		at := map[int]bool{} // whose racks stand there
		for _, number := range h.racks {
			if k := m.racks[number].kind; k.Cold == a || k.Hot == a {
				at[rackOf[number]] = true
			}
		}
		delete(at, none)
		for n := range at {
			if aisle.Contained {
				return nil, fmt.Errorf("the aisle %s/%s is contained, and racks of %s stand there. That border is not worked "+
					"out, unless it is a cold aisle and the pod is that of it", h.name, h.aisles[a].name, m.pods[n].name)
			}
			ceiling := aisle.Opening > 0 && h.spec.Ceiling != nil
			if aisle.Hot && !ceiling && m.pods[n].aisle != none && !slices.ContainsFunc(h.racks, func(r int) bool {
				return m.racks[r].kind.Hot == a && rackOf[r] != n
			}) {
				owner[a] = n
			}
		}
	}
	return owner, nil
}

// air makes the models of the rooms of a part, now that its devices are in them.
func (sp *Split) air(p *share, at int) error {
	p.m.air = make([]room.Flows, len(p.m.rooms))
	for i := range p.m.rooms {
		h := &p.m.rooms[i]
		p.m.above(i) // the numbers of the machines are those of the part
		var err error
		if at != none && !sp.whole.pods[at].all {
			aisles, lent := len(h.aisles), make([]int, p.rooms[i].lent)
			for n := range lent {
				lent[n] = aisles - len(lent) + n
			}
			p.pod, err = room.NewPod(h.spec, lent)
		} else {
			h.model, err = room.New(h.spec)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// programs gives a part the programs that cap its devices alone. One with a feed is the hall's, as only that knows its draw.
func (sp *Split) programs(p *share, at int, of []int) {
	for i, c := range sp.whole.cappers {
		owner := of[c.members[0].device]
		for _, member := range c.members {
			if c.feed != none || of[member.device] != owner {
				owner = none
			}
		}
		if owner != at {
			continue
		}
		members := make([]member, len(c.members))
		for n, one := range c.members {
			if pod := of[one.device]; pod != at {
				members[n] = member{none, []int{0}} // see below
				sp.fars = append(sp.fars, farMember{pod, len(p.cappers), n, one.device, one.cords})
				continue
			}
			members[n] = member{slices.Index(p.devices, one.device), one.cords}
			d := &p.m.devices[members[n].device]
			d.capped = append(d.capped, place{len(p.cappers), n})
		}
		c.members = members
		p.m.byCapper[c.name] = len(p.cappers)
		p.m.cappers, p.cappers = append(p.m.cappers, c), append(p.cappers, i)
	}
	if at == none { // what those in pods draw follows the devices of the hall in its output
		for n, far := range sp.fars {
			p.m.cappers[far.capper].members[far.member].device = len(p.devices) + n
		}
	}
}

func (sp *Split) probes(p *share, at int, of, rackOf []int) error {
	m := sp.whole
	for i, one := range m.probes {
		owner, given := none, one.given
		if given.Rack != "" {
			owner = rackOf[m.byRack[given.Rack]]
		}
		if given.Device != "" {
			owner = of[m.byDevice[given.Device]]
		}
		for n, pod := range m.pods {
			if pod.room == none {
				continue
			}
			h := &m.rooms[pod.room]
			own := pod.all && (given.Room == h.name || given.AirHandler != "" && m.unitIn(given.AirHandler, pod.room))
			if r, name, err := m.inRoom(given.Aisle); err == nil && r == pod.room {
				owners, err := sp.aisles(r, rackOf)
				if err != nil {
					return err
				}
				own = own || owners[h.byAisle[name]] == n
			}
			if own {
				owner = n
			}
		}
		if owner != at {
			continue
		}
		if err := p.m.placeProbe(&one); err != nil {
			return err
		}
		p.m.byProbe[one.name] = len(p.probe)
		p.m.probes, p.probe = append(p.m.probes, one), append(p.probe, i)
	}
	return nil
}

func (m *Model) unitIn(name string, in int) bool {
	r, _, err := m.airHandler(name)
	return err == nil && r == in
}

// borders notes what a pod takes from its hall, and puts in place of feeds and loops some that are only told.
func (p *share) borders() {
	m := p.m
	p.isPod = true
	drawn := map[int]bool{none: true}
	from := func(feed int) {
		if !drawn[feed] {
			drawn[feed], p.feeds = true, append(p.feeds, feed)
		}
	}
	tap := func(b branch) {
		if b.loop != none {
			p.taps = append(p.taps, b)
		}
	}
	for i := range m.devices {
		for _, feed := range m.devices[i].feeds {
			from(feed)
		}
		for _, b := range m.devices[i].branches {
			tap(b)
		}
	}
	for i := range m.rooms {
		for _, u := range m.rooms[i].units {
			from(u.feed)
			tap(u.water.branch)
		}
	}
	for _, r := range m.racks {
		if r.door != nil {
			from(r.feed)
			tap(r.water.branch)
		}
	}
	specs, names := make([]feeds.Feed, len(m.feeds)), make([]feed, len(m.feeds))
	for i, f := range m.feeds {
		specs[i], names[i] = feeds.Feed{From: feeds.Mains}, feed{name: f.name, on: none, other: none, pdu: none}
	}
	m.feeds = names
	var err error
	if m.tree, err = feeds.New(specs); err != nil { // feeds that hang on nothing and have nothing
		panic(err)
	}
	loops := make([]circuit, len(m.loops))
	for i, l := range m.loops {
		loops[i] = circuit{name: l.name, unit: 1, spec: loop.Spec{Branches: l.spec.Branches},
			water: supplyOf{branch: branch{loop: none}}}
	}
	m.loops, m.coolest = loops, nil
}

// PodState is what a pod remembers of its hall.
type PodState struct {
	Of   string     `json:"of,omitempty"` // the pod, as a plant may be cut another way than the one that a state is of
	Hall room.Reply `json:"hall"`         // as it said last
	// J that the hall has not had yet, or has had too much: of the air, and by place on a loop.
	Owed float64   `json:"owed"`
	Late []float64 `json:"late,omitempty"`
}

// cut returns the part of a state. The state of a pod has the loops and feeds as its hall tells them, and none of their own.
func (p *share) cut(s *State) State {
	to := State{Of: p.m.digest, Since: s.Since, Step: s.Step, Steps: s.Steps, Into: s.Into, On: slices.Clone(s.On),
		Jobs: slices.Clone(s.Jobs), Devices: pick(s.Devices, p.devices), Capping: pick(s.Capping, p.cappers),
		Probes: pick(s.Probes, p.probe), Feeds: s.Feeds.Copied(), Loops: slices.Clone(s.Loops)}
	if p.isPod {
		to.Feeds = p.m.tree.Start()
		for i, l := range s.Loops {
			to.Loops[i] = LoopState{Coolant: l.Coolant, Flows: slices.Clone(l.Flows)}
		}
	}
	for _, r := range p.rooms {
		was := &s.Rooms[r.room[0]]
		air, n := was.Air, len(was.Air.Layers())
		air.Aisles, air.Doors = pick(air.Aisles, cells(r.aisles, n)), pick(air.Doors, r.racks)
		if len(r.units) == 0 { // the metal and the fans of the units go with them
			air.Metal, air.Speeds = nil, nil
		}
		to.Rooms = append(to.Rooms, RoomState{Air: air, AirHandlers: pick(was.AirHandlers, r.units),
			Opened: pick(was.Opened, r.aisles), Gave: pick(was.Gave, r.aisles), Doors: pick(was.Doors, r.racks),
			OutOfRange: was.OutOfRange && !r.shell && p.pod == nil}) // the other part tells of it
	}
	return to
}

// put is the other way round: it writes a part into a state of the plant, whose lists are its own.
func (p *share) put(s *State, from State, hall bool) {
	lay(s.Devices, p.devices, from.Devices)
	lay(s.Capping, p.cappers, from.Capping)
	lay(s.Probes, p.probe, from.Probes)
	for i, r := range p.rooms {
		to, was := &s.Rooms[r.room[0]], &from.Rooms[i]
		lay(to.Air.Aisles, cells(r.own(), len(to.Air.Layers())), was.Air.Aisles)
		lay(to.Air.Doors, r.racks, was.Air.Doors)
		lay(to.AirHandlers, r.units, was.AirHandlers)
		if len(r.units) > 0 {
			to.Air.Metal, to.Air.Speeds = was.Air.Metal, was.Air.Speeds
		}
		lay(to.Opened, r.own(), was.Opened)
		lay(to.Gave, r.own(), was.Gave)
		lay(to.Doors, r.racks, was.Doors)
		if hall && !r.shell || !hall && p.pod == nil {
			was.Air.Aisles, was.Air.Doors = to.Air.Aisles, to.Air.Doors
			if len(r.units) == 0 {
				was.Air.Metal, was.Air.Speeds = to.Air.Metal, to.Air.Speeds
			}
			to.Air, to.OutOfRange = was.Air, was.OutOfRange
		}
	}
	if hall {
		s.Since, s.Step, s.Steps, s.Into = from.Since, from.Step, from.Steps, from.Into
		s.On, s.Feeds, s.Loops, s.Jobs = from.On, from.Feeds, from.Loops, from.Jobs
	}
}

// show writes what went on in a part into an output of the plant.
func (p *share) show(out *Output, from Output, hall bool) {
	lay(out.Devices, p.devices, from.Devices)
	lay(out.Capping, p.cappers, from.Capping)
	for i, r := range p.rooms {
		to, was := &out.Rooms[r.room[0]], &from.Rooms[i]
		aisles, racks, units, machines := to.Aisles, to.Racks, to.Units, to.Machines
		lay(aisles, r.own(), was.Aisles)
		lay(racks, r.racks, was.Racks)
		lay(units, r.units, was.Units)
		if len(was.Machines) == len(r.machines) { // a pod may not have worked yet
			lay(machines, r.machines, was.Machines)
		}
		if hall && !r.shell || !hall && p.pod == nil {
			*to = *was
			to.Aisles, to.Racks, to.Units, to.Machines = aisles, racks, units, machines
		}
	}
	if hall {
		out.Feeds, out.Loops = from.Feeds, from.Loops
	}
}

// cells are the places of the layers of some aisles in a list that has every aisle with its layers together.
func cells(aisles []int, layers int) []int {
	all := make([]int, 0, len(aisles)*layers)
	for _, a := range aisles {
		for l := range layers {
			all = append(all, a*layers+l)
		}
	}
	return all
}

func pick[V any](all []V, which []int) []V {
	if all == nil {
		return nil
	}
	some := make([]V, len(which))
	for n, i := range which {
		some[n] = all[i]
	}
	return some
}

func lay[V any](all []V, which []int, some []V) {
	for n, i := range which {
		all[i] = some[n]
	}
}

// coolantAt is what comes to a place on a loop.
func (s *State) coolantAt(b branch) edge.Coolant {
	l := &s.Loops[b.loop]
	return edge.Coolant{Temperature: l.Coolant.Supply, Stream: edge.Stream{Told: true, Flow: l.Flows[b.at]}}
}
