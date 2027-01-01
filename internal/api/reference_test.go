// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/sineferro/libhootl/testing/reference"

	"github.com/sineferro/updraft/internal/graph"
	"github.com/sineferro/updraft/plant"
)

func TestReference(t *testing.T) {
	b, err := json.Marshal(Document(), json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		t.Fatal(err)
	}
	reference.Matches(t, "operator-api.json", string(b)+"\n")
	if b, err = json.Marshal(PodDocument(), json.Deterministic(true), jsontext.WithIndent("  ")); err != nil {
		t.Fatal(err)
	}
	reference.Matches(t, "pod-api.json", string(b)+"\n")
	reference.Matches(t, "schema.graphql", graph.Schema())
}

// A verb that updraft gains is a call without anything done here.
func TestEachVerbIsACall(t *testing.T) {
	paths := Document().(map[string]any)["paths"].(map[string]any)
	for _, v := range plant.Verbs() {
		if _, is := paths["/v0/"+string(v.Do)]; !is {
			t.Errorf("no call for %s", v.Do)
		}
	}
}
