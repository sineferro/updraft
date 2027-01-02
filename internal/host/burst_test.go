// SPDX-License-Identifier: Apache-2.0

package host

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/api/eventlog"

	"github.com/sineferro/updraft/plantapi"
)

// A pod opens its aisle without its hall having looked, so the hall has to look before it takes an act that shuts it.
func TestAnAisleThatAPodOpenedCanBeShut(t *testing.T) {
	h, _, _ := cut(t, strings.NewReplacer("volume: 30}", "volume: 30, contained: true}",
		"opening: 1}", "opening: 1, leak: 0.1, holds: 40}", "set: 22,", "set: 22, speed: 0.5,").Replace(podded), true)
	to := func(speed float64) plantapi.Act {
		return plantapi.Act{Do: "airHandler/speed", Of: "hall/unit", To: &speed}
	}
	steps(t, h, 1, to(1))
	steps(t, h, 30)
	steps(t, h, 1, to(0.5))
	var gave []string
	for _, c := range changes(t, h) {
		if c.Key == "aisle/burst" && c.Pressure > 40 {
			gave = append(gave, c.Of)
		}
	}
	slices.Sort(gave)
	if !slices.Equal(gave, []string{"hall/c1", "hall/c2"}) {
		t.Fatalf("what gave way is %v", gave)
	}
	steps(t, h, 30, plantapi.Act{Do: "aisle/shut", Of: "hall/c1"})
	v := h.View()
	st, err := v.Model.Status(v.State, v.Output)
	if err != nil {
		t.Fatal(err)
	}
	aisles := st.Rooms["hall"].Aisles
	if !(aisles["c1"].Pressure > 1) || aisles["c2"].Pressure != 0 {
		t.Errorf("the aisle that was shut is at %v Pa, and the other at %v", aisles["c1"].Pressure, aisles["c2"].Pressure)
	}
}

func changes(t *testing.T, h *Host) []plantapi.Change {
	t.Helper()
	page, err := h.log.Answer(t.Context(), nil, eventlog.Query{})
	if err != nil {
		t.Fatal(err)
	}
	return page.Events
}
