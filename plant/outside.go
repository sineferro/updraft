// SPDX-License-Identifier: Apache-2.0

package plant

import "slices"

// Cords tells by cord of a device whether it has power.
func (m *Model) Cords(s State, device int) []bool {
	live, feeds := m.Live(s), m.devices[device].feeds
	of := make([]bool, len(feeds))
	for i, f := range feeds {
		of[i] = live[f]
	}
	return of
}

// CappedBy is the name of a program that may cap what a device draws, or "" if none does.
func (m *Model) CappedBy(device int) string {
	for _, p := range m.cappers {
		if slices.ContainsFunc(p.members, func(b member) bool { return b.device == device }) {
			return p.name
		}
	}
	return ""
}
