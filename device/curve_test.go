// SPDX-License-Identifier: Apache-2.0

package device_test

import (
	"math"
	"slices"
	"testing"

	"github.com/sineferro/roost/platform/physics"
	"github.com/sineferro/updraft/device"
)

// curved is small with its fan left to a curve: 0.2 at an inlet of 23 C to 0.7 at 41, and a line of each part of of.
func curved(of []string, byLimit bool) *physics.Device {
	d := small()
	d.Movers[0].Speed = ""
	d.Movers[0].Curve = &physics.Curve{Inlet: []physics.CurvePoint{{Temperature: 23, Speed: 0.2}, {Temperature: 41, Speed: 0.7}},
		ByLimit: byLimit, Of: of, Rises: 0.02, Falls: 0.005}
	if !byLimit && of != nil {
		d.Movers[0].Curve.Parts = []physics.CurvePoint{{Temperature: 30, Speed: 0.2}, {Temperature: 60, Speed: 1}}
	}
	return d
}

// restSpeed returns the speed of the fan at rest, and what rest came to.
func restSpeed(t *testing.T, d *physics.Device, read map[string]float64, given func(string) bool) (float64, []float64) {
	t.Helper()
	h := deviceOf(t, d)
	in := h.Input(allOn(), calm(read), given)
	_, out, err := h.Rest(in)
	if err != nil {
		t.Fatal(err)
	}
	var told float64
	names := h.Tells()
	h.Told(&in, &out, func(i int, is float64) {
		if names[i] == "fan1.rotation" {
			told = is / 9000
		}
	})
	return told, []float64{out.Parts[0].Temperature, out.Parts[1].Temperature}
}

func inletLine(at float64) float64 { return min(max(0.2+0.5*(at-23)/18, 0.2), 0.7) }

func limitLine(at, limit float64) float64 { return min(max(0.2+0.8*(at-limit+35)/35, 0.2), 1) }

// A fan without a speed follows its curve, and its rotation says how fast it turns.
func TestCurve(t *testing.T) {
	inlet := map[string]float64{"air.in": 32}
	t.Run("the inlet alone, by the air", func(t *testing.T) {
		if got, _ := restSpeed(t, curved(nil, false), inlet, none); !near(got, inletLine(32)) {
			t.Errorf("the fan turns at %v", got)
		}
	})
	t.Run("the inlet as its sensor shows it, once somebody says that", func(t *testing.T) {
		read := map[string]float64{"air.in": 32, "air.sensor": 39}
		if got, _ := restSpeed(t, curved(nil, false), read, each); !near(got, inletLine(39)) {
			t.Errorf("the fan turns at %v", got)
		}
		if reads := deviceOf(t, curved(nil, false)).Reads(); !slices.Contains(reads, "air.sensor") {
			t.Errorf("Reads = %v", reads)
		}
	})
	t.Run("a stated line of a part", func(t *testing.T) {
		got, warm := restSpeed(t, curved([]string{"board"}, false), nil, none)
		want := max(inletLine(25), min(max(0.2+0.8*(warm[1]-30)/30, 0.2), 1))
		if math.Abs(got-want) > 0.02 || want <= inletLine(25) {
			t.Errorf("the fan turns at %v with the board at %v, want %v", got, warm[1], want)
		}
	})
	for name, limit := range map[string]*float64{"a line by the limit of a part": new(70.0), "and by 85 C without one": nil} {
		t.Run(name, func(t *testing.T) {
			d := curved([]string{"board"}, true)
			d.Parts[1].Limit = limit
			most := 85.0
			if limit != nil {
				most = *limit
			}
			read := map[string]float64{"board.watts": 190}
			got, warm := restSpeed(t, d, read, none)
			if want := max(inletLine(25), limitLine(warm[1], most)); !near(got, want) || want <= inletLine(25) || want == 1 {
				t.Errorf("the fan turns at %v with the board at %v, want %v", got, warm[1], want)
			}
		})
	}
	t.Run("the speed of the curve is what Input leaves it to, and it comes there by its rate", func(t *testing.T) {
		h := deviceOf(t, curved(nil, false))
		in := h.Input(allOn(), calm(inlet), none)
		state, _, err := h.Step(h.Start(25), in, 10)
		if err != nil {
			t.Fatal(err)
		}
		if in.Speed[0] != -1 || !slices.Equal(state.Speeds, []float64{0.2}) {
			t.Errorf("Speed = %v, and after 10 s %v", in.Speed, state.Speeds)
		}
	})
}

func TestNoCurve(t *testing.T) {
	d := small()
	d.Movers[0].Speed = ""
	if in := deviceOf(t, d).Input(allOn(), calm(nil), none); in.Speed[0] != 1 {
		t.Errorf("a pump that follows nothing has the speed %v", in.Speed[0])
	}
	bad := curved([]string{"gpu9"}, true)
	if _, err := device.New(bad); err == nil {
		t.Error("a curve of a part that is not there is taken")
	}
}

// A die warms and is seen apart from its sink.
func TestDie(t *testing.T) {
	d := small()
	d.Parts[0].Die = 25
	d.Parts[0].Leaks, d.Parts[0].LeaksFrom = 2, 40
	h := deviceOf(t, d)
	in := h.Input(allOn(), calm(map[string]float64{"gpu1.foul": 3}), none)
	state, out, err := h.Step(h.Start(30), in, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Dies) != 2 || state.Dies[0] <= state.Parts[0]+1 || out.Parts[0].Temperature != state.Dies[0] {
		t.Fatalf("the dies are at %v, the sinks at %v", state.Dies, state.Parts)
	}
	watts := out.Power.Parts[0].Watts
	h.Seen(0, 50, &in, &state, &out)
	// 3 x 0.01 K/W is between the die and its sink.
	if state.Dies[0] != 50 || !near(state.Parts[0], 50-0.03*watts) {
		t.Errorf("seen at 50 with %v W: the die %v, the sink %v", watts, state.Dies[0], state.Parts[0])
	}
	h.Seen(1, 45, &in, &state, &out)
	if state.Dies[1] != state.Parts[1] {
		t.Errorf("a part without a die has %v and %v", state.Dies[1], state.Parts[1])
	}
	// What leaks goes by the die, which is the sensor.
	if got, err := h.Watts(0, 60, calm(map[string]float64{"gpu1.load": 0})); err != nil || math.Abs(got-140) > 1e-5 {
		t.Errorf("Watts = %v, %v, want 140", got, err)
	}
}
