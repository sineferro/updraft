// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/loss"
)

// A litre in a minute, in m3/s, and a kilopascal in Pa.
const (
	litre      = 1. / 60000
	kilopascal = 1000
)

// deviceKind is a kind of device, ready to step.
type deviceKind struct {
	name     string
	inside   *inside.Model // nil for one that is outside
	cords    int
	circuits int
	parts    []string
	fans     []string
	fanIn    []int  // by fan, the supply that it is in, or none. Empty if none is in one
	watts    []bool // of each part: its load is in watts
	limits   []float64
	cordOf   []int       // of each supply
	supplies []supply    // the same
	guarded  bool        // one of them has a limit, or goes on without its feed
	spans    []float64   // W between no load of a part and all of it
	floors   []float64   // W below which no cap takes a part
	face     edge.Face   // with a Full of 0 if no air passes it
	inlet    float64     // C, its limit
	yes, no  []bool      // for what is all on or all off, as long as the longest list
	noCap    []float64   // +Inf for each part
	curved   []bool      // of each fan, whether it has a curve
	coolants []coolantOf // of each circuit
}

// mostParts is how many parts, fans, supplies or cords a device may have.
const mostParts = 1024

// coolantOf is what a circuit was made for.
type coolantOf struct{ stores float64 }

// bodies finds parts, fans and supplies by their names, which are one set.
type bodies struct {
	parts, fans, supplies index
}

func (c *compiler) deviceKind(name string, coolants []float64) (*deviceKind, error) {
	spec, ok := c.plant.Kinds.Devices[name]
	if !ok {
		return nil, fmt.Errorf("there is no kind of device %q", name)
	}
	at := "/kinds/devices/" + name
	k := &deviceKind{name: name, inlet: math.Inf(1)}
	for _, stores := range coolants {
		k.coolants = append(k.coolants, coolantOf{stores})
	}
	if spec.InletLimit != nil {
		k.inlet = *spec.InletLimit
	}
	var err error
	if spec.Outside {
		err = k.outside(spec)
	} else {
		err = c.within(k, spec, at)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", at, err)
	}
	if len(coolants) != k.circuits {
		return nil, fmt.Errorf("%s: it has %d circuits, and a device of it names %d loops", at, k.circuits, len(coolants))
	}
	c.faceOf(k, spec, at)
	return k, nil
}

func (k *deviceKind) outside(spec DeviceKind) error {
	if len(spec.Parts)+len(spec.Fans)+len(spec.Supplies)+len(spec.Air)+len(spec.Coolant)+len(spec.Shares) > 0 {
		return errors.New("a device that is outside has no parts, fans, supplies, shares or streams here")
	}
	if spec.Cords < 0 || spec.Cords > most || spec.Circuits < 0 || spec.Circuits > most || !(spec.Flow >= 0) {
		return errors.New("cords, circuits and flow are 0 or more")
	}
	k.cords, k.circuits, k.face.Total.Full = max(spec.Cords, 1), spec.Circuits, spec.Flow
	return nil
}

// fanLine is how straight the flow of a device falls with the pressure, if its kind does not say it.
const fanLine = 0.6

// faceOf fills in how the air of a device follows the pressure. Package room judges the numbers.
func (c *compiler) faceOf(k *deviceKind, spec DeviceKind, at string) {
	if k.face.Total.Full == 0 {
		return
	}
	line := c.or(at+"/line", spec.Line, fanLine)
	k.face.Total.Stops, k.face.Total.Line, k.face.Misreads = spec.Stops, line, spec.Misreads
	k.face.Intake = k.face.Total
	if spec.Intake != nil {
		k.face.Intake = edge.Passage{Full: spec.Intake.Flow, Stops: spec.Intake.Stops, Line: line}
	}
}

