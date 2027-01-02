// SPDX-License-Identifier: Apache-2.0

// Package edgeapi is the contract by which a plant and a device that lives in another program tell each other air, heat and
// power. The plant is the client and the device the server, which answers three calls, the same in every program:
//
//	GET  /v0/edge        what the device is, and who drives it. It changes nothing
//	POST /v0/edge/step   what the device is given from now on, whole each time. The answer is what it does
//	POST /v0/edge/leave  the driver lets go
//
// # For whoever serves it
//
// Package edgeapi/edgeserver is the server: it has the calls, the driver, the refusals and the OpenAPI document, and asks of
// you only its Device. Mount it on the listener of your operator API, so that address, token and TLS are those. Package
// edgeapi/edgetest holds your server to what a plant relies on.
//
// A Step is whole: whatever it does not say is not so any more. Compare it with what your machine has and not with the step
// before, so that a restore of either side heals itself. Units are C, W and m3/s, and power is by cord, in the order of
// Edge.Cords. A cord that is dark gives nothing, and what your machine draws is then none of it. Cap is the W that the machine
// may draw, and is sent only if Edge.TakesCap says so.
//
// There are two kinds of device, by Edge.Mode. A driven one has no time but the steps: it passes Step.Seconds with what it is
// given, and answers the mean of that time. A free one goes by its own clock: it takes the step for its coming ticks, answers at
// once with what its last tick told, and has no use for Seconds. If SetsScale, it takes Step.Scale as its own whenever a step
// has one, and 0 holds it. A step of 0 seconds is a sign of life.
//
// One driver has the device at a time, by Seat, which package edgeserver has for you. While it is linked, a program keeps its
// operator off the same facts, and refuses with the word Linked what would say the edge, take a linked cord or set the scale.
// After the lease those are free again, and the machine keeps what it was told last.
package edgeapi

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/sineferro/libhootl/api/driven"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edge"
)

// The modes of a device.
const (
	Free   = driven.Free
	Driven = driven.Driven
)

// The bounds of what crosses.
const (
	MaxCords    = 64
	MaxCircuits = 16
	MaxLayers   = 16
	MaxName     = 64    // bytes, of a driver and of a cord
	MaxSeconds  = 86400 // of a step
	MaxBody     = 16 << 10
	MaxAnswer   = 64 << 10

	coldest, hottest = -273.15, 1000 // C
	mostWatts        = 1e9
	mostHeat         = 1e7  // W, that a device gives off into air, far more than any machine does
	mostFlow         = 1e6  // m3/s
	mostPassing      = 1    // m3/s at a drop of 1 kPa
	rounded          = 1e-6 // by which the shares of the layers may miss 1
)

// Edge is what a device is, and who drives it.
type Edge struct {
	Run       string    `json:"run" doc:"Another text each time that the program starts."`
	Mode      string    `json:"mode" doc:"How its time moves." enum:"free,driven"`
	Now       time.Time `json:"now" doc:"Its time."`
	Scale     float64   `json:"scale" doc:"Against real time. 0 where it stands, as a driven one does."`
	SetsScale bool      `json:"setsScale" doc:"Whether it takes the scale of a step as its own."`
	Cords     []string  `json:"cords" doc:"By cord, its name, \"\" for one that the machine cannot lose by itself."`
	Circuits  int       `json:"circuits" doc:"How many circuits of coolant it has."`
	TakesCap  bool      `json:"takesCap" doc:"Whether a step may cap what it draws."`
	// Driver, Number and Heard are left out while nobody drives it.
	Driver string `json:"driver,omitempty" doc:"Who drives it."`
	Number uint64 `json:"number,omitempty" doc:"The number of the driver's last step."`
	Heard  string `json:"heard,omitempty" doc:"How long ago the driver was last heard, as '0.4s'."`
}

// Step is what a device is given from now on.
type Step struct {
	Driver  string   `json:"driver" doc:"Who drives, another text each time that it starts." minLength:"1" maxLength:"64"`
	Number  uint64   `json:"number" doc:"One more than the last, and the last again is answered as before." minimum:"1"`
	Seconds float64  `json:"seconds" doc:"The time that a driven device passes. 0 is a sign of life." minimum:"0" maximum:"86400"`
	Scale   *float64 `json:"scale,omitempty" doc:"0 or 0.001 to 1000. Left out if stepped." minimum:"0" maximum:"1000"`
	Power   []bool   `json:"power" doc:"By cord, whether it has power." maxItems:"64"`
	In
	Cap *float64 `json:"cap,omitempty" doc:"The W that the machine may draw. Left out if nothing caps it." minimum:"0"`
}

