// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package fromroost_test

import (
	"slices"
	"testing"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
)

// at is what is listed at a place, each time that it is.
func at(b *fromroost.Built, place string) (is []float64) {
	for _, f := range b.Filled {
		if f.Place == place {
			is = append(is, f.Is)
		}
	}
	return is
}

// What the files of devices and of platforms leave out is listed with what is taken, once for each kind and not for each
// machine.
func TestFilledOfDevices(t *testing.T) {
	p := resolved(t, "chain")
	part := resolved(t, "power").Devices["large"].Parts[0].Name
	p.Platforms = p.Devices
	p.Platforms["server"].Movers[0].Filled = []string{"still"}
	p.Platforms["server"].Movers[0].Still = 3
	p.Devices = nil
	for name, u := range p.Units {
		u.Platform, u.Device = u.Device, ""
		p.Units[name] = u
	}
	b := built(t, p)
	for place, is := range map[string]float64{
		"/platforms/server/physics/parts/cpu1/clockExponent": 2,
		"/platforms/server/physics/parts/cpu1/share":         0.5,
		"/platforms/server/physics/movers/fan1/still":        3,
		"/platforms/server/physics/air/line":                 0.6,
		"/platforms/server/physics/air/streams/main/mixes":   0,
		"/platforms/server/physics/air/intake":               0.1,
	} {
		if got := at(b, place); !slices.Equal(got, []float64{is}) {
			t.Errorf("%s: %v, want %v once", place, got, is)
		}
	}
	if got := at(b, "/platforms/server/physics/parts/cpu1/stores"); got != nil {
		t.Errorf("a stated number is listed: %v", got)
	}
	d := built(t, resolved(t, "power"))
	if got := at(d, "/devices/large/parts/"+part+"/clockExponent"); len(got) != 1 {
		t.Errorf("of a device file: %v", got)
	}
}

// A step of another length replaces the plant's own, which is then not one that was filled in.
func TestWithStep(t *testing.T) {
	b := built(t, resolved(t, "chain"))
	if len(at(b, "/step")) != 1 {
		t.Fatal("the plant states a step")
	}
	if err := b.WithStep(0.5); err != nil {
		t.Fatal(err)
	}
	if s := b.Model.Start(20); s.Step != 0.5 || *b.Plant.Step != 0.5 || at(b, "/step") != nil {
		t.Errorf("step %v, listed %v", s.Step, at(b, "/step"))
	}
	if err := b.WithStep(-1); err == nil || b.Model.Start(20).Step != 0.5 {
		t.Errorf("a step of -1: %v", err)
	}
}

// A coil's metal that a roost works out is what plant.New works out for the same kind without a roost.
func TestStoresOfACoil(t *testing.T) {
	for name, kind := range map[string]string{"chain": "crah", "hall": "unit"} {
		b := built(t, resolved(t, name))
		k := b.Plant.Kinds.AirHandlers[kind]
		want := *k.Stores
		k.Stores = nil
		b.Plant.Kinds.AirHandlers[kind] = k
		m, err := plant.New(b.Plant)
		if err != nil {
			t.Fatal(err)
		}
		got := -1.0
		for _, f := range m.Filled() {
			if f.Place == "/kinds/airHandlers/"+kind+"/stores" {
				got = f.Is
			}
		}
		if got != want || want == 0 {
			t.Errorf("%s: %v, and the roost has %v", name, got, want)
		}
	}
}
