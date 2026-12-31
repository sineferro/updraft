// SPDX-License-Identifier: Apache-2.0

package backup

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
	"github.com/sineferro/updraft/loss"
	"github.com/sineferro/updraft/overload"
)

// shelf is a UPS of round numbers: a minute and a half at its rating of 10 kW, 2^1.25 = 2.3784 times that at half of it, and a
// battery that takes 1000 s at 1 kW, but for the last fifth, which goes ever slower.
func shelf() Spec {
	return Spec{Rated: 10000, Loss: loss.Curve{Fixed: 0.01, Linear: 0.02}, Battery: Battery{Full: 90, Exponent: 1.25},
		Charger: Charger{Watts: 1000, Seconds: 1000, Knee: 0.2}}
}

func ups(t testing.TB, s Spec) *UPS {
	t.Helper()
	u, err := New(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func limit(t testing.TB, load, seconds float64) *overload.Limit {
	t.Helper()
	l, err := overload.New(overload.Spec{Rules: []overload.Rule{{Load: load, Seconds: seconds}}})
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

// 20 ms at the rating are 40 at half of it, and 13.33 at one and a half.
func TestHoldUp(t *testing.T) {
	near(t, "the time at half the load", HoldUp(0.020, 0.5), 0.040, 1e-15)
	near(t, "the time above the rating", HoldUp(0.020, 1.5), 0.01333, 1e-5)
	near(t, "the time without a load", HoldUp(0.020, 0), math.Inf(1), 0)
}

// By hand: 45 s at the rating use half of the battery, and the other half lasts 45 x 2.37841 = 107.029 s at half the load.
func TestTheBatteryLastsByItsLoad(t *testing.T) {
	u := ups(t, shelf())
	for _, h := range []float64{0.1, 1, 5, 45} {
		s := u.Rest(State{}, true, 10000)
		near(t, "the time at the rating", u.ChangesIn(s, false, 10000), 90, 1e-9)
		for range int(math.Round(45 / h)) {
			live, drawn := u.Live(s, false), 0.0
			if s, drawn = u.Step(s, false, 10000, h); !live || !s.OnBattery || drawn != 0 {
				t.Fatalf("on its battery it draws %v and has %+v", drawn, s)
			}
		}
		near(t, "what is used", s.Used, 0.5, 1e-9)
		near(t, "the time at half the load", u.ChangesIn(s, false, 5000), 107.0286, 1e-3)
		near(t, "the time without a load", u.ChangesIn(s, false, 0), math.Inf(1), 0)

		s, _ = u.Step(s, false, 5000, u.ChangesIn(s, false, 5000))
		if u.Live(s, false) || s.Used != 1 {
			t.Errorf("at the instant at which the battery is empty the state is %+v", s)
		}
		if _, drawn := u.Step(s, false, 5000, 1); drawn != 0 {
			t.Errorf("in the dark it draws %v", drawn)
		}
		if !u.Live(s, true) {
			t.Error("the mains are back, and it stays dark")
		}
	}
}

// By hand, from half: 300 s at 1 kW, and from the fifth on less by e every 200 s. In all that is 1 kW x 1000 s x 0.5. On top the
// load of 5 kW takes itself and 10 kW x (0.01 + 0.02 x 0.5) = 200 W.
func TestChargingIsALoad(t *testing.T) {
	u := ups(t, shelf())
	for _, h := range []float64{0.5, 5, 100} {
		s := u.Rest(State{}, true, 5000)
		s, _ = u.Step(s, false, 10000, 45)
		energy, drawn := 0.0, 0.0
		for at := 0.0; at < 4000; at += h {
			s, drawn = u.Step(s, true, 5000, h)
			charges := drawn - 5200
			energy += charges * h
			switch {
			case at+h <= 300:
				near(t, "what charging draws", charges, 1000, 1e-6)
			case at == 500:
				near(t, "what charging draws later", charges, 1000*math.Exp(-1)*200/h*(1-math.Exp(-h/200)), 1e-6)
			}
			if !u.Live(s, true) || s.OnBattery {
				t.Fatalf("on the mains it has %+v", s)
			}
		}
		near(t, "the energy", energy, 500e3, 1)
		near(t, "what charging draws in the end", drawn, 5200, 0.1)
	}
}

// Of a battery that was used for a moment only, charging begins at full power all the same, and is over so much sooner: 9 s use a
// tenth, which goes down by e every 100 s.
func TestAShortOutageIsChargedAtFullPowerToo(t *testing.T) {
	u := ups(t, shelf())
	s, _ := u.Step(u.Rest(State{}, true, 10000), false, 10000, 9)
	_, drawn := u.Step(s, true, 0, 0.001)
	near(t, "what charging draws at once", drawn, 1000+100, 0.01)
	s, _ = u.Step(s, true, 0, 100)
	near(t, "what is missing after 100 s", s.Used, 0.1*math.Exp(-1), 1e-12)
	s, _ = u.Step(u.Rest(State{}, true, 0), false, 0, 9) // an outage without a load
	_, drawn = u.Step(s, true, 0, 1)
	near(t, "what a full one draws", drawn, 100, 0)
}

// At 1.33 from 0.67 the mean over 10 s passes 1.25 after 10 x 0.58 / 0.66 = 8.788 s, and over 60 s after 52.73 s.
func TestItsLimitsGoByWhereThePowerComesFrom(t *testing.T) {
	spec := shelf()
	spec.Online, spec.OnBattery = limit(t, 1.25, 60), limit(t, 1.25, 10)
	u := ups(t, spec)
	s := u.Rest(State{}, true, 6700)
	near(t, "the time on the mains", u.ChangesIn(s, true, 13300), 52.7273, 1e-3)
	near(t, "the time on the battery", u.ChangesIn(s, false, 13300), 8.7879, 1e-3)

	s, _ = u.Step(s, false, 13300, 9)
	if u.Live(s, false) || u.Live(s, true) || s.Used > 0.2 {
		t.Errorf("over its limit it has %+v", s)
	}
	_, drawn := u.Step(s, true, 13300, 1)
	near(t, "what it draws while it is off", drawn, 1000, 10)

	// Once the battery is empty nothing is given, so there is nothing to go off for.
	spec.Battery.Full = 1
	u = ups(t, spec)
	s, _ = u.Step(u.Rest(State{}, true, 6700), false, 6700, 10)
	near(t, "the time in the dark", u.ChangesIn(s, false, 13300), math.Inf(1), 0)
	if s, _ = u.Step(s, false, 13300, 100); s.Limit.Off {
		t.Error("in the dark it went over its limit")
	}

	u = ups(t, shelf())
	near(t, "the time without limits", u.ChangesIn(u.Rest(State{}, true, 1e5), true, 1e5), math.Inf(1), 0)
}

// For 8 ms it gives nothing as it goes to its battery, and again as it goes back. Its battery loses nothing in them, and how long
// it bridges is without them.
func TestATransferIsAGap(t *testing.T) {
	spec := shelf()
	spec.Transfer = 0.008
	u := ups(t, spec)
	s := u.Rest(State{}, true, 5000)
	near(t, "how long it bridges", u.Bridges(s, 10000), 90, 1e-9)
	for _, fed := range []bool{false, true} {
		if u.Live(s, fed) {
			t.Errorf("fed %v: it gives power as it turns", fed)
		}
		near(t, "the time until it does", u.ChangesIn(s, fed, 5000), 0.008, 0)
		used := s.Used
		s, _ = u.Step(s, fed, 5000, 0.005)
		if u.Live(s, fed) || s.OnBattery == fed {
			t.Errorf("fed %v: within its gap it has %+v", fed, s)
		}
		if left := u.Bridges(s, 10000); !(left > 80) {
			t.Errorf("fed %v: within its gap it bridges %v s", fed, left)
		}
		if !fed && s.Used != used {
			t.Error("in its gap the battery gives power")
		}
		s, _ = u.Step(s, fed, 5000, 0.003)
		if !u.Live(s, fed) || s.Gap != 0 {
			t.Errorf("fed %v: after its gap it has %+v", fed, s)
		}
		s, _ = u.Step(s, fed, 5000, 10)
	}
}

// After a long time it is full, or empty. What its limit took off stays off until somebody resets it.
func TestRestAndReset(t *testing.T) {
	spec := shelf()
	spec.OnBattery = limit(t, 1.1, 10)
	u := ups(t, spec)
	s, _ := u.Step(u.Rest(State{}, true, 0), false, 12000, 30)
	if !s.Limit.Off || u.Bridges(s, 5000) != 0 {
		t.Fatalf("over its limit it has %+v", s)
	}
	full, empty := u.Rest(s, true, 5000), u.Rest(s, false, 5000)
	if full.Used != 0 || full.OnBattery || empty.Used != 1 || !empty.OnBattery || !full.Limit.Off || !empty.Limit.Off {
		t.Errorf("after a long time with its feed it has %+v, and without %+v", full, empty)
	}
	if on := u.Reset(full); !u.Live(on, true) || u.Live(full, true) {
		t.Errorf("after a reset it has %+v", on)
	}
	if on := u.Reset(s); on.Used != s.Used || !u.Live(on, false) {
		t.Errorf("a reset changes its battery: %+v from %+v", on, s)
	}
}

func TestNewRefuses(t *testing.T) {
	for name, change := range map[string]func(*Spec){
		"no rating":                         func(s *Spec) { s.Rated = 0 },
		"a loss that gives power":           func(s *Spec) { s.Loss.Fixed = -1 },
		"a battery that lasts for ever":     func(s *Spec) { s.Battery.Full = math.Inf(1) },
		"more energy the faster it goes":    func(s *Spec) { s.Battery.Exponent = 0.9 },
		"a transfer that takes less than 0": func(s *Spec) { s.Transfer = -1 },
		"a charger that takes no time":      func(s *Spec) { s.Charger.Seconds = 0 },
		"a charger with no last part":       func(s *Spec) { s.Charger.Knee = 0 },
		"a charger that gives power":        func(s *Spec) { s.Charger.Watts = -1 },
		"a last part that is more than all": func(s *Spec) { s.Charger.Knee = 1.1 },
	} {
		s := shelf()
		change(&s)
		if _, err := New(s); err == nil {
			t.Errorf("%s: it is taken", name)
		}
	}
}

func TestFitRefuses(t *testing.T) {
	for name, points := range map[string][]Point{
		"nothing":                      nil,
		"one load":                     {{1, 60}, {1, 70}},
		"a load of 0":                  {{0, 60}, {1, 70}},
		"no time":                      {{0.5, 60}, {1, 0}},
		"less energy the slower it is": {{0.5, 60}, {1, 50}},
	} {
		if b, err := Fit(points); err == nil {
			t.Errorf("%s: it gives %+v", name, b)
		}
	}
}

// Random outages: a state is only changed by its own step, goes to JSON and back, and never uses more than there is. The hash
// shows that the results have the same bits on every processor.
func TestTheSameBitsEverywhere(t *testing.T) {
	const want = "5674718646389016"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(8, 8))
	upTo := func(most float64) float64 { return float64(random.Float64() * most) }
	spec := shelf()
	spec.OnBattery = limit(t, 1.1, 10)
	u := ups(t, spec)
	s, fed, dark := u.Rest(State{}, true, 5000), true, 0
	for range 20000 {
		if random.IntN(30) == 0 {
			fed = !fed
		}
		s = u.Reset(s)
		given, seconds := upTo(12000), 0.1+upTo(10)
		saved, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		live := u.Live(s, fed)
		next, drawn := u.Step(s, fed, given, seconds)
		var back State
		if err := json.Unmarshal(saved, &back); err != nil {
			t.Fatal(err)
		}
		if again, _ := u.Step(back, fed, given, seconds); !reflect.DeepEqual(again, next) {
			t.Fatal("a state that was given has changed, or JSON has changed it")
		}
		if !(next.Used >= 0 && next.Used <= 1) || !(drawn >= 0 && drawn < 14000) {
			t.Fatalf("it draws %v and has %+v", drawn, next)
		}
		if !live {
			dark++
		}
		s = next
		bits.Add(s.Used, s.Knee, drawn)
	}
	if dark < 100 {
		t.Errorf("it was dark in only %d steps", dark)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