// within makes the inside of a device.
func (c *compiler) within(k *deviceKind, spec DeviceKind, at string) error {
	if spec.Cords != 0 || spec.Circuits != 0 || spec.Flow != 0 {
		return errors.New("cords, circuits and flow are for a device that is outside: supplies and streams say them")
	}
	if len(spec.Parts) == 0 {
		return errors.New("it has no parts. Say `outside: true` if somebody else works it out")
	}
	parts, err := each("parts", spec.Parts)
	if err != nil {
		return err
	}
	fans, err := each("fans", spec.Fans)
	if err != nil {
		return err
	}
	supplies, err := each("supplies", spec.Supplies)
	if err != nil {
		return err
	}
	for _, n := range []int{len(parts), len(fans), len(supplies)} {
		if n > mostParts {
			return fmt.Errorf("it has more than %d parts, fans or supplies", mostParts)
		}
	}
	s := inside.Spec{Feeds: 1, Line: fanLine}
	if spec.Line != nil {
		s.Line = *spec.Line
	}
	for _, p := range parts {
		body := inside.Body{Stores: p.spec.Stores, Within: p.spec.Within, Passes: p.spec.Passes, ToAir: p.spec.ToAir}
		k.spans, k.floors = append(k.spans, p.spec.Busy-p.spec.Idle), append(k.floors, max(p.spec.Idle, p.spec.Lowest))
		limit := math.Inf(1)
		if p.spec.Limit != nil {
			limit = *p.spec.Limit
		}
		if p.spec.Die != 0 && !(p.spec.Die > 0 && p.spec.Within > 0) {
			return fmt.Errorf("parts/%s/die: it is above 0, and stands within above 0 of the rest", p.name)
		}
		s.Parts = append(s.Parts, inside.Part{Idle: p.spec.Idle, Busy: p.spec.Busy, Leaks: p.spec.Leaks,
			LeaksFrom: p.spec.LeaksFrom, Lowest: p.spec.Lowest, Body: body, Die: p.spec.Die, ClockExponent: inside.ClockExponent})
		if e := p.spec.ClockExponent; e != nil {
			s.Parts[len(s.Parts)-1].ClockExponent = *e
		}
		k.parts, k.limits = append(k.parts, p.name), append(k.limits, limit)
		k.watts, k.noCap = append(k.watts, p.spec.Idle == 0 && p.spec.Busy == 1), append(k.noCap, math.Inf(1))
	}
	for _, name := range sorted(spec.Parts) {
		c.or(at+"/parts/"+name+"/clockExponent", spec.Parts[name].ClockExponent, inside.ClockExponent)
	}
	for _, f := range fans {
		s.Movers = append(s.Movers, inside.Mover{Still: f.spec.Still, Turning: f.spec.Turning})
		k.fans = append(k.fans, f.name)
	}
	for _, e := range supplies {
		cord := max(e.spec.Cord, 1) - 1
		if e.spec.Cord < 0 || cord >= most {
			return fmt.Errorf("supplies/%s/cord: from 1", e.name)
		}
		supply := inside.Supply{Feed: cord, Rated: e.spec.Rated,
			Body: inside.Body{Stores: e.spec.Stores, Within: e.spec.Within, Passes: e.spec.Passes, ToAir: e.spec.ToAir}}
		switch l := e.spec.Loss; {
		case l != nil && e.spec.Efficiency != nil:
			return fmt.Errorf("supplies/%s/loss: it has either that or an efficiency", e.name)
		case l != nil:
			supply.Loss = loss.Curve{Fixed: l[0], Linear: l[1], Square: l[2]}
		}
		if e.spec.Efficiency != nil {
			if supply.Loss, err = fitted(e.spec.Efficiency); err != nil {
				return fmt.Errorf("supplies/%s/efficiency: %w", e.name, err)
			}
		}
		more, err := newSupply(e.spec, e.name)
		if err != nil {
			return fmt.Errorf("supplies/%s/%w", e.name, err)
		}
		k.supplies, k.guarded = append(k.supplies, more), k.guarded || more.limit != nil || more.holdUp > 0
		s.Supplies, k.cordOf = append(s.Supplies, supply), append(k.cordOf, cord)
		s.Feeds = max(s.Feeds, cord+1)
	}
	for _, name := range sorted(spec.Supplies) {
		if spec.Supplies[name].Efficiency == nil && spec.Supplies[name].Loss == nil {
			c.or(at+"/supplies/"+name+"/efficiency", nil, 1)
		}
	}
	s.Shares = spec.Shares
	by := bodies{indexOf(parts), indexOf(fans), indexOf(supplies)}
	for name := range by.parts {
		_, fan := by.fans[name]
		_, supply := by.supplies[name]
		if fan || supply {
			return fmt.Errorf("parts/%s: a fan or a supply has the same name", name)
		}
	}
	for name := range by.fans {
		if _, supply := by.supplies[name]; supply {
			return fmt.Errorf("fans/%s: a supply has the same name", name)
		}
	}
	for i, f := range fans {
		if f.spec.Supply == "" {
			continue
		}
		in, err := by.supplies.find("supply", numbered(f.spec.Supply, f.number))
		if err != nil {
			return fmt.Errorf("fans/%s/supply: %w", f.name, err)
		}
		if k.fanIn == nil {
			k.fanIn = slices.Repeat([]int{none}, len(fans))
		}
		k.fanIn[i] = in
	}
	for i, stream := range spec.Air {
		made, err := c.stream(stream, by, inside.AirExponent, fmt.Sprintf("%s/air/%d", at, i))
		if err != nil {
			return fmt.Errorf("air/%d/%w", i, err)
		}
		if stream.Passes != 0 {
			return fmt.Errorf("air/%d/passes: only a circuit of coolant has it", i)
		}
		made.Full = stream.Flow
		s.Air = append(s.Air, made)
		k.face.Total.Full += stream.Flow
	}
	if len(spec.Coolant) != len(k.coolants) {
		return fmt.Errorf("it has %d circuits, and a device of it names %d loops", len(spec.Coolant), len(k.coolants))
	}
	for i, stream := range spec.Coolant {
		made, err := c.stream(stream, by, 0, fmt.Sprintf("%s/coolant/%d", at, i))
		if err != nil {
			return fmt.Errorf("coolant/%d/%w", i, err)
		}
		if !(stream.Passes > 0) {
			return fmt.Errorf("coolant/%d/passes: it has to let pass something", i)
		}
		made.Full, made.Passes = float64(stream.Flow*litre), float64(stream.Passes*litre)
		made.Capacity = k.coolants[i].stores
		s.Coolant = append(s.Coolant, made)
	}
	if err := c.curves(k, &s, spec, fans, by.parts, at); err != nil {
		return err
	}
	if s.Feeds > mostParts {
		return fmt.Errorf("supplies: a device has at most %d cords", mostParts)
	}
	k.cords, k.circuits = s.Feeds, len(s.Coolant)
	longest := max(len(s.Parts), len(s.Movers), len(s.Supplies))
	k.yes, k.no = slices.Repeat([]bool{true}, longest), make([]bool, longest)
	if k.inside, err = inside.New(s); err != nil {
		return spoken(err, map[string][]string{"part": k.parts, "mover": k.fans, "supply": namesOf(supplies)})
	}
	return nil
}

