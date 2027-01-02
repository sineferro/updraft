// SPDX-License-Identifier: Apache-2.0

package exchanger

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
	"github.com/sineferro/updraft/internal/published"
)

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

const litre = 1.0 / 60000 // l/min in m3/s

// With 3000 W/K, 1000 W/K in the hot stream and 2000 in the cold one: N = 3, r = 0.5, exp(-1.5) = 0.22313, so
// (1 - 0.22313) / (1 - 0.11157) = 0.87442 of the hot stream. With both at 1000, 3/4.
func TestPassesByHand(t *testing.T) {
	e := Exchanger{UA: 3000, HotFlow: 1, ColdFlow: 1}
	near(t, "with twice the cold stream", e.Passes(Stream{1, 1000}, Stream{1, 2000}), 874.42, 0.01)
	near(t, "turned round", e.Passes(Stream{1, 2000}, Stream{1, 1000}), 874.42, 0.01)
	near(t, "with streams alike", e.Passes(Stream{1, 1000}, Stream{1, 1000}), 750, 1e-9)
	near(t, "with streams nearly alike", e.Passes(Stream{1, 1000}, Stream{1, 1000.01}), 750, 0.01)
	near(t, "with no cold stream", e.Passes(Stream{1, 1000}, Stream{}), 0, 0)
	near(t, "with no hot stream", e.Passes(Stream{}, Stream{1, 1000}), 0, 0)
	// A quarter of the hot flow at a power of 0.5 doubles a resistance of 0.75, and 16 times the cold one at 0.5 quarters 0.25.
	e = Exchanger{UA: 100, HotFlow: 4, ColdFlow: 1, HotPower: 0.5, ColdPower: 0.5, ColdPart: 0.25}
	near(t, "the conductance", e.Passes(Stream{1, 1e9}, Stream{16, 1e12}), 100/(1.5+0.0625), 1e-3)
}

func TestRateIsTheReverse(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		hot, cold := Stream{1, 100 + random.Float64()*1e4}, Stream{1, 100 + random.Float64()*1e4}
		if random.IntN(10) == 0 {
			cold = hot
		}
		watts := (0.01 + random.Float64()*0.97) * min(hot.Heat, cold.Heat) * 10
		ua, err := Rate(watts, 10, hot, cold)
		if err != nil {
			t.Fatal(err)
		}
		near(t, "the watts at 10 K", 10*Exchanger{UA: ua, HotFlow: 1, ColdFlow: 1}.Passes(hot, cold), watts, 1e-6*watts)
	}
	for _, watts := range []float64{0, -1, 10000, 20000} {
		if _, err := Rate(watts, 10, Stream{1, 1000}, Stream{1, 2000}); err == nil {
			t.Errorf("%v W of at most 10000 were taken", watts)
		}
	}
}

// In a row the two halves are the whole, and where there is hardly any air the metal is as cold as the water.
func TestHalves(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 3))
	for range 20000 {
		e := Exchanger{UA: math.Pow(10, 1+random.Float64()*4), HotFlow: 1, ColdFlow: 1e-3, HotPower: random.Float64(),
			ColdPower: random.Float64(), ColdPart: random.Float64() * 0.9}
		hot, cold := Of(math.Pow(10, random.Float64()*8-6), 1206), Of(math.Pow(10, random.Float64()*5-6), Water)
		toMetal, toCold := e.Halves(hot, cold)
		whole := e.Passes(hot, cold)
		if !(toMetal > 0 && toCold > 0) || math.IsInf(toCold, 1) {
			t.Fatalf("%+v has halves of %v and %v", e, toMetal, toCold)
		}
		both := toMetal * toCold / (toMetal + toCold)
		if hot.Flow < 1e-3 { // where the film of the cold side comes in
			if !(both > whole/2 && both <= whole*(1+1e-6)) {
				t.Errorf("with %v of the air both in a row are %v, and the whole %v", hot.Flow, both, whole)
			}
			continue
		}
		near(t, "both in a row", both, whole, 1e-6*whole)
	}
	e := Exchanger{UA: 1000, HotFlow: 1, ColdFlow: 1e-3, ColdPart: 0.2}
	if toMetal, toCold := e.Halves(Stream{}, Of(1e-3, Water)); toMetal != 0 || !(toCold > 0) {
		t.Errorf("with no air the halves are %v and %v", toMetal, toCold)
	}
	_, alone := e.Halves(Stream{}, Of(1e-3, Water))
	if _, toCold := e.Halves(Of(1e-9, 1206), Of(1e-3, Water)); math.Abs(toCold-alone) > 1e-6*alone {
		t.Errorf("with next to no air %v passes to the water, and with none %v", toCold, alone)
	}
	// All of the resistance on the hot side, and that side stands: the metal is at the cold stream.
	bare := Exchanger{UA: 1000, HotFlow: 1, ColdFlow: 1e-3}
	if toMetal, toCold := bare.Halves(Stream{}, Of(1e-3, Water)); toMetal != 0 || toCold != Of(1e-3, Water).Heat {
		t.Errorf("without a film on the cold side %v and %v pass", toMetal, toCold)
	}
	if toMetal, toCold := e.Halves(Of(1, 1206), Stream{}); !(toMetal > 0) || toCold != 0 {
		t.Errorf("with no water the halves are %v and %v", toMetal, toCold)
	}
}

