// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/sineferro/libhootl/testing/repocheck"
)

func TestRepository(t *testing.T) {
	r := repocheck.Open(t, ".")
	r.SPDX(t, "Apache-2.0")
	r.Links(t)
	r.Reached(t)
	r.Plain(t)
	r.Wrapped(t, 130)
}

// make check runs every step of CI.
func TestWorkflows(t *testing.T) {
	repocheck.Open(t, ".").Workflows(t, repocheck.Workflows{
		Skip: map[string]string{"release.yml": "it only publishes a release",
			"container.yml":   "it only publishes the image of a release",
			"integration.yml": "it needs the latest releases of other projects"},
		Except: map[string]string{
			"make profile":     "it measures, and judges nothing",
			"make test-image":  "it needs a container builder",
			"install net-snmp": "it sets up the runner",
		},
		RollUp: "verdict",
	})
}
