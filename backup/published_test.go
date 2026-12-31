// SPDX-License-Identifier: Apache-2.0

package backup

import (
	"testing"

	"github.com/sineferro/updraft/internal/published"
)

// docs/math/limits.md has the sources by these numbers.
func TestWhatIsPublished(t *testing.T) {
	var checks []published.Check
	add := func(kind published.Kind, what, source string, theirs, ours, within float64, misses bool) {
		checks = append(checks, published.Check{What: what, Source: source, Kind: kind, Published: theirs, Computed: ours,
			Within: within, Misses: misses})
	}

	// Minutes that a cabinet with some number of battery strings lasts, at four ratings. Two of them give the battery.
	for _, row := range []struct {
		strings                string
		kW20, kW30, kW40, kW50 float64
	}{{"3 strings", 18.5, 10.5, 7.3, 5.2}, {"10 strings", 83.5, 51, 35.5, 27}, {"28 strings", 285, 175, 125, 95.5}} {
		b, err := Fit([]Point{{0.4, 60 * row.kW20}, {1, 60 * row.kW50}})
		if err != nil {
			t.Fatal(err)
		}
		minutes := func(load float64) float64 {
			u := ups(t, Spec{Rated: 50000, Battery: b, Charger: Charger{Seconds: 1, Knee: 1}})
			return u.Bridges(u.Rest(State{}, true, 0), load*50000) / 60
		}
		add(published.Test, "runtime at 30 kW, min, "+row.strings, "[7] page 55", row.kW30, minutes(0.6), 0.06*row.kW30, false)
		add(published.Test, "runtime at 40 kW, min, "+row.strings, "[7] page 55", row.kW40, minutes(0.8), 0.06*row.kW40, false)
	}

	// A rack's battery unit after a full discharge draws 260 W for 20 min, and then less by e^(-0.18 a minute). That gives the
	// charger. The rest is what figure 4 has for smaller discharges, by our reading.
	const decay = 0.18
	charger := Charger{Watts: 260, Seconds: 60 * (20 + 1/decay), Knee: 1 / decay / (20 + 1/decay)}
	u := ups(t, Spec{Rated: 3300, Battery: Battery{Full: 90, Exponent: 1.2}, Charger: charger})
	after := func(discharged, minutes float64) float64 {
		s := State{Used: discharged, Knee: min(discharged, charger.Knee), Limit: u.Rest(State{}, true, 0).Limit}
		if minutes > 0 {
			s, _ = u.Step(s, true, 0, 60*minutes)
		}
		_, drawn := u.Step(s, true, 0, 0.01)
		return drawn
	}
	steady := func(discharged float64) float64 {
		minutes := 0.0
		for after(discharged, minutes) > 259.99 {
			minutes += 0.05
		}
		return minutes
	}
	const figure = "[9] figure 4"
	add(published.Fit, "minutes of charging at full power, from 100 %", figure, 20.3, steady(1), 0.5, false)
	add(published.Test, "the same from 66 %", figure, 11.8, steady(0.66), 0.7, false)
	add(published.Test, "the same from 44 %", figure, 6.3, steady(0.44), 0.7, false)
	add(published.Test, "the same from 22 %", figure, 1.4, steady(0.22), 0.7, true)
	add(published.Test, "the first watts after 11 %", figure, 260, after(0.11, 0), 10, false)
	add(published.Test, "watts 3 min after 11 %", figure, 100, after(0.11, 3), 20, false)
	add(published.Test, "watts 10 min after 11 %", figure, 20, after(0.11, 10), 10, true)
	add(published.Fit, "watts 30 min after 100 %", figure, 50, after(1, 30), 10, false)
	published.Compare(t, checks)
}