// Stepped is what the device does.
type Stepped struct {
	Number uint64    `json:"number"`
	Now    time.Time `json:"now" doc:"The time of the device."`
	Scale  float64   `json:"scale"`
	Mode   string    `json:"mode" enum:"free,driven"`
	Out    Out       `json:"out"`
}

// Leave is a driver that lets go.
type Leave struct {
	Driver string `json:"driver" doc:"Who drives." minLength:"1" maxLength:"64"`
}

// Stream is a flow that somebody has worked out, or none.
type Stream struct {
	Told bool    `json:"told" doc:"Whether 'flow' says what passes, also if that is 0."`
	Flow float64 `json:"flow" doc:"m3/s."`
}

// Air is the air that a device is given.
type Air struct {
	Temperature float64 `json:"temperature" doc:"C, of what its parts breathe."`
	Sensor      float64 `json:"sensor" doc:"C, what a sensor at its inlet sees."`
	Stream
	Layers []Layer `json:"layers,omitempty" doc:"By height, from the bottom up, if it lies in more than one layer of air."`
}

// Layer is the part of a device that lies in one layer of air.
type Layer struct {
	Temperature float64 `json:"temperature" doc:"C, of what its parts breathe there."`
	Share       float64 `json:"share" doc:"Of the device, 0 to 1."`
}

// Coolant is what one circuit of a device is given.
type Coolant struct {
	Temperature float64 `json:"temperature" doc:"C."`
	Stream
}

// In is the air and the coolant that a device is given for a step.
type In struct {
	Air     Air       `json:"air"`
	Coolant []Coolant `json:"coolant" doc:"By circuit."`
}

// Out is what a device gives.
type Out struct {
	Feeds   []float64 `json:"feeds" doc:"W, what it draws from each cord."`
	Exhaust float64   `json:"exhaust" doc:"W, the heat that leaves with its air."`
	Shed    float64   `json:"shed" doc:"W, the heat that goes into the air around by any other way."`
	Speed   float64   `json:"speed" doc:"The free flow of its air as a part of the full one."`
	Coolant []Branch  `json:"coolant" doc:"By circuit."`
}

// Branch is what a circuit does to its loop.
type Branch struct {
	Heat   float64 `json:"heat" doc:"W, into the coolant."`
	Passes float64 `json:"passes" doc:"m3/s at a drop of 1 kPa."`
}

// InOf is what updraft gives a device, as a body.
func InOf(in edge.In) In {
	of := In{Air: Air{Temperature: in.Air.Temperature, Sensor: in.Air.Sensor, Stream: Stream(in.Air.Stream)},
		Coolant: []Coolant{}}
	for _, l := range in.Air.Layers {
		of.Air.Layers = append(of.Air.Layers, Layer(l))
	}
	for _, c := range in.Coolant {
		of.Coolant = append(of.Coolant, Coolant{c.Temperature, Stream(c.Stream)})
	}
	return of
}

// Edge is the body as updraft has it.
func (in In) Edge() edge.In {
	of := edge.In{Air: edge.Air{Temperature: in.Air.Temperature, Sensor: in.Air.Sensor, Stream: edge.Stream(in.Air.Stream)}}
	for _, l := range in.Air.Layers {
		of.Air.Layers = append(of.Air.Layers, edge.Layer(l))
	}
	for _, c := range in.Coolant {
		of.Coolant = append(of.Coolant, edge.Coolant{Temperature: c.Temperature, Stream: edge.Stream(c.Stream)})
	}
	return of
}

// OutOf is what a device gives, as a body.
func OutOf(out edge.Out) Out {
	of := Out{Feeds: append([]float64{}, out.Feeds...), Exhaust: out.Exhaust, Shed: out.Shed, Speed: out.Speed,
		Coolant: []Branch{}}
	for _, b := range out.Coolant {
		of.Coolant = append(of.Coolant, Branch(b))
	}
	return of
}

// Edge is the body as updraft has it.
func (out Out) Edge() edge.Out {
	of := edge.Out{Feeds: out.Feeds, Exhaust: out.Exhaust, Shed: out.Shed, Speed: out.Speed}
	for _, b := range out.Coolant {
		of.Coolant = append(of.Coolant, edge.Branch(b))
	}
	return of
}

