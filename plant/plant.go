// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/sineferro/updraft/backup"
	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/loop"
	"github.com/sineferro/updraft/room"
)

// none stands for no room, no rack, no feed but the mains and the like.
const none = -1

// What a plant takes for the times that it leaves out. Nobody measured these.
const (
	coilSeconds = 60  // s of its UA that the metal of an air handler's coil stores, as the roost has it
	fanRamp     = 30  // s
	chillerRamp = 180 // s
)

// shortest is the shortest step that a loop may ask for, in seconds.
const shortest = 0.01

// Model is a plant that is ready to step. What it is of does not change, and it may be used by many at once. It keeps the flows
// of air of the last step of each room, which makes no difference to what comes of a step.
type Model struct {
	step     float64
	tree     *feeds.Tree
	feeds    []feed
	pdus     []pdu
	devices  []device
	racks    []rack
	rooms    []hall
	loops    []circuit
	coolest  []int // the loops, each before the one that cools it
	cappers  []capper
	jobs     []job
	probes   []probe
	byFeed   index
	byDevice index
	byRack   index
	byRoom   index
	byLoop   index
	byCapper index
	byJob    index
	byProbe  index
	pods     []pod
	filled   []Filled
	origins  map[From]int
	stated   []Stated
	unmoving []string
	digest   string       // see wired
	air      []room.Flows // by room, kept from one Step to the next
}

type feed struct {
	name    string
	breaker *breaker.Breaker
	rating  float64
	on      int         // the feed that it hangs on, or none for the mains
	other   int         // the feed that its switch turns to, or none
	ups     *backup.UPS // nil if it is none
	standby *feeds.Generator
	turns   bool // it has a transfer switch
	pdu     int  // that it is a part of, or none
	within  bool // that, as a bank or an outlet
}

type device struct {
	name     string
	written  string
	kind     *deviceKind
	feeds    []int // by cord
	branches []branch
	room     int
	rack     int     // or none
	machine  int     // in the room, or none if it stands loose in it or has no air
	air      float64 // C, if it is in no room
	units    [2]int  // the lowest and the highest rack unit that it takes, or 0
	load     float64
	loads    map[string]float64
	speed    float64
	capped   []place // by programs
	job      int     // or none
	works    []int   // the parts that it runs on
}

// branch is a place on a loop.
type branch struct{ loop, at int }

type rack struct {
	name         string
	written      string
	number       string
	spec         Rack
	kind         room.Rack // its leak and its share of hot air
	gap          float64
	high         int // rack units that it has
	manifold     *Drop
	room, inRoom int
	door         *DoorKind
	water        supplyOf
	feed         int
	manifolds    map[int]int // by loop
}

// supplyOf is where the water of a door or an air handler comes from.
type supplyOf struct {
	branch         // with a loop of none if it is
	fixed  Water   // l/min
	passes float64 // m3/s at 1 kPa
}

type hall struct {
	name     string
	model    *room.Model
	dewPoint float64
	aisles   []entry[Aisle]
	units    []unit
	byAisle  index
	holds    []float64 // by aisle, Pa against the room, 0 for one that never gives way
	byUnit   index
	racks    []int
	machines []int // devices
	loose    []int // devices that stand in it without a stream from a cold to a hot side
	spec     room.Spec
}

type unit struct {
	name         string
	set          float64
	speed        float64
	fan          float64 // W
	feed         int
	water        supplyOf
	draws, blows float64 // mm, where that counts
}

type circuit struct {
	name    string
	model   *loop.Model
	spec    loop.Spec
	stores  float64
	given   Loop
	held    float64 // in what it holds
	restart float64 // of a chiller, s
	ramp    float64 // of a chiller, s
	hold    loop.Hold
	unit    float64 // of what it holds, in SI units
	running int
	feeds   []int // of each pump
	watts   float64
	rooms   map[int]bool // that it serves
	least   float64      // s, the longest step at the most that its pumps can move
	water   supplyOf     // of its exchanger, with a loop of none unless another one cools it
	chills  *Chillers    // nil for none
	chillOn []int        // the feed of each chiller
}

// compiler makes a model of a plant.
type compiler struct {
	filler
	plant Plant
	kinds map[string]*deviceKind // by name and coolants
	m     *Model
	cords []plug // that have no outlet yet
	// The devices that the pumps of a loop stand in, by its name.
	pumpsIn map[string][]string
}

// New returns the model of a plant. An error says in which place of the plant what is wrong.
func New(p Plant) (*Model, error) {
	counted, groups, err := origins(p)
	if err != nil {
		return nil, err
	}
	c := compiler{filler: filler{map[string]float64{}}, plant: p, kinds: map[string]*deviceKind{},
		m: &Model{origins: counted, stated: groups}, pumpsIn: map[string][]string{}}
	c.m.step = c.or("/step", p.Step, 1)
	if !(c.m.step >= 0.001 && c.m.step <= 3600) {
		return nil, errors.New("/step: from 0.001 to 3600 seconds")
	}
	for _, part := range []func() error{c.kindsAlone, c.feeds, c.loops, c.rooms, c.racks, c.devices, c.plugIn, c.probes, c.jobs,
		c.cappings, c.pods, c.finish} {
		if err := part(); err != nil {
			return nil, err
		}
	}
	c.m.filled, c.m.digest, c.m.air = c.list(), c.m.wired(), make([]room.Flows, len(c.m.rooms))
	return c.m, nil
}

// Filled returns the numbers that the plant left out and New chose, by their places. All of them are invented.
func (m *Model) Filled() []Filled { return append([]Filled(nil), m.filled...) }

// Origins counts the numbers that the plant states by where they come from. What New filled in is not among them.
func (m *Model) Origins() map[From]int {
	counted := make(map[From]int, len(m.origins))
	for from, n := range m.origins {
		counted[from] = n
	}
	return counted
}

