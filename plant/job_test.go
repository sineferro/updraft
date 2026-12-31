// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"testing"

	"github.com/sineferro/updraft/breaker"
	"github.com/sineferro/updraft/edge"
)

// swinging is a device without losses on one feed, with a job between 1600 and 400 W.
func swinging(period, length float64) Plant {
	return Plant{
		Step: &length,
		Kinds: Kinds{Breakers: map[string]BreakerKind{"quick": {Points: curve, TestedFrom: &[2]float64{0, 0}}},
			Devices: map[string]DeviceKind{"one": plain(1), "out": {Outside: true}}},
		Feeds:   map[string]Feed{"a": {Breaker: "quick", Rating: 1000}},
		Devices: map[string]Device{"d": {Kind: "one", Feeds: []string{"a"}, Loads: watts(100)}},
		Jobs:    map[string]Job{"j": {Of: []string{"d"}, High: 1600, Low: 400, Period: period}},
	}
}

// By hand: the mean is 1000 W, the whole rating, which no breaker opens at. The mean square is (1.6^2 + 0.4^2) / 2 = 1.36, as of
// a steady 1.166. If the high and the low are played it opens on top of a wave, so sooner, by more the longer the waves are.
func TestAJobThatSwingsOpensWhatItsMeanDoesNot(t *testing.T) {
	b, err := breaker.New(breaker.Curve{Points: points(curve)}, breaker.Early)
	if err != nil {
		t.Fatal(err)
	}
	want := b.TripsIn(breaker.State{}, 1.36)
	if !(want > 100 && want < 1000) {
		t.Fatalf("by the mean square it opens after %v s", want)
	}
	for _, c := range []struct{ period, step, within float64 }{{1, 1, 1e-6}, {0.2, 1, 1e-6}, {1, 0.25, 2}, {4, 1, 10},
		{5, 1, 12}} {
		p := swinging(c.period, c.step)
		m := model(t, p)
		_, out := step(t, m, m.Start(22), 2000)
		near(t, "the instant", when(out.Events, BreakerOpened, "a"), want, c.within)
		if at := when(out.Events, BreakerOpened, "a"); c.period > c.step && !(at < want) {
			t.Errorf("%+v: it opens after %v s, and no sooner", c, at)
		}
		m = model(t, p)
		s := act(t, m, m.Start(22), Act{Do: JobStop, Of: "j"}, Act{Do: Load, Of: "d", To: new(1000.)})
		if _, out = step(t, m, s, 2000); len(out.Events) != 0 || out.Feeds[0].Drawn != 1000 {
			t.Errorf("%+v: a steady load of the mean: %v, %v W", c, out.Events, out.Feeds[0].Drawn)
		}
	}

	m := model(t, swinging(1, 1))
	s, out := step(t, m, m.Start(22), 1)
	near(t, "the draw", out.Feeds[0].Drawn, 1000, 1e-9)
	if st := statusOf(t, m, s, out).Feeds["a"].Breaker; st.Warms == nil || math.Abs(*st.Warms-math.Sqrt(1.36)) > 1e-12 ||
		st.OpensEarly == nil {
		t.Errorf("%+v", st)
	}
	// Its load of 1 is covered by the curve. What warms it is judged, and that is beyond the first point here.
	between := swinging(1, 1)
	between.Jobs["j"] = Job{Of: []string{"d"}, High: 1300, Low: 700, Period: 1}
	mid := model(t, between)
	s, out = step(t, mid, mid.Start(22), 1)
	if st := statusOf(t, mid, s, out).Feeds["a"].Breaker; !st.OutsidePoints || st.Load != 1 {
		t.Errorf("a load that warms as 1.04 of the rating: %+v", st)
	}
	// At rest it warms the breaker by its mean square, but never by more than its rating.
	slow := swinging(1, 1)
	slow.Jobs["j"] = Job{Of: []string{"d"}, High: 800, Low: 200, Period: 1}
	s, _ = rest(t, model(t, slow))
	near(t, "the heat at rest", s.Feeds.Breakers[0].Heat[0], (0.64+0.04)/2, 1e-12)
}

// 1600 W for a quarter of the time and 400 for the rest are 700 W, and a mean square of (2.56 + 3 x 0.16) / 4 = 0.76.
func TestTheShareOfAJob(t *testing.T) {
	p := swinging(1, 1)
	change(p.Jobs, "j", func(j *Job) { j.Share = new(0.25) })
	_, out := step(t, model(t, p), model(t, p).Start(22), 1)
	near(t, "the mean", out.Feeds[0].Drawn, 700, 1e-9)
	near(t, "the mean square", out.Feeds[0].MeanSquare, 0.76, 1e-12)
	p = swinging(8, 1)
	change(p.Jobs, "j", func(j *Job) { j.Share = new(0.25) })
	m := model(t, p)
	s, got := m.Start(22), ""
	for range 9 {
		s, out = step(t, m, s, 1)
		got += map[float64]string{1600: "H", 400: "l"}[out.Feeds[0].Drawn]
	}
	if got != "HHllllllH" {
		t.Errorf("it goes %s", got)
	}
}

// The devices of one job go up together, so their amplitudes add. Two jobs know nothing of each other, so it is their variances.
func TestJobsOnOneFeed(t *testing.T) {
	p := swinging(1, 1)
	p.Devices["d{1..2}"] = p.Devices["d"]
	delete(p.Devices, "d")
	p.Jobs = map[string]Job{"j": {Of: []string{"d{1..2}"}, High: 500, Low: 100, Period: 1}}
	_, out := step(t, model(t, p), model(t, p).Start(22), 1)
	near(t, "one job on two devices", out.Feeds[0].MeanSquare, 0.6*0.6+0.4*0.4, 1e-12)
	p.Jobs = map[string]Job{"j{1..2}": {Of: []string{"d{}"}, High: 500, Low: 100, Period: 1}}
	_, out = step(t, model(t, p), model(t, p).Start(22), 1)
	near(t, "two jobs", out.Feeds[0].MeanSquare, 0.6*0.6+2*0.2*0.2, 1e-12)
}

