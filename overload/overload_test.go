// SPDX-License-Identifier: Apache-2.0

package overload

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
)

// supply has the limits of the rack supply of 12 kW of the Open Compute Project (docs/math/limits.md).
var supply = Spec{Rules: []Rule{{1.15, 10}, {1.20, 0.1}}, Times: 1, After: 5, Forgets: 1800}

func limit(t testing.TB, s Spec) *Limit {
	t.Helper()
	l, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(got == want || math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

// By hand: from 0.6 the mean over 10 s passes 1.15 at a load of 1.18 after 10 x 0.55 / 0.58 = 9.483 s. At 1.3 the mean over a
// tenth of a second passes 1.20 after 0.1 x 0.6 / 0.7 = 0.0857 s, long before the other. 1.15 is held for ever.
func TestWhenItGoesOff(t *testing.T) {
	l := limit(t, supply)
	for _, c := range []struct{ load, want float64 }{{1.18, 9.482759}, {1.3, 0.085714}, {1.15, math.Inf(1)}, {0.2, math.Inf(1)}} {
		s := l.Rest(0.6)
		near(t, "the time until it goes off", l.ChangesIn(s, c.load), c.want, 1e-6)
		for _, h := range []float64{0.05, 0.1, 1, 5} {
			s, at := l.Rest(0.6), 0.0
			for ; !s.Off && at < 60; at += h {
				s = l.Step(s, c.load, h)
			}
			if want := min(c.want, 60); at < want-1e-6 || at > want+h+1e-6 {
				t.Errorf("at %v, in steps of %v s, it is off after %v s, want %v", c.load, h, at, want)
			}
		}
		if in := l.ChangesIn(s, c.load); !math.IsInf(in, 1) {
			if s = l.Step(s, c.load, in); !s.Off {
				t.Errorf("at %v a step that was cut at the instant leaves it on", c.load)
			}
		}
	}
}

// 1.6 and 0.9 in turn, for 2 s each, have the mean 1.25. No load above 1.15 lasts for 10 s, and yet it goes off: by hand after
// 1.6, 0.9, 1.6 and 0.9 from 0.6 the sum is 2 x 0.6 + 10 = 11.2, and 0.3 / 1 s later, at 1.6, it is 11.5.
func TestALoadThatSwingsAboveTheLevel(t *testing.T) {
	l := limit(t, Spec{Rules: []Rule{{1.15, 10}}})
	s, at := l.Rest(0.6), 0.0
	for i := 0; !s.Off && i < 100; i++ {
		load := 1.6 - 0.7*float64(i%2)
		h := min(2, l.ChangesIn(s, load))
		s = l.Step(s, load, h)
		at += h
	}
	near(t, "the time until it goes off", at, 8.3, 1e-9)

	// The mean of 1.3 and 0.8 is 1.05. A rule of a tenth of a second sees the half that is above it, and not the mean.
	l = limit(t, supply)
	if s = l.Step(l.Rest(1), 1.05, 1); s.Off {
		t.Error("the mean of a swing put it off")
	}
	if s = l.Step(l.Rest(1), 1.3, 0.5); !s.Off {
		t.Error("the upper half of a swing did not put it off")
	}
}

// It goes off at 1.3, comes back after 5 s, and is at 1.20 again 0.1 x 1.2 / 1.3 = 0.0923 s later.
func TestItComesBackAsOftenAsItIsSaid(t *testing.T) {
	for _, c := range []struct{ times, want int }{{0, 0}, {1, 1}, {3, 3}, {Always, 20}} {
		spec := supply
		spec.Times = c.times
		l := limit(t, spec)
		s, at, back := l.Rest(0.6), 0.0, 0
		for at < 100 {
			in := l.ChangesIn(s, 1.3)
			if math.IsInf(in, 1) {
				break
			}
			was := s.Off
			s = l.Step(s, 1.3, in)
			at += in
			if was && !s.Off {
				back++
				near(t, "the time that it was off", in, 5, 1e-9)
				near(t, "the time until it is off again", l.ChangesIn(s, 1.3), 0.092308, 1e-6)
			}
		}
		if back != c.want {
			t.Errorf("with %d times it came back %d times", c.times, back)
		}
		if c.times != Always && !l.Step(s, 1.3, 1e6).Off {
			t.Error("it gave up, and came back")
		}
	}
}

func TestWithoutARuleItNeverGoesOff(t *testing.T) {
	l := limit(t, Spec{})
	s := l.Step(l.Rest(1), 1e6, 1e6)
	if in := l.ChangesIn(s, 1e6); s.Off || !math.IsInf(in, 1) {
		t.Errorf("it goes off in %v s: %+v", in, s)
	}
}

func TestTheTimesAreCountedAnew(t *testing.T) {
	for _, c := range []struct {
		good  float64
		again bool
	}{{1799, false}, {1800, true}} {
		l := limit(t, supply)
		s := l.Step(l.Rest(0.6), 1.3, 1)
		s = l.Step(s, 1.3, 5)
		for range 2 {
			s = l.Step(s, 0.8, c.good/2)
		}
		s = l.Step(s, 1.3, 1)
		if in := l.ChangesIn(s, 1.3); !s.Off || math.IsInf(in, 1) == c.again {
			t.Errorf("after %v good seconds it comes back in %v s", c.good, in)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	good := []Rule{{1.1, 10}}
	for name, s := range map[string]Spec{
		"a rule without a load":            {Rules: []Rule{{0, 10}}},
		"a rule without a time":            {Rules: []Rule{{1, 0}}},
		"a rule that never ends":           {Rules: []Rule{{1, math.Inf(1)}}},
		"fewer times than none":            {Rules: good, Times: -2, After: 1},
		"back at once":                     {Rules: good, Times: Always},
		"times forgotten after no number":  {Rules: good, Forgets: math.NaN()},
		"times forgotten before they were": {Rules: good, Forgets: -1},
	} {
		if _, err := New(s); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
}

// Random loads and steps: a state is only changed by its own step, and goes to JSON and back. The hash shows that the results
// have the same bits on every processor.
func TestTheSameBitsEverywhere(t *testing.T) {
	const want = "5139093fca90cc81"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(6, 6))
	spec := supply
	spec.Times = Always
	l := limit(t, spec)
	s, changed := l.Rest(0.6), 0
	for range 20000 {
		load, seconds := 0.7+float64(random.Float64()*0.6), 0.01+float64(random.Float64()*3)
		saved, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		next := l.Step(s, load, seconds)
		var back State
		if err := json.Unmarshal(saved, &back); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(l.Step(back, load, seconds), next) {
			t.Fatal("a state that was given has changed, or JSON has changed it")
		}
		if next.Off != s.Off {
			changed++
		}
		s = next
		bits.Add(s.Since, s.Loads.Mean(0, 10))
	}
	if changed < 1000 {
		t.Errorf("it went off or on only %d times", changed)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
