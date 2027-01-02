// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// flowsOf returns the paths of the air of a room.
func flowsOf(t testing.TB, m *Model, s State, out Output, room string) []Flow {
	t.Helper()
	all, err := m.Flows(s, out, room)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// closes holds the paths of a room to this: in each place, layer by layer, what comes is what goes.
func closes(t testing.TB, what string, all []Flow, layers int) {
	t.Helper()
	type at struct {
		place string
		layer int
	}
	where := func(place string, layer int) at {
		if place == "floor" || place == "ceiling" || strings.HasPrefix(place, "airHandler/") {
			layer = 0
		}
		return at{place, layer}
	}
	left := map[at]float64{}
	for _, f := range all {
		from, to := f.Layer, f.Layer
		switch f.Kind {
		case "up":
			to++
		case "over":
			from = layers
		}
		left[where(f.From, from)] -= f.Flow
		left[where(f.To, to)] += f.Flow
		if (f.Flow == 0) != (f.Temperature == 0) {
			t.Errorf("%s: %+v", what, f)
		}
	}
	for place, over := range left {
		if math.Abs(over) > 1e-6 {
			t.Errorf("%s: %v m3/s too much in %+v", what, over, place)
		}
	}
}

// laid is the paths without what goes along them.
func laid(all []Flow) (paths []Flow) {
	for _, f := range all {
		paths = append(paths, Flow{From: f.From, To: f.To, Kind: f.Kind, Layer: f.Layer})
	}
	return paths
}

func TestThePathsOfTheAirStayAndClose(t *testing.T) {
	for _, c := range []struct {
		name      string
		contained string
		layers    int
		door      string
		change    func(*Room)
		pods      bool
	}{
		{"cold contained", "cold", 3, "", nil, false},
		{"hot contained, a ceiling", "hot", 3, "", func(r *Room) { r.Ceiling = &Plenum{Volume: 100, Leak: 1} }, false},
		{"open, doors, one layer", "", 1, "passive", nil, false},
		{"no floor", "cold", 3, "", func(r *Room) { r.Floor = nil }, false},
		{"in pods", "cold", 3, "", func(r *Room) { r.Ceiling = &Plenum{Volume: 100, Leak: 1} }, true},
	} {
		p := layered(aHall(2, c.contained, c.door), c.layers)
		change(p.Kinds.Aisles, "doors", func(k *AisleKind) { k.Opening = 2 })
		if c.change != nil {
			change(p.Rooms, "hall", c.change)
		}
		if c.pods {
			p = inPods(p, 2)
		}
		m := model(t, p)
		s, out := rest(t, m)
		var parts apart
		if c.pods {
			parts = split(t, m)
			parts.become(t, s, out)
			s, out = parts.step(t, s, nil, 1)
		}
		first := flowsOf(t, m, s, out, "hall")
		closes(t, c.name+" at rest", first, c.layers)
		acts := []Act{{Do: AirHandlerOff, Of: "hall/crah1"}, {Do: FanSpeed, Of: "r1-1/n1", To: new(0.0)},
			{Do: FeedOff, Of: "a2"}, {Do: FeedOff, Of: "b2"}}
		if c.contained != "" {
			acts = append(acts, Act{Do: AisleOpen, Of: "hall/" + c.contained[:1] + "1"})
		}
		if c.pods {
			parts.hall.Tell(acts...)
			s, _ = parts.step(t, s, nil, 30)
			s, out = parts.step(t, s, nil, 30)
		} else {
			s, out = step(t, m, act(t, m, s, acts...), 30)
		}
		then := flowsOf(t, m, s, out, "hall")
		closes(t, c.name+" after the acts", then, c.layers)
		if !slices.Equal(laid(first), laid(then)) || slices.Equal(first, then) {
			t.Errorf("%s: %d paths are %d, or nothing changed", c.name, len(first), len(then))
		}
		if !slices.ContainsFunc(first, func(f Flow) bool { return f.Kind == "devices" && f.Flow > 0.1 }) {
			t.Errorf("%s: nothing goes through a device: %+v", c.name, first)
		}
	}
}

// What a path says is what the status says, with the temperature of the air that goes.
func TestThePathsSayWhatTheStatusDoes(t *testing.T) {
	m := model(t, tallProbed(nil))
	s, out := rest(t, m)
	st := statusOf(t, m, s, out)
	all := flowsOf(t, m, s, out, "hall")
	path := func(from, to, kind string, layer int) Flow {
		for _, f := range all {
			if f.From == from && f.To == to && f.Kind == kind && f.Layer == layer {
				return f
			}
		}
		t.Fatalf("no path from %s to %s, %s %d", from, to, kind, layer)
		return Flow{}
	}
	hall, rack := st.Rooms["hall"], st.Racks["r1-1"]
	handler := hall.AirHandlers["crah1"]
	for name, c := range map[string]struct {
		path              Flow
		flow, temperature float64
	}{
		"to the handler":   {path("ceiling", "airHandler/crah1", "return", 0), handler.Flow, handler.Return},
		"from the handler": {path("airHandler/crah1", "floor", "supply", 0), handler.Flow, handler.Supply},
		"the tiles":        {path("floor", "aisle/c1", "supply", 1), *hall.Aisles["c1"].Supplied, s.Rooms[0].Air.Floor},
		"up the room":      {path("room", "room", "up", 1), hall.Up[0], hall.Layers[0]},
		"to the rack":      {path("rack/r1-1", "aisle/h1", "gives", 3), rack.Layers[2].Gives, rack.Layers[2].Out},
	} {
		near(t, name, c.path.Flow, c.flow, 1e-9)
		if c.flow > 0 {
			near(t, name+", its air", c.path.Temperature, c.temperature, 1e-9)
		}
	}
	leaks := 0.0
	for l := 1; l <= 3; l++ {
		leaks += path("aisle/c1", "rack/r1-1", "past", l).Flow
	}
	near(t, "past the devices", leaks, rack.Leaks, 1e-9)
	if _, err := m.Flows(s, out, "cellar"); err == nil {
		t.Error("a room that is not there was taken")
	}
	if _, err := m.Flows(s, Output{}, "hall"); err == nil {
		t.Error("an output of no step was taken")
	}
}
