// SPDX-License-Identifier: Apache-2.0

package command

import (
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/roost/format/roostdir"

	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/edgeapi/edgetest"
	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
)

// device runs `updraft device` of a device of a roost, and gives a client of it.
func device(t testing.TB, roost, name string, args ...string) *edgeapi.Client {
	t.Helper()
	token := filepath.Join(t.TempDir(), "token")
	at := running(t, slices.Concat([]string{"device", "--roost", roost, name, "--token-file", token}, args))
	c, err := edgeapi.Dial(at, func() string { return readToken(t, token) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestDeviceKeepsTheContract(t *testing.T) {
	for _, name := range []string{"server", "liquid-tray"} {
		t.Run(name, func(t *testing.T) {
			skipped := edgetest.Run(t, func(t testing.TB) edgetest.Server { return device(t, "examples/roost", name) })
			if !slices.Equal(skipped, []string{"silence"}) { // the lease is by real time
				t.Errorf("left out %q", skipped)
			}
		})
	}
}

// onePlant is a roost with one device of the examples on one feed, and a plant of it.
func onePlant(t *testing.T, name string) (dir string, m *plant.Model) {
	t.Helper()
	dir = t.TempDir()
	file := func(path, text string) {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	text, err := os.ReadFile("examples/roost/devices/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	file("roost.yaml", "apiVersion: roost/v1\nkind: Roost\n")
	// A plant lets a supply ride through a loss by its holdUp, which a device by itself does not have.
	file("devices/"+name+".yaml", strings.ReplaceAll(string(text), ", holdUp: 0.02", ""))
	file("plants/one.yaml", "apiVersion: roost/v1\nkind: Plant\nfeeds: {a: {}}\n"+
		"stands: {devices: {n1: {device: "+name+", feeds: [a]}}}\n")
	r, err := roostdir.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	resolved, err := r.Plant("one", nil)
	if err != nil {
		t.Fatal(err)
	}
	built, err := fromroost.Build(resolved)
	if err != nil {
		t.Fatal(err)
	}
	return dir, built.Model
}

// A device in a plant and the same one by itself, given what the plant gives it, do the same at each step.
func TestDeviceAgreesWithAPlant(t *testing.T) {
	for _, name := range []string{"server", "box"} {
		t.Run(name, func(t *testing.T) {
			dir, m := onePlant(t, name)
			c := device(t, dir, name)
			s, out, err := m.Rest(m.Start(25), nil)
			if err != nil {
				t.Fatal(err)
			}
			power := true
			for number := uint64(1); number <= 120; number++ {
				if number == 60 {
					if s, err = m.Act(s, plant.Act{Do: "feed/off", Of: "a"}); err != nil {
						t.Fatal(err)
					}
					power = false
				}
				asked := edgeapi.Step{Driver: "test", Number: number, Seconds: 1, Power: []bool{power},
					In: edgeapi.InOf(m.Next(s, 0))}
				if s, out, err = m.Step(s, nil, 1); err != nil {
					t.Fatal(err)
				}
				got, err := c.Step(t.Context(), asked)
				if err != nil {
					t.Fatal(err)
				}
				want := out.Devices[0].Out
				near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*(1+math.Abs(b)) }
				if !near(got.Out.Feeds[0], want.Feeds[0]) || !near(got.Out.Exhaust, want.Exhaust) ||
					!near(got.Out.Shed, want.Shed) || !near(got.Out.Speed, want.Speed) {
					t.Fatalf("step %d: %+v by itself, %+v in the plant", number, got.Out, want)
				}
				if number == 1 && got.Out.Feeds[0] == 0 {
					t.Fatal("it draws nothing with power")
				}
			}
		})
	}
}

// A step of no length passes no time, and a long one answers the mean of its time.
func TestDeviceAnswersTheMeanOfAStep(t *testing.T) {
	c := device(t, "examples/roost", "server", "--load", "0.5")
	of, err := c.Edge(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	number := uint64(0)
	step := func(live bool, temperature, seconds float64) edgeapi.Stepped {
		number++
		a, err := c.Step(t.Context(), edgeapi.Step{Driver: "test", Number: number, Seconds: seconds,
			Power: slices.Repeat([]bool{live}, len(of.Cords)),
			In:    edgeapi.In{Air: edgeapi.Air{Temperature: temperature, Sensor: temperature}, Coolant: []edgeapi.Coolant{}}})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	first := step(true, 20, 1)
	still := step(true, 35, 0)
	if !still.Now.Equal(first.Now) {
		t.Errorf("0 s passed %v", still.Now.Sub(first.Now))
	}
	// The fans go up with the warmer air, so the mean of a long time is below what it ends at.
	long, last := step(true, 35, 600), step(true, 35, 1)
	mean := long.Out.Exhaust
	if long.Now.Sub(first.Now).Seconds() != 600 || mean >= last.Out.Exhaust || mean <= first.Out.Exhaust {
		t.Errorf("exhaust %g, mean %g, at the end %g", first.Out.Exhaust, mean, last.Out.Exhaust)
	}
	if dark := step(false, 35, 1); dark.Out.Feeds[0] != 0 {
		t.Errorf("dark: %+v", dark.Out)
	}
}

func TestDeviceRefuses(t *testing.T) {
	run(t, exitcode.Usage, "device", "server")
	run(t, exitcode.Usage, "device", "--roost", "examples/roost", "none")
	run(t, exitcode.Usage, "device", "--roost", "examples/roost", "server", "--load", "1.5")
}