// wrong keeps the first thing that is wrong, by its place. It never says what was there.
type wrong struct{ err error }

func (w *wrong) unless(holds bool, place, is string) {
	if !holds && w.err == nil {
		w.err = errors.New(place + ": " + is)
	}
}

// within also refuses a NaN.
func (w *wrong) within(x, least, most float64, place string) {
	w.unless(x >= least && x <= most, place, "out of range")
}

func (w *wrong) scale(x float64) {
	w.unless(x == 0 || x >= clock.MinScale && x <= clock.MaxScale, "scale", "out of range")
}

func (w *wrong) mode(mode string) { w.unless(mode == Free || mode == Driven, "mode", "unknown") }

// Check refuses a device that is out of bounds, as "place: what".
func (e Edge) Check() error {
	var w wrong
	w.mode(e.Mode)
	w.scale(e.Scale)
	w.unless(len(e.Cords) <= MaxCords, "cords", "too many")
	for i, name := range e.Cords {
		w.unless(len(name) <= MaxName, fmt.Sprintf("cords[%d]", i), "too long")
	}
	w.unless(e.Circuits >= 0 && e.Circuits <= MaxCircuits, "circuits", "out of range")
	return w.err
}

// Check refuses a step that the device of cannot be given, as "place: what".
func (s Step) Check(of Edge) error {
	var w wrong
	w.unless(s.Driver != "" && len(s.Driver) <= MaxName, "driver", "expected 1 to 64 bytes")
	w.unless(s.Number > 0, "number", "out of range")
	w.within(s.Seconds, 0, MaxSeconds, "seconds")
	if s.Scale != nil {
		w.scale(*s.Scale)
	}
	w.unless(len(s.Power) == len(of.Cords), "power", "another count than the cords")
	w.within(s.Air.Temperature, coldest, hottest, "air.temperature")
	w.within(s.Air.Sensor, coldest, hottest, "air.sensor")
	w.within(s.Air.Flow, -mostFlow, mostFlow, "air.flow")
	w.unless(len(s.Air.Layers) <= MaxLayers, "air.layers", "too many")
	all := 0.0
	for i, l := range s.Air.Layers {
		w.within(l.Temperature, coldest, hottest, fmt.Sprintf("air.layers[%d].temperature", i))
		w.within(l.Share, 0, 1, fmt.Sprintf("air.layers[%d].share", i))
		all += l.Share
	}
	w.unless(len(s.Air.Layers) == 0 || math.Abs(all-1) <= rounded, "air.layers", "the shares do not make 1")
	w.unless(len(s.Coolant) == of.Circuits, "coolant", "another count than the circuits")
	for i, c := range s.Coolant {
		w.within(c.Temperature, coldest, hottest, fmt.Sprintf("coolant[%d].temperature", i))
		w.within(c.Flow, -mostFlow, mostFlow, fmt.Sprintf("coolant[%d].flow", i))
	}
	if s.Cap != nil {
		w.unless(of.TakesCap, "cap", "the device takes none")
		w.within(*s.Cap, 0, mostWatts, "cap")
	}
	return w.err
}

// Check refuses an answer to asked that a plant cannot go by, as "place: what". A driver calls it for each answer.
func (s Stepped) Check(asked Step, of Edge) error {
	var w wrong
	w.unless(s.Number == asked.Number, "number", "not that of the step")
	w.mode(s.Mode)
	w.scale(s.Scale)
	w.unless(len(s.Out.Feeds) == len(of.Cords), "out.feeds", "another count than the cords")
	for i, watts := range s.Out.Feeds {
		w.within(watts, 0, mostWatts, fmt.Sprintf("out.feeds[%d]", i))
	}
	w.within(s.Out.Exhaust, -mostHeat, mostHeat, "out.exhaust")
	w.within(s.Out.Shed, -mostHeat, mostHeat, "out.shed")
	w.within(s.Out.Speed, 0, 1, "out.speed")
	w.unless(len(s.Out.Coolant) == of.Circuits, "out.coolant", "another count than the circuits")
	for i, b := range s.Out.Coolant {
		w.within(b.Heat, -mostWatts, mostWatts, fmt.Sprintf("out.coolant[%d].heat", i))
		w.within(b.Passes, 0, mostPassing, fmt.Sprintf("out.coolant[%d].passes", i))
	}
	return w.err
}
