// SPDX-License-Identifier: Apache-2.0

package plant_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/plantfile"
)

func TestLayout(t *testing.T) {
	p, err := plantfile.ReadFile("../examples/chain.yaml")
	if err != nil {
		t.Fatal(err)
	}
	hall, err := plantfile.ReadFile("../examples/hall.yaml")
	if err != nil {
		t.Fatal(err)
	}
	of := func(p plant.Plant) plant.Layout {
		m, err := plant.New(p)
		if err != nil {
			t.Fatal(err)
		}
		return m.Layout()
	}
	l := of(hall)
	rack := l.Racks[slices.IndexFunc(l.Racks, func(r plant.RackLayout) bool { return r.Name == "row2-1" })]
	want := plant.RackLayout{Name: "row2-1", Room: "hall", Cold: "hall/cold-2", Hot: "hall/hot-2", DoorLoop: "chilled"}
	if rack != want {
		t.Errorf("rack %+v", rack)
	}
	tray := l.Devices[slices.IndexFunc(l.Devices, func(d plant.DeviceLayout) bool { return d.Name == "liquid/t1" })]
	if !reflect.DeepEqual(tray, plant.DeviceLayout{Name: "liquid/t1", Room: "hall", Rack: "liquid", Feeds: []string{"a", "b"},
		Loops: []string{"plates"}}) {
		t.Errorf("tray %+v", tray)
	}
	room := l.Rooms[0]
	if a := room.Aisles[2]; a != (plant.AisleLayout{Name: "hall/cold-3", Contained: true}) {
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
