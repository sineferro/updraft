// SPDX-License-Identifier: Apache-2.0

package fromroost

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sineferro/roost/format/layoutfile"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/platform/physics"

	"github.com/sineferro/updraft/device"
	"github.com/sineferro/updraft/plant"
)

// machine is the physics that a unit has, and the place of its file.
type machine struct {
	name, at string
	is       *physics.Device
	outside  bool
	linked   bool // another program has it
}

func (b *builder) machine(unit string, u plantfile.Unit) (machine, error) {
	m := machine{name: u.Device, at: "/devices/" + u.Device + ".yaml", is: b.from.Devices[u.Device]}
	if u.Platform != "" {
		m = machine{name: u.Platform, at: "/platforms/" + u.Platform + "/physics", is: b.from.Platforms[u.Platform]}
	}
	if m.is == nil {
		return m, refused("/stands", "%s has no physics in the plant", unit)
	}
	m.outside = b.from.Outside && !m.is.Silent
	// Whoever has a linked one says itself what it can tell a plant.
	m.linked = b.linked[unit]
	m.outside = m.outside || m.linked
	return m, nil
}

// called is what a notice calls it.
func (m machine) called(u plantfile.Unit) string {
	if u.Platform != "" {
		return "the platform " + m.name
	}
	return "the device " + m.name
}

// units puts in what stands, in its rack or by itself.
func (b *builder) units() error {
	for _, name := range sorted(b.from.Units) {
		u := b.from.Units[name]
		m, err := b.machine(name, u)
		if err != nil {
			return err
		}
		d := plant.Device{Loops: u.Loops}
		var spot layoutfile.Spot
		var r *rack
		if u.Rack != "" {
			r = b.racks[u.Rack]
			spot = r.spots[u.Slot]
		}
		cords, err := b.cords(m, len(u.Feeds))
		if err != nil {
			return err
		}
		if cords > len(u.Feeds) {
			return refused("/stands", "%s has %d feeds, and %d cords", name, len(u.Feeds), cords)
		}
		d.Feeds = u.Feeds[:cords]
		if d.Kind, err = b.kind(m, cords, spot.Units); err != nil {
			return err
		}
		if !m.outside {
			d.Load, d.Loads = new(u.Load), u.Loads
		}
		if r == nil {
			d.Room, d.Air = u.In, u.Air
			if b.out.Devices == nil {
				b.out.Devices = map[string]plant.Device{}
			}
			b.out.Devices[name] = d
			b.places["/devices/"+name] = "/stands/devices/" + name
			continue
		}
		d.RU = spot.Unit
		d.Aside = spot.Breathes != "" && (spot.Breathes == layoutfile.Rear) != r.backwards
		// Of this one a room can only take the free flow, by the roost.
		if !m.outside && len(m.is.Air.Streams) > 0 && m.is.Air.Face == nil {
			d.Aside = true
			b.aside[m.called(u)+" has no `stops`, the pressure that stops its air: in a rack it takes the air of the room, "+
				"and not that of its aisle"] = true
		}
		b.out.Racks[u.Rack].Devices[u.Slot] = d
	}
	return b.pipes()
}

// cords is how many cords the machine has in the plant. A linked one has those that its hardware file has, as the program
// that has it does.
func (b *builder) cords(m machine, fed int) (cords int, err error) {
	if m.linked {
		return max(1, len(m.is.Feeds)), nil
	}
	if m.outside {
		return fed, nil
	}
	cords = 1
	for _, s := range m.is.Supplies {
		cords = max(cords, s.Feed+1)
	}
	return cords, nil
}

