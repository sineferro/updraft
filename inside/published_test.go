// SPDX-License-Identifier: Apache-2.0

package inside

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
)

const (
	cfm = 4.719e-4 // m3/s
	lpm = 1. / 60000
	// PG25, water with a quarter of propylene glycol, at 25 C, and water, J/(m3 K).
	pg25  = 1021.52 * 3967.5
	water = 997.05 * 4187
)

// published is one number that somebody else has published, beside ours. Sources are by their numbers in docs/math/inside.md,
// which says how the constants were found and what each comparison is worth.
type published struct {
	source, what     string
	theirs, computed float64
	within           float64 // in the unit of the number, by what the reading and the source allow, and not by our result
	kind             string  // fit: a constant was chosen to meet this number, or this one and others. test: none was
	misses           bool    // it is further off than that, and we say so
}

// plate is a cold plate with its resistances from the case to the coolant as it comes in, K/W, by l/min. The last flow is the
// highest.
type plate struct {
	source, name string
	capacity     float64
	flows        []float64
	resistances  []float64
}

func plates() []plate {
	many := []float64{.4, .5, .6, .7, .8, .9, 1, 1.2, 1.4, 1.6, 1.8, 2, 2.2, 2.4}
	return []plate{
		{"[8] fig. 5", "plate Y, PG25", pg25, []float64{.5, 1, 1.49, 1.99}, []float64{.0349, .0254, .0219, .0199}},
		{"[8] fig. 5", "plate X, PG25", pg25, []float64{.5, 1, 1.44, 1.99}, []float64{.0381, .0271, .0237, .0224}},
		{"[8] fig. 5", "plate Z, PG25", pg25, []float64{.5, 1, 1.5, 1.91}, []float64{.0399, .0285, .0253, .0236}},
		{"[9] fig. 10", "copper plate, water", water, []float64{.93, 1.02, 1.27, 1.4, 1.46},
			[]float64{.0365, .0357, .0334, .0328, .0326}},
		{"[10] fig. 16", "one plate, water", 997.05 * 4187, []float64{.5, 2}, []float64{.03906, .0189}},
		{"[10] fig. 10", "one plate, PG10", 1015.8 * 4103, []float64{.5, 2}, []float64{.0417, .0222}},
		{"[10] fig. 11", "one plate, PG25", pg25, []float64{.5, 2}, []float64{.04319, .02318}},
		{"[10] fig. 12", "one plate, PG55", 1042.72 * 3465, []float64{.5, 2}, []float64{.0497, .0277}},
		{"[10] fig. 13", "one plate, EG10", 1022.4 * 4091.5, []float64{.5, 2}, []float64{.0406, .0209}},
		{"[10] fig. 14", "one plate, EG25", 1041.94 * 3888.5, []float64{.5, 2}, []float64{.042, .0223}},
		{"[10] fig. 15", "one plate, EG55", 1089.28 * 3395, []float64{.5, 2}, []float64{.0465, .0257}},
		{"[11] fig. 7", "plate 1, PG25", pg25, many,
			[]float64{.0403, .0329, .0304, .0285, .0270, .0259, .0250, .0237, .0227, .0219, .0214, .0209, .0205, .0201}},
		{"[11] fig. 7", "plate 4, PG25", pg25, many,
			[]float64{.0374, .0320, .0293, .0272, .0258, .0244, .0238, .0225, .0215, .0207, .0202, .0197, .0194, .0192}},
		{"[11] fig. 8", "a plate, water", water, []float64{2, 3, 4, 5}, []float64{.0172, .01605, .0154, .0151}},
		{"[11] 6.3.3", "plates in a system, water", water, []float64{1.5, 3.5}, []float64{.019, .014}},
		{"[12] fig. 9b", "a chip on its plate, PG15", 1.015 * pg25, []float64{.32, 1.15}, []float64{.207, .153}},
	}
}

// steady returns what a body stands above its stream at rest, for each watt.
func steady(b Body, flow, capacity float64) float64 {
	return b.Within + 1/grip(b.Passes*math.Pow(flow, AirExponent), capacity)
}

// passes returns the W/K from a body to a stream that give a resistance.
func passes(resistance, capacity float64) float64 {
	return -capacity * math.Log(1-1/(resistance*capacity))
}