// Stated has the same by the place that states them.
func (m *Model) Stated() []Stated {
	all := make([]Stated, len(m.stated))
	for i, g := range m.stated {
		all[i] = Stated{g.Place, maps.Clone(g.By)}
	}
	return all
}

// kindsAlone judges kinds as far as that can be done without a place, as a plant may have some that nothing names yet.
func (c *compiler) kindsAlone() error {
	kinds := &c.plant.Kinds
	for _, name := range sorted(kinds.Breakers) {
		if _, err := c.breaker(name); err != nil {
			return err
		}
	}
	for _, name := range sorted(kinds.PDUs) {
		kind := kinds.PDUs[name]
		if err := kind.check(); err != nil {
			return fmt.Errorf("/kinds/pdus/%s: %w", name, err)
		}
	}
	for _, name := range sorted(kinds.Loops) {
		if _, err := c.loopKind(kinds.Loops[name], "/kinds/loops/"+name); err != nil {
			return fmt.Errorf("/kinds/loops/%s: %w", name, err)
		}
	}
	for _, name := range sorted(kinds.Racks) {
		if p := kinds.Racks[name].Manifold.path(); p != (loop.Path{}) && !(p.Flow > 0 && p.Drop > 0) {
			return fmt.Errorf("/kinds/racks/%s/manifold: a drop above 0 at a flow above 0", name)
		}
	}
	for _, name := range sorted(kinds.Doors) {
		at := "/kinds/doors/" + name + "/coil"
		if _, err := c.exchanger(kinds.Doors[name].Coil, 1, edge.AirPerDegree, at); err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
	}
	for _, name := range sorted(kinds.AirHandlers) {
		at := "/kinds/airHandlers/" + name + "/coil"
		if _, err := c.exchanger(kinds.AirHandlers[name].Coil, 1, edge.AirPerDegree, at); err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
	}
	for _, name := range sorted(kinds.Devices) {
		if u := kinds.Devices[name].Units; u < 0 || u > mostUnits {
			return fmt.Errorf("/kinds/devices/%s/units: up to %d, as high as a rack", name, mostUnits)
		}
		circuits := max(len(kinds.Devices[name].Coolant), kinds.Devices[name].Circuits, 0)
		if circuits > mostParts {
			return fmt.Errorf("/kinds/devices/%s: it has more than %d circuits", name, mostParts)
		}
		if _, err := c.deviceKind(name, slices.Repeat([]float64{exchanger.Water}, circuits)); err != nil {
			return err
		}
	}
	if err := c.fansInNoStream(); err != nil {
		return err
	}
	for _, name := range sorted(kinds.UPS) {
		if _, err := c.upsKind(name); err != nil {
			return err
		}
	}
	for _, name := range sorted(kinds.Capping) {
		if _, err := c.cappingKind(name); err != nil {
			return err
		}
	}
	return nil
}

// Unmoving returns the places of the fans that are in no stage of the air of their device. They draw, and move nothing, which may
// be a stage that was forgotten.
func (m *Model) Unmoving() []string { return slices.Clone(m.unmoving) }

func (c *compiler) fansInNoStream() error {
	for _, kind := range sorted(c.plant.Kinds.Devices) {
		spec, past := c.plant.Kinds.Devices[kind], map[string]bool{}
		if len(spec.Air) == 0 {
			continue
		}
		for _, stream := range spec.Air {
			for _, stage := range stream.Stages {
				for _, pattern := range stage.Past {
					names, _, err := expand(pattern)
					if err != nil {
						return err
					}
					for _, name := range names {
						past[name] = true
					}
				}
			}
		}
		fans, err := each("fans", spec.Fans)
		if err != nil {
			return err
		}
		for _, f := range fans {
			if !past[f.name] {
				c.m.unmoving = append(c.m.unmoving, "/kinds/devices/"+kind+"/fans/"+f.name)
			}
		}
	}
	return nil
}

func (c *compiler) feeds() error {
	all, err := each("/feeds", c.plant.Feeds)
	if err != nil {
		return err
	}
	alone := len(all)
	if all, err = c.pdus(all); err != nil {
		return err
	}
	c.m.byFeed = indexOf(all)
	breakers := map[string]*breaker.Breaker{}
	specs := make([]feeds.Feed, len(all))
	for i, f := range all {
		at := "/feeds/" + f.name
		if i >= alone {
			at = "/pdus/" + f.name
		}
		on, err := c.m.byFeed.findOr("feed", numbered(f.spec.On, f.number), feeds.Mains)
		if err != nil {
			return fmt.Errorf("%s/on: %w", at, err)
		}
		line, ok := lineBy[f.spec.Line]
		if !ok {
			return fmt.Errorf("%s/line: there is no line %q, but %s", at, f.spec.Line, strings.Join(lineNames[1:], ", "))
		}
		specs[i] = feeds.Feed{From: on, Rating: f.spec.Rating, Line: line}
		if kind := f.spec.Breaker; kind != "" {
			if breakers[kind] == nil {
				if breakers[kind], err = c.breaker(kind); err != nil {
					return err
				}
			}
			if specs[i].Breaker = breakers[kind]; !(f.spec.Rating > 0) {
				return fmt.Errorf("%s/rating: a breaker has a rating above 0", at)
			}
		} else if f.spec.Rating != 0 {
			return fmt.Errorf("%s/rating: it is that of a breaker, and there is none", at)
		}
		if f.spec.Loss != nil {
			if specs[i].Loss, err = fitted(f.spec.Loss.Efficiency); err != nil {
				return fmt.Errorf("%s/loss: %w", at, err)
			}
			if specs[i].Rated = f.spec.Loss.Rated; !(specs[i].Rated > 0) {
				return fmt.Errorf("%s/loss/rated: above 0", at)
			}
		}
		if kind := f.spec.UPS; kind != "" {
			if f.spec.Breaker != "" || f.spec.Loss != nil {
				return fmt.Errorf("%s/ups: it has neither a breaker nor a loss of its own", at)
			}
			if specs[i].UPS, err = c.upsKind(kind); err != nil {
				return err
			}
		}
		other := none
		if f.spec.Transfer != nil {
			if specs[i].Switch, err = c.transfer(f, at+"/transfer"); err != nil {
				return err
			}
			other = specs[i].Switch.Other
		}
		if g := f.spec.Generator; g != nil {
			switch {
			case f.spec.On != "" || f.spec.UPS != "" || f.spec.Transfer != nil:
				return fmt.Errorf("%s/generator: it hangs on nothing, and is neither a UPS nor behind a switch of its own", at)
			case g.Starts == nil || !(*g.Starts >= 1 && *g.Starts <= 1e6):
				return fmt.Errorf("%s/generator/starts: it has to say in how many seconds, 1 to 1e6", at)
			}
			specs[i].Generator = &feeds.Generator{Starts: *g.Starts}
		}
		c.m.feeds = append(c.m.feeds, feed{name: f.name, breaker: specs[i].Breaker, rating: f.spec.Rating, on: on, other: other,
			ups: specs[i].UPS, standby: specs[i].Generator, turns: specs[i].Switch != nil, pdu: none,
			within: strings.Contains(f.name, "/")})
	}
	for i, p := range c.m.pdus {
		c.m.feeds[p.inlet].pdu = i
		for _, bank := range p.banks {
			c.m.feeds[bank].pdu = i
		}
		for _, o := range p.outlets {
			c.m.feeds[o.feed].pdu = i
		}
	}
	for i, f := range all {
		at := "/feeds/"
		if i >= alone { // a bank and an outlet hang on what they are a part of
			if at = "/pdus/"; c.m.feeds[i].within {
				continue
			}
		}
		for _, source := range []int{c.m.feeds[i].on, c.m.feeds[i].other} {
			if err := c.plugs(source, f.name); err != nil {
				return fmt.Errorf("%s%s: %w", at, f.name, err)
			}
		}
	}
	if c.m.tree, err = feeds.New(specs); err != nil {
		return fmt.Errorf("/feeds: %w", spoken(err, map[string][]string{"feed": namesOf(all)}))
	}
	return c.m.knowsLines()
}

