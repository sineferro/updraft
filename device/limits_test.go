// SPDX-License-Identifier: Apache-2.0

package device_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/roost/platform/physics"

	"github.com/sineferro/updraft/device"
	"github.com/sineferro/updraft/inside"
)

// resolve is what roost makes of a block, on a machine that has every part and signal, and two feeds for supplies psu1 and psu2.
func resolve(t *testing.T, text string) (*physics.Device, error) {
	t.Helper()
	var b physics.Block
	d := yaml.NewDecoder(strings.NewReader(text))
	d.KnownFields(true)
	if err := d.Decode(&b); err != nil {
		t.Fatal(err)
	}
	return b.Resolve(physics.Machine{
		Part: func(string) bool { return true },
		Signal: func(string) (physics.Signal, bool) {
			return physics.Signal{Input: true, Number: true, Value: true}, true
		},
		Region:  func(string) bool { return true },
		Sources: []string{"a"},
		Feeds: func(part string) []string {
			if part == "psu2" {
				return []string{"b"}
			}
			return []string{"a"}
		},
	})
}

// block is one of a part in air, with the keys of the part and of the stream, and whatever else there is.
func block(part, stream, more string) string {
	return "{from: invented, air: {inlet: in, flow: f, streams: {main: {past: [p], " + stream + "}}}, " +
		"parts: {p: {" + part + "}}" + more + "}"
}

const (
	plain = "idle: 100, stores: 100, passes: 10"
	wide  = "full: 6"
)

// What roost lets through at each end of each of its bounds, updraft takes.
func TestWhatRoostLetsThroughIsTaken(t *testing.T) {
	load := "idle: 1, busy: 2, load: l, stores: 100, passes: 10, clockExponent: "
	coolant := func(keys string) string {
		return ", coolant: {c: {inlet: ci, flow: cf, past: [q], " + keys + "}}"
	}
	// A second part, which stands in the coolant.
	cold := func(stream string) string {
		return "{from: invented, air: {inlet: in}, parts: {q: {idle: 100, stores: 100, passes: 10}}" + coolant(stream) + "}"
	}
	supply := func(keys string) string {
		return block(plain, wide, ", supplies: {psu1: {"+keys+"}}")
	}
	good := "rated: 1000, loss: [1, 0, 0]"
	for name, text := range map[string]string{
		"a part that draws nothing": block("idle: 0, stores: 100, passes: 10", wide, ""),
		"the most watts": block("idle: 1e9, busy: 1e9, load: l, ready: 1e9, job: j, lowest: 1e9, stores: 1, passes: 1",
			wide, ""),
		"the least clock exponent":    block(load+"1", wide, ""),
		"the most clock exponent":     block(load+"3", wide, ""),
		"leaks of the coldest":        block("idle: 1, leaks: 0, leaksFrom: -1000, stores: 100, passes: 10", wide, ""),
		"the most leak, of no body":   "{from: invented, air: {inlet: in}, parts: {p: {draw: w, leaks: 1e9, leaksFrom: 1000}}}",
		"the least stored":            block("idle: 1, stores: 1e-3, passes: 10", wide, ""),
		"the most of a body":          block("idle: 1, stores: 1e9, within: 1e3, toAir: 1e9, passes: 1e9", wide, ""),
		"the least passed":            block("idle: 1, stores: 1, passes: 1e-6", wide, ""),
		"the least air":               block(plain, "full: 0.05", ""),
		"the most air":                block(plain, "full: 6e7", ""),
		"all of a stream at nothing":  block(plain, wide+", exponent: 0, walls: 0, chassis: 0, hole: 0, mixes: 0", ""),
		"all of a stream at the most": block(plain, wide+", exponent: 1, walls: 1, chassis: 1, hole: 1e9, mixes: 1", ""),
		"the least share":             block(plain+", share: 1e-300", wide, ""),
		"all of the share":            block(plain+", share: 1", wide, ""),
		"no line":                     strings.Replace(block(plain, wide, ""), "inlet: in", "line: 0, inlet: in", 1),
		"the straightest line":        strings.Replace(block(plain, wide, ""), "inlet: in", "line: 0.95, inlet: in", 1),
		"the smallest supply":         supply("rated: 1e-3, loss: [0, 0, 0]"),
		"the largest supply":          supply("rated: 1e9, loss: [1e3, 1e3, 1e3]"),
		"a loss with a falling part":  supply("rated: 1, loss: [1e3, -1e3, 1e3]"),
		"points to the most load":     supply("rated: 1, efficiency: [[0.1, 0.9], [1, 0.95], [10, 0.9]]"),
		"the most of a mover":         block(plain, wide, ", movers: {m: {still: 1e9, turning: 1e9}}"),
		"the least coolant":           cold("full: 60000, capacity: 1"),
		"the most coolant":            cold("full: 1e9, capacity: 1e9, passes: 1e9"),
		"the least share of a feed": block(plain, wide, ", supplies: {psu1: {"+good+"}, psu2: {"+good+"}}, "+
			"feeds: {a: {share: 1e-9}, b: {share: 0.999999999}}"),
	} {
		d, err := resolve(t, text)
		if err != nil {
			t.Errorf("%s: roost refuses it: %v", name, err)
		} else if _, err := device.New(d); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Two things that roost cannot know without the equations, which updraft refuses. Each is let through by roost.
func TestWhatOnlyTheEquationsRefuse(t *testing.T) {
	for want, text := range map[string]string{
		// Roost holds the leak to what the body passes, and updraft to what the stream can take of that.
		"nothing holds it": block("idle: 1, leaks: 0.6, leaksFrom: 40, stores: 100, passes: 1e9", "full: 0.05", ""),
		"well apart": block(plain, wide,
			", supplies: {psu1: {rated: 1, efficiency: [[0.5, 0.9], [0.5000001, 0.9], [0.5000002, 0.9]]}}"),
	} {
		d, err := resolve(t, text)
		if err != nil {
			t.Errorf("%s: roost refuses it: %v", want, err)
		} else if _, err := device.New(d); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// A part that names no clock exponent has the same one in both, and both refuse the same ones.
func TestClockExponent(t *testing.T) {
	d, err := resolve(t, block(plain, wide, ""))
	if err != nil || d.Parts[0].ClockExponent != inside.ClockExponent {
		t.Fatalf("roost fills in %v, %v, want %d", d.Parts[0].ClockExponent, err, inside.ClockExponent)
	}
	for _, x := range []float64{math.Nextafter(1, 0), math.Nextafter(3, 4)} {
		part := fmt.Sprintf("idle: 1, busy: 2, load: l, stores: 1, passes: 1, clockExponent: %v", x)
		_, roost := resolve(t, block(part, wide, ""))
		_, updraft := inside.New(inside.Spec{Feeds: 1, Parts: []inside.Part{{Busy: 1, ClockExponent: x}}})
		if roost == nil || updraft == nil {
			t.Errorf("%v: roost says %v, and updraft %v", x, roost, updraft)
		}
	}
}
