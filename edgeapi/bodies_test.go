// SPDX-License-Identifier: Apache-2.0

package edgeapi_test

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/edgeapi"
)

// The layers of the air of a device cross as a body, and one without has no member of it.
func TestLayersOfADeviceCross(t *testing.T) {
	in := edge.In{Air: edge.Air{Temperature: 22, Sensor: 22, Layers: []edge.Layer{{Temperature: 20, Share: 0.25},
		{Temperature: 24, Share: 0.75}}}}
	body, err := json.Marshal(edgeapi.InOf(in))
	if err != nil {
		t.Fatal(err)
	}
	var read edgeapi.In
	if err := json.Unmarshal(body, &read); err != nil || !reflect.DeepEqual(read.Edge(), in) {
		t.Errorf("%s comes back as %+v: %v", body, read.Edge(), err)
	}
	in.Air.Layers = nil
	if body, err = json.Marshal(edgeapi.InOf(in)); err != nil || strings.Contains(string(body), "layers") {
		t.Errorf("one layer is %s: %v", body, err)
	}
}

func device() edgeapi.Edge {
	return edgeapi.Edge{Run: "b41c", Mode: edgeapi.Free, Now: time.Unix(0, 0).UTC(), Scale: 1, SetsScale: true,
		Cords: []string{"a", "b"}, Circuits: 1, TakesCap: true}
}

const example = `{"driver":"plant-7f3a","number":42,"seconds":1,"scale":1,"power":[true,true],
 "air":{"temperature":24.1,"sensor":24.1,"told":true,"flow":0.052,
  "layers":[{"temperature":23.2,"share":0.5},{"temperature":25,"share":0.5}]},
 "coolant":[{"temperature":32,"told":true,"flow":0.00015}],"cap":5200}`