func (c *compiler) transfer(f entry[Feed], at string) (*feeds.Switch, error) {
	t := f.spec.Transfer
	if f.spec.On == "" || f.spec.UPS != "" {
		return nil, fmt.Errorf("%s: the feed has to be on another, and no UPS", at)
	}
	if t.Other == "" {
		return nil, fmt.Errorf("%s/other: it has to name a feed", at)
	}
	other, err := c.m.byFeed.findOr("feed", numbered(t.Other, f.number), feeds.Mains)
	if err != nil {
		return nil, fmt.Errorf("%s/other: %w", at, err)
	}
	for _, seconds := range []*float64{t.Waits, t.Gap, t.Returns} {
		if seconds == nil || !(*seconds >= 0 && *seconds <= 1e6) {
			return nil, fmt.Errorf("%s: waits, gap, returns: it has to say each, from 0 to 1e6 seconds", at)
		}
	}
	return &feeds.Switch{Other: other, Waits: *t.Waits, Gap: *t.Gap, Returns: *t.Returns}, nil
}

func (c *compiler) breaker(kind string) (*breaker.Breaker, error) {
	spec, ok := c.plant.Kinds.Breakers[kind]
	at := "/kinds/breakers/" + kind
	if !ok {
		return nil, fmt.Errorf("%s: there is no such kind", at)
	}
	curve := breaker.Curve{Points: make([]breaker.Point, len(spec.Points)), Warmest: 1}
	for i, p := range spec.Points {
		curve.Points[i] = breaker.Point{Load: p[0], Seconds: p[1]}
	}
	if from := spec.TestedFrom; from != nil {
		curve.Coldest, curve.Warmest = from[0], from[1]
	} else {
		c.or(at+"/testedFrom/0", nil, 0)
		c.or(at+"/testedFrom/1", nil, 1)
	}
	reading, ok := map[string]breaker.Reading{"": breaker.Early, "early": breaker.Early, "late": breaker.Late}[spec.RunsOn]
	if !ok {
		return nil, fmt.Errorf("%s/runsOn: early or late", at)
	}
	b, err := breaker.New(curve, reading)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	return b, nil
}

// loops makes the loops but for their branches, which the rest of the plant adds.
func (c *compiler) loops() error {
	all, err := each("/loops", c.plant.Loops)
	if err != nil {
		return err
	}
	c.m.byLoop = indexOf(all)
	for _, l := range all {
		at := "/loops/" + l.written
		made := circuit{name: l.name, given: l.spec, unit: 1, rooms: map[int]bool{}}
		kind, ok := c.plant.Kinds.Loops[l.spec.Kind]
		if !ok {
			return fmt.Errorf("%s/kind: there is no kind of loop %q", at, l.spec.Kind)
		}
		if made.spec, err = c.loopKind(kind, "/kinds/loops/"+l.spec.Kind); err != nil {
			return fmt.Errorf("/kinds/loops/%s: %w", l.spec.Kind, err)
		}
		made.stores, made.watts = made.spec.Stores, kind.Pump.Watts
		switch l.spec.Hold {
		case "", "speed":
			made.hold = loop.Speed
		case "pressure":
			made.hold, made.unit = loop.Pressure, kilopascal
		case "flow":
			made.hold, made.unit = loop.Flow, litre
		default:
			return fmt.Errorf("%s/hold: speed, pressure or flow", at)
		}
		if l.spec.Held == nil && made.hold != loop.Speed {
			return fmt.Errorf("%s/held: how much %s the pumps hold", at, l.spec.Hold)
		}
		held := c.or(at+"/held", l.spec.Held, 1)
		made.held, made.running = held, kind.Pumps
		if l.spec.Running != nil {
			made.running = *l.spec.Running
		}
		if !(held >= 0) || made.hold == loop.Speed && held > 1 || made.running < 0 || made.running > kind.Pumps {
			return fmt.Errorf("%s: held is 0 or more, a speed at most 1, and no more pumps run than there are", at)
		}
		if err := l.spec.Water.check(); err != nil {
			return fmt.Errorf("%s/water: %w", at, err)
		}
		if err := made.cooledBy(kind); err != nil {
			return fmt.Errorf("%s: %w", at, err)
		}
		if made.chills != nil {
			place := "/kinds/loops/" + l.spec.Kind + "/chillers/ramp"
			made.ramp = c.or(place, made.chills.Ramp, chillerRamp)
		}
		if made.chillOn, err = c.onFeeds(allNumbered(l.spec.ChillerFeeds, l.number), l.name); err != nil {
			return fmt.Errorf("%s/chillerFeeds: %w", at, err)
		}
		if len(l.spec.From) > 0 {
			c.pumpsIn[l.name] = allNumbered(l.spec.From, l.number)
		}
		if n := len(l.spec.Feeds); n != 0 && n != kind.Pumps {
			return fmt.Errorf("%s/feeds: one for each of its %d pumps, or none", at, kind.Pumps)
		}
		if made.feeds, err = c.onFeeds(allNumbered(l.spec.Feeds, l.number), l.name); err != nil {
			return fmt.Errorf("%s/feeds: %w", at, err)
		}
		c.m.loops = append(c.m.loops, made)
	}
	return c.chain(all)
}

