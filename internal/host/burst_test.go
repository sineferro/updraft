// SPDX-License-Identifier: Apache-2.0

package host

import (
	"maps"
	"math"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/api/eventlog"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plantapi"
)

// bursting is a plant whose two cold aisles bear 40 Pa, which air handlers at full speed push them over.
var bursting = strings.NewReplacer("volume: 30}", "volume: 30, contained: true}",
	"opening: 1}", "opening: 1, leak: 0.1, holds: 40}", "set: 22,", "set: 22, speed: 0.5,").Replace(podded)

func unitAt(speed float64) plantapi.Act {
	return plantapi.Act{Do: "airHandler/speed", Of: "hall/unit", To: &speed}
}

// burst has both aisles give way, and returns by aisle the pressure that was told.
func burst(t *testing.T, h *Host) map[string]float64 {
	t.Helper()
	steps(t, h, 1, unitAt(1))
	steps(t, h, 30)
	gave := bursts(t, h)
	if len(gave) != 2 || !(gave["hall/c1"] > 40) || !(gave["hall/c2"] > 40) {
		t.Fatalf("what gave way is %v", gave)
	}
	return gave
}

func bursts(t *testing.T, h *Host) map[string]float64 {
	t.Helper()
	gave := map[string]float64{}
	for _, c := range changes(t, h) {
		if c.Key == "aisle/burst" {
			if _, twice := gave[c.Of]; twice {
				t.Errorf("%s gave way twice", c.Of)
			}
			gave[c.Of] = c.Pressure
		}
	}
	return gave
}

func aisles(t *testing.T, h *Host) map[string]*plant.AisleStatus {
	t.Helper()
	v := h.View()
	st, err := v.Model.Status(v.State, v.Output)
	if err != nil {
		t.Fatal(err)
	}
	return st.Rooms["hall"].Aisles
}

// wantBurst is that each aisle of gave says that it gave way, at the pressure that was told.
func wantBurst(t *testing.T, h *Host, gave map[string]float64) {
	t.Helper()
	is := aisles(t, h)
	for of, pressure := range gave {
		want := plant.Opening{By: "burst", Pressure: pressure}
		if got := is[strings.TrimPrefix(of, "hall/")].Opened; got == nil || *got != want {
			t.Errorf("%s says %+v, and gave way at %v Pa", of, got, pressure)
		}
	}
}

// A pod opens its aisle without its hall having collected it, which the hall knows of all the same when it is shut.
func TestAnAisleThatAPodOpenedCanBeShut(t *testing.T) {
	h, _, _ := cut(t, bursting, true)
	burst(t, h)
	steps(t, h, 1, unitAt(0.5))
	steps(t, h, 30, plantapi.Act{Do: "aisle/shut", Of: "hall/c1"})
	is := aisles(t, h)
	if !(is["c1"].Pressure > 1) || is["c1"].Opened != nil || is["c2"].Pressure != 0 || is["c2"].Opened == nil {
		t.Errorf("the aisle that was shut is %+v, and the other %+v", is["c1"], is["c2"])
	}
}

func TestAHallInPodsSaysWhyAnAisleIsOpenAsAWholeOneDoes(t *testing.T) {
	cutUp, _, c := cut(t, bursting, true)
	c.Pods = nil
	whole, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	said := func(h *Host) string {
		t.Helper()
		is := aisles(t, h)
		return asText(t, []*plant.Opening{is["c1"].Opened, is["c2"].Opened})
	}
	var gave [2]map[string]float64
	for n, h := range []*Host{whole, cutUp} {
		gave[n] = burst(t, h)
		wantBurst(t, h, gave[n])
	}
	// The pods reach the pressure by other sums than a whole plant, which differ in the last bits.
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if !maps.EqualFunc(gave[0], gave[1], near) {
		t.Errorf("whole it says %s of %v, and in pods %s of %v", said(whole), gave[0], said(cutUp), gave[1])
	}
	for _, h := range []*Host{whole, cutUp} {
		steps(t, h, 1, unitAt(0.5), plantapi.Act{Do: "aisle/shut", Of: "hall/c1"})
		steps(t, h, 1, plantapi.Act{Do: "aisle/open", Of: "hall/c1"})
	}
	by := func(h *Host) string {
		is := aisles(t, h)
		return is["c1"].Opened.By + " " + is["c2"].Opened.By
	}
	if by(whole) != "act burst" || by(cutUp) != "act burst" {
		t.Errorf("shut and opened, whole it says %s, and in pods %s", said(whole), said(cutUp))
	}
}

// A pod that is lost and begins anew has what its hall heard from it, collected or not.
func TestAPodThatBeganAnewHasItsAisleAsItGaveWay(t *testing.T) {
	h, pods, c := cut(t, bursting, true)
	gave := burst(t, h)
	pods[0].pod = NewPod(c)
	steps(t, h, 1, unitAt(0.5))
	look(h, t.Context())
	steps(t, h, 30)
	if !h.Status().Valid {
		t.Fatalf("the pod is not back: %+v", h.Status())
	}
	wantBurst(t, h, gave)
	if again := bursts(t, h); !maps.Equal(again, gave) {
		t.Errorf("it told %v, and then %v", gave, again)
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
