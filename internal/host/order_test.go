// SPDX-License-Identifier: Apache-2.0

// The roost's reader of a directory does not build for a browser.
//go:build !js

package host

import (
	"log/slog"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/plant/fromroost"
	"github.com/sineferro/updraft/plantapi"
)

// The site goes by device, rack, row, pod, hall and site, and a caller may have any part of it that the roost names, and a
// hall, worked out in a process of its own. It goes on as it does whole.
func TestASiteOfARoostCutAtEachLevel(t *testing.T) {
	r, err := roostdir.Open("../../plant/fromroost/testdata/roost")
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := r.Plant("site", nil)
	if err != nil {
		t.Fatal(err)
	}
	built, err := fromroost.Build(resolved)
	if err != nil {
		t.Fatal(err)
	}
	config := Config{Plant: &built.Plant, Base: clock.NewDriven(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Driven: true,
		ParentTimeout: time.Minute, Log: slog.New(slog.DiscardHandler)}
	run := func(t *testing.T, parts ...string) (View, []string) {
		t.Helper()
		c := config
		c.Pods = map[string]PodServer{}
		for _, name := range parts {
			c.Pods[name] = &beside{pod: NewPod(config)}
		}
		h, err := New(c)
		if err != nil {
			t.Fatal(err)
		}
		steps(t, h, 30, load("q1/n1", 1))
		steps(t, h, 30, feedOffOf("pumps"))
		var cut []string
		if h.pods != nil {
			cut = h.pods.parts
		}
		return h.View(), cut
	}
	whole, _ := run(t)
	for name, of := range map[string]struct{ parts, cut []string }{
		"a rack": {[]string{"wet"}, []string{"order/wet"}},
		"a row":  {[]string{"order/open"}, []string{"order/open"}},
		"a pod":  {[]string{"p1"}, []string{"order/p1"}},
		"a hall": {[]string{"small"}, []string{"small"}},
		"all":    {[]string{"small", "wet", "p1", "open"}, []string{"order/open", "order/p1", "order/wet", "small"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, cut := run(t, of.parts...)
			if !slices.Equal(cut, of.cut) {
				t.Errorf("cut into %v, want %v", cut, of.cut)
			}
			apart, moved := 0.0, 0.0
			for i := range whole.Output.Devices {
				apart = max(apart, math.Abs(got.Output.Devices[i].Inlet-whole.Output.Devices[i].Inlet))
				moved = max(moved, math.Abs(whole.Output.Devices[i].Inlet-22))
			}
			if !(apart <= 0.01) || !(moved > 1) {
				t.Errorf("inlets are %v K apart, of %v", apart, moved)
			}
		})
	}
	c := config
	for says, parts := range map[string][]string{
		"both have":  {"order", "p1"},
		"two places": {"p1", "order/p1"},
	} {
		c.Pods = map[string]PodServer{}
		for _, name := range parts {
			c.Pods[name] = &beside{pod: NewPod(config)}
		}
		if _, err := New(c); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("want %q, got %v", says, err)
		}
	}
}

func feedOffOf(name string) plantapi.Act { return plantapi.Act{Do: "feed/off", Of: name} }