// cooledBy settles which of three things cools a loop: water, another loop or chillers.
func (l *circuit) cooledBy(kind LoopKind) error {
	l.water.loop = none
	n := 0
	if kind.Chillers != nil {
		own := *kind.Chillers // the file's may change once the model is made
		l.chills, l.restart, n = &own, *own.Restart, own.Number
	}
	switch {
	case l.chills != nil && (l.given.Loop != "" || l.given.Water != Water{}):
		return errors.New("its chillers cool it, and so neither water nor a loop")
	case l.given.Loop != "" && l.given.Water != Water{}:
		return errors.New("it has either a loop that cools it or water")
	case l.chills == nil && l.given.Loop == "" && l.given.Water == Water{}:
		return errors.New("nothing cools it: it has water, a loop or chillers in its kind")
	case len(l.given.ChillerFeeds) != 0 && len(l.given.ChillerFeeds) != n:
		return fmt.Errorf("chillerFeeds: one for each of its %d chillers, or none", n)
	}
	return nil
}

// chain hangs the loops on those that cool them, and puts them in order.
func (c *compiler) chain(all []entry[Loop]) error {
	for i, l := range all {
		if l.spec.Loop == "" {
			continue
		}
		var err error
		if c.m.loops[i].water, err = c.watered(numbered(l.spec.Loop, l.number), nil,
			c.plant.Kinds.Loops[l.spec.Kind].Passes, none); err != nil {
			return fmt.Errorf("/loops/%s/loop: %w", l.written, err)
		}
	}
	depth := make([]int, len(c.m.loops))
	for i := range c.m.loops {
		for at := c.m.loops[i].water.loop; at != none; at = c.m.loops[at].water.loop {
			if depth[i]++; depth[i] > len(c.m.loops) {
				return fmt.Errorf("/loops/%s/loop: it ends up cooling itself", c.m.loops[i].name)
			}
		}
		c.m.coolest = append(c.m.coolest, i)
	}
	slices.SortStableFunc(c.m.coolest, func(a, b int) int { return depth[b] - depth[a] })
	return nil
}

func (w Water) check() error {
	if !(w.Flow >= 0 && w.Flow <= 1e9) || !(w.Temperature >= -100 && w.Temperature <= 1000) {
		return errors.New("a flow of 0 or more, and a temperature from -100 to 1000 C")
	}
	return nil
}

func (c *compiler) onFeeds(names []string, of string) ([]int, error) {
	all := make([]int, len(names))
	for i, name := range names {
		var err error
		if all[i], err = c.m.byFeed.find("feed", name); err != nil {
			return nil, err
		}
		if f := c.m.feeds[all[i]]; f.pdu != none && !f.within {
			c.cords, all[i] = append(c.cords, plug{f.pdu, of, &all[i]}), none // until plugIn
		} else if err := c.plugs(all[i], of); err != nil {
			return nil, err
		}
	}
	return all, nil
}

func (c *compiler) loopKind(k LoopKind, at string) (loop.Spec, error) {
	stores, ok := map[string]float64{"water": exchanger.Water, "pg25": exchanger.PG25}[k.Coolant]
	if !ok {
		return loop.Spec{}, errors.New("coolant: water or pg25")
	}
	if k.Pumps < 1 || k.Pumps > mostParts {
		return loop.Spec{}, fmt.Errorf("pumps: from 1 to %d", mostParts)
	}
	s := loop.Spec{Stores: stores, Volume: k.Volume / 1000, Exponent: c.or(at+"/exponent", k.Exponent, 1.7), Pumps: k.Pumps,
		InSeries: k.InSeries, Unit: k.Unit.path(), Common: k.Common.path(),
		Pump: loop.Pump{Head: float64(k.Pump.Head * kilopascal), Falls: float64(k.Pump.Falls * kilopascal),
			At: float64(k.Pump.At * litre)}}
	if !(k.Pump.Watts >= 0) {
		return s, errors.New("pump/watts: 0 or more")
	}
	if s.Unit == (loop.Path{}) && s.Common == (loop.Path{}) && k.Pump.Falls == 0 {
		return s, errors.New("unit, common, pump/falls: one of them has to hold back the flow")
	}
	if k.Chillers != nil {
		s.Chills = true
		if k.Exchanger != (Exchanger{}) {
			return s, errors.New("it has either an exchanger or chillers")
		}
		if err := k.Chillers.check(); err != nil {
			return s, fmt.Errorf("chillers: %w", err)
		}
		return s, nil
	}
	var err error
	if s.Exchanger, err = c.exchanger(k.Exchanger, litre, stores, at+"/exchanger"); err != nil {
		return s, fmt.Errorf("exchanger: %w", err)
	}
	return s, nil
}