// kind is the name of the kind of a machine that takes some rack units and has some cords, which it makes if need be.
func (b *builder) kind(m machine, cords, units int) (string, error) {
	if !m.outside {
		cords = -1
	}
	key := fmt.Sprint(m.at, " ", cords, " ", units)
	if name, ok := b.kinds[key]; ok {
		return name, nil
	}
	name := m.name
	for n := 2; ; n++ {
		if _, taken := b.out.Kinds.Devices[name]; !taken {
			break
		}
		name = fmt.Sprintf("%s#%d", m.name, n)
	}
	var kind plant.DeviceKind
	var err error
	if m.outside {
		kind, err = outside(m, cords)
	} else {
		kind, err = within(m)
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w: %w", m.at, ErrRefused, err)
	}
	kind.Units = units
	if b.out.Kinds.Devices == nil {
		b.out.Kinds.Devices = map[string]plant.DeviceKind{}
	}
	b.out.Kinds.Devices[name], b.kinds[key] = kind, name
	b.places["/kinds/devices/"+name] = m.at
	return name, nil
}

// face puts in how the air of a machine follows the pressure, and what of its inlet is too warm.
func face(k *plant.DeviceKind, d *physics.Device) {
	k.InletLimit = d.Air.InletLimit
	if f := d.Air.Face; f != nil {
		k.Stops, k.Misreads = f.Total.Stops, f.Misreads
		if f.Intake != f.Total {
			k.Intake = &plant.Intake{Flow: f.Intake.Full, Stops: f.Intake.Stops}
		}
	}
}

// outside is a machine that is told from outside.
func outside(m machine, cords int) (plant.DeviceKind, error) {
	k := plant.DeviceKind{Outside: true, Cords: cords, Circuits: len(m.is.Coolant)}
	if _, err := device.EdgeOf(m.is); err != nil && !m.linked {
		return k, err
	}
	face(&k, m.is)
	if f := m.is.Air.Face; f != nil {
		k.Flow, k.Line = f.Total.Full, new(f.Total.Line)
	}
	return k, nil
}

// within is a machine that is worked out. package device says first whether the equations can have it.
func within(m machine) (plant.DeviceKind, error) {
	d := m.is
	var k plant.DeviceKind
	if _, err := device.New(d); err != nil {
		return k, err
	}
	k = plant.DeviceKind{Origin: origin(d.From), Line: new(d.Air.Line), Parts: map[string]plant.Part{},
		Fans: map[string]plant.Fan{}, Supplies: map[string]plant.Supply{}}
	face(&k, d)
	for _, p := range d.Parts {
		k.Parts[p.Name] = plant.Part{Idle: p.Idle, Busy: p.Busy, ClockExponent: new(p.ClockExponent), Leaks: p.Leaks,
			LeaksFrom: p.LeaksFrom, Lowest: p.Lowest, Stores: p.Body.Stores, Within: p.Body.Within, Passes: p.Body.Passes,
			ToAir: p.Body.ToAir, Die: p.Die, Limit: p.Limit}
	}
	for _, f := range d.Movers {
		k.Fans[f.Name] = plant.Fan{Still: f.Still, Turning: f.Turning, Supply: f.In, Curve: curve(f)}
	}
	for _, s := range d.Supplies {
		to := plant.Supply{Cord: s.Feed + 1, Rated: s.Rated, Retries: s.Retries, RetryAfter: s.RetryAfter, Forgets: s.Forgets,
			HoldUp: s.HoldUp, Stores: s.Body.Stores, Within: s.Body.Within, Passes: s.Body.Passes, ToAir: s.Body.ToAir}
		for _, p := range s.Efficiency {
			to.Efficiency = append(to.Efficiency, [2]float64{p.Load, p.Efficiency})
		}
		if s.Efficiency == nil && s.Loss != ([3]float64{}) {
			to.Loss = new(s.Loss)
		}
		for _, t := range s.Limits {
			to.Limits = append(to.Limits, [2]float64{t.Load, t.Seconds})
		}
		k.Supplies[s.Name] = to
	}
	// Shares that no file states are by the ratings, which inside has to the bit.
	if len(d.Supplies) > 0 && !slices.Contains(d.Feeds[0].Filled, "share") {
		for _, f := range d.Feeds {
			k.Shares = append(k.Shares, f.Share)
		}
	}
	for _, s := range d.Air.Streams {
		k.Air = append(k.Air, stream(d, s, s.Full))
	}
	for _, c := range d.Coolant {
		s := stream(d, c.Stream, perMinute(c.Full))
		s.Passes = perMinute(c.Passes)
		k.Coolant = append(k.Coolant, s)
	}
	return k, nil
}

