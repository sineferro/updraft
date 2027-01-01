// SPDX-License-Identifier: Apache-2.0

package host

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/sineferro/updraft/plant"
)

// spec is the built plant that a test writes as YAML.
func spec(t testing.TB, text string) *plant.Plant {
	t.Helper()
	var p struct {
		APIVersion  string `yaml:"apiVersion"`
		Kind        string `yaml:"kind"`
		plant.Plant `yaml:",inline"`
	}
	d := yaml.NewDecoder(strings.NewReader(text))
	d.KnownFields(true)
	if err := d.Decode(&p); err != nil {
		t.Fatal(err)
	}
	return &p.Plant
}
