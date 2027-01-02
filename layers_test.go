// SPDX-License-Identifier: Apache-2.0

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/sineferro/libhootl/testing/repocheck"
)

// knowsRoost are the packages that may import the roost: what puts its files before the model, and what is above that.
var knowsRoost = []string{"device", "plant/fromroost", "plantapi", "plantapi/fake", "plantapi/planttest", "internal/host",
	"internal/manage", "internal/command"}

// model are the packages that a program may embed with nothing but the standard library beside them.
var model = []string{"internal/num", "internal/root", "internal/window", "edge", "capping", "overload", "backup", "breaker",
	"loss", "feeds", "inside", "exchanger", "room", "loop", "plant"}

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
		// What puts a hardware file of the roost before the model.
		"device": {"edge", "inside", "loss", "github.com/sineferro/roost/platform/physics"},
		// What makes a plant of one that the roost has resolved.
		"plant/fromroost": {"device", "plant", "github.com/sineferro/roost/format/layoutfile",
			"github.com/sineferro/roost/format/plantfile", "github.com/sineferro/roost/platform/physics"},
		// From here on it is a program, and may read files.
		"scenario": {"plant", "github.com/sineferro/libhootl/clock/duration", "github.com/sineferro/libhootl/files/yamlfile"},
		// What a plant and a device in another program tell each other, what tries a server of it, and a device that does.
		"edgeapi": {"edge", "github.com/sineferro/libhootl/api/client", "github.com/sineferro/libhootl/api/driven",
			"github.com/sineferro/libhootl/clock", "net/http", "time"},
		"edgeapi/edgetest": {"edgeapi", "testing", "time"},
		"edgeapi/fake": {"edgeapi", "time", "github.com/sineferro/libhootl/api/client",
			"github.com/sineferro/libhootl/clock"},
		"edgeapi/edgeserver": {"edgeapi", "github.com/sineferro/libhootl/api/operator", "github.com/sineferro/libhootl/clock",
			"github.com/danielgtaylor/huma/v2", "log/slog", "net/http"},
		// A plant.Plant as the text that the service takes.
		"plantapi": {"edgeapi", "github.com/sineferro/libhootl/api/driven", "github.com/sineferro/roost/format/plantfile",
			"plant", "github.com/sineferro/libhootl/api/client", "net/http", "time"},
		"plantapi/planttest": {"edgeapi", "plant", "plantapi", "testing", "time", "os", "github.com/sineferro/libhootl/clock",
			"github.com/sineferro/roost/format/plantfile",
			"github.com/sineferro/roost/format/roostdir", "github.com/sineferro/roost/platform/physics"},
		"plantapi/fake": {"github.com/sineferro/libhootl/api/driven",
			"edgeapi", "plant", "plantapi", "github.com/sineferro/libhootl/api/eventlog",
			"github.com/sineferro/libhootl/clock", "github.com/sineferro/roost/format/plantfile", "time"},
		"internal/link":   {"edgeapi", "github.com/sineferro/libhootl/clock", "log/slog", "time"},
		"internal/podapi": {"github.com/sineferro/libhootl/api/client", "net/http", "time"},
		"internal/graph":  {"plant", "github.com/sineferro/libhootl/api/gqlguard"},
		"internal/host": {"github.com/sineferro/libhootl/api/driven",
			"edgeapi", "device", "internal/link", "plant", "plant/fromroost", "plantapi", "internal/podapi", "room",
			"github.com/sineferro/roost/format/plantfile", "github.com/sineferro/libhootl/api/eventlog",
			"github.com/sineferro/libhootl/api/validity", "github.com/sineferro/libhootl/clock", "log/slog", "time"},
		// The faces by which those who manage PDUs see a plant that runs, and do its acts.
		"internal/manage": {"internal/host", "plant", "plantapi", "github.com/sineferro/libhootl/clock",
			"github.com/sineferro/libhootl/redfish/service", "github.com/sineferro/libhootl/net/httpserver",
			"github.com/sineferro/libhootl/net/tlscert", "github.com/sineferro/libhootl/net/tlsfiles",
			"github.com/sineferro/libhootl/files/wholefile", "os",
			"github.com/sineferro/libhootl/files/secret", "github.com/sineferro/libhootl/files/yamlfile",
			"github.com/sineferro/libhootl/net/snmp", "github.com/sineferro/roost/format/plantfile",
			"github.com/sineferro/roost/format/snmpfile", "github.com/sineferro/roost/platform/snmpview",
			"go.yaml.in/yaml/v3", "log/slog", "net", "net/netip", "time"},
		"internal/api": {"internal/graph", "internal/host", "internal/link", "internal/podapi", "plant", "plantapi",
			"github.com/sineferro/libhootl/api/endpoint",
			"github.com/sineferro/libhootl/api/gqlcall", "github.com/sineferro/libhootl/api/gqlguard",
			"github.com/sineferro/libhootl/api/eventlog", "github.com/sineferro/libhootl/api/operator",
			"github.com/danielgtaylor/huma/v2", "log/slog", "net/http", "time"},
		"internal/command": {"device", "edge", "edgeapi", "edgeapi/edgeserver", "inside", "internal/link", "plant", "plantapi",
			"github.com/sineferro/libhootl/files/yamlfile", "net", "net/netip", "net/url",
			"github.com/sineferro/libhootl/api/eventlog", "github.com/sineferro/libhootl/api/operator",
			"github.com/sineferro/roost/platform/physics", "github.com/danielgtaylor/huma/v2", "net/http",
			"github.com/spf13/pflag", "plant", "plant/fromroost", "internal/api", "internal/host", "internal/manage",
			"internal/podapi",
			"scenario", "github.com/sineferro/roost/format/plantfile", "github.com/sineferro/roost/format/roostdir",
			"github.com/sineferro/libhootl/api/endpoint", "github.com/sineferro/libhootl/clock",
			"github.com/sineferro/libhootl/files/secret", "log/slog",
			"github.com/sineferro/libhootl/net/tlscert", "github.com/sineferro/libhootl/cli/exitcode",
			"github.com/sineferro/libhootl/cli/program", "github.com/sineferro/libhootl/clock/duration", "github.com/spf13/cobra",
			"github.com/sineferro/libhootl/process/watch",
			"time"},
		".": {"internal/command", "os", "github.com/sineferro/libhootl/cli/program",
			"github.com/sineferro/libhootl/process/watch"},
	},
	Guarded:  []string{"github.com", "golang.org", "go.yaml.in", "net", "os", "time", "log", "testing"},
	ForTests: []string{"internal/num/numtest", "internal/published"},
}

func TestLayers(t *testing.T) {
	repocheck.Open(t, ".").Layers(t, layers)
}

// The table above is what TestLayers holds the code to, and this holds the table.
func TestTheModelStandsAlone(t *testing.T) {
	for name, may := range layers.May {
		for _, imported := range may {
			if strings.HasPrefix(imported, "github.com/sineferro/roost") && !slices.Contains(knowsRoost, name) {
				t.Errorf("%s may import %s", name, imported)
			}
			if slices.Contains(model, name) && !slices.Contains(model, imported) {
				t.Errorf("%s, of the model, may import %s", name, imported)
			}
		}
	}
	for _, name := range model {
		if _, is := layers.May[name]; !is {
			t.Errorf("the model has %s, which has no layer", name)
		}
	}
}
