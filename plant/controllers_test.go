// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"slices"
	"testing"
)

// A PDU's controller hangs before its own breaker: on what the PDU is on, and not where the PDU is switched off.
func TestControllers(t *testing.T) {
	m := model(t, Plant{
		Kinds: Kinds{
			Breakers: map[string]BreakerKind{"b": {Points: curve, RunsOn: "early"}},
			PDUs:     map[string]PDUKind{"strip": {Outlets: 2, Breaker: "b", Rating: 100}},
		},
		Feeds: map[string]Feed{"row": {}, "other": {}},
		PDUs:  map[string]PDU{"a": {Kind: "strip", On: "row"}, "c": {Kind: "strip", On: "other"}},
	})
	for _, c := range []struct {
		name string
		acts []Act
		want []bool
	}{
		{"all is on", nil, []bool{true, true}},
		{"what one hangs on is off", []Act{{Do: FeedOff, Of: "row"}}, []bool{false, true}},
		{"one is switched off itself", []Act{{Do: FeedOff, Of: "c"}}, []bool{true, false}},
		{"its own breaker is open", []Act{{Do: BreakerOpen, Of: "a"}}, []bool{true, true}},
		{"an outlet is off", []Act{{Do: FeedOff, Of: "a/1"}}, []bool{true, true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, err := m.Act(m.Start(20), c.acts...)
			if err != nil {
				t.Fatal(err)
			}
			if got := m.Controllers(s); !slices.Equal(got, c.want) {
				t.Errorf("%v, want %v", got, c.want)
			}
		})
	}
}