// 1000 W/K in the stream, 400 to a far side at 10 C, held at 20 C: at 24 C it could go to 18.4, so the valve closes a bit; at 40
// it goes to 28.
func TestOut(t *testing.T) {
	c := Cooled{Heat: 1000, Set: 20, Full: Line{Part: 0.4, To: 10}}
	for _, one := range []struct{ from, want float64 }{{15, 15}, {20, 20}, {24, 20}, {40, 28}} {
		near(t, "what leaves", c.Out(one.from), one.want, 1e-12)
	}
	c.Full.To = 50
	near(t, "beside a warm far side", c.Out(40), 40, 0)
	c = Cooled{Heat: 1000, Warmer: 2, Set: 20, Full: Line{Part: 0.4, To: 10}}
	near(t, "after a fan", c.Out(38), 28, 1e-12)
}

// Metal at 8 C takes a quarter of the way to it from the stream with the valve shut, and with it open half of the way to 6 C.
// Held at 20 C: at 22 C the metal alone gives 18.5; at 28 it gives 23, and the valve opens as far as needed; at 40 it is open
// and gives 23.
func TestOutOfMetalThatIsCold(t *testing.T) {
	c := Cooled{Heat: 1000, Set: 20, Full: Line{Part: 0.5, To: 6}, Shut: Line{Part: 0.25, To: 8}}
	for _, one := range []struct{ from, want float64 }{{8, 8}, {22, 18.5}, {28, 20}, {40, 23}} {
		near(t, "what leaves", c.Out(one.from), one.want, 1e-12)
	}
}

func TestSettleApartByHand(t *testing.T) {
	// One draws 30 C and holds 20. The other draws 10 + m/2 and its coil stands still.
	m := SettleApart([]Cooled{
		{Heat: 1, Set: 20, Full: Line{Part: 1, To: 0}, Still: 30},
		{Heat: 3, Set: 20, Still: 10, Follows: 0.5},
	})
	if math.Abs(m-20) > 1e-12 {
		t.Errorf("the mean is %v, want 20", m)
	}
}

// Streams of places of their own have one mean, on whichever lines they are.
func TestSettleApart(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 2))
	for range 3000 {
		cooled := make([]Cooled, 1+random.IntN(5))
		for i := range cooled {
			cooled[i] = Cooled{Heat: 1 + random.Float64()*1000, Warmer: random.Float64() * 2, Set: 10 + random.Float64()*30,
				Full: Line{Part: random.Float64(), To: random.Float64() * 20}, Shut: Line{Part: random.Float64() * 0.5, To: 20},
				Still: random.Float64() * 30, Follows: random.Float64() * float64(random.IntN(2))}
		}
		m := SettleApart(cooled)
		sum, heat := 0.0, 0.0
		for _, c := range cooled {
			sum, heat = sum+c.Heat*c.Out(c.Still+c.Follows*m), heat+c.Heat
		}
		if math.Abs(sum/heat-m) > 1e-9 {
			t.Fatalf("%+v: the mean is %v, and %v comes of it", cooled, m, sum/heat)
		}
	}
}

func TestSettle(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 4))
	pieces := map[int]int{}
	for range 50000 {
		cooled := make([]Cooled, random.IntN(5))
		for i := range cooled {
			cooled[i] = Cooled{Heat: 1 + random.Float64()*1000, Warmer: random.Float64() * 2, Set: 10 + random.Float64()*30,
				Full: Line{Part: min(random.Float64()*1.1, 1), To: random.Float64() * 50}}
			if random.IntN(2) == 0 {
				cooled[i].Shut = Line{Part: min(random.Float64()*1.1, 1), To: random.Float64() * 50}
			}
		}
		follows := min(random.Float64()*1.05, 1-1e-7)
		still := (random.Float64()*100 - 20) * (1 - follows)
		at := Settle(still, follows, cooled)
		if len(cooled) == 0 {
			near(t, "alone", at, still, 0)
			continue
		}
		near(t, "the balance", at, still+follows*Mean(cooled, at), 1e-9*(1+math.Abs(at)))
		on := 0
		for _, c := range cooled {
			if c.Out(at) < at+c.Warmer-1e-12 {
				on++
			}
		}
		pieces[on]++
	}
	for on := range 5 {
		if pieces[on] < 100 {
			t.Errorf("%d streams were cooled only %d times", on, pieces[on])
		}
	}
}

