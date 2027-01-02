// SPDX-License-Identifier: Apache-2.0

package device_test

import (
	"reflect"
	"testing"

	"github.com/sineferro/updraft/device"
	"github.com/sineferro/updraft/edge"
)

func TestDark(t *testing.T) {
	out := edge.Out{Feeds: []float64{100, 200}, Exhaust: 250, Shed: 50, Speed: 0.5,
		Coolant: []edge.Branch{{Heat: 9, Passes: 0.1}}}
	for _, c := range []struct {
		name  string
		power []bool
		want  edge.Out
	}{
		{"all live", []bool{true, true}, out},
		{"one dark", []bool{false, true},
			edge.Out{Feeds: []float64{0, 200}, Exhaust: 250, Shed: 50, Speed: 0.5, Coolant: out.Coolant}},
		{"all dark", []bool{false, false}, edge.Out{Feeds: []float64{0, 0}, Coolant: []edge.Branch{{Passes: 0.1}}}},
	} {
		if got := device.Dark(out, c.power); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	if out.Feeds[0] != 100 || out.Coolant[0].Heat != 9 {
		t.Error("what was given is changed")
	}
}
