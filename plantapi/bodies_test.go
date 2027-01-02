// SPDX-License-Identifier: Apache-2.0

package plantapi_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/plantapi"
)

// The layers of the air of a device cross as a body, and one without has no member of it.
func TestLayersOfADeviceCross(t *testing.T) {
	in := edge.In{Air: edge.Air{Temperature: 22, Sensor: 22, Layers: []edge.Layer{{Temperature: 20, Share: 0.25},
		{Temperature: 24, Share: 0.75}}}}
	body, err := json.Marshal(plantapi.InOf(in))
	if err != nil {
		t.Fatal(err)
	}
	var read plantapi.In
	if err := json.Unmarshal(body, &read); err != nil || !reflect.DeepEqual(read.Edge(), in) {
		t.Errorf("%s comes back as %+v: %v", body, read.Edge(), err)
	}
	in.Air.Layers = nil
	if body, err = json.Marshal(plantapi.InOf(in)); err != nil || strings.Contains(string(body), "layers") {
		t.Errorf("one layer is %s: %v", body, err)
	}
}