func (c *Chillers) check() error {
	switch {
	case c.Number < 1 || c.Number > mostParts:
		return fmt.Errorf("number: from 1 to %d", mostParts)
	case !(c.Watts > 0 && c.Watts <= 1e9) || !(c.COP > 0 && c.COP <= 100):
		return errors.New("watts, cop: above 0, and a cop is at most 100")
	case c.Restart == nil || !(*c.Restart >= 0 && *c.Restart <= 1e6):
		return errors.New("restart: it has to say how many seconds one takes to cool again, 0 or more")
	case c.Ramp != nil && !(*c.Ramp >= 0 && *c.Ramp <= 1e6):
		return errors.New("ramp: 0 to 1e6 seconds")
	}
	return nil
}

// path of a drop that is left out costs nothing. One that is there and has no number is refused by package loop.
func (d *Drop) path() loop.Path {
	if d == nil {
		return loop.Path{}
	}
	return loop.Path{Flow: float64(d.Flow * litre), Drop: float64(d.Drop * kilopascal)}
}

// branch hangs something in a room on a loop.
func (c *compiler) branch(loopName string, manifold, inRoom int) (branch, error) {
	i, err := c.m.byLoop.find("loop", loopName)
	if err != nil {
		return branch{}, err
	}
	l := &c.m.loops[i]
	l.spec.Branches = append(l.spec.Branches, manifold)
	if inRoom != none {
		l.rooms[inRoom] = true
	}
	return branch{i, len(l.spec.Branches) - 1}, nil
}

// watered returns where a coil gets its water: from a loop, or from a facility.
func (c *compiler) watered(loopName string, fixed *Water, passes float64, inRoom int) (supplyOf, error) {
	s := supplyOf{branch: branch{loop: none}, passes: float64(passes * litre)}
	switch {
	case (loopName == "") == (fixed == nil):
		return s, errors.New("it has either a loop or water")
	case fixed != nil:
		s.fixed = *fixed
		return s, fixed.check()
	case !(passes > 0):
		return s, errors.New("its kind has to say what it `passes`, as it hangs on a loop")
	}
	var err error
	s.branch, err = c.branch(loopName, loop.Direct, inRoom)
	return s, err
}

func (c *compiler) rooms() error {
	all, err := each("/rooms", c.plant.Rooms)
	if err != nil {
		return err
	}
	c.m.byRoom = indexOf(all)
	for i, r := range all {
		at := "/rooms/" + r.written
		h := hall{name: r.name, dewPoint: c.or(at+"/dewPoint", r.spec.DewPoint, 10)}
		if !(h.dewPoint >= -100 && h.dewPoint <= 100) {
			return fmt.Errorf("%s/dewPoint: from -100 to 100 C", at)
		}
		h.spec = room.Spec{Volume: r.spec.Volume, Layers: r.spec.Layers, Stack: r.spec.Stack, UnitsPush: r.spec.Push,
			Structure: room.Structure{Stores: r.spec.Structure.Stores, Passes: r.spec.Structure.Passes},
			Floor:     r.spec.Floor.made(), Ceiling: r.spec.Ceiling.made()}
		if r.spec.Structure == (Structure{}) {
			c.or(at+"/structure/stores", nil, 0)
		}
		// The open side of a row is an aisle, as row-1/front.
		if h.aisles, err = eachWithout("{} ", at+"/aisles", r.spec.Aisles); err != nil {
			return err
		}
		h.byAisle = indexOf(h.aisles)
		for _, a := range h.aisles {
			if err := c.aisle(&h, a); err != nil {
				return fmt.Errorf("%s/aisles/%s%w", at, a.name, err)
			}
		}
		units, err := each(at+"/airHandlers", r.spec.AirHandlers)
		if err != nil {
			return err
		}
		h.byUnit = indexOf(units)
		for _, u := range units {
			if err := c.airHandler(&h, i, u, at+"/airHandlers/"+u.written); err != nil {
				return fmt.Errorf("%s/airHandlers/%s: %w", at, u.name, err)
			}
		}
		c.m.rooms = append(c.m.rooms, h)
	}
	return nil
}

func (p *Plenum) made() *room.Plenum {
	if p == nil {
		return nil
	}
	return &room.Plenum{Volume: p.Volume, Leak: p.Leak}
}

func (c *compiler) aisle(h *hall, a entry[Aisle]) error {
	if a.spec.Side != "cold" && a.spec.Side != "hot" {
		return errors.New("/side: cold or hot")
	}
	made := room.Aisle{Hot: a.spec.Side == "hot", Volume: a.spec.Volume, Contained: a.spec.Contained}
	holds := 0.0
	if a.spec.Kind != "" {
		kind, known := c.plant.Kinds.Aisles[a.spec.Kind]
		if !known {
			return fmt.Errorf("/kind: there is no kind of aisle %q", a.spec.Kind)
		}
		made.Leak, made.Opening = kind.Leak, kind.Opening
		if kind.Holds != nil {
			switch {
			case !(*kind.Holds > 0):
				return fmt.Errorf("/kind: the kind %q: holds: above 0", a.spec.Kind)
			case !made.Contained:
				return fmt.Errorf("/kind: the kind %q holds a pressure, and an aisle that is open has nothing to give way",
					a.spec.Kind)
			}
			holds = *kind.Holds
		}
	}
	h.holds = append(h.holds, holds)
	h.spec.Aisles = append(h.spec.Aisles, made)
	return nil
}