// The default curve of a fan in the air. Nobody measured its rates.
var defaultInlet = [][2]float64{{23, 0.2}, {41, 0.7}}

const fanRises, fanFalls = 0.02, 0.005 // of full speed in a second

// curves gives each fan its curve, and the default one to a fan that states none, unless it moves coolant alone.
func (c *compiler) curves(k *deviceKind, s *inside.Spec, spec DeviceKind, fans []entry[Fan], parts index, at string) error {
	moves := func(streams []inside.Stream, fan int) bool {
		return slices.ContainsFunc(streams, func(one inside.Stream) bool {
			return slices.ContainsFunc(one.Stages, func(t inside.Stage) bool { return slices.Contains(t.Movers, fan) })
		})
	}
	var warmed []int
	for i, p := range s.Parts {
		if p.Body.Stores > 0 {
			warmed = append(warmed, i)
		}
	}
	k.curved = make([]bool, len(fans))
	for i, f := range fans {
		curve := f.spec.Curve
		if curve == nil {
			if !moves(s.Air, i) && moves(s.Coolant, i) {
				continue
			}
			curve = &Curve{Inlet: defaultInlet}
		}
		lines, err := linesOf(*curve, s.Parts, k.limits, parts, warmed, f.spec.Curve == nil && f.spec.Supply == "")
		if err != nil {
			return fmt.Errorf("fans/%s/curve%w", f.name, err)
		}
		m := &s.Movers[i]
		m.Curves, m.Rises, m.Falls, k.curved[i] = lines, fanRises, fanFalls, true
		if curve.Rises != nil {
			m.Rises = *curve.Rises
		}
		if curve.Falls != nil {
			m.Falls = *curve.Falls
		}
	}
	for _, name := range sorted(spec.Fans) {
		names, _, err := expand(name)
		if err != nil || spec.Fans[name].Curve != nil || !k.curved[slices.Index(k.fans, names[0])] {
			continue
		}
		c.or(at+"/fans/"+name+"/curve/rises", nil, fanRises)
		c.or(at+"/fans/"+name+"/curve/falls", nil, fanFalls)
	}
	return nil
}

