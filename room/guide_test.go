// SPDX-License-Identifier: Apache-2.0

package room

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The tables of the guide are those that this makes. If the model changes, this prints the new ones.
func TestTheGuideHasTheNumbersOfTheModel(t *testing.T) {
	const strips = 0.016
	names := []string{"open", "cold contained", "hot contained"}
	doors := []string{"none", "passive", "with fans"}
	table := "| Aisle | Door | Inlet before | after 1 min | 10 min | at rest | Flow of the machines | Behind them |\n" +
		"|---|---|---|---|---|---|---|---|\n"
	then := "| Aisle | Shut, at rest: inlet, flow | Opened, 10 min later: inlet, flow |\n|---|---|---|\n"
	for aisle, name := range names {
		for i, door := range []*Door{nil, &passive, active()} {
			spec, in := row(aisle, strips, 1, door)
			spec.Supply = fittedSupply // of another hall, so invented here
			unit := spec.Units[0]
			unit.Flow /= 3
			spec.Units = []Unit{unit, unit, unit}
			in.Units = []UnitInput{in.Units[0], in.Units[0], in.Units[0]}
			m := model(t, spec)
			s, before, rests := m.Rest(m.Start(22), in)
			in.Units[2].On = false
			after := func(s State, seconds int) (State, Output) {
				var out Output
				for range seconds {
					s, out = m.Step(s, in, 1)
				}
				return s, out
			}
			s, first := after(s, 60)
			s, second := after(s, 540)
			s, last, restsToo := m.Rest(s, in)
			if !rests || !restsToo {
				t.Fatal("no rest")
			}
			table += fmt.Sprintf("| %s | %s | %.1f | %.1f | %.1f | %.1f | %.0f %% | %.1f |\n", name, doors[i],
				before.Machines[0].Inlet,
				first.Machines[0].Inlet, second.Machines[0].Inlet, last.Machines[0].Inlet, 100*last.Machines[0].Intake/need,
				last.Racks[0].Behind)
			if door == nil && aisle != openRow {
				in.Opened[aisle-coldContained] = true
				_, opened := after(s, 600)
				then += fmt.Sprintf("| %s | %.1f C, %.0f %% | %.1f C, %.0f %% |\n", name, last.Machines[0].Inlet,
					100*last.Machines[0].Intake/need, opened.Machines[0].Inlet, 100*opened.Machines[0].Intake/need)
			}
		}
	}
	text, err := os.ReadFile("../docs/containment-and-doors.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, has := range []string{table, then} {
		if !strings.Contains(string(text), has) {
			t.Errorf("the guide does not have this:\n%s", has)
		}
	}
}