func (c *compiler) airHandler(h *hall, at int, u entry[AirHandler], place string) error {
	kind, ok := c.plant.Kinds.AirHandlers[u.spec.Kind]
	if !ok {
		return fmt.Errorf("there is no kind of air handler %q", u.spec.Kind)
	}
	coil, err := c.exchanger(kind.Coil, 1, edge.AirPerDegree, "/kinds/airHandlers/"+u.spec.Kind+"/coil")
	if err != nil {
		return fmt.Errorf("the coil of its kind: %w", err)
	}
	made := unit{name: u.name, set: u.spec.Set, speed: c.or(place+"/speed", u.spec.Speed, 1), fan: kind.Fan}
	if !(made.speed >= 0 && made.speed <= 1) || !(made.set >= -100 && made.set <= 100) {
		return errors.New("a speed from 0 to 1, and a set point from -100 to 100 C")
	}
	if made.feed, err = c.m.byFeed.findOr("feed", numbered(u.spec.Feed, u.number), none); err != nil {
		return fmt.Errorf("feed: %w", err)
	}
	if err = c.plugs(made.feed, h.name+"/"+u.name); err != nil {
		return fmt.Errorf("feed: %w", err)
	}
	if made.water, err = c.watered(numbered(u.spec.Loop, u.number), u.spec.Water, kind.Passes, at); err != nil {
		return err
	}
	place = "/kinds/airHandlers/" + u.spec.Kind
	stores := c.or(place+"/stores", kind.Stores, math.Floor(float64(coilSeconds*coil.UA)+0.5))
	ramp := c.or(place+"/ramp", kind.Ramp, fanRamp)
	if kind.Stores != nil && !(stores >= 0 && stores <= 1e9) || !(ramp >= 0 && ramp <= 1e6) {
		return errors.New("its kind: stores from 0 to 1e9 J/K, and a ramp from 0 to 1e6 s")
	}
	for _, at := range []struct {
		name  string
		given *float64
		is    float64 // if it is left out
		count bool
		to    *float64
	}{
		{"/draws", kind.Draws, 2000, h.spec.Ceiling == nil, &made.draws},
		{"/blows", kind.Blows, 300, h.spec.Floor == nil, &made.blows},
	} {
		switch {
		case at.given != nil && !(*at.given >= 0 && *at.given <= mostHeight):
			return errors.New("its kind: draws and blows from 0 to 20000 mm")
		case at.count && h.spec.Layers > 1:
			*at.to = c.or(place+at.name, at.given, at.is)
		}
	}
	h.units = append(h.units, made)
	h.spec.Units = append(h.spec.Units, room.Unit{Flow: kind.Flow, Standing: kind.Standing, Fan: kind.Fan, Coil: coil,
		Stores: stores, Ramp: ramp})
	return nil
}

func (c *compiler) racks() error {
	all, err := each("/racks", c.plant.Racks)
	if err != nil {
		return err
	}
	c.m.byRack = indexOf(all)
	for i, r := range all {
		made, err := c.rack(r, i)
		if err != nil {
			return fmt.Errorf("/racks/%s: %w", r.name, err)
		}
		c.m.racks = append(c.m.racks, made)
	}
	return nil
}

func (c *compiler) rack(r entry[Rack], i int) (rack, error) {
	made := rack{name: r.name, written: r.written, number: r.number, spec: r.spec, feed: none, manifolds: map[int]int{}}
	kind, known := c.plant.Kinds.Racks[r.spec.Kind]
	if !known && r.spec.Kind != "" {
		return made, fmt.Errorf("there is no kind of rack %q", r.spec.Kind)
	}
	var err error
	if made.room, err = c.m.byRoom.find("room", numbered(r.spec.Room, r.number)); err != nil {
		return made, err
	}
	h := &c.m.rooms[made.room]
	at := "/kinds/racks/" + r.spec.Kind
	made.gap, made.manifold = kind.Gap, kind.Manifold
	if made.high = kind.Units; made.high == 0 {
		made.high = usualUnits
	}
	if made.high < 1 || made.high > mostUnits {
		return made, fmt.Errorf("its kind: units from 1 to %d", mostUnits)
	}
	made.kind = room.Rack{Leak: c.or(at+"/leak", kind.Leak, 0.016), ByMix: kind.ByMix}
	if made.kind.Cold, err = h.byAisle.findOr("aisle", numbered(r.spec.Cold, r.number), room.Open); err != nil {
		return made, fmt.Errorf("cold: %w", err)
	}
	if made.kind.Hot, err = h.byAisle.findOr("aisle", numbered(r.spec.Hot, r.number), room.Open); err != nil {
		return made, fmt.Errorf("hot: %w", err)
	}
	contained := false
	for _, aisle := range []int{made.kind.Cold, made.kind.Hot} {
		contained = contained || aisle != room.Open && h.spec.Aisles[aisle].Contained
	}
	const share = 0.2
	if contained && kind.HotShare == nil {
		made.kind.HotShare = share // it counts once the containment is open, and is not told as filled in
	} else {
		made.kind.HotShare = c.or(at+"/hotShare", kind.HotShare, share)
	}
	if err := c.doorOf(&made, r); err != nil {
		return made, fmt.Errorf("door: %w", err)
	}
	made.inRoom = len(h.racks)
	h.racks = append(h.racks, i)
	h.spec.Racks = append(h.spec.Racks, made.kind)
	return made, nil
}

func (c *compiler) doorOf(made *rack, r entry[Rack]) error {
	made.water.loop = none
	if r.spec.Door == "" {
		if r.spec.DoorLoop != "" || r.spec.DoorWater != nil || r.spec.DoorFeed != "" {
			return errors.New("it has none, and so neither a loop, water nor a feed")
		}
		return nil
	}
	kind, known := c.plant.Kinds.Doors[r.spec.Door]
	if !known {
		return fmt.Errorf("there is no kind of door %q", r.spec.Door)
	}
	coil, err := c.exchanger(kind.Coil, 1, edge.AirPerDegree, "/kinds/doors/"+r.spec.Door+"/coil")
	if err != nil {
		return err
	}
	made.door = &kind
	made.kind.Door = &room.Door{Coil: coil, Stores: kind.Stores, Drag: room.Drag{Line: kind.Drag[0], Square: kind.Drag[1]},
		Bypass: kind.Bypass, Fans: room.DoorFans{Push: kind.Push, Watts: kind.Fans}}
	if made.feed, err = c.m.byFeed.findOr("feed", numbered(r.spec.DoorFeed, r.number), none); err != nil {
		return err
	}
	if err = c.plugs(made.feed, r.name); err != nil {
		return fmt.Errorf("doorFeed: %w", err)
	}
	made.water, err = c.watered(numbered(r.spec.DoorLoop, r.number), r.spec.DoorWater, kind.Passes, made.room)
	return err
}

