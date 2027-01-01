// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package plant_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
)

// example is the plant of that name among the examples.
func example(t *testing.T, name string) plant.Plant {
	t.Helper()
	r, err := roostdir.Open("../examples/roost")
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := r.Plant(name, nil)
	if err != nil {
		t.Fatal(err)
	}
	built, err := fromroost.Build(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return built.Plant
}

func TestLayout(t *testing.T) {
	p, hall := example(t, "chain"), example(t, "hall")
	of := func(p plant.Plant) plant.Layout {
		m, err := plant.New(p)
		if err != nil {
			t.Fatal(err)
		}
		return m.Layout()
	}
	l := of(hall)
	rack := l.Racks[slices.IndexFunc(l.Racks, func(r plant.RackLayout) bool { return r.Name == "row2-1" })]
	want := plant.RackLayout{Name: "row2-1", Room: "hall", Cold: "hall/row2/front", Hot: "hall/row2/rear", DoorLoop: "chilled"}
	if rack != want {
		t.Errorf("rack %+v", rack)
	}
	tray := l.Devices[slices.IndexFunc(l.Devices, func(d plant.DeviceLayout) bool { return d.Name == "liquid/t1" })]
	if !reflect.DeepEqual(tray, plant.DeviceLayout{Name: "liquid/t1", Room: "hall", Rack: "liquid", Feeds: []string{"a", "b"},
		Loops: []string{"plates"}}) {
		t.Errorf("tray %+v", tray)
	}
	room := l.Rooms[0]
	if a := room.Aisles[0]; a != (plant.AisleLayout{Name: "hall/cold-3", Contained: true}) {
		t.Errorf("aisle %+v", a)
	}
	if u := room.AirHandlers[0]; u != (plant.AirHandlerLayout{Name: "hall/unit-1", Feed: "cooling"}) {
		t.Errorf("air handler %+v", u)
	}
	got := l.Loops[1]
	if got.Name != "plates" || !slices.Equal(got.Pumps, []string{"cooling", "cooling"}) || got.Chillers != nil {
		t.Errorf("loop %+v", got)
	}
	l = of(p)
	var cooled, chilled, hung bool
	for _, one := range l.Loops {
		cooled = cooled || one.CooledBy != ""
		chilled = chilled || len(one.Chillers) > 0 && one.Chillers[0] != ""
	}
	for _, f := range l.Feeds {
		hung = hung || f.On != ""
	}
	if !cooled || !chilled || !hung {
		t.Errorf("no loop of another, no chiller or no feed on another: %+v", l)
	}
}
