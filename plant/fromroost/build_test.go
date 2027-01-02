// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package fromroost_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
)

// resolved is a plant of the test roost, as the roost resolves it. Each call gives one that may be changed.
func resolved(t *testing.T, name string) *plantfile.Plant {
	t.Helper()
	r, err := roostdir.Open("testdata/roost")
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.Plant(name, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func built(t *testing.T, p *plantfile.Plant) *fromroost.Built {
	t.Helper()
	b, err := fromroost.Build(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// after600 is what 600 steps from some temperature make of a plant, as parliament and updraft froze theirs.
func after600(t *testing.T, m *plant.Model, start float64) (plant.State, plant.Output) {
	t.Helper()
	s := m.Start(start)
	var out plant.Output
	var err error
	for range 600 {
		if s, out, err = m.Step(s, nil, s.Step); err != nil {
			t.Fatal(err)
		}
	}
	return s, out
}

type frozen struct {
	State  string             `json:"state"`
	Output string             `json:"output"`
	Feeds  map[string]float64 `json:"feeds"`
	Rooms  map[string]float64 `json:"rooms,omitempty"`
	Loops  map[string]float64 `json:"loops,omitempty"`
}

func hashOf(t *testing.T, of any) string {
	t.Helper()
	text, err := json.Marshal(of)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(text)
	return fmt.Sprintf("%x", sum[:8])
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9*max(math.Abs(a), math.Abs(b)) }

// The roost's form of updraft's power and of parliament's chillers comes to what those came to when they were frozen: the same
// bits, as testdata/frozen.json has them from the tests of the two. The names of the devices of chillers are the roost's, which
// the hashes do not see, as they have no names of devices.
func TestFrozen(t *testing.T) {
	text, err := os.ReadFile("testdata/frozen.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]frozen
	if err := json.Unmarshal(text, &want); err != nil {
		t.Fatal(err)
	}
	for name, start := range map[string]float64{"power": 20, "chillers": 22} {
		t.Run(name, func(t *testing.T) {
			b := pinned(t, built(t, resolved(t, name)))
			s, out := after600(t, b.Model, start)
			status, err := b.Model.Status(s, out)
			if err != nil {
				t.Fatal(err)
			}
			s.Of = ""
			// The speeds that curves would set are new in a state and in an output, and here all are 1.
			for i := range s.Devices {
				s.Devices[i].Inside.Speeds = nil
				if of := out.Devices[i].Inside; of != nil {
					of.Speeds = nil
				}
			}
			// So is the pressure at which a containment gave way, and here none did.
			for i := range s.Rooms {
				if slices.ContainsFunc(s.Rooms[i].Gave, func(pa float64) bool { return pa != 0 }) {
					t.Errorf("a containment gave way: %v Pa", s.Rooms[i].Gave)
				}
				s.Rooms[i].Gave = nil
			}
			was := want[name]
			same := func(what string, is float64, in map[string]float64, of string) {
				if w, ok := in[of]; !ok || !near(is, w) {
					t.Errorf("%s %s: it is %v and was %v", what, of, is, w)
				}
			}
			for feed, f := range status.Feeds {
				if !strings.Contains(feed, "/") {
					same("feed", f.Watts, was.Feeds, feed)
				}
			}
			for room, r := range status.Rooms {
				if was.Rooms != nil {
					same("room", r.Temperature, was.Rooms, room)
				}
			}
			for loop, l := range status.Loops {
				same("loop", l.Return, was.Loops, loop)
			}
			if got := hashOf(t, s); got != was.State {
				t.Errorf("the state hashes to %s and was %s", got, was.State)
			}
			if got := hashOf(t, out); got != was.Output {
				t.Errorf("the output hashes to %s and was %s", got, was.Output)
			}
		})
	}
}

// pinned is a plant with every fan at full speed and all that cools there at once, as it was when the frozen numbers were taken.
func pinned(t *testing.T, b *fromroost.Built) *fromroost.Built {
	t.Helper()
	pin := func(devices map[string]plant.Device) {
		for name, d := range devices {
			if len(b.Plant.Kinds.Devices[d.Kind].Fans) > 0 {
				d.Speed = new(1.0)
				devices[name] = d
			}
		}
	}
	pin(b.Plant.Devices)
	for _, r := range b.Plant.Racks {
		pin(r.Devices)
	}
	// Nor had the air of a hall layers, or did devices warm those above them,
	for name, r := range b.Plant.Rooms {
		r.Layers, r.Stack = 1, 0
		b.Plant.Rooms[name] = r
	}
	// or air handlers metal or a ramp, or chillers one.
	for name, k := range b.Plant.Kinds.AirHandlers {
		k.Stores, k.Ramp = new(0.0), new(0.0)
		b.Plant.Kinds.AirHandlers[name] = k
	}
	for _, k := range b.Plant.Kinds.Loops {
		if k.Chillers != nil {
			k.Chillers.Ramp = new(0.0)
		}
	}
	m, err := plant.New(b.Plant)
	if err != nil {
		t.Fatal(err)
	}
	b.Model = m
	return b
}

// parliament's hall comes to what it came to when it was frozen, to 1e-9 and not to the bit: the devices have other names, and
// so the parts of some sums are in another order.
func TestTheHallOfParliament(t *testing.T) {
	text, err := os.ReadFile("testdata/frozen.json")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]frozen
	if err := json.Unmarshal(text, &want); err != nil {
		t.Fatal(err)
	}
	b := pinned(t, built(t, resolved(t, "hall")))
	s, out := after600(t, b.Model, 22)
	status, err := b.Model.Status(s, out)
	if err != nil {
		t.Fatal(err)
	}
	got := frozen{Feeds: map[string]float64{}, Rooms: map[string]float64{}, Loops: map[string]float64{}}
	for feed, f := range status.Feeds {
		if !strings.Contains(feed, "/") {
			got.Feeds[feed] = f.Watts
		}
	}
	for room, r := range status.Rooms {
		got.Rooms[room] = r.Temperature
	}
	for loop, l := range status.Loops {
		got.Loops[loop] = l.Return
	}
	was := want["hall"]
	was.State, was.Output = "", ""
	// The hall has the name of its layout.
	was.Rooms = map[string]float64{"three": was.Rooms["hall"]}
	alike(t, "hall", plain(t, got), plain(t, was))
}

// alike fails where two values differ by more than 1e-9 of them.
func alike(t *testing.T, at string, is, was any) {
	t.Helper()
	switch a := is.(type) {
	case map[string]any:
		b, ok := was.(map[string]any)
		if !ok || len(a) != len(b) {
			t.Fatalf("%s: it is %v and was %v", at, is, was)
		}
		for k := range a {
			alike(t, at+"/"+k, a[k], b[k])
		}
	case []any:
		b, ok := was.([]any)
		if !ok || len(a) != len(b) {
			t.Fatalf("%s: it is %v and was %v", at, is, was)
		}
		for i := range a {
			alike(t, fmt.Sprintf("%s/%d", at, i), a[i], b[i])
		}
	case float64:
		if b, ok := was.(float64); !ok || !near(a, b) {
			t.Fatalf("%s: it is %v and was %v", at, is, was)
		}
	default:
		if is != was {
			t.Fatalf("%s: it is %v and was %v", at, is, was)
		}
	}
}

func plain(t *testing.T, of any) (out any) {
	t.Helper()
	text, err := json.Marshal(of)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
