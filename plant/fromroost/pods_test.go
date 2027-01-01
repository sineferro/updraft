// SPDX-License-Identifier: Apache-2.0

//go:build !js

package fromroost_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/plant"
)

// A plant has every part that the roost names, by hall/name: rows at a contained cold aisle with the racks at it, and any
// other by its racks. A pod with a rack that an earlier one has is left to its hall, and refuses nothing.
func TestPods(t *testing.T) {
	p := resolved(t, "chain")
	h := p.Halls["small"]
	h.Pods = []plantfile.PlantPod{
		{Name: "again", Rows: []string{"c"}},
		{Name: "liquid", Racks: []string{"c/1"}},
		{Name: "p1", Rows: []string{"a", "b"}, Aisle: "cold"},
	}
	p.Halls["small"] = h
	b := built(t, p)
	want := map[string]plant.Pod{"small/p1": {Aisle: "small/cold", Of: []string{"r1", "r2", "r3", "r4"}},
		"small/again": {Of: []string{"liquid"}}}
	if !reflect.DeepEqual(b.Plant.Pods, want) {
		t.Errorf("the pods are %+v, want %+v", b.Plant.Pods, want)
	}
	for _, part := range []string{"p1", "small/again"} {
		if _, err := b.Model.Split(part); err != nil {
			t.Error(err)
		}
	}
}

// A pod at a hot aisle is one of racks, which is not cut as long as the aisle is contained. The plant is worked out whole.
func TestPodsAtAHotAisle(t *testing.T) {
	p := resolved(t, "hall")
	h := p.Halls["three"]
	h.Pods = []plantfile.PlantPod{{Name: "p1", Rows: []string{"row-1", "row-2"}, Aisle: "hot-1"}}
	p.Halls["three"] = h
	b := built(t, p)
	if pod := b.Plant.Pods["three/p1"]; pod.Aisle != "" || len(pod.Of) == 0 {
		t.Errorf("the pod is %+v", pod)
	}
	if _, err := b.Model.Split("p1"); err == nil || !strings.Contains(err.Error(), "three/hot-1 is contained") {
		t.Errorf("the split says %v", err)
	}
}

func TestPodsWhereNothingStands(t *testing.T) {
	p := resolved(t, "chain")
	for unit, u := range p.Units {
		if u.Rack != "liquid" {
			delete(p.Units, unit)
		}
	}
	p.Probes, p.Jobs, p.Capping = nil, nil, nil
	h := p.Halls["small"]
	h.Pods = []plantfile.PlantPod{{Name: "p1", Rows: []string{"a", "b"}, Aisle: "cold"}}
	p.Halls["small"] = h
	if b := built(t, p); len(b.Plant.Pods) != 0 {
		t.Errorf("the pods are %+v, want none", b.Plant.Pods)
	}
}

// The example of the levels of a site is cut at each of them.
func TestTheExampleOfLevels(t *testing.T) {
	r, err := roostdir.Open("../../examples/roost")
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.Plant("levels", nil)
	if err != nil {
		t.Fatal(err)
	}
	b := built(t, p)
	for _, parts := range [][]string{{"wet"}, {"open"}, {"p1"}, {"levels"}, {"wet", "open", "p1"}} {
		if _, err := b.Model.Split(parts...); err != nil {
			t.Errorf("%v: %v", parts, err)
		}
	}
}
