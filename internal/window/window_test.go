// SPDX-License-Identifier: Apache-2.0

package window

import (
	"math"
	"math/rand/v2"
	"testing"
)

func of(pairs ...float64) Window {
	var w Window
	for i := 0; i < len(pairs); i += 2 {
		w = append(w, Span{Seconds: pairs[i], Values: []float64{pairs[i+1]}})
	}
	return w
}

func TestMean(t *testing.T) {
	w := of(100, 9, 3, 2, 2, 6)
	for _, c := range []struct{ over, want float64 }{
		{1, 6}, {2, 6}, {4, 4}, {5, 3.6}, {10, 6.3}, // of the oldest only what is within
		{1000, 8.973}, // before the oldest it was as in it
	} {
		if got := w.Mean(0, c.over); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("over %v s the mean is %v, want %v", c.over, got, c.want)
		}
	}
}

func TestAValueThatStaysIsItsOwnMean(t *testing.T) {
	var w Window
	for range 1000 {
		w = w.Add([]float64{1.15, float64(len(w))}, 0.1, 7)
		if got := w.Mean(0, 7); got != 1.15 {
			t.Fatalf("the mean is %v", got)
		}
		if got := w.PassesIn(0, 1.15, 7, 1.15); !math.IsInf(got, 1) {
			t.Fatalf("it passes itself in %v s", got)
		}
	}
}

func TestAddKeepsWhatAMeanNeeds(t *testing.T) {
	w := of(3, 1)
	next := w.Add([]float64{2}, 4, 6)
	next = next.Add([]float64{3}, 1, 6)
	if len(next) != 3 || next.Mean(0, 6) != (1.+4*2+3)/6 {
		t.Errorf("it has %v", next)
	}
	if next = next.Add([]float64{3}, 1, 6); len(next) != 2 || next[1].Seconds != 2 {
		t.Errorf("it has %v, and the oldest is of no use", next)
	}
	if len(w) != 1 || w[0].Seconds != 3 {
		t.Errorf("what was given became %v", w)
	}
	values := []float64{5}
	next = w.Add(values, 1, 6)
	values[0] = 7
	if next.Mean(0, 1) != 5 {
		t.Error("it kept the values that it was given")
	}
}

// By hand. From 0.6 to 1.3 the mean over 10 s is at 1.15 after 10 x 0.55 / 0.7. With 4 s at 2 and then 6 s at 0 behind it the
// mean falls from 0.8, whatever comes. With 6 s at 0 and 4 s at 2 it rises at 1 by 0.1 a second to 1.4, and then falls.
func TestPassesIn(t *testing.T) {
	never := math.Inf(1)
	for _, c := range []struct {
		w                Window
		now, level, want float64
	}{
		{of(1, 0.6), 1.3, 1.15, 10 * 0.55 / 0.7},
		{of(1, 0.6), 1.1, 1.15, never},
		{of(1, 1.2), 0, 1.15, 0},
		{of(4, 2, 6, 0), 0.5, 0.81, never},
		{of(4, 2, 6, 0), 1, 0.99, 10 - 6*0.01/0.6},
		{of(6, 0, 4, 2), 1, 1.3, 5},
		{of(6, 0, 4, 2), 1, 1.5, never},
	} {
		if got := c.w.PassesIn(0, c.now, 10, c.level); got != c.want && !(math.Abs(got-c.want) < 1e-9) {
			t.Errorf("%v and then %v passes %v in %v s, want %v", c.w, c.now, c.level, got, c.want)
		}
	}
}

// Against a search in small steps, over windows of any kind.
func TestPassesInIsTheFirstTime(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 1))
	passed := 0
	for range 2000 {
		var w Window
		for range 1 + random.IntN(6) {
			w = append(w, Span{Seconds: 0.1 + 4*random.Float64(), Values: []float64{2 * random.Float64()}})
		}
		now, level := 2*random.Float64(), 2*random.Float64()
		got := w.PassesIn(0, now, 7, level)
		const h = 1. / 16
		for at := 0.0; at <= 8; at += h {
			mean := w.Mean(0, 7)
			if at > 0 {
				mean = w.Add([]float64{now}, at, 7).Mean(0, 7)
			}
			if at < got-1e-9 && mean > level+1e-9 {
				t.Fatalf("%v and then %v is at %v after %v s, and passes %v in %v", w, now, mean, at, level, got)
			}
			if at >= got && at < got+h {
				passed++
				if after := w.Add([]float64{now}, got+1e-6, 7).Mean(0, 7); after < level-1e-9 {
					t.Fatalf("%v and then %v is at %v, below %v, after %v s", w, now, after, level, got)
				}
			}
		}
	}
	if passed < 500 {
		t.Errorf("only %d passed", passed)
	}
}
