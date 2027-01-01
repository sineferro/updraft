// SPDX-License-Identifier: Apache-2.0

package plantapi

import (
	"github.com/sineferro/libhootl/api/client"
	"github.com/sineferro/libhootl/clock"
)

// DialBy is a client whose limits of time go by a clock of the test.
func DialBy(address string, by clock.Clock) (*Client, error) {
	return dial(client.Config{Address: address, Clock: by})
}
