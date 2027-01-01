// SPDX-License-Identifier: Apache-2.0

package fake_test

import (
	"slices"
	"testing"

	"github.com/sineferro/roost/format/plantfile"

	"github.com/sineferro/updraft/plantapi/fake"
	"github.com/sineferro/updraft/plantapi/planttest"
)

type server struct {
	planttest.Server
	again func(*testing.T) planttest.Server
}

func (s server) Restart(t *testing.T) planttest.Server { return s.again(t) }

func start(as func(*fake.Plant)) planttest.Start {
	return func(t *testing.T, plant *plantfile.Plant, driven bool) planttest.Server {
		begin := func(t *testing.T) *fake.Plant {
			p, err := fake.New(plant, driven)
			if err != nil {
				t.Fatal(err)
			}
			as(p)
			t.Cleanup(p.Close)
			return p
		}
		return server{begin(t), func(t *testing.T) planttest.Server { return begin(t) }}
	}
}

// The fake has no graph, and misses nobody.
func TestConformance(t *testing.T) {
	skipped := planttest.Run(t, start(func(*fake.Plant) {}))
	if want := []string{"driven/graph", "driven/silence", "free/graph"}; !slices.Equal(skipped, want) {
		t.Errorf("skipped %q", skipped)
	}
}

func TestConformanceStretched(t *testing.T) {
	skipped := planttest.Run(t, start((*fake.Plant).Stretch))
	want := []string{"driven/again", "driven/graph", "driven/heat", "driven/restart", "driven/silence", "driven/snapshot",
		"free/graph", "free/restart", "free/scale", "free/snapshot"}
	if !slices.Equal(skipped, want) {
		t.Errorf("skipped %q", skipped)
	}
}

// One whose time cannot be stepped goes by lines.
func TestConformanceWithoutSteps(t *testing.T) {
	skipped := planttest.Run(t, start((*fake.Plant).NoSteps))
	want := []string{"driven/again", "driven/graph", "driven/heat", "driven/numbering", "driven/silence", "driven/told",
		"free/graph"}
	if !slices.Equal(skipped, want) {
		t.Errorf("skipped %q", skipped)
	}
}

func TestRefused(t *testing.T) {
	other := planttest.Plant(t, "suite")
	other.APIVersion = "roost/v0"
	for name, p := range map[string]*plantfile.Plant{"of another version": other} {
		if _, err := fake.New(p, true); err == nil {
			t.Errorf("a plant %s is taken", name)
		}
	}
}