// linesOf returns the curves of inside for one of a fan. followsAll says that it goes by each part that warms.
func linesOf(c Curve, all []inside.Part, limits []float64, by index, warmed []int, followsAll bool) (out []inside.Curve,
	err error) {
	points := func(pairs [][2]float64) (out []inside.Point) {
		for _, p := range pairs {
			out = append(out, inside.Point{At: p[0], Speed: p[1]})
		}
		return out
	}
	if c.Inlet != nil {
		out = append(out, inside.Curve{Of: inside.Inlet, Points: points(c.Inlet)})
	}
	var followed []int
	for _, pattern := range c.Of {
		names, _, err := expand(pattern)
		if err != nil {
			return nil, fmt.Errorf("/of: %w", err)
		}
		for _, name := range names {
			i, err := by.find("part", name)
			if err != nil {
				return nil, fmt.Errorf("/of: %w", err)
			}
			if all[i].Body.Stores == 0 {
				return nil, fmt.Errorf("/of: %s has no body", name)
			}
			followed = append(followed, i)
		}
	}
	if c.Of == nil && (c.Parts != nil || followsAll) {
		followed = warmed
	}
	for _, i := range followed {
		line := points(c.Parts)
		if c.Parts == nil {
			line = inside.ByLimit(limits[i])
		}
		out = append(out, inside.Curve{Of: i, Points: line})
	}
	if out == nil {
		return nil, errors.New(": it follows neither the inlet nor a part")
	}
	return out, nil
}

// stream returns a stream but for its flow, whose unit differs.
func (c *compiler) stream(s Stream, by bodies, exponent float64, at string) (inside.Stream, error) {
	made := inside.Stream{Exponent: c.or(at+"/exponent", s.Exponent, exponent)}
	movers, behind := 0, false
	for n, st := range s.Stages {
		stage := inside.Stage{Mixes: st.Mixes}
		named := map[string]bool{}
		for _, pattern := range st.Past {
			names, _, err := expand(pattern)
			if err != nil {
				return made, fmt.Errorf("stages/%d/past/%s: %w", n, pattern, err)
			}
			for _, name := range names {
				named[name] = true
				if i, fan := by.fans[name]; fan {
					stage.Movers = append(stage.Movers, i)
					movers++
					continue
				}
				i, part := by.parts[name]
				if !part {
					var supply bool
					if i, supply = by.supplies[name]; !supply {
						return made, fmt.Errorf("stages/%d/past: there is no part, fan or supply %q", n, name)
					}
				}
				place := inside.Place{Index: i}
				if part {
					stage.Parts = append(stage.Parts, place)
				} else {
					stage.Supplies = append(stage.Supplies, place)
				}
			}
		}
		if err := setPlaces(&stage, st, by, named, n); err != nil {
			return made, err
		}
		behind = behind || len(st.Behind) > 0
		made.Stages = append(made.Stages, stage)
	}
	if behind {
		made.Walls = c.or(at+"/walls", s.Walls, 0.7)
	} else if s.Walls != nil {
		return made, errors.New("walls: no part of it is behind a fan")
	}
	if movers > 0 {
		made.Chassis, made.Hole = c.or(at+"/chassis", s.Chassis, 0.4), c.or(at+"/hole", s.Hole, 0.5)
	} else if s.Chassis != nil || s.Hole != nil {
		return made, errors.New("chassis, hole: no fan is in it")
	}
	return made, nil
}

