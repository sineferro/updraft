// SPDX-License-Identifier: Apache-2.0

package planttest

import (
	"embed"
	"os"
	"path/filepath"
	"testing"

	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform/physics"
)

// The roost of the plants of the suite.
//
//go:embed roost
var files embed.FS

// Plant is a plant of the suite's roost by name, as the roost resolves it, each call one of its own that may be changed: suite,
// other, which has none of its names, and small. The machines of the devices told and box are told from outside.
func Plant(t testing.TB, name string) *plantfile.Plant {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, files); err != nil {
		t.Fatal(err)
	}
	r, err := roostdir.Open(filepath.Join(dir, "roost"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.Plant(name, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.Outside = true
	for _, told := range []string{"told", "box"} {
		if d := p.Devices[told]; d != nil {
			d.Silent, d.Tells = false, map[string]string{physics.Draw: "draw", physics.Exhaust: "exhaust"}
		}
	}
	return p
}
