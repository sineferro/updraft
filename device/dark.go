// SPDX-License-Identifier: Apache-2.0

package device

import (
	"slices"

	"github.com/sineferro/updraft/edge"
)

// Dark is what a machine that is told from outside does of what it was last heard to do, as power says by cord which of them
// has any: nothing is drawn from a cord that is dark, and no heat comes when all are. Whoever told it may not have seen the
// dark yet, or may not be heard any more.
func Dark(out edge.Out, power []bool) edge.Out {
	out.Feeds, out.Coolant = slices.Clone(out.Feeds), slices.Clone(out.Coolant)
	for i := range out.Feeds {
		if i >= len(power) || !power[i] {
			out.Feeds[i] = 0
		}
	}
	if !slices.Contains(power, true) {
		out.Exhaust, out.Shed, out.Speed = 0, 0, 0
		for i := range out.Coolant {
			out.Coolant[i].Heat = 0
		}
	}
	return out
}