// A cap of 1000 W takes the tops alone: of 1600 and 400 W are left 1000 and 400, so 700 in the mean, and a mean square of 0.58.
func TestACapTakesTheTops(t *testing.T) {
	for _, period := range []float64{1, 2} {
		p := swinging(period, 1)
		m := model(t, p)
		s := act(t, m, m.Start(22), Act{Do: Cap, Of: "d", To: new(1000.)})
		drawn, square := 0.0, 0.0
		for range 2 {
			var out Output
			s, out = step(t, m, s, 1)
			drawn, square = drawn+out.Feeds[0].Drawn/2, square+out.Feeds[0].MeanSquare/2
		}
		near(t, "the mean", drawn, 700, 1e-9)
		near(t, "the mean square", square, 0.58, 1e-12)
		if s, out, err := m.Rest(s, nil); err != nil || math.Abs(out.Feeds[0].Drawn-700) > 1e-9 || s.Devices[0].Caps == nil {
			t.Errorf("at rest it draws %v, %v", out.Feeds, err)
		}
	}
}

// What is told of a device outside is its mean. With a job of 1 and 0.5 it goes to 4/3 and 2/3 of that.
func TestAJobOutside(t *testing.T) {
	for _, period := range []float64{1, 2} {
		p := swinging(period, 1)
		p.Devices["d"] = Device{Kind: "out", Feeds: []string{"a"}}
		p.Jobs["j"] = Job{Of: []string{"d"}, High: 1, Low: 0.5, Period: period}
		m := model(t, p)
		s, square, mean := m.Start(22), 0.0, 0.0
		for range 2 {
			next, out, err := m.Step(s, Told{"d": edge.Out{Feeds: []float64{900}}}, 1)
			if err != nil {
				t.Fatal(err)
			}
			s, square, mean = next, square+out.Feeds[0].MeanSquare/2, mean+out.Feeds[0].Drawn/2
		}
		near(t, "the mean", mean, 900, 1e-9)
		near(t, "the mean square", square, (1.2*1.2+0.6*0.6)/2, 1e-12)
	}
}

// A job on some parts leaves the others their load, and a job that starts begins with its high.
func TestAJobOnAPart(t *testing.T) {
	p := swinging(4, 1)
	p.Kinds.Devices["one"] = DeviceKind{Parts: map[string]Part{"x": {Busy: 1}, "y": {Busy: 1}}}
	p.Devices["d"] = Device{Kind: "one", Feeds: []string{"a"}, Loads: map[string]float64{"x": 10, "y": 20}}
	p.Jobs["j"] = Job{Of: []string{"d/x"}, High: 300, Low: 200, Period: 4}
	m := model(t, p)
	s, out := step(t, m, m.Start(22), 3)
	near(t, "low", out.Feeds[0].Drawn, 220, 1e-9)
	s, out = step(t, m, act(t, m, s, Act{Do: JobStop, Of: "j"}), 1)
	near(t, "stopped", out.Feeds[0].Drawn, 30, 1e-9)
	if st := statusOf(t, m, s, out).Jobs["j"]; st.Runs {
		t.Errorf("%+v", st)
	}
	s, out = step(t, m, act(t, m, s, Act{Do: JobStart, Of: "j"}), 2)
	near(t, "started", out.Feeds[0].Drawn, 320, 1e-9)
	if st := statusOf(t, m, s, out).Jobs["j"]; !st.Runs || st.Load != 200 {
		t.Errorf("%+v", st)
	}
}

// Leaks hang on the temperature, so a rest is where the plant goes by itself with the job running.
func TestARestUnderAJob(t *testing.T) {
	p := swinging(1, 1)
	p.Kinds.Devices["one"] = DeviceKind{Parts: map[string]Part{
		"all": {Idle: 100, Busy: 900, Leaks: 5, LeaksFrom: 22, Stores: 100, ToAir: 20}}}
	p.Jobs["j"] = Job{Of: []string{"d"}, High: 1, Low: 0, Period: 1}
	change(p.Devices, "d", func(d *Device) { d.Loads = nil })
	m := model(t, p)
	s := act(t, m, m.Start(22), Act{Do: Cap, Of: "d", To: new(800.)})
	_, still := rest2(t, m, s)
	_, out := step(t, m, s, 600)
	near(t, "the draw", still.Feeds[0].Drawn, out.Feeds[0].Drawn, 0.1)
}

// What was told for a cord that has no power swings nothing.
func TestAJobOutsideWithoutACord(t *testing.T) {
	p := swinging(1, 1)
	p.Kinds.Devices["out"] = DeviceKind{Outside: true, Cords: 2}
	p.Feeds["b"], p.Feeds["c"] = Feed{On: "a"}, Feed{On: "a"}
	p.Devices["d"] = Device{Kind: "out", Feeds: []string{"b", "c"}}
	m := model(t, p)
	s := act(t, m, m.Start(22), Act{Do: FeedOff, Of: "b"})
	_, out, err := m.Step(s, Told{"d": edge.Out{Feeds: []float64{500, 500}}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the mean square", out.Feeds[m.byFeed["a"]].MeanSquare, 0.8*0.8/2+0.2*0.2/2, 1e-12)
}
