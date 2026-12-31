// SPDX-License-Identifier: Apache-2.0

package loop

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/internal/num/numtest"
	"github.com/sineferro/updraft/internal/published"
)

const litre = 1.0 / 60000 // l/min in m3/s

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

// trays is a rack of 18 trays of 8.6 l/min on one manifold, with two pumps side by side and 150 l of coolant. All is invented.
func trays() Spec {
	return Spec{
		Stores: 4e6, Volume: 0.15, Exponent: 1.7, Pump: Pump{Head: 200e3, Falls: 100e3, At: 155 * litre}, Pumps: 2,
		Unit: Path{155 * litre, 20e3}, Common: Path{155 * litre, 15e3}, Manifolds: []Path{{155 * litre, 15e3}},
		Branches: make([]int, 18),
		Exchanger: exchanger.Exchanger{UA: 25e3, HotFlow: 155 * litre, ColdFlow: 200 * litre, HotPower: 0.7, ColdPower: 0.7,
			ColdPart: 0.5},
	}
}

func model(t *testing.T, spec Spec) *Model {
	t.Helper()
	m, err := New(spec)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func each(n int, value float64) []float64 {
	all := make([]float64, n)
	for i := range all {
		all[i] = value
	}
	return all
}

// running has 70 kPa across each of n trays at 155/18 l/min, whose drop at 1 kPa would be 70^(-1/1.7) of that flow.
func running(n int) Input {
	return Input{Running: 2, Hold: Pressure, Held: 100e3, Passes: each(n, 155.0/18*litre*math.Pow(70, -1/1.7)), Heat: each(n,
		5400),
		Facility: exchanger.Fluid{Temperature: 30, Flow: 200 * litre}, Set: 40, DewPoint: 13}
}

func TestFlowByHand(t *testing.T) {
	m := model(t, trays())
	in := running(18)
	_, out := m.Step(m.Start(40), in, 1)
	near(t, "the flow at 100 kPa", out.Flow, 155*litre, 1e-9)
	near(t, "a tray's", out.Branches[3], 155.0/18*litre, 1e-10)
	near(t, "the push of the pumps", out.Push, 120e3, 0.1)
	near(t, "what is left beyond the unit", out.Beyond, 100e3, 0.1)
	// Side by side each gives half of the flow, so loses a quarter of 100 kPa: 200 s^2 - 25 = 120.
	near(t, "the speed", out.Speed, math.Sqrt(145.0/200), 1e-6)
	near(t, "the longest step", out.Longest, 0.15/8/(155*litre), 1e-9)

	in.Running = 1 // one alone falls by 100 kPa at that flow. 200 - 100 x^2 = 120 x^1.7 has x = 0.9494
	_, out = m.Step(m.Start(40), in, 1)
	near(t, "the flow with one pump at full speed", out.Flow/(155*litre), 0.9494, 1e-4)
	near(t, "its speed", out.Speed, 1, 0)

	in = running(18)
	in.Hold, in.Held = Flow, 100*litre
	_, out = m.Step(m.Start(40), in, 1)
	near(t, "a flow that is held", out.Flow, 100*litre, 1e-12)
	in.Hold, in.Held = Speed, 0.5 // 50 - 25 x^2 = 120 x^1.7 has x = 0.5438
	_, out = m.Step(m.Start(40), in, 1)
	near(t, "the flow at half speed", out.Flow/(155*litre), 0.5438, 1e-4)
}

func TestPumpsInSeries(t *testing.T) {
	spec := trays()
	spec.InSeries = true
	in := running(18)
	in.Hold, in.Held = Speed, 1 // 400 - 200 x^2 = 120 x^1.7 has x = 1.1254
	_, out := model(t, spec).Step(State{40, 40}, in, 1)
	near(t, "the flow of two", out.Flow/(155*litre), 1.1254, 1e-4)
}

// Of 100 kPa the trays have 70. One of 18 that is out, with the pressure held, leaves the others a bit more; a clogged one gets
// less, and a shut one nothing.
func TestTraysShareByWhatTheyLetThrough(t *testing.T) {
	m := model(t, trays())
	flows := func(change func(*Input)) Output {
		in := running(18)
		change(&in)
		_, out := m.Step(m.Start(40), in, 1)
		sum := 0.0
		for _, q := range out.Branches {
			sum += q
		}
		near(t, "the sum of the trays", sum, out.Flow, 1e-12)
		return out
	}
	all := flows(func(*Input) {}).Branches[1]
	out := flows(func(in *Input) { in.Passes[0] = 0 })
	near(t, "a pulled tray", out.Branches[0], 0, 0)
	near(t, "another then", out.Branches[1]/all, math.Pow(0.3*math.Pow(17.0/18, 1.7)+0.7, -1/1.7), 1e-6)
	out = flows(func(in *Input) { in.Passes[0] /= 2 })
	near(t, "a clogged tray by the others", out.Branches[0]/out.Branches[1], 0.5, 1e-9)
	out = flows(func(in *Input) { in.Passes[0], in.Hold, in.Held = 0, Flow, 155*litre })
	near(t, "another with the flow held", out.Branches[1]/all, 18.0/17, 1e-6)
}

func TestNoFlow(t *testing.T) {
	m := model(t, trays())
	for name, change := range map[string]func(*Input){
		"all trays shut": func(in *Input) { in.Passes = each(18, 0) }, "no pump runs": func(in *Input) { in.Running = 0 },
		"no speed":    func(in *Input) { in.Hold, in.Held = Speed, 0 },
		"no pressure": func(in *Input) { in.Held = 0 },
	} {
		in := running(18)
		change(&in)
		next, out := m.Step(State{40, 50}, in, 10)
		if out.Flow != 0 || out.Branches[0] != 0 || out.Heat != 0 || !math.IsInf(out.Longest, 1) {
			t.Errorf("%s: %+v", name, out)
		}
		near(t, name+": the supply", next.Supply, 40, 0)
		near(t, name+": what still gets heat", next.Return, 50+10*18*5400/(0.075*4e6), 1e-9)
		if _, _, rests := m.Rest(State{40, 50}, in); rests {
			t.Errorf("%s: it comes to rest", name)
		}
	}
}

func TestAtRest(t *testing.T) {
	m := model(t, trays())
	in := running(18)
	s, out, rests := m.Rest(m.Start(20), in)
	if !rests {
		t.Fatal("it does not come to rest")
	}
	near(t, "the supply", s.Supply, 40, 1e-6)
	near(t, "the heat to the facility", out.Heat, 18*5400, 0.1)
	near(t, "the rise", s.Return-s.Supply, 18*5400/(155*litre*4e6), 1e-5)

	in.DewPoint = 45
	s, out, _ = m.Rest(s, in)
	near(t, "a supply that is held above the dew point", s.Supply, 47, 1e-6)
	if out.Wet {
		t.Error("it is wet above the dew point")
	}
	if _, out = m.Step(State{40, 50}, in, 1); !out.Wet {
		t.Error("40 C is not wet with a dew point of 45 C")
	}

	in = running(18)
	in.Facility.Temperature = 60 // the exchanger is at its end, and passes g for each degree
	s, out, _ = m.Rest(s, in)
	g := m.spec.Exchanger.Passes(exchanger.Of(155*litre, 4e6), exchanger.Of(200*litre, exchanger.Water))
	near(t, "the return above the facility", s.Return-60, 18*5400/g, 1e-4)
	in.Facility.Flow = 0
	if _, _, rests = m.Rest(s, in); rests {
		t.Error("it comes to rest without water of the facility")
	}
}

// From any state and with any input, over steps of a hundredth of a second to a day.
func TestHeatIsKept(t *testing.T) {
	const want = "0bdc6dc534a1372e"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(2, 1))
	upTo := func(most float64) float64 { return float64(random.Float64() * most) }
	for range 20000 {
		spec := trays()
		spec.InSeries, spec.Pumps = random.IntN(2) == 0, 1+random.IntN(3)
		spec.Exponent, spec.Volume, spec.Pump.Falls = 1+random.Float64(), 0.001+upTo(1), upTo(200e3)
		spec.Manifolds = []Path{{}, {100 * litre, 1 + upTo(50e3)}}
		if random.IntN(3) == 0 {
			spec.Unit, spec.Common = Path{}, Path{}
		}
		n := 1 + random.IntN(8)
		spec.Branches = make([]int, n)
		in := Input{Running: random.IntN(4), Hold: Hold(random.IntN(3)), Passes: make([]float64, n), Heat: make([]float64, n),
			Facility: exchanger.Fluid{Temperature: upTo(50), Flow: float64(random.IntN(3)) * litre * 100}, Set: 10 + upTo(40),
			DewPoint: upTo(20)}
		in.Held = []float64{upTo(1), upTo(300e3), upTo(300 * litre)}[in.Hold]
		given := 0.0
		for i := range n {
			spec.Branches[i] = random.IntN(3) - 1
			in.Passes[i] = upTo(litre) * float64(random.IntN(3))
			in.Heat[i] = upTo(8000) - 1000*float64(random.IntN(2)) // a door in cold air may take heat out
			given += in.Heat[i]
		}
		m := model(t, spec)
		s := State{10 + upTo(50), 10 + upTo(50)}
		h := []float64{0.01, 0.1, 1, 7, 60, 3600, 86400}[random.IntN(7)]
		next, out := m.Step(s, in, h)
		half := spec.Volume / 2 * spec.Stores
		stored := half*(next.Supply-s.Supply) + half*(next.Return-s.Return)
		moved := h*(math.Abs(given)+out.Heat+1) + half*(math.Abs(next.Supply-s.Supply)+math.Abs(next.Return-s.Return))
		rounding := half * 1e-13 // a temperature has 16 digits, which counts in a short step
		if off := math.Abs(stored - h*(given-out.Heat)); off > 1e-9*moved+rounding {
			t.Fatalf("a step of %v s is off by %v J of %v that it moved: %+v, %+v", h, off, moved, in, out)
		}
		coldest := min(s.Supply, s.Return, max(in.Facility.Temperature, 0), in.Set)
		if given >= 0 && next.Supply < coldest-1e-9 {
			t.Fatalf("the supply fell to %v, below all that could cool it: %+v from %+v", next.Supply, in, s)
		}
		if out.Speed > 1 || out.Speed < 0 || out.Heat < 0 {
			t.Fatalf("%+v", out)
		}
		bits.Add(next.Supply, next.Return, out.Flow, out.Speed, out.Heat)
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}

// An hour in which a pump and then the facility are lost, by steps of 1 s and of 0.1 s.
func TestShorterStepsAgree(t *testing.T) {
	m := model(t, trays())
	run := func(h float64) (at [3]State) {
		in := running(18)
		s, _, _ := m.Rest(m.Start(40), in)
		steps := int(math.Round(200 / h))
		in.Running = 1
		for range steps {
			s, _ = m.Step(s, in, h)
		}
		at[0], in.Facility.Flow = s, 0
		for i := range steps {
			s, _ = m.Step(s, in, h)
			if i+1 == steps/20 {
				at[1] = s
			}
		}
		at[2] = s
		return at
	}
	coarse, fine := run(1), run(0.1)
	for i := range coarse {
		near(t, "the supply by steps of 1 s", coarse[i].Supply, fine[i].Supply, 0.1)
		near(t, "the return by steps of 1 s", coarse[i].Return, fine[i].Return, 0.1)
	}
}

// A device that is stepped apart gets the supply of the step before. At the longest step that is told it still does not swing.
func TestADeviceSteppedApart(t *testing.T) {
	m := model(t, trays())
	in := running(18)
	s, out, _ := m.Rest(m.Start(40), in)
	const stores, passes = 1500.0, 400.0 // of a tray
	h, body := out.Longest, s.Supply+5400/passes
	in.Heat = each(18, 5400)
	in.Set = 30
	last := s.Supply
	for range 200 {
		tau := stores / passes
		rest := s.Supply + 5400/passes
		mean := rest + (body-rest)*(1-math.Exp(-h/tau))*tau/h
		body = rest + (body-rest)*math.Exp(-h/tau)
		in.Heat = each(18, passes*(mean-s.Supply))
		s, _ = m.Step(s, in, h)
		if s.Supply > last+1e-9 {
			t.Fatalf("the supply rose from %v to %v on its way down", last, s.Supply)
		}
		last = s.Supply
	}
	// The exchanger is at its end: with 25 kW/K between 10333 and 13900 W/K it passes 0.770 of the first, so the return is 12.2 K
	// above the facility, and the supply 9.4 K below that.
	near(t, "the supply in the end", s.Supply, 32.8, 0.05)
}

func TestStateGoesThroughJSON(t *testing.T) {
	s := State{1.0 / 3, 2.0 / 3}
	text, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var back State
	if err := json.Unmarshal(text, &back); err != nil || back != s {
		t.Errorf("%s came back as %+v, %v", text, back, err)
	}
}

func TestNothingGivenIsChanged(t *testing.T) {
	m := model(t, trays())
	in, same := running(18), running(18)
	m.Step(m.Start(40), in, 1)
	if !reflect.DeepEqual(in, same) {
		t.Error("the input was changed")
	}
}

func TestRefused(t *testing.T) {
	for name, wrong := range map[string]func(*Spec){
		"no coolant":               func(s *Spec) { s.Volume = 0 },
		"a coolant without heat":   func(s *Spec) { s.Stores = math.NaN() },
		"an exponent below 1":      func(s *Spec) { s.Exponent = 0.9 },
		"an exponent above 2":      func(s *Spec) { s.Exponent = 2.1 },
		"no pump":                  func(s *Spec) { s.Pumps = 0 },
		"no head":                  func(s *Spec) { s.Pump.Head = 0 },
		"a pump that turns round":  func(s *Spec) { s.Pump.Falls = 300e3 },
		"no exchanger":             func(s *Spec) { s.Exchanger = exchanger.Exchanger{} },
		"no branch":                func(s *Spec) { s.Branches = nil },
		"half a path":              func(s *Spec) { s.Common.Drop = 0 },
		"half a manifold":          func(s *Spec) { s.Manifolds[0].Flow = 0 },
		"a branch on no manifold":  func(s *Spec) { s.Branches[2] = 1 },
		"a branch below any place": func(s *Spec) { s.Branches[2] = -2 },
	} {
		spec := trays()
		wrong(&spec)
		if _, err := New(spec); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// docs/math/loop.md has the sources by their numbers.
func TestAgainstWhatOthersPublished(t *testing.T) {
	const psi, a = 6894.76, 1.7
	const rack = "[1], figures 3 and 5, a rack of six loops, measured"
	var checks []published.Check
	// The two ends of the drop with the flow held give what is common and what a loop is, for an exponent of 1.7.
	loops := (26.3 - 11.0) / (math.Pow(3, -a) - math.Pow(6, -a)) // psi at 45 l/min through one
	common := 11.0 - loops*math.Pow(6, -a)
	speeds := map[int]float64{6: 64, 5: 68, 4: 74.5, 3: 86}
	// head s^2 - falls = drop at both ends.
	head := (26.3 - 11.0) / (0.86*0.86 - 0.64*0.64)
	falls := head*0.64*0.64 - 11.0
	spec := trays()
	spec.Pump, spec.Pumps = Pump{head * psi, falls * psi, 45 * litre}, 1
	spec.Unit, spec.Common, spec.Manifolds, spec.Branches = Path{}, Path{45 * litre, common * psi}, nil, []int{-1, -1, -1, -1,
		-1, -1}
	m := model(t, spec)
	open := func(n int) []float64 {
		passes := each(6, 0)
		for i := range n {
			passes[i] = 45 * litre * math.Pow(loops*psi/1000, -1/a)
		}
		return passes
	}
	for _, c := range []struct {
		n    int
		drop float64
	}{{6, 11}, {5, 13.6}, {4, 18}, {3, 26.3}} {
		_, out := m.Step(m.Start(30), Input{Running: 1, Hold: Flow, Held: 45 * litre, Passes: open(c.n), Heat: each(6, 0)}, 1)
		kind := published.Test
		if c.n == 6 || c.n == 3 {
			kind = published.Fit
		}
		what := string(rune('0'+c.n)) + " loops open, 45 l/min held: "
		checks = append(checks,
			published.Check{What: what + "drop, psi", Source: rack, Kind: kind, Published: c.drop, Computed: out.Push / psi,
				Within: 0.6},
			published.Check{What: what + "speed of the pump, %", Source: rack, Kind: kind, Published: speeds[c.n],
				Computed: 100 * out.Speed, Within: 1})
	}

	// The same rack with a pressure held. The paper has three readings of a loop's flow, by three ways, and they disagree.
	spec.Common = Path{45 * litre, 0.3 * 60e3} // the common part of the drop that is taken where nothing is known
	spec.Pump = Pump{200e3, 0, 45 * litre}
	m = model(t, spec)
	held := func(n int) float64 {
		passes := each(6, 0)
		for i := range n {
			passes[i] = 7.5 * litre * math.Pow(42, -1/a)
		}
		_, out := m.Step(m.Start(30), Input{Running: 1, Hold: Pressure, Held: 60e3, Passes: passes, Heat: each(6, 0)}, 1)
		return out.Branches[0]
	}
	for _, c := range []struct {
		n            int
		meter, drops float64
	}{{5, 1.07, 1.06}, {4, 1.17, 1.09}, {3, 1.29, 1.10}} {
		what := string(rune('0'+c.n)) + " loops open, 60 kPa held: a loop's flow by that with six, "
		checks = append(checks,
			published.Check{What: what + "by the unit's meter", Source: rack, Kind: published.Test, Published: c.meter,
				Computed: held(c.n) / held(6), Within: 0.06, Misses: c.n < 5},
			published.Check{What: what + "by its drop", Source: rack, Kind: published.Test, Published: c.drops,
				Computed: held(c.n) / held(6), Within: 0.06})
	}
	checks = append(checks, published.Check{What: "3 loops open, 60 kPa held: by the meters of the loops", Source: rack,
		Kind: published.Test, Published: 1.14, Computed: held(3) / held(6), Within: 0.06})

	spec = trays()
	spec.InSeries, spec.Pump.Falls, spec.Unit, spec.Common = true, 0, Path{}, Path{}
	m = model(t, spec)
	in := running(18)
	in.Hold, in.Held = Speed, 1
	_, two := m.Step(m.Start(30), in, 1)
	in.Running = 1
	_, one := m.Step(m.Start(30), in, 1)
	checks = append(checks, published.Check{What: "one of two pumps in series is lost: the flow that is left",
		Source: "[5], measured",
		Kind:   published.Test, Published: 0.68, Computed: one.Flow / two.Flow, Within: 0.04})

	// 100 l of water, 10 kW and no cooling.
	spec = trays()
	spec.Stores, spec.Volume, spec.Branches = exchanger.Water, 0.1, []int{-1}
	m = model(t, spec)
	in = Input{Running: 2, Hold: Flow, Held: 100 * litre, Passes: []float64{100 * litre}, Heat: []float64{10e3}, Set: 20}
	s, seconds := m.Start(20), 0.0
	for ; s.Supply < 35; seconds++ {
		s, _ = m.Step(s, in, 1)
	}
	checks = append(checks, published.Check{What: "facility lost, 100 l and 10 kW: time to warm by 15 K, s",
		Source: "example of [7], app. H, by hand",
		Kind:   published.Program, Published: 628, Computed: seconds, Within: 20})

	// In a long and thin manifold of 30 servers the top one had 28 to 33 % more than the bottom one.
	spec = trays()
	_, out := model(t, spec).Step(State{30, 30}, running(18), 1)
	checks = append(checks, published.Check{What: "flow of the highest tray by that of the lowest",
		Source: "[3], simulated, 30 servers",
		Kind:   published.Test, Published: 1.305, Computed: out.Branches[17] / out.Branches[0], Within: 0.1, Misses: true})

	// Tables of the vapour pressure.
	for _, c := range []struct{ temperature, humidity, want float64 }{{24, 50, 12.9}, {27, 60, 18.6}} {
		checks = append(checks, published.Check{What: "dew point, C", Source: "equation of [8], by another program",
			Kind: published.Program, Published: c.want,
			Computed: DewPoint(c.temperature, c.humidity), Within: 0.05})
	}
	published.Compare(t, checks)
}

func BenchmarkStep(b *testing.B) {
	spec := trays()
	spec.Manifolds = make([]Path, 16)
	spec.Branches = make([]int, 432)
	for i := range spec.Branches {
		spec.Branches[i] = i / 27
	}
	m, err := New(spec)
	if err != nil {
		b.Fatal(err)
	}
	s, in := m.Start(40), running(432)
	in.Hold, in.Held = Speed, 1
	for b.Loop() {
		s, _ = m.Step(s, in, 1)
	}
}

// Chillers hold what is set as long as they can, take all that they can beyond that, and never warm the coolant.
func TestChillers(t *testing.T) {
	spec := Spec{Stores: 4e6, Volume: 0.1, Exponent: 1.7, Pump: Pump{Head: 1e5, Falls: 5e4, At: 1e-3}, Pumps: 1,
		Common: Path{Flow: 1e-3, Drop: 1e4}, Branches: []int{Direct}, Chills: true}
	m := model(t, spec)
	in := Input{Running: 1, Hold: Flow, Held: 1e-3, Passes: []float64{1e-3}, Heat: []float64{20e3}, Set: 10, Chill: 50e3,
		DewPoint: -100}
	s, out, rests := m.Rest(m.Start(30), in)
	if !rests {
		t.Fatal("it comes to no rest")
	}
	near(t, "the supply", s.Supply, 10, 1e-6)
	near(t, "the return", s.Return, 15, 1e-4) // 20 kW in 1 l/s that stores 4 MJ
	near(t, "what they take", out.Heat, 20e3, 1)

	for _, c := range []struct{ from, chill, set, takes float64 }{
		{30, 50e3, 10, 50e3}, {30, 0, 10, 0}, {8, 50e3, 10, 0}, {30, 1e9, 10, math.Inf(1)}} {
		in.Heat[0], in.Chill, in.Set = 0, c.chill, c.set
		before := m.Start(c.from)
		next, out := m.Step(before, in, 1)
		stored := 0.05 * 4e6 * (before.Supply + before.Return - next.Supply - next.Return)
		near(t, "what leaves the coolant", stored, out.Heat, 1e-6*max(1, out.Heat))
		if math.IsInf(c.takes, 1) {
			if !(out.Heat > 50e3 && out.Heat < 1e9 && next.Supply > 10) {
				t.Errorf("without a bound they take %v W, to %v C", out.Heat, next.Supply)
			}
			continue
		}
		near(t, "what they take", out.Heat, c.takes, 1e-3)
	}
	in.Heat[0], in.Chill, in.Set = 0, 50e3, 20 // which could cool it to 17.5
	next, out := m.Step(m.Start(30), in, 1)
	near(t, "what they take to hold the supply", out.Heat, 4e3*(next.Return-20), 1e-3)
	in.Heat[0], in.Chill = 20e3, 19e3
	if _, _, rests := m.Rest(m.Start(20), in); rests {
		t.Error("it rests with more heat than they take")
	}
	spec.Chills = false
	if _, err := New(spec); err == nil {
		t.Error("a loop with neither an exchanger nor chillers was taken")
	}
}