// until returns after how many seconds a processor of 86 J/K whose coolant stands passes 87 C, and what it ends at. 0.8 W/K go to
// air of 25 C. It is Model.Step in steps of 0.1 s.
func until(t *testing.T, watts, from float64) (seconds, level float64) {
	t.Helper()
	s := Spec{Feeds: 1, Parts: []Part{{Busy: watts, Body: Body{Stores: 86, ToAir: 0.8}}}}
	m, in := model(t, s), all(s)
	in.Edge.Air.Temperature = 25
	rest, _, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	if rest.Parts[0] <= 87 {
		return math.Inf(1), rest.Parts[0]
	}
	state := m.Start(from)
	for ; state.Parts[0] < 87; seconds += 0.1 {
		state, _ = step(t, m, state, in, 0.1)
	}
	return seconds, rest.Parts[0]
}

func comparisons(t *testing.T) (rows []published) {
	add := func(source, what string, theirs, computed, within float64, kind string) {
		rows = append(rows, published{source, what, theirs, computed, within, kind, false})
	}
	missed := func(source, what string, theirs, computed, within float64, kind string) {
		rows = append(rows, published{source, what, theirs, computed, within, kind, true})
	}

	// Two cards in a duct: the flow at which each may stand in air of a temperature. Both numbers of each were fitted.
	for _, card := range []struct {
		source, name string
		watts, limit float64
		body         Body
		flows, rises []float64
	}{
		{"[1] table 6", "GPU card of 250 W", 250, 80, Body{Within: 0.0510, Passes: 25.15}, []float64{15, 19, 26, 37},
			[]float64{45, 40, 35, 30}},
		{"[2] table 3-1", "GPU card of 600 W", 600, 80, Body{Within: 0.0078, Passes: 23.55}, []float64{43, 51, 65, 84, 125},
			[]float64{55, 50, 45, 40, 35}},
	} {
		full := card.flows[len(card.flows)-1]
		for i, flow := range card.flows {
			rise := card.watts * steady(card.body, flow/full, edge.AirPerDegree*cfm*flow)
			add(card.source, fmt.Sprintf("%s at %v CFM: K above the air", card.name, flow), card.rises[i], rise, 1, "fit")
		}
	}

	// Two processors at three speeds of the fans. The flow is not given, so all of the resistance that follows it is that of the
	// body here. Both numbers are from the lowest and the highest speed.
	for _, c := range []struct {
		name               string
		slow, middle, fast float64
	}{{"1 at 25 C", 42.5, 31.5, 28}, {"1 at 35 C", 44, 31.5, 26}, {"2 at 25 C", 47.5, 33.5, 28}, {"2 at 35 C", 51, 36, 30}} {
		by := func(rpm float64) float64 { return 1 / grip(math.Pow(rpm/16600, AirExponent), 1e9) }
		slope := (c.slow - c.fast) / (by(3500) - by(16600))
		add("[3] fig. 9 to 12", "processor "+c.name+" at 9800 rpm: K above the air", c.middle,
			c.fast+slope*(by(9800)-by(16600)), 1, "test")
	}

	// Four parts of 400 W before four others, in 840 CFM.
	rows = append(rows, rear(t))

	// What it costs in power of the fans to have the same flow with one out. The chassis takes 0.4 in all three rows, which was
	// chosen for the first.
	cost := func(n int) float64 {
		s := Stream{Chassis: 0.4}
		return float64(n-1) / float64(n) * math.Pow(s.free(1, n-1, n, 1), -3)
	}
	add("[13] table 7", "power of 3 of 4 fans of 120 mm over that of 4", 8.33/6.26, cost(4), 0.04, "fit")
	missed("[13] table 7", "power of 8 of 9 fans of 80 mm over that of 9", 6.23/6.41, cost(9), 0.03, "test")
	missed("[13] table 7", "power of 15 of 16 fans of 60 mm, 4 to a server", 12.81/12.66, (3+cost(4))/4, 0.03, "test")

	rows = append(rows, memory(t)...)

	// The two numbers of each plate are from its lowest and its highest flow, so those in between are tests. The model takes no
	// exponent below 0, and where the two flows ask for one, it is 0 and the number is from the highest flow alone. 5 % is for
	// what a reading of a figure and the power that is lost on the way to the plate may cost.
	for _, p := range plates() {
		last := len(p.flows) - 1
		at := func(i int) float64 { return passes(p.resistances[i], p.capacity*lpm*p.flows[i]) }
		full := at(last)
		n := max(math.Log(at(0)/full)/math.Log(p.flows[0]/p.flows[last]), 0)
		for i, flow := range p.flows {
			theirs := p.resistances[i]
			row := published{p.source, fmt.Sprintf("%s at %v l/min, n %.2f: K/W", p.name, flow, n), theirs,
				1 / grip(full*math.Pow(flow/p.flows[last], n), p.capacity*lpm*flow), 0.05 * theirs, "test", false}
			row.misses = p.name == "plate 1, PG25" && (flow == 0.5 || flow == 0.6) || p.name == "plate 4, PG25" && flow <= 0.7
			if i == last || i == 0 && n > 0 {
				row.kind = "fit"
			}
			rows = append(rows, row)
		}
	}

	// Pumps that stop: seconds until a processor of 140 W is at 87 C. The start is read off. The leakage is half of what is
	// stated for the whole way, as its mean. 86 J/K and 0.8 W/K were fitted to the first four.
	for _, c := range []struct {
		name                       string
		watts, from, leaks, theirs float64
		kind                       string
	}{
		{"coolant 45 C, all load", 140, 62, .03, 23, "fit"},
		{"coolant 20 C, all load", 140, 39, .0375, 34, "fit"},
		{"coolant 45 C, a quarter", 86, 51.5, .05, 56, "fit"},
		{"coolant 20 C, a quarter", 86, 29.5, .064, 82, "fit"},
		{"coolant 45 C, idle", 44.5, 36.5, .075, 305, "test"},
		{"coolant 20 C, idle", 44.5, 22, .185, 353, "test"},
	} {
		seconds, level := until(t, c.watts*(1+c.leaks), c.from)
		name := "pumps stop, " + c.name
		if c.kind == "test" {
			add("[12] fig. 5, 6", name+": C at which it levels off", 86, level, 6, c.kind)
		}
		row := published{"[12] fig. 5, 6", name + ": s to 87 C", c.theirs, seconds, 0.1 * c.theirs, c.kind, c.kind == "test"}
		rows = append(rows, row)
	}
	// The same constants for a rack that has servers of that model too, which starts at 40 to 47 C and is throttled at 93 C.
	body := Body{Stores: 86, ToAir: 0.8}
	for _, from := range []float64{40, 47} {
		c, seconds := body.cooling(0, 0.1), 0.0
		for at := from; at < 93; seconds += 0.1 {
			at, _, _ = c.step(at, 144, 0, 25)
		}
		add("[14] fig. 4", fmt.Sprintf("pumps stop, from %v C: s to 93 C", from), 35, seconds, 8, "test")
	}
	// And for another server, whose processors are rated for 135 W. What they drew is not told.
	c, seconds := body.cooling(0, 0.1), 0.0
	for at := 47.; at < 88; seconds += 0.1 {
		at, _, _ = c.step(at, 135, 0, 25)
	}
	missed("[15] fig. 8", "both pumps stop at full load: s from 47 to 88 C", 14, seconds, 5, "test")
	// At rest at 61 C, 0.25 of 140 W went to the air.
	still := body.cooling(0, 1)
	_, _, air := still.step(61, 0.8*36, 0, 25)
	missed("[12]", "W into the air at 61 C, as anticipated there", 34.9, air, 3, "test")
	return rows
}

