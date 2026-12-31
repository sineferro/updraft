// SPDX-License-Identifier: Apache-2.0

// Command updraft works out the power and the heat of a plant from a file.
package main

import (
	"os"

	"github.com/sineferro/updraft/internal/command"
)

var stamped string // the version, which the build gives by -X main.stamped=

func main() { os.Exit(command.Main(stamped)) }
