// SPDX-License-Identifier: Apache-2.0

//go:build !js

package fromroost_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/updraft/inside"
)

// The fans of a machine follow the curves that the roost resolved, and each that nobody stated is named.
func TestCurvesOfTheRoost(t *testing.T) {
	p := resolved(t, "chain")
	m := p.Devices["server"]
	if m == nil {
		t.Fatalf("the chain has no server: %v", p.Devices)
	}
	m.Movers[0].Curve.Rises = 0.5
	b := built(t, p)
	unit := b.Plant.Racks["r1"].Devices["n1"]
	if unit.Speed != nil {
		t.Errorf("the speed is %v", *unit.Speed)
	}
	kind := b.Plant.Kinds.Devices["server"]
	one := kind.Fans[m.Movers[0].Name].Curve
	if one == nil || !one.Default || *one.Rises != 0.5 || !slices.Equal(one.Of, m.Movers[0].Curve.Of) ||
		one.Inlet[1] != [2]float64{41, 0.7} {
		t.Fatalf("the curve is %+v", one)
	}
	s, _, err := b.Model.Rest(b.Model.Start(20), nil)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.Index(b.Model.Devices(), "r1/n1")
	if got := s.Devices[at]; got.Speeds[0] != inside.ByCurve || !(got.Inside.Speeds[0] > 0.1 && got.Inside.Speeds[0] < 1) {
		t.Errorf("the fans are set to %v and turn at %v", got.Speeds, got.Inside.Speeds)
	}
	var curves, dies int
	for _, line := range b.Defaults {
		if strings.HasPrefix(line, "/devices/server/movers/fan{1..4}/curve: ") {
			curves++
		}
		if strings.HasPrefix(line, "/devices/server/parts/") && strings.Contains(line, "/die: ") {
			dies++
		}
	}
	if curves != 1 || dies != 1 {
		t.Errorf("the defaults are %q", b.Defaults)
	}
	for _, f := range b.Filled {
		if strings.HasSuffix(f.Place, "/curve") {
			t.Errorf("%s is listed as a number", f.Place)
		}
	}
}