// rear is how much warmer the second four of eight parts of 400 W are than the first, if all of 840 CFM passes them.
func rear(t *testing.T) published {
	t.Helper()
	s := Spec{Feeds: 1}
	var stages []Stage
	for range 2 {
		var places []Place
		for range 4 {
			places = append(places, Place{Index: len(s.Parts), Share: 1. / 4})
			s.Parts = append(s.Parts, Part{Busy: 400, Body: Body{Stores: 600, Passes: 20}})
		}
		stages = append(stages, Stage{Parts: places})
	}
	s.Air = []Stream{{Full: 840 * cfm, Stages: stages}}
	in := all(s)
	in.Edge.Air.Stream = edge.Stream{Told: true, Flow: 840 * cfm}
	_, out, err := model(t, s).Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	return published{"[6] fig. 9", "K from the front GPUs to the rear ones, by their medians", 3,
		out.Parts[4].Temperature - out.Parts[0].Temperature, 1.5, "test", false}
}

// memory has two groups of memory at the sides of a server with five fans, all at full speed, and one of them out. The air was
// not told, and is taken as 25 C, so they stood 10 K above it.
func memory(t *testing.T) (rows []published) {
	t.Helper()
	s := Spec{Feeds: 1, Movers: make([]Mover, 5), Parts: []Part{{Busy: 10, Body: Body{Stores: 50, Passes: 1}},
		{Busy: 10, Body: Body{Stores: 50, Passes: 1}}}}
	s.Air = []Stream{{Full: 0.02, Exponent: AirExponent, Walls: 0.925, Chassis: 0.4, Stages: []Stage{
		{Movers: []int{0, 1, 2, 3, 4}},
		{Parts: []Place{{Index: 0, Share: 0.2, Behind: []int{0}}, {Index: 1, Share: 0.2, Behind: []int{1}}}}}}}
	in := all(s)
	in.Edge.Air.Temperature = 25
	m := model(t, s)
	_, before, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	in.MoverOn[0] = false
	_, after, err := m.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	risen := func(part int) float64 {
		return 25 + 10*(after.Parts[part].Temperature-25)/(before.Parts[part].Temperature-25)
	}
	// With a fan before the processors out, and each at a duty that we take for its speed: by how much the memory gets warmer.
	for _, c := range []struct{ duty, theirs float64 }{{1, 1}, {0.7, 4}, {0.55, 8}, {0.4, 6}} {
		for i := range in.Speed {
			in.Speed[i] = c.duty
		}
		at := func(on bool) float64 {
			in.MoverOn[0] = on
			_, out, err := m.Rest(in)
			if err != nil {
				t.Fatal(err)
			}
			return 10 * (out.Parts[1].Temperature - 25) / (before.Parts[1].Temperature - 25)
		}
		rows = append(rows, published{"[15] fig. 6", fmt.Sprintf("memory with a processor's fan out, duty %v: K warmer", c.duty),
			c.theirs, at(false) - at(true), 1, "test", c.duty < 1})
	}
	return append(rows, []published{
		{"[15] fig. 7", "memory 1 behind the fan at its side that is out, C, from 35", 66, risen(0), 4, "fit", false},
		{"[15] fig. 7", "memory 2 with that fan out", 40, risen(1), 1, "test", true},
		{"[15] fig. 7", "memory 2 behind the fan at its side that is out", 62, risen(0), 4, "fit", false},
		{"[15] fig. 7", "memory 1 with that fan out", 38, risen(1), 1, "test", true},
		{"[15] fig. 7", "memory 1 with the fan between them out", 45, risen(1), 1, "test", true},
		{"[15] fig. 7", "memory 2 with the fan between them out", 47, risen(1), 1, "test", true},
	}...)
}

// Each number that we found published for these equations, whether we meet it or not. A miss that ends is news too.
func TestPublished(t *testing.T) {
	var table strings.Builder
	fits, tests, misses := 0, 0, 0
	for _, r := range comparisons(t) {
		off, verdict := math.Abs(r.computed-r.theirs), "met"
		if off > r.within {
			verdict = "missed"
			misses++
		}
		if r.kind == "fit" {
			fits++
		} else {
			tests++
		}
		fmt.Fprintf(&table, "%-15s %-66s %8.4g %8.4g %7.2g  %-4s %s\n", r.source, r.what, r.theirs, r.computed, r.within, r.kind,
			verdict)
		if (off > r.within) != r.misses {
			t.Errorf("%s, %s: they have %v and we %v, within %v, and the table has a miss: %v", r.source, r.what, r.theirs,
				r.computed, r.within, r.misses)
		}
	}
	t.Logf("%d fits and %d tests, %d of all are missed\n%s", fits, tests, misses, table.String())
}
