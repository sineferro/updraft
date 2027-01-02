// SPDX-License-Identifier: Apache-2.0

// Command updraft works out the power and the heat of a plant from a file.
package main

import (
	"os"

	"github.com/sineferro/libhootl/cli/program"
	"github.com/sineferro/libhootl/process/watch"

	"github.com/sineferro/updraft/internal/command"
)

var stamped string // the version, which the build gives by -X main.stamped=

func main() {
	// With UPDRAFT_TELL set, a second process tells that URL how this one ended.
	os.Exit(watch.Run("updraft", stamped, func() (int, error) { return command.Main(stamped), program.Failure() }))
}