func (c *compiler) devices() error {
	for i := range c.m.racks {
		r := &c.m.racks[i]
		all, err := each("/racks/"+r.name+"/devices", r.spec.Devices)
		if err != nil {
			return err
		}
		for _, d := range all {
			d.name, d.number = r.name+"/"+d.name, r.number
			d.written = "/racks/" + r.written + "/devices/" + d.written
			if d.spec.Room != "" {
				return fmt.Errorf("/racks/%s/room: its rack says that", d.name)
			}
			if err := c.device(d, r); err != nil {
				return fmt.Errorf("/racks/%s: %w", strings.Replace(d.name, "/", "/devices/", 1), err)
			}
		}
		if err := c.m.stack(i); err != nil {
			return fmt.Errorf("/racks/%s: %w", r.name, err)
		}
	}
	loose, err := each("/devices", c.plant.Devices)
	if err != nil {
		return err
	}
	for _, d := range loose {
		d.written = "/devices/" + d.written
		if _, ok := c.m.byRack[d.name]; ok {
			return fmt.Errorf("/devices/%s: there is a rack %s as well", d.name, d.name)
		}
		if err := c.device(d, nil); err != nil {
			return fmt.Errorf("/devices/%s: %w", d.name, err)
		}
	}
	c.m.byDevice = make(index, len(c.m.devices))
	for i, d := range c.m.devices {
		c.m.byDevice[d.name] = i
	}
	for i := range c.m.loops {
		for _, name := range c.pumpsIn[c.m.loops[i].name] {
			if _, err := c.m.byDevice.find("device", name); err != nil {
				return fmt.Errorf("/loops/%s/from: %w", c.m.loops[i].name, err)
			}
		}
	}
	return nil
}

func (c *compiler) device(d entry[Device], in *rack) error {
	if len(c.m.devices) == most {
		return fmt.Errorf("a plant has at most %d devices", most)
	}
	made := device{name: d.name, written: d.written, room: none, machine: none, load: 1, loads: d.spec.Loads, speed: 1,
		job: none, rack: none}
	if d.spec.Aside && in == nil {
		return errors.New("aside: it stands in no rack")
	}
	var err error
	coolants := make([]float64, len(d.spec.Loops))
	for i, name := range allNumbered(d.spec.Loops, d.number) {
		at, err := c.m.byLoop.find("loop", name)
		if err != nil {
			return fmt.Errorf("loops: %w", err)
		}
		coolants[i] = c.m.loops[at].stores
	}
	key := fmt.Sprint(d.spec.Kind, " ", coolants)
	if made.kind = c.kinds[key]; made.kind == nil {
		if made.kind, err = c.deviceKind(d.spec.Kind, coolants); err != nil {
			return err
		}
		c.kinds[key] = made.kind
	}
	if made.units, err = c.unitsOf(d, in != nil); err != nil {
		return err
	}
	switch {
	case in != nil:
		made.room, made.rack = in.room, c.m.byRack[in.name]
	case d.spec.Room != "":
		if made.room, err = c.m.byRoom.find("room", numbered(d.spec.Room, d.number)); err != nil {
			return err
		}
	default:
		made.air = c.or(d.written+"/air", d.spec.Air, 22)
	}
	if made.room != none && d.spec.Air != nil {
		return errors.New("air: its room says that")
	}
	if !(made.air >= -100 && made.air <= 200) {
		return errors.New("air: from -100 to 200 C")
	}
	if made.feeds, err = c.onFeeds(allNumbered(d.spec.Feeds, d.number), made.name); err != nil {
		return fmt.Errorf("feeds: %w", err)
	}
	if len(made.feeds) != made.kind.cords {
		return fmt.Errorf("feeds: one for each of the %d cords of its kind", made.kind.cords)
	}
	for _, name := range allNumbered(d.spec.Loops, d.number) {
		manifold := loop.Direct
		if in != nil && in.manifold != nil {
			manifold = c.manifold(in, c.m.byLoop[name])
		}
		b, err := c.branch(name, manifold, made.room)
		if err != nil {
			return err
		}
		made.branches = append(made.branches, b)
	}
	if err := c.settings(&made, d.spec); err != nil {
		return err
	}
	c.stand(&made, in, d.spec.Aside)
	c.m.devices = append(c.m.devices, made)
	return nil
}

// manifold returns the number that the pipes of a rack have on a loop.
func (c *compiler) manifold(in *rack, onLoop int) int {
	at, ok := in.manifolds[onLoop]
	if !ok {
		l := &c.m.loops[onLoop]
		at = len(l.spec.Manifolds)
		l.spec.Manifolds = append(l.spec.Manifolds, in.manifold.path())
		in.manifolds[onLoop] = at
	}
	return at
}

// settings takes over how a device is loaded.
func (c *compiler) settings(made *device, d Device) error {
	if made.kind.inside == nil {
		if d.Load != nil || d.Loads != nil || d.Speed != nil {
			return errors.New("load, loads, speed: it is outside, and nobody here loads it")
		}
		return nil
	}
	made.load = c.or(made.written+"/load", d.Load, 1)
	made.speed = inside.ByCurve
	if d.Speed != nil {
		made.speed = *d.Speed
	}
	if !(made.load >= 0 && made.load <= 1) || d.Speed != nil && !part(made.speed) {
		return errors.New("load, speed: from 0 to 1")
	}
	loads, err := each("loads", d.Loads)
	if err != nil {
		return err
	}
	made.loads = make(map[string]float64, len(loads))
	parts := partsOf(made.kind)
	for _, l := range loads {
		i, err := parts.find("part", l.name)
		if err != nil {
			return fmt.Errorf("loads: %w", err)
		}
		if err := made.kind.loadFits(i, l.spec); err != nil {
			return fmt.Errorf("loads/%s: %w", l.name, err)
		}
		made.loads[l.name] = l.spec
	}
	return nil
}

