// SPDX-License-Identifier: Apache-2.0

package num

import (
	"math"
	"math/big"
	"math/rand/v2"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
)

// exact returns e to the x, by Taylor's series for x / 2^40, squared 40 times, with more bits than a float64 has.
func exact(x float64) *big.Float {
	small := new(big.Float).SetPrec(300).SetFloat64(x)
	small.SetMantExp(small, -40)
	sum, term := new(big.Float).SetPrec(300).SetInt64(1), new(big.Float).SetPrec(300).SetInt64(1)
	for n := int64(1); n < 12; n++ {
		term.Mul(term, small)
		term.Quo(term, new(big.Float).SetInt64(n))
		sum.Add(sum, term)
	}
	for range 40 {
		sum.Mul(sum, sum)
	}
	return sum
}

// apart returns by how much got differs from want, as a part of want.
func apart(got float64, want *big.Float) float64 {
	d := new(big.Float).SetPrec(300).SetFloat64(got)
	d.Quo(d.Sub(d, want), want)
	part, _ := d.Float64()
	return math.Abs(part)
}

const ulp = 0x1p-52 // of a number just above 1. Of any other it is half of this to this, as a part of it

func TestExpIsAccurate(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		x := (random.Float64() - 0.5) * math.Pow(2, random.Float64()*12-1.5) // most of them near 0, all within 725
		if x > 709.7 || x < -708.3 {
			continue
		}
		if off := apart(Exp(x), exact(x)); off > ulp {
			t.Fatalf("Exp(%v) is off by %v of it", x, off)
		}
		if got, theirs := Exp(x), math.Exp(x); math.Abs(got-theirs) > 2*ulp*theirs {
			t.Fatalf("Exp(%v) = %v, and package math has %v", x, got, theirs)
		}
	}
}

func TestLogIsAccurate(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	for range 20000 {
		x := math.Exp((random.Float64() - 0.5) * math.Pow(2, random.Float64()*16-6))
		if math.IsInf(x, 0) || x < 0x1p-1022 {
			continue
		}
		// x is e^y (1 + d) for a small d, which is then what y lacks.
		y := Log(x)
		if off := apart(x, exact(y)); off > 2*ulp*math.Abs(y) {
			t.Fatalf("Log(%v) = %v is off by %v", x, y, off)
		}
	}
}

func TestPowIsAccurate(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	for range 20000 {
		x, y := random.Float64()*10, random.Float64()*6-3
		want := math.Pow(x, y)
		if got := Pow(x, y); math.Abs(got-want) > 2*ulp*(1+math.Abs(y*math.Log(x)))*want {
			t.Fatalf("Pow(%v, %v) = %v, and package math has %v", x, y, got, want)
		}
	}
}

func TestEdges(t *testing.T) {
	inf, nan := math.Inf(1), math.NaN()
	for _, c := range []struct {
		name      string
		got, want float64
	}{
		{"Exp(0)", Exp(0), 1},
		{"Exp(-Inf)", Exp(-inf), 0},
		{"Exp(Inf)", Exp(inf), inf},
		{"Exp(NaN)", Exp(nan), nan},
		{"Exp of the largest number", Exp(math.MaxFloat64), inf},
		{"Exp of the lowest", Exp(-math.MaxFloat64), 0},
		{"Exp of the first that is too large", Exp(709.782712893385), inf},
		{"Exp of the last above 0", Exp(-745.1332191019411), 0x1p-1074},
		{"Exp of the first that is 0", Exp(-745.1332191019413), 0},
		{"Exp of nearly 0", Exp(-1e-300), 1},
		{"Log(1)", Log(1), 0},
		{"Log(0)", Log(0), -inf},
		{"Log(-1)", Log(-1), nan},
		{"Log(Inf)", Log(inf), inf},
		{"Log(NaN)", Log(nan), nan},
		{"Log(2)", Log(2), math.Ln2},
		{"Log of the smallest", Log(0x1p-1074), -1074 * math.Ln2},
		{"Pow(0, 0)", Pow(0, 0), 1},
		{"Pow(0, 0.8)", Pow(0, 0.8), 0},
		{"Pow(0, -1)", Pow(0, -1), inf},
		{"Pow(1, NaN)", Pow(1, nan), 1},
		{"Pow(-1, 2)", Pow(-1, 2), nan},
	} {
		if c.got != c.want && !(math.IsNaN(c.got) && math.IsNaN(c.want)) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

// A longer time may never leave more of a difference, also where Exp goes from one power of 2 to the next.
func TestExpNeverFalls(t *testing.T) {
	last := 0.0
	try := func(x float64) {
		now := Exp(x)
		if now < last || x <= 0 && now > 1 {
			t.Fatalf("Exp(%v) = %v after %v", x, now, last)
		}
		last = now
	}
	for k := -60; k <= 4; k++ {
		x := (float64(k) + 0.5) * math.Ln2
		for range 2000 {
			x = math.Nextafter(x, -1000)
		}
		last = 0
		for range 4000 {
			x = math.Nextafter(x, 1000)
			try(x)
		}
	}
	last = 0
	for i := -400000; i <= 0; i++ {
		try(float64(i) * 1e-4)
	}
}

func TestTheSameBitsEverywhere(t *testing.T) {
	const want = "be5e72781cf65251"
	var bits numtest.Bits
	for i := range 200000 {
		x := float64(i) / 1000
		bits.Add(Exp(-x), Exp(x), Log(x), Pow(x/200, 0.8), Pow(x, 1/1.7))
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}
