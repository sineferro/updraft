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
	repocheck.Open(t, ".").Workflows(t, repocheck.Workflows{RollUp: "verdict"})
}
