// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package fromroost_test

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/format/layoutfile"
)

// The layers of a hall, the heights of racks and of air handlers come from the roost. A height counts only where no plenum is
// on that side, and is else neither in the plant nor said to be filled in.
func TestHeightsOfAPlant(t *testing.T) {
	for _, plenums := range []bool{true, false} {
		p := resolved(t, "hall")
		h := p.Halls["three"]
		h.Room.Physics.Layers = 5
		h.Room.Physics.Floor, h.Room.Physics.Ceiling = &layoutfile.Plenum{Volume: 20, Leak: 6}, nil
		if plenums {
			h.Room.Physics.Ceiling = &layoutfile.Plenum{Volume: 30, Leak: 12}
		}
		p.Halls["three"] = h
		b := built(t, p)
		if got := b.Plant.Rooms["three"].Layers; got != 5 {
			t.Errorf("the room has %d layers", got)
		}
		for name, r := range b.Plant.Racks {
			if k := b.Plant.Kinds.Racks[r.Kind]; k.Units != p.Racks[p.Stands[name].Rack].Units || k.Units == 0 {
				t.Errorf("the rack %s has %d units", name, k.Units)
			}
		}
		var said []string
		for _, f := range b.Filled {
			said = append(said, f.Place)
		}
		for name, k := range b.Plant.Kinds.AirHandlers {
			at := "/kinds/airHandlers/" + name
			// Nobody states the heights, and the hall has a floor.
			if (k.Draws == nil) != plenums || slices.Contains(said, at+"/draws") == plenums {
				t.Errorf("plenums %v: draws is %v, said %v", plenums, k.Draws, slices.Contains(said, at+"/draws"))
			}
			if k.Blows != nil || slices.Contains(said, at+"/blows") {
				t.Errorf("plenums %v: blows is %v", plenums, k.Blows)
			}
		}
	}
}
