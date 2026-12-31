// SPDX-License-Identifier: Apache-2.0

package edge

import (
	"math"
	"testing"
)

// point is a flow in CFM at a pressure in Pa, the cold side less the hot one. We read all of them off the figures.
type point struct{ pressure, flow float64 }

// Two servers of others, whose flow was measured against a pressure. Sources are by their numbers in docs/math/inside.md.
var (
	allFans = []point{
		{-90.8, 5.5}, {-88.9, 8.5}, {-86.5, 11.5}, {-81.7, 17.6}, {-77.8, 21.4}, {-74.4, 25.8}, {-69.1, 32.4},
		{-61.4, 40.6}, {-58.0, 47.2}, {-48.8, 60.1}, {-41.6, 71.9}, {-34.3, 80.4}, {-30.4, 84.0}, {-24.6, 89.5},
		{-19.3, 96.1}, {-15.9, 103.5}, {-8.7, 112.8}, {2.4, 132.3}, {7.7, 137.0}, {11.6, 142.5}, {39.1, 166.6},
		{94.2, 202.6},
	}
	allFansBackwards = []point{
		{-228.6, -143.3}, {-157.0, -85.9}, {-129.5, -50.8}, {-113.1, -29.6},
	}
	allFansSlower = []point{
		{-32.4, 6.9}, {-30.0, 10.2}, {-28.5, 13.7}, {-23.2, 24.2}, {-20.8, 33.2}, {-14.0, 45.3}, {-6.8, 58.2},
	}
	allFansSlowAided = []point{
		{2.4, 90.6}, {13.5, 102.7}, {24.6, 115.6}, {30.4, 119.1}, {44.9, 134.2}, {66.7, 153.4}, {90.4, 172.9},
	}
	boardAlone = []point{
		{-88.0, 0}, {-83.4, 6.2}, {-76.8, 16.9}, {-72.2, 23.1}, {-68.1, 28.7}, {-61.0, 39.7}, {-57.3, 44.1},
		{-55.2, 48.3}, {-46.9, 59.3}, {-37.4, 71.4}, {-27.4, 79.7}, {-22.4, 84.4}, {-8.7, 94.8}, {-2.1, 99.3},
		{2.1, 104.3}, {20.8, 116.7}, {41.9, 129.5}, {51.1, 134.8},
	}
	intake = []point{
		{30.1, 103.4}, {20.1, 100.2}, {10.1, 96.4}, {0, 92.1}, {-10.0, 87.9}, {-19.9, 83.8}, {-29.9, 79.7},
		{-50.0, 71.6}, {-60.0, 67.4}, {-70.1, 63.1}, {-79.1, 59.0}, {-90.0, 53.6}, {-100.0, 48.6}, {-110.1, 43.7},
		{-120.1, 38.0}, {-130.1, 32.4}, {-139.1, 26.9}, {-149.0, 20.1}, {-155.1, 15.1}, {-160.1, 10.7}, {-166.2, 4.6},
	}
	total = []point{
		{30.1, 115.6}, {20.1, 113.5}, {10.1, 111.1}, {0, 107.9}, {-10.0, 104.6}, {-19.9, 101.3}, {-29.9, 97.9},
		{-50.0, 90.7}, {-60.0, 87.0}, {-70.1, 83.3}, {-79.1, 79.7}, {-90.0, 74.9}, {-100.0, 70.6}, {-110.1, 66.0},
		{-120.1, 61.1}, {-130.1, 56.0}, {-139.1, 51.0}, {-149.0, 45.2}, {-155.1, 41.7}, {-163.2, 36.6}, {-169.1, 32.9},
	}
)

// How far the curve is off, as the root of the mean square, in parts of the free flow at that speed. The two numbers of a
// passage were fitted to each curve at full speed with a Line of 0.6. The rows that are tests have no number fitted to them.
func TestPublished(t *testing.T) {
	const slower = 5427. / 8022
	fans := Passage{Full: 122.4, Stops: 89.1, Line: 0.6}
	for _, c := range []struct {
		source, what string
		passage      Passage
		speed        float64
		points       []point
		off, within  float64
		kind         string
		misses       bool
	}{
		{"[16] fig. 15", "server, all fans, full speed", fans, 1, allFans, 0.052, 0.05, "fit", true},
		{"[16] fig. 16", "its board alone", Passage{Full: 100.9, Stops: 87.6, Line: 0.6}, 1, boardAlone,
			0.022, 0.05, "fit", false},
		{"[17] fig. 10", "another server, its front", Passage{Full: 92.25, Stops: 173.9, Line: 0.6}, 1, intake, 0.007,
			0.05, "fit", false},
		{"[17] fig. 10", "the same, all its air", Passage{Full: 108.2, Stops: 221, Line: 0.6}, 1, total,
			0.012, 0.05, "fit", false},
		{"[16] fig. 15", "the first at 0.68 of its speed, opposed", fans, slower, allFansSlower, 0.20, 0.05, "test", true},
		{"[16] fig. 15", "the same, aided", fans, slower, allFansSlowAided, 0.05, 0.05, "test", true},
		{"[16] fig. 15", "the first, pushed back", fans, 1, allFansBackwards, 0.15, 0.05, "test", true},
	} {
		sum := 0.0
		for _, p := range c.points {
			off := c.passage.Flow(c.speed, p.pressure) - p.flow
			sum += off * off
		}
		off := math.Sqrt(sum/float64(len(c.points))) / (c.passage.Full * c.speed)
		verdict := "met"
		if off > c.within {
			verdict = "missed"
		}
		if (verdict == "missed") != c.misses {
			t.Errorf("%s, %s: off by %v within %v, and the table has a miss: %v", c.source, c.what, off, c.within, c.misses)
		}
		t.Logf("%-13s %-50s off by %.3f, within %.2f: %s, %s", c.source, c.what, off, c.within, c.kind,
			verdict)
		near(t, c.what+": the error", off, c.off, 0.01)
	}
}
