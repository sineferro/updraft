// SPDX-License-Identifier: Apache-2.0

//go:build !js

package fromroost_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/updraft/plant/fromroost"
)

// A linked unit is outside, whatever the plant says, and the others of its kind are worked out as before.
func TestLinked(t *testing.T) {
	chain := func() *plantfile.Plant { return resolved(t, "chain") }
	was := built(t, chain())
	// Also one that tells a plant nothing can be linked: whoever has it says what it can.
	all := was.Model.Devices()
	name := "r1/n1"
	if !slices.Contains(all, name) {
		t.Fatalf("the plant has %v", all)
	}
	b, err := fromroost.Build(chain(), name)
	if err != nil {
		t.Fatal(err)
	}
	s := b.Model.Start(22)
	for i, device := range b.Model.Devices() {
		if outside := s.Devices[i].Told != nil; outside != (device == name) {
			t.Errorf("%s: outside is %v", device, outside)
		}
	}
	i, j := slices.Index(b.Model.Devices(), name), slices.Index(all, name)
	if got, want := len(b.Model.Cords(s, i)), len(was.Model.Cords(was.Model.Start(22), j)); got != want {
		t.Errorf("%d cords, %d worked out here", got, want)
	}
}

func TestLinkedRefused(t *testing.T) {
	_, err := fromroost.Build(resolved(t, "chain"), "r1/n99")
	if !errors.Is(err, fromroost.ErrRefused) || !strings.Contains(err.Error(), "r1/n99 is linked") {
		t.Errorf("no unit: %v", err)
	}
}