func partsOf(k *deviceKind) index {
	by := make(index, len(k.parts))
	for i, name := range k.parts {
		by[name] = i
	}
	return by
}

func (k *deviceKind) loadFits(part int, load float64) error {
	switch {
	case k.watts[part] && !(load >= 0 && load <= 1e9):
		return errors.New("it is in watts, 0 or more")
	case !k.watts[part] && !(load >= 0 && load <= 1):
		return errors.New("a load is from 0 to 1")
	}
	return nil
}

// stand puts a device into its room.
func (c *compiler) stand(made *device, in *rack, aside bool) {
	if made.room == none {
		return
	}
	h, number := &c.m.rooms[made.room], len(c.m.devices)
	if in == nil || aside || made.kind.face.Total.Full == 0 {
		h.loose = append(h.loose, number)
		return
	}
	made.machine = len(h.machines)
	h.machines = append(h.machines, number)
	h.spec.Machines = append(h.spec.Machines, room.Machine{Rack: in.inRoom, Face: made.kind.face, Gap: in.gap})
}

// heights places the machines and air handlers of a hall in its layers of air, which all are as high as those of the others:
// the hall is as high as its highest rack.
func (m *Model) heights(at int) {
	h := &m.rooms[at]
	layers := h.spec.Layers
	if layers < 2 || layers > room.MostLayers {
		return
	}
	top := m.units(at)
	for n, d := range h.machines {
		if units := m.devices[d].units; units[0] != 0 {
			h.spec.Machines[n].Layers = byUnits(units, top, layers)
		}
	}
	for n, u := range h.units {
		layer := func(mm float64) int {
			return min(layers-1, int(float64(mm*float64(layers))/float64(unitHigh*float64(top))))
		}
		h.spec.Units[n].Draws, h.spec.Units[n].Blows = layer(u.draws), layer(u.blows)
	}
}

// above says of each machine of a hall which is right above it: in its rack, with no free unit between.
func (m *Model) above(at int) {
	h := &m.rooms[at]
	lowest := map[[2]int]int{} // by rack and unit, the machine that begins there
	for n, d := range h.machines {
		if d := &m.devices[d]; d.units[0] != 0 {
			lowest[[2]int{d.rack, d.units[0]}] = n + 1
		}
	}
	for n, d := range h.machines {
		if d := &m.devices[d]; d.units[0] != 0 {
			h.spec.Machines[n].Above = lowest[[2]int{d.rack, d.units[1] + 1}]
		}
	}
}

// units is how many rack units high a hall is.
func (m *Model) units(at int) (top int) {
	for _, r := range m.rooms[at].racks {
		top = max(top, m.racks[r].high)
	}
	for _, d := range m.devices {
		if d.room == at && d.rack != none {
			top = max(top, d.units[1])
		}
	}
	if top == 0 {
		return usualUnits
	}
	return top
}

// LayerUnits returns the first and the last rack unit of a layer of air, 1 for the bottom one, in a hall of some units and
// layers, both 1 or more. A layer has the units whose middle is in it. One that has none has a last unit below its first.
func LayerUnits(units, layers, layer int) (from, to int) {
	below := func(layer int) int { return (2*layer*units + layers - 1) / (2 * layers) }
	return below(layer-1) + 1, below(layer)
}

// byUnits returns the part of the units from the first to the last that lies in each layer of a hall of some units.
func byUnits(units [2]int, top, layers int) []float64 {
	from, to := float64(units[0]-1), float64(units[1])
	part := make([]float64, layers)
	for l := range part {
		low, high := float64(l*top)/float64(layers), float64((l+1)*top)/float64(layers)
		part[l] = max(min(to, high)-max(from, low), 0) / (to - from)
	}
	return part
}

// finish makes the models of rooms and loops, now that all is in its place.
func (c *compiler) finish() error {
	for i := range c.m.rooms {
		h := &c.m.rooms[i]
		c.m.heights(i)
		c.m.above(i)
		var err error
		if h.model, err = room.New(h.spec); err != nil {
			names := map[string][]string{"aisle": namesOf(h.aisles)}
			for _, u := range h.units {
				names["unit"] = append(names["unit"], u.name)
			}
			for _, r := range h.racks {
				names["rack"] = append(names["rack"], c.m.racks[r].name)
			}
			for _, d := range h.machines {
				names["machine"] = append(names["machine"], c.m.devices[d].name)
			}
			return fmt.Errorf("/rooms/%s: %w", h.name, spoken(err, names))
		}
	}
	for i := range c.m.loops {
		l := &c.m.loops[i]
		if len(l.spec.Branches) == 0 {
			return fmt.Errorf("/loops/%s: nothing hangs on it", l.name)
		}
		var err error
		if l.model, err = loop.New(l.spec); err != nil {
			return fmt.Errorf("/loops/%s: %w", l.name, err)
		}
		// Steps are cut to what a loop can bear, so one that is emptied in no time would take for ever.
		n := len(l.spec.Branches)
		_, most := l.model.Step(l.model.Start(0), loop.Input{Running: l.spec.Pumps, Held: 1,
			Passes: slices.Repeat([]float64{1e3}, n), Heat: make([]float64, n)}, 1)
		if l.least = most.Longest; l.least < shortest {
			return fmt.Errorf("/loops/%s: its pumps replace its volume within %.2g s, which is too short to step", l.name,
				8*shortest)
		}
	}
	return nil
}