// setPlaces fills in what a stage says of single parts and supplies.
func setPlaces(stage *inside.Stage, st Stage, by bodies, named map[string]bool, n int) error {
	place := func(name string) *inside.Place {
		for i := range stage.Parts {
			if at, ok := by.parts[name]; ok && stage.Parts[i].Index == at {
				return &stage.Parts[i]
			}
		}
		for i := range stage.Supplies {
			if at, ok := by.supplies[name]; ok && stage.Supplies[i].Index == at {
				return &stage.Supplies[i]
			}
		}
		return nil
	}
	shares, err := each("share", st.Share)
	if err != nil {
		return fmt.Errorf("stages/%d/%w", n, err)
	}
	for _, s := range shares {
		p := place(s.name)
		if !named[s.name] || p == nil {
			return fmt.Errorf("stages/%d/share/%s: no such part is in this stage", n, s.name)
		}
		p.Share = s.spec
	}
	behind, err := each("behind", st.Behind)
	if err != nil {
		return fmt.Errorf("stages/%d/%w", n, err)
	}
	for _, b := range behind {
		p := place(b.name)
		if !named[b.name] || p == nil {
			return fmt.Errorf("stages/%d/behind/%s: no such part is in this stage", n, b.name)
		}
		for _, pattern := range allNumbered(b.spec, b.number) {
			fans, _, err := expand(pattern)
			if err != nil {
				return fmt.Errorf("stages/%d/behind/%s: %w", n, b.name, err)
			}
			for _, fan := range fans {
				i, err := by.fans.find("fan", fan)
				if err != nil {
					return fmt.Errorf("stages/%d/behind/%s: %w", n, b.name, err)
				}
				p.Behind = append(p.Behind, i)
			}
		}
	}
	return nil
}

func fitted(efficiency [][2]float64) (loss.Curve, error) {
	points := make([]loss.Point, len(efficiency))
	for i, p := range efficiency {
		points[i] = loss.Point{Load: p[0], Efficiency: p[1]}
	}
	return loss.Fit(points)
}

// exchanger returns an exchanger. The flow of what is cooled is in units of a size in m3/s, and stores some J/(m3 K).
func (c *compiler) exchanger(e Exchanger, unit, stores float64, at string) (exchanger.Exchanger, error) {
	x := exchanger.Exchanger{UA: e.UA, HotFlow: float64(e.Flow * unit), ColdFlow: float64(e.Water * litre),
		HotPower: c.or(at+"/exponent", e.Exponent, 0.7), ColdPower: c.or(at+"/waterExponent", e.WaterExponent, 0.7),
		ColdPart: c.or(at+"/waterPart", e.WaterPart, 0.5)}
	if (e.UA != 0) == (e.Watts != 0 || e.Difference != 0) {
		return x, errors.New("it has either ua, or watts and difference")
	}
	if e.UA == 0 {
		var err error
		x.UA, err = exchanger.Rate(e.Watts, e.Difference, exchanger.Of(x.HotFlow, stores), exchanger.Of(x.ColdFlow,
			exchanger.Water))
		if err != nil {
			return x, err
		}
	}
	return x, x.Check()
}
