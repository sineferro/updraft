// SPDX-License-Identifier: Apache-2.0

// Package window keeps what a few values were in the last seconds, and says what their means are and when one passes a level.
package window

import (
	"math"
	"slices"
)

// Span is a time in which the values kept to their means.
type Span struct {
	Seconds float64   `json:"seconds"`
	Values  []float64 `json:"values"`
}

// Window is some spans, the oldest first. Before the oldest the values are taken to have been as in it.
type Window []Span

// Add returns the window after some more seconds, with what a mean over keep seconds needs. It keeps neither w nor values.
func (w Window) Add(values []float64, seconds, keep float64) Window {
	next := make(Window, 0, len(w)+1)
	covered, first := seconds, len(w)
	for ; first > 0 && covered < keep; first-- {
		covered += w[first-1].Seconds
	}
	next = append(next, w[first:]...)
	if last := len(next) - 1; last >= 0 && slices.Equal(next[last].Values, values) {
		next[last].Seconds += seconds
		return next
	}
	return append(next, Span{Seconds: seconds, Values: slices.Clone(values)})
}

// Mean returns the mean of value k over the last seconds. Of a value that did not change it is that very value.
func (w Window) Mean(k int, over float64) float64 {
	now := w[len(w)-1].Values[k]
	return now + w.beside(k, now, over)
}

// beside returns by how much the mean of value k over the last seconds is above now.
func (w Window) beside(k int, now, over float64) float64 {
	sum := 0.0
	w.back(over, func(i int, _, seconds float64) {
		sum += float64((w[i].Values[k] - now) * (seconds / over))
	})
	return sum
}

// back goes through the last seconds from now on back: which span, how long ago it ended, and how much of it counts.
func (w Window) back(over float64, visit func(i int, ago, seconds float64)) {
	ago := 0.0
	for i := len(w) - 1; i >= 0 && ago < over; i-- {
		seconds := min(w[i].Seconds, over-ago)
		if i == 0 {
			seconds = over - ago
		}
		visit(i, ago, seconds)
		ago += seconds
	}
}

// PassesIn returns after how many more seconds at the value now the mean of value k over the last seconds is first above a
// level: 0 if it is by now, and +Inf for never. A mean that comes to the level and no further never passes it.
func (w Window) PassesIn(k int, now, over, level float64) float64 {
	first, above := math.Inf(1), 0.0
	// The spans leave the window from the oldest on. So the sum of those up to one is what is left once all older ones are out.
	w.back(over, func(i int, ago, seconds float64) {
		slope := (w[i].Values[k] - now) / over
		with := above + float64(slope*seconds)
		// While this span leaves, the mean less now goes from with to above.
		if with <= level-now && above > level-now {
			first = over - ago - float64(seconds*((above-(level-now))/(above-with)))
		}
		above = with
	})
	if now+above > level {
		return 0
	}
	return first
}
