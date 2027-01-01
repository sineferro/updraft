// SPDX-License-Identifier: Apache-2.0

package device

import (
	"errors"
	"slices"

	"github.com/sineferro/roost/platform/physics"

	"github.com/sineferro/updraft/edge"
)

// Edge is what a plant hears of a machine that works itself out, and gives it, by the signals of its hardware file. Nothing
// changes it.
type Edge struct {
	from  *physics.Device
	cords []int // of each feed of the machine, or nil if nothing says otherwise than Out does
}

// EdgeOf is the edge of d, or an error where d keeps from us what a plant has to know: its draw, by each of its feeds or else
// as one number, the heat that leaves with its air, and of each circuit its heat and what it lets pass.
func EdgeOf(d *physics.Device) (*Edge, error) {
	e := &Edge{from: d}
	if len(e.draw()) == 0 {
		return nil, errors.New("physics: none of its signals tells its draw")
	}
	if d.Tells[physics.Exhaust] == "" {
		return nil, errors.New("physics.tells: none of its signals tells its exhaust")
	}
	for _, c := range d.Coolant {
		if c.Tells[physics.Heat] == "" || c.Tells[physics.Passes] == "" {
			return nil, errors.New("physics.coolant: a circuit does not tell its heat and what it lets pass")
		}
	}
	return e, nil
}

// Cords is e with its feeds on the cords of a plant: feed i of the machine is cord of[i], or none in particular if that is
// below 0.
func (e *Edge) Cords(of []int) *Edge { return &Edge{from: e.from, cords: slices.Clone(of)} }

// drawn is a signal that tells watts, and the feed of the machine that they come by, or -1 for all of them.
type drawn struct {
	signal string
	feed   int
}

// draw is what tells the watts of the machine: each of its feeds, or else one signal for all.
func (e *Edge) draw() []drawn {
	var by []drawn
	for i, f := range e.from.Feeds {
		signal := f.Tells[physics.Draw]
		if signal == "" {
			by = nil
			break
		}
		by = append(by, drawn{signal, i})
	}
	if by == nil {
		if signal := e.from.Tells[physics.Draw]; signal != "" {
			return []drawn{{signal, -1}}
		}
	}
	return by
}

// Tells are the signals that Out reads.
func (e *Edge) Tells() []string {
	var all []string
	for _, d := range e.draw() {
		all = append(all, d.signal)
	}
	add := func(of map[string]string, words ...string) {
		for _, word := range words {
			if of[word] != "" {
				all = append(all, of[word])
			}
		}
	}
	add(e.from.Tells, physics.Exhaust, physics.Shed, physics.Speed)
	for _, c := range e.from.Coolant {
		add(c.Tells, physics.Heat, physics.Passes)
	}
	return all
}

// Takes are the signals that In has values for.
func (e *Edge) Takes() []string {
	all := []string{e.from.Air.Inlet, e.from.Air.Sensor, e.from.Air.Flow}
	for _, c := range e.from.Coolant {
		all = append(all, c.Inlet, c.Flow)
	}
	return slices.DeleteFunc(all, func(signal string) bool { return signal == "" })
}

// Out is what crosses the edge of the machine, within what a model can bear, by what read says of its signals, which is never
// a NaN. What has no value is not drawn or given off, as of a machine that is off, but what a circuit let pass in was it lets
// pass still: a cold plate stays open. A machine that tells no speed turns fully while it has power.
//
// live says of each cord whether it has power. A draw that is told by feed is on the cord of that feed, which without Cords is
// the one of the same place if there are as many cords as feeds. What is on no cord in particular is drawn in equal parts by
// those that have power.
func (e *Edge) Out(read func(signal string) (float64, bool), live []bool, was edge.Out) edge.Out {
	getOr := func(signal string, without, least, most float64) float64 {
		x, says := read(signal)
		if !says {
			x = without
		}
		return min(max(x, least), most)
	}
	get := func(signal string, least, most float64) float64 { return getOr(signal, 0, least, most) }
	powered := 0
	for _, on := range live {
		if on {
			powered++
		}
	}
	out := edge.Out{Feeds: make([]float64, len(live)), Coolant: make([]edge.Branch, len(e.from.Coolant))}
	for _, d := range e.draw() {
		watts := get(d.signal, 0, mostWatts)
		cord := -1
		switch {
		case d.feed < 0:
		case e.cords != nil:
			cord = e.cords[d.feed]
		case len(live) == len(e.from.Feeds):
			cord = d.feed
		}
		if cord >= 0 {
			out.Feeds[cord] += watts
			continue
		}
		for i, on := range live {
			if on {
				out.Feeds[i] += watts / float64(powered)
			}
		}
	}
	out.Exhaust = get(e.from.Tells[physics.Exhaust], -mostWatts, mostWatts)
	if signal := e.from.Tells[physics.Shed]; signal != "" {
		out.Shed = get(signal, -mostWatts, mostWatts)
	}
	if signal := e.from.Tells[physics.Speed]; signal != "" {
		out.Speed = get(signal, 0, 1)
	} else if powered > 0 {
		out.Speed = 1
	}
	for i, c := range e.from.Coolant {
		before := 0.0
		if i < len(was.Coolant) {
			before = float64(was.Coolant[i].Passes * litresAMinute)
		}
		out.Coolant[i] = edge.Branch{Heat: get(c.Tells[physics.Heat], -mostWatts, mostWatts),
			Passes: getOr(c.Tells[physics.Passes], before, 0, mostPassing) / litresAMinute}
	}
	return out
}

// In has each signal of Takes take what it is in in, in the unit of the signal. A flow that nobody worked out is not given.
func (e *Edge) In(in edge.In, each func(signal string, value float64)) {
	temperature := func(signal string, c float64) {
		if signal != "" {
			each(signal, c)
		}
	}
	flow := func(signal string, of edge.Stream, unit float64) {
		if signal != "" && of.Told {
			each(signal, float64(of.Flow*unit))
		}
	}
	temperature(e.from.Air.Inlet, in.Air.Temperature)
	temperature(e.from.Air.Sensor, in.Air.Sensor)
	flow(e.from.Air.Flow, in.Air.Stream, cubicMetresAMinute)
	for i, c := range e.from.Coolant {
		if i < len(in.Coolant) {
			temperature(c.Inlet, in.Coolant[i].Temperature)
			flow(c.Flow, in.Coolant[i].Stream, litresAMinute)
		}
	}
}
