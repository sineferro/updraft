// SPDX-License-Identifier: Apache-2.0

package device_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/platform/physics"

	"github.com/sineferro/updraft/device"
	"github.com/sineferro/updraft/edge"
)

// heard is a machine of two feeds and two circuits that says all that a plant hears.
func heard() *physics.Device {
	circuit := func(of string) physics.Coolant {
		return physics.Coolant{Inlet: of + ".in", Flow: of + ".flow",
			Stream: physics.Stream{Tells: map[string]string{physics.Heat: of + ".heat", physics.Passes: of + ".passes"}}}
	}
	return &physics.Device{
		Feeds:   []physics.Feed{{Name: "a"}, {Name: "b"}},
		Air:     physics.Air{Inlet: "in", Sensor: "in.shown", Flow: "in.flow"},
		Tells:   map[string]string{physics.Draw: "watts", physics.Exhaust: "out", physics.Shed: "shed", physics.Speed: "speed"},
		Coolant: []physics.Coolant{circuit("left"), circuit("right")},
	}
}

// perFeed has each feed of d tell its own draw.
func perFeed(d *physics.Device) *physics.Device {
	for i := range d.Feeds {
		d.Feeds[i].Tells = map[string]string{physics.Draw: d.Feeds[i].Name + ".watts"}
	}
	return d
}

func edgeOf(t *testing.T, d *physics.Device) *device.Edge {
	t.Helper()
	e, err := device.EdgeOf(d)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func from(values map[string]float64) func(string) (float64, bool) {
	return func(signal string) (float64, bool) {
		v, says := values[signal]
		return v, says
	}
}

func TestEdgeOfRefuses(t *testing.T) {
	for want, spoil := range map[string]func(*physics.Device){
		"tells its draw":                 func(d *physics.Device) { delete(d.Tells, physics.Draw) },
		"tells its exhaust":              func(d *physics.Device) { delete(d.Tells, physics.Exhaust) },
		"its heat and what it lets pass": func(d *physics.Device) { delete(d.Coolant[1].Tells, physics.Passes) },
		"does not tell its heat":         func(d *physics.Device) { delete(d.Coolant[0].Tells, physics.Heat) },
	} {
		d := heard()
		spoil(d)
		if _, err := device.EdgeOf(d); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", want, err)
		}
	}
	// A draw by each feed is a draw, and by one of them alone it is none.
	d := perFeed(heard())
	delete(d.Tells, physics.Draw)
	edgeOf(t, d)
	d.Feeds[1].Tells = nil
	if _, err := device.EdgeOf(d); err == nil {
		t.Error("the draw of one feed of two is taken for all of it")
	}
}

func TestEdgeSignals(t *testing.T) {
	rest := []string{"out", "shed", "speed", "left.heat", "left.passes", "right.heat", "right.passes"}
	if got := edgeOf(t, heard()).Tells(); !slices.Equal(got, append([]string{"watts"}, rest...)) {
		t.Errorf("Tells = %v", got)
	}
	if got := edgeOf(t, perFeed(heard())).Tells(); !slices.Equal(got, append([]string{"a.watts", "b.watts"}, rest...)) {
		t.Errorf("Tells by feed = %v", got)
	}
	bare := heard()
	bare.Air = physics.Air{}
	bare.Coolant = bare.Coolant[:1]
	bare.Coolant[0].Inlet, bare.Coolant[0].Flow = "", ""
	delete(bare.Tells, physics.Shed)
	delete(bare.Tells, physics.Speed)
	e := edgeOf(t, bare)
	if got := e.Tells(); !slices.Equal(got, []string{"watts", "out", "left.heat", "left.passes"}) || len(e.Takes()) != 0 {
		t.Errorf("with less: Tells = %v, Takes = %v", got, e.Takes())
	}
	if got := edgeOf(t, heard()).Takes(); !slices.Equal(got,
		[]string{"in", "in.shown", "in.flow", "left.in", "left.flow", "right.in", "right.flow"}) {
		t.Errorf("Takes = %v", got)
	}
}

