// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/sineferro/libhootl/testing/repocheck"
)

// layers has what each package may import of this module and of others, from the lowest up. The model runs inside other programs,
// so its packages speak to nothing: no file, no network, no clock. Nothing here imports a program that has updraft inside, or
// might have it one day.
var layers = repocheck.Layers{
	May: map[string][]string{
		"internal/num":         {},
		"internal/num/numtest": {},
		"internal/published":   {"testing"},
		"internal/root":        {},
		"internal/window":      {},
		"edge":                 {},
		"capping":              {"internal/window"},
		"overload":             {"internal/window"},
		"backup":               {"internal/num", "loss", "overload"},
		"breaker":              {"internal/num"},
		"loss":                 {},
		"feeds":                {"backup", "breaker", "loss"},
		"inside":               {"edge", "internal/num", "loss"},
		"exchanger":            {"internal/num"},
		"room":                 {"edge", "exchanger", "internal/num", "internal/root"},
		"loop":                 {"exchanger", "internal/num", "internal/root"},
		"plant": {"backup", "breaker", "capping", "edge", "exchanger", "feeds", "inside", "internal/num", "internal/window",
			"loop", "loss", "overload", "room"},
		// From here on it is a program, and may read files.
		"plant/plantfile": {"plant", "github.com/sineferro/libhootl/clock/duration",
			"github.com/sineferro/libhootl/files/yamlfile"},
		"internal/command": {"plant", "plant/plantfile", "github.com/sineferro/libhootl/cli/exitcode",
			"github.com/sineferro/libhootl/cli/program", "github.com/sineferro/libhootl/clock/duration", "github.com/spf13/cobra",
			"time"},
		".": {"internal/command", "os"},
	},
	Guarded:  []string{"github.com", "golang.org", "go.yaml.in", "net", "os", "time", "log", "testing"},
	ForTests: []string{"internal/num/numtest", "internal/published"},
}

func TestLayers(t *testing.T) {
	repocheck.Open(t, ".").Layers(t, layers)
}