func TestCheck(t *testing.T) {
	good := Exchanger{UA: 1, HotFlow: 1, ColdFlow: 1, HotPower: 0.5, ColdPower: 0.8, ColdPart: 0.2}
	if err := good.Check(); err != nil {
		t.Error(err)
	}
	for name, wrong := range map[string]func(*Exchanger){
		"no conductance": func(e *Exchanger) { e.UA = 0 }, "no hot flow": func(e *Exchanger) { e.HotFlow = 0 },
		"no cold flow":         func(e *Exchanger) { e.ColdFlow = math.NaN() },
		"a power above 1":      func(e *Exchanger) { e.HotPower = 1.1 },
		"a power below 0":      func(e *Exchanger) { e.ColdPower = -0.1 },
		"all in the cold film": func(e *Exchanger) { e.ColdPart = 1 },
	} {
		e := good
		if wrong(&e); e.Check() == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// docs/math/loop.md has the sources by their numbers.
func TestAgainstWhatOthersPublished(t *testing.T) {
	const cdu = "loop [4], fig. 11, a unit for 91 kW at 56.6 kW, measured"
	// Set at 80 l/min, with the powers that are taken where nothing is known. The flow of air did not change.
	e := Exchanger{UA: 7530, HotFlow: 80 * litre, ColdFlow: 1, HotPower: 0.7, ColdPower: 0.7, ColdPart: 0.5}
	ua := func(flow float64) float64 { return 1 / (0.5/7530*math.Pow(80/flow, 0.7) + 0.5/7530) }
	part := func(flow float64) float64 {
		// Its table 4 has 55.6 to 56 kW with 16.6 to 16.9 K in the air, so 3350 W/K of it.
		hot := Of(flow*litre, PG25)
		return e.Passes(hot, Stream{1, 3350}) / min(hot.Heat, 3350)
	}
	// 200 kW between 90 l/min of coolant and 100 of water.
	guide := func(approach float64) float64 {
		hot := Of(90*litre, PG25)
		ua, err := Rate(200e3, approach+200e3/hot.Heat, hot, Of(100*litre, Water))
		if err != nil {
			t.Fatal(err)
		}
		return ua
	}
	five := Exchanger{UA: guide(10), HotFlow: 90 * litre, ColdFlow: 100 * litre, HotPower: 0.7, ColdPower: 0.7, ColdPart: 0.5}
	hot, cold := Of(300*litre, PG25), Of(300*litre, Water)
	published.Compare(t, []published.Check{
		{What: "UA at 55 l/min, W/K", Source: cdu, Kind: published.Test, Published: 6340, Computed: ua(55), Within: 300},
		{What: "UA at 80 l/min, W/K", Source: cdu, Kind: published.Fit, Published: 7530, Computed: ua(80), Within: 1},
		{What: "UA at 94 l/min, W/K", Source: cdu, Kind: published.Test, Published: 7940, Computed: ua(94), Within: 100},
		{What: "effectiveness at 55 l/min", Source: "loop [4], table 4", Kind: published.Test, Published: 0.67,
			Computed: part(55), Within: 0.02},
		{What: "effectiveness at 80 l/min", Source: "loop [4], table 4", Kind: published.Fit, Published: 0.78,
			Computed: part(80), Within: 0.02},
		{What: "effectiveness at 94 l/min", Source: "loop [4], table 4", Kind: published.Test, Published: 0.82,
			Computed: part(94), Within: 0.02},
		{What: "approach of 200 kW at 1.5 l/min for each kW, K", Source: "loop [6], stated target", Kind: published.Test,
			Published: 5,
			Computed:  200e3/five.Passes(hot, cold) - 200e3/hot.Heat, Within: 1},
	})
}

func TestTheSameBitsEverywhere(t *testing.T) {
	const want = "6d8f7d71ee2d2d31"
	var bits numtest.Bits
	random := rand.New(rand.NewPCG(1, 5))
	for range 5000 {
		e := Exchanger{UA: 1 + float64(random.Float64()*1e4), HotFlow: 1, ColdFlow: 1e-3, HotPower: 0.5, ColdPower: 0.8,
			ColdPart: 0.2}
		hot, cold := Of(random.Float64(), 1206), Of(float64(random.Float64()*2e-3), Water)
		toMetal, toCold := e.Halves(hot, cold)
		c := Cooled{Heat: hot.Heat, Set: 20, Warmer: 0.5, Full: Line{Part: e.Passes(hot, cold) / hot.Heat, To: 7}}
		bits.Add(toMetal, toCold, e.Passes(hot, cold), Settle(float64(random.Float64()*20), 0.8, []Cooled{c}))
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