// What the cords draw, by which of them have power and what feed of the machine each is.
func TestEdgeDraw(t *testing.T) {
	all := map[string]float64{"watts": 900, "a.watts": 600, "b.watts": 300}
	for name, c := range map[string]struct {
		feeds bool // each tells its draw
		cords []int
		live  []bool
		want  []float64
	}{
		"one number, in equal parts":          {false, nil, []bool{true, true, true}, []float64{300, 300, 300}},
		"by the cords that have power":        {false, nil, []bool{true, false, true}, []float64{450, 0, 450}},
		"none has power":                      {false, nil, []bool{false, false}, []float64{0, 0}},
		"a cord for each feed":                {true, nil, []bool{true, false}, []float64{600, 300}},
		"two feeds on one cord":               {true, []int{1, 1}, []bool{true, true}, []float64{0, 900}},
		"feeds on cords in another order":     {true, []int{1, 0}, []bool{true, true}, []float64{300, 600}},
		"feeds that are on no cord are split": {true, []int{-1, -1}, []bool{true, false}, []float64{900, 0}},
		"one on a cord and one split":         {true, []int{1, -1}, []bool{true, true}, []float64{150, 750}},
		"fewer cords than feeds":              {true, nil, []bool{true}, []float64{900}},
		"more cords than feeds":               {true, nil, []bool{true, true, true}, []float64{300, 300, 300}},
	} {
		d := heard()
		if c.feeds {
			perFeed(d)
		}
		e := edgeOf(t, d)
		if c.cords != nil {
			e = e.Cords(c.cords)
		}
		if got := e.Out(from(all), c.live, edge.Out{}).Feeds; !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// Cords leaves the edge that it is asked of as it was.
	e := edgeOf(t, perFeed(heard()))
	e.Cords([]int{1, 0})
	if got := e.Out(from(all), []bool{true, true}, edge.Out{}).Feeds; !slices.Equal(got, []float64{600, 300}) {
		t.Errorf("after Cords the first edge draws %v", got)
	}
}

func TestEdgeOut(t *testing.T) {
	was := edge.Out{Coolant: []edge.Branch{{Heat: 1, Passes: 0.25}, {Heat: 2, Passes: 0.5}}}
	live := []bool{true}
	got := edgeOf(t, heard()).Out(from(map[string]float64{"watts": 500, "out": 400, "shed": 40, "speed": 0.5,
		"left.heat": 60, "left.passes": 90, "right.heat": -5}), live, was)
	want := edge.Out{Feeds: []float64{500}, Exhaust: 400, Shed: 40, Speed: 0.5,
		Coolant: []edge.Branch{{Heat: 60, Passes: 90.0 / 60000}, {Heat: -5, Passes: 0.5}}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("it is %+v, want %+v", got, want)
	}
	// What is beyond what updraft takes is held, and what has no value is not drawn or given off.
	got = edgeOf(t, heard()).Out(from(map[string]float64{"watts": 2e9, "out": -2e9, "speed": 2, "left.passes": 1e9,
		"right.passes": -1}), live, was)
	want = edge.Out{Feeds: []float64{1e9}, Exhaust: -1e9, Speed: 1,
		Coolant: []edge.Branch{{Passes: 1}, {}}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("held it is %+v, want %+v", got, want)
	}
	// With nothing said before, what a circuit does not say lets nothing pass.
	d := heard()
	delete(d.Tells, physics.Speed)
	e := edgeOf(t, d)
	got = e.Out(from(nil), live, edge.Out{})
	if got.Speed != 1 || got.Coolant[1] != (edge.Branch{}) {
		t.Errorf("a machine that tells no speed has %v with power, and %+v passes", got.Speed, got.Coolant[1])
	}
	if got = e.Out(from(nil), []bool{false}, was); got.Speed != 0 {
		t.Errorf("without power it turns at %v", got.Speed)
	}
}

func TestEdgeIn(t *testing.T) {
	d := heard()
	d.Air.Sensor = ""
	in := edge.In{
		Air: edge.Air{Temperature: 21, Sensor: 22, Stream: edge.Stream{Told: true, Flow: 0.5}},
		Coolant: []edge.Coolant{{Temperature: 30, Stream: edge.Stream{Told: true, Flow: 0.001}},
			{Temperature: 31, Stream: edge.Stream{Flow: 7}}},
	}
	var got []string
	edgeOf(t, d).In(in, func(signal string, value float64) { got = append(got, fmt.Sprintf("%s %v", signal, value)) })
	if want := []string{"in 21", "in.flow 30", "left.in 30", "left.flow 60", "right.in 31"}; !slices.Equal(got, want) {
		t.Errorf("it takes %q, want %q", got, want)
	}
	d.Air.Sensor = "in.shown"
	got = nil
	in.Air.Told, in.Coolant = false, nil
	edgeOf(t, d).In(in, func(signal string, value float64) { got = append(got, fmt.Sprintf("%s %v", signal, value)) })
	if want := []string{"in 21", "in.shown 22"}; !slices.Equal(got, want) {
		t.Errorf("with no flow told and no coolant it takes %q, want %q", got, want)
	}
}
