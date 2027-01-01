// SPDX-License-Identifier: Apache-2.0

package edge

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/sineferro/updraft/internal/num/numtest"
)

func near(t *testing.T, what string, got, want, within float64) {
	t.Helper()
	if !(math.Abs(got-want) <= within) {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

func TestFlowByHand(t *testing.T) {
	p := Passage{Full: 2, Stops: 100, Line: 0.6}
	for _, c := range []struct {
		name                  string
		speed, pressure, want float64
	}{
		{"full speed", 1, 0, 2},
		{"half speed: half the flow", 0.5, 0, 1},
		{"stopped by the pressure", 1, -100, 0},
		{"half speed is stopped by a quarter of it", 0.5, -25, 0},
		{"0.4 u^2 + 0.6 u = 0.5", 1, -50, 2 * 0.5963},
		{"pushed back: -0.4 u^2 + 0.6 u = -0.5", 1, -150, -2 * 0.5963},
		{"dark, with a push: 0.4 u^2 = 0.1", 0, 10, 2 * 0.5},
		{"dark, pushed back", 0, -10, -2 * 0.5},
		{"dark and alone", 0, 0, 0},
	} {
		near(t, c.name, p.Flow(c.speed, c.pressure), c.want, 1e-4)
	}
	near(t, "a square root", Passage{Full: 1, Stops: 100}.Flow(1, -75), 0.5, 1e-12)
}

// The room looks for the pressure at which the flows balance, and there is one only if no flow falls as the pressure rises.
func TestFlowNeverFalls(t *testing.T) {
	const want = "0963c035e7e056c8"
	var bits numtest.Bits
	r := rand.New(rand.NewPCG(3, 1))
	for range 2000 {
		p := Passage{Full: 0.01 + r.Float64(), Stops: 1 + float64(r.Float64()*500), Line: float64(r.Float64() * 0.95)}
		speed := r.Float64() * float64(r.IntN(2))
		last := math.Inf(-1)
		for i := -40; i <= 40; i++ {
			pressure := float64(i) * p.Stops / 20
			now := p.Flow(speed, pressure)
			if now < last || pressure <= 0 && p.Flow(speed+0.01, pressure) < now {
				t.Fatalf("%+v gives %v after %v at a speed of %v and %v Pa", p, now, last, speed, pressure)
			}
			last = now
			bits.Add(now)
		}
	}
	if got := bits.String(); got != want {
		t.Errorf("the results have the bits %s, want %s", got, want)
	}
}

// What the comment of Flow admits: fans that begin to turn in a wind let up to a tenth less pass.
func TestFansThatHardlyTurnInAWind(t *testing.T) {
	still, least := Part(0.6, 0, 1), math.Inf(1)
	for i := range 100 {
		least = min(least, Part(0.6, float64(i)/50, 1))
	}
	near(t, "the least of the flow that passes fans at rest", least/still, 0.9, 0.01)
}

func TestFace(t *testing.T) {
	f := Face{Intake: Passage{Full: 0.85, Stops: 160}, Total: Passage{Full: 1, Stops: 200}, Misreads: 0.5}
	free, intake := f.Air(1, 0, 20, 40)
	near(t, "the free intake", intake, 0.85, 1e-12)
	near(t, "what the parts breathe, 15 % of it hot", free.Temperature, 23, 1e-12)
	near(t, "the sensor of a free device", free.Sensor, 20, 0)

	stopped, intake := f.Air(1, -160, 20, 40)
	near(t, "the intake at its stop", intake, 0, 1e-12)
	near(t, "the total there: the root of 0.2", stopped.Flow, math.Sqrt(0.2), 1e-12)
	near(t, "all that is breathed is hot", stopped.Temperature, 40, 1e-12)
	near(t, "the sensor is halfway", stopped.Sensor, 30, 1e-12)

	back, intake := f.Air(1, -300, 20, 40)
	if !(back.Flow < 0 && intake < 0) {
		t.Errorf("against 300 Pa it takes %v and lets %v pass", intake, back.Flow)
	}
	near(t, "air that comes backwards is hot", back.Temperature, 40, 0)

	one := Face{Intake: f.Intake, Total: f.Intake}
	same, _ := one.Air(0.5, -10, 20, 40)
	near(t, "a device with one passage breathes the cold side", same.Temperature, 20, 1e-12)
	dark, _ := one.Air(0, 0, 20, 40)
	near(t, "so does a dark one", dark.Temperature, 20, 0)
}

// A device that stands has the air of its cold side around it, whichever way next to nothing goes.
func TestStillAirIsOfTheColdSide(t *testing.T) {
	f := Face{Intake: Passage{Full: 0.05, Stops: 100, Line: 0.6}, Total: Passage{Full: 0.06, Stops: 100, Line: 0.6}}
	for _, pressure := range []float64{-1e-9, 0, 1e-9} {
		air, _ := f.Air(0, pressure, 20, 40)
		near(t, "the air of one that stands", air.Temperature, 20, 0.01)
	}
	blown, _ := f.Air(0, -10, 20, 40)
	near(t, "the air of one that is blown through backwards", blown.Temperature, 40, 1e-9)
}