// curve is the curve of a mover as the roost has it. The roost leaves the lines by a limit to who simulates it.
func curve(m physics.Mover) *plant.Curve {
	c := m.Curve
	if c == nil {
		return nil
	}
	pairs := func(points []physics.CurvePoint) (out [][2]float64) {
		for _, p := range points {
			out = append(out, [2]float64{p.Temperature, p.Speed})
		}
		return out
	}
	return &plant.Curve{Inlet: pairs(c.Inlet), Parts: pairs(c.Parts), Of: c.Of, Rises: new(c.Rises), Falls: new(c.Falls),
		Default: slices.Contains(m.Filled, "curve")}
}

func stream(d *physics.Device, from physics.Stream, flow float64) plant.Stream {
	to := plant.Stream{Flow: flow, Exponent: new(from.Exponent)}
	movers, behind := false, false
	for _, t := range from.Stages {
		stage := plant.Stage{Mixes: t.Mixes}
		for _, i := range t.Movers {
			stage.Past, movers = append(stage.Past, d.Movers[i].Name), true
		}
		place := func(name string, p physics.Place) {
			stage.Past = append(stage.Past, name)
			if p.Share != 0 {
				if stage.Share == nil {
					stage.Share = map[string]float64{}
				}
				stage.Share[name] = p.Share
			}
			if len(p.Behind) > 0 {
				if stage.Behind == nil {
					stage.Behind = map[string][]string{}
				}
				for _, i := range p.Behind {
					stage.Behind[name] = append(stage.Behind[name], d.Movers[i].Name)
				}
				behind = true
			}
		}
		for _, p := range t.Parts {
			place(d.Parts[p.Index].Name, p)
		}
		for _, p := range t.Supplies {
			place(d.Supplies[p.Index].Name, p)
		}
		to.Stages = append(to.Stages, stage)
	}
	if behind {
		to.Walls = new(from.Walls)
	}
	if movers {
		to.Chassis, to.Hole = new(from.Chassis), new(from.Hole)
	}
	return to
}

// serving says what of the coolant is not as one may think.
func (b *builder) serving() error {
	pumps := map[string]bool{}
	for _, l := range b.from.Loops {
		for _, from := range l.From {
			pumps[from] = true
		}
	}
	for _, name := range sorted(b.from.Units) {
		u := b.from.Units[name]
		m, err := b.machine(name, u)
		if err != nil {
			return err
		}
		what := m.called(u)
		if len(u.Loops) > 1 && len(slices.Compact(slices.Clone(u.Loops))) > 1 {
			var pairs []string
			for i, loop := range u.Loops {
				circuit := fmt.Sprint(i + 1)
				if i < len(m.is.Coolant) && m.is.Coolant[i].Name != "" {
					circuit = m.is.Coolant[i].Name
				}
				pairs = append(pairs, circuit+" on "+loop)
			}
			b.paired["circuits of "+what+": "+strings.Join(pairs, ", ")]++
		}
		// What sends a loop round takes the heat of that to the loop that serves it.
		if len(m.is.Coolant) > 0 || pumps[name] {
			continue
		}
		for _, loop := range sorted(b.from.Loops) {
			if b.serves(loop, name, u) {
				b.uncooled[loop+" takes no heat from "+what+", which has no circuit of coolant"]++
			}
		}
	}
	return nil
}

// serves says whether a loop serves a unit, by its name or by a manifold.
func (b *builder) serves(loop, name string, u plantfile.Unit) bool {
	served := b.from.Loops[loop].Serves
	if slices.Contains(served, name) {
		return true
	}
	r := b.racks[u.Rack]
	return r != nil && slices.ContainsFunc(r.file.Manifolds, func(m layoutfile.Manifold) bool {
		return slices.Contains(m.Serves, u.Slot) && slices.Contains(served, u.Rack+"/"+m.Name)
	})
}