func step(t *testing.T) (s edgeapi.Step) {
	t.Helper()
	d := json.NewDecoder(strings.NewReader(example))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The members of a step are those of the example, and each that is out of range is refused at its place.
func TestAStepIsRefusedAtItsPlace(t *testing.T) {
	good := step(t)
	if err := good.Check(device()); err != nil || good.Air.Layers[1].Temperature != 25 || *good.Cap != 5200 {
		t.Fatalf("the example: %v %+v", err, good)
	}
	nan, high := math.NaN(), 2000.0
	for place, change := range map[string]func(*edgeapi.Step){
		"driver":                    func(s *edgeapi.Step) { s.Driver = "" },
		"number":                    func(s *edgeapi.Step) { s.Number = 0 },
		"seconds":                   func(s *edgeapi.Step) { s.Seconds = 86401 },
		"scale":                     func(s *edgeapi.Step) { s.Scale = &high },
		"power":                     func(s *edgeapi.Step) { s.Power = []bool{true} },
		"air.temperature":           func(s *edgeapi.Step) { s.Air.Temperature = nan },
		"air.sensor":                func(s *edgeapi.Step) { s.Air.Sensor = -300 },
		"air.flow":                  func(s *edgeapi.Step) { s.Air.Flow = math.Inf(1) },
		"air.layers":                func(s *edgeapi.Step) { s.Air.Layers[0].Share = 0.25 },
		"air.layers[0].share":       func(s *edgeapi.Step) { s.Air.Layers[0].Share = -0.5 },
		"air.layers[1].temperature": func(s *edgeapi.Step) { s.Air.Layers[1].Temperature = nan },
		"coolant":                   func(s *edgeapi.Step) { s.Coolant = nil },
		"coolant[0].temperature":    func(s *edgeapi.Step) { s.Coolant[0].Temperature = high },
		"coolant[0].flow":           func(s *edgeapi.Step) { s.Coolant[0].Flow = nan },
		"cap":                       func(s *edgeapi.Step) { s.Cap = &nan },
	} {
		s := step(t)
		change(&s)
		if err := s.Check(device()); err == nil || !strings.HasPrefix(err.Error(), place+": ") {
			t.Errorf("%s: %v", place, err)
		}
	}
	many := step(t)
	many.Air.Layers = make([]edgeapi.Layer, edgeapi.MaxLayers+1)
	for i := range many.Air.Layers {
		many.Air.Layers[i].Share = 1.0 / float64(len(many.Air.Layers))
	}
	if err := many.Check(device()); err == nil || !strings.HasPrefix(err.Error(), "air.layers: ") {
		t.Errorf("17 layers: %v", err)
	}
	none := device()
	none.TakesCap = false
	if err := good.Check(none); err == nil || !strings.HasPrefix(err.Error(), "cap: ") {
		t.Errorf("a cap for a device that takes none: %v", err)
	}
}

// An answer that a plant cannot go by is refused, as one machine must never stop it.
func TestAnAnswerIsCheckedAgainstItsStep(t *testing.T) {
	asked := step(t)
	answer := func() edgeapi.Stepped {
		return edgeapi.Stepped{Number: 42, Mode: edgeapi.Free, Scale: 1, Out: edgeapi.Out{Feeds: []float64{410.5, 398.2},
			Exhaust: 790.1, Shed: 18.6, Speed: 0.43, Coolant: []edgeapi.Branch{{}}}}
	}
	if err := answer().Check(asked, device()); err != nil {
		t.Fatal(err)
	}
	for place, change := range map[string]func(*edgeapi.Stepped){
		"number":                func(s *edgeapi.Stepped) { s.Number = 41 },
		"mode":                  func(s *edgeapi.Stepped) { s.Mode = "slow" },
		"scale":                 func(s *edgeapi.Stepped) { s.Scale = -1 },
		"out.feeds":             func(s *edgeapi.Stepped) { s.Out.Feeds = nil },
		"out.feeds[1]":          func(s *edgeapi.Stepped) { s.Out.Feeds[1] = -1 },
		"out.exhaust":           func(s *edgeapi.Stepped) { s.Out.Exhaust = 1e8 }, // finite nonsense too
		"out.shed":              func(s *edgeapi.Stepped) { s.Out.Shed = -1e8 },
		"out.speed":             func(s *edgeapi.Stepped) { s.Out.Speed = 1.5 },
		"out.coolant":           func(s *edgeapi.Stepped) { s.Out.Coolant = nil },
		"out.coolant[0].heat":   func(s *edgeapi.Stepped) { s.Out.Coolant[0].Heat = math.NaN() },
		"out.coolant[0].passes": func(s *edgeapi.Stepped) { s.Out.Coolant[0].Passes = 2 },
	} {
		a := answer()
		change(&a)
		if err := a.Check(asked, device()); err == nil || !strings.HasPrefix(err.Error(), place+": ") {
			t.Errorf("%s: %v", place, err)
		}
	}
}

// What a device says of itself is bounded too.
func TestADeviceIsBounded(t *testing.T) {
	if err := device().Check(); err != nil {
		t.Fatal(err)
	}
	for place, change := range map[string]func(*edgeapi.Edge){
		"mode":     func(e *edgeapi.Edge) { e.Mode = "" },
		"scale":    func(e *edgeapi.Edge) { e.Scale = math.NaN() },
		"cords":    func(e *edgeapi.Edge) { e.Cords = make([]string, edgeapi.MaxCords+1) },
		"cords[1]": func(e *edgeapi.Edge) { e.Cords[1] = strings.Repeat("x", 65) },
		"circuits": func(e *edgeapi.Edge) { e.Circuits = -1 },
	} {
		e := device()
		change(&e)
		if err := e.Check(); err == nil || !strings.HasPrefix(err.Error(), place+": ") {
			t.Errorf("%s: %v", place, err)
		}
	}
}

// While nobody drives a device, what it says of a driver is left out, the number too.
func TestNobodyDrivesSaysNoNumber(t *testing.T) {
	b, err := jsonv2.Marshal(device())
	for _, member := range []string{`"driver"`, `"number"`, `"heard"`} {
		if err != nil || strings.Contains(string(b), member) {
			t.Errorf("%s is said: %s %v", member, b, err)
		}
	}
}
