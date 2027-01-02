// SPDX-License-Identifier: Apache-2.0

package api

import (
	"slices"
	"testing"
	"time"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/scenario"
)

// instant is the example hall at one time of a story.
type instant struct {
	plant.Status
	paths []plant.Flow
}

// sound takes from the example hall what its containments hold, so that no breach is worked out.
func sound(p *plant.Plant) {
	for name, k := range p.Kinds.Aisles {
		k.Holds = nil
		p.Kinds.Aisles[name] = k
	}
}

// story runs a story on the example hall, and returns it at rest and after each of some seconds. It holds that the paths of its
// air are the same at all of them.
func story(t *testing.T, name string, after ...int) []instant {
	t.Helper()
	return storyOf(t, func(*plant.Plant) {}, name, after...)
}

// storyOf is story with the example hall changed.
func storyOf(t *testing.T, change func(*plant.Plant), name string, after ...int) []instant {
	t.Helper()
	read, err := scenario.Read("../../examples/scenarios/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := *example(t, "hall")
	change(&p)
	m, err := plant.New(p)
	if err != nil {
		t.Fatal(err)
	}
	s, out, err := m.Rest(m.Start(20), nil)
	if err != nil {
		t.Fatal(err)
	}
	var all []instant
	var first []plant.Flow
	look := func() {
		st, err := m.Status(s, out)
		if err != nil {
			t.Fatal(err)
		}
		paths, err := m.Flows(s, out, "hall")
		if err != nil {
			t.Fatal(err)
		}
		bare := make([]plant.Flow, len(paths))
		for i, f := range paths {
			bare[i] = plant.Flow{From: f.From, To: f.To, Kind: f.Kind, Layer: f.Layer}
		}
		if first == nil {
			first = bare
		} else if !slices.Equal(first, bare) {
			t.Errorf("the paths are %d, and were %d, or others", len(bare), len(first))
		}
		all = append(all, instant{st, paths})
	}
	look()
	acts := read.Acts
	for second := range after[len(after)-1] {
		for len(acts) > 0 && acts[0].At.Duration <= time.Duration(second)*time.Second {
			if s, err = m.Act(s, acts[0].Act); err != nil {
				t.Fatal(err)
			}
			acts = acts[1:]
		}
		if s, out, err = m.Step(s, nil, 1); err != nil {
			t.Fatal(err)
		}
		if slices.Contains(after, second+1) {
			look()
		}
	}
	return all
}

// path is the flow along the one path from a place to another in a layer.
func (i instant) path(t *testing.T, from, to string, layer int) float64 {
	t.Helper()
	for _, f := range i.paths {
		if f.From == from && f.To == to && f.Layer == layer && f.Kind != "past" && f.Kind != "over" {
			return f.Flow
		}
	}
	t.Fatalf("no path from %s to %s in layer %d", from, to, layer)
	return 0
}

// perTurn is what a device moves as a part of what the same speed of its fans moves with nothing in the way.
func (i instant) perTurn(device string) float64 {
	return *i.Devices[device].Flow / *i.Devices[device].Free
}

func (i instant) pressure(aisle string) float64 { return i.Rooms["hall"].Aisles[aisle].Pressure }

func TestAHotAisleThatIsDrawnTooLittle(t *testing.T) {
	at := story(t, "hot-aisle-short", 600)
	rest, end := at[0], at[1]
	if !(rest.pressure("hot-5") > 0 && end.pressure("hot-5") > rest.pressure("hot-5")+1) {
		t.Errorf("the hot aisle is at %v Pa, and was at %v", end.pressure("hot-5"), rest.pressure("hot-5"))
	}
	for _, rack := range []string{"row5-1", "row6-2"} {
		was, is := rest.Racks[rack], end.Racks[rack]
		if !(is.Drop < was.Drop && is.Leaks < was.Leaks && is.Leaks < 0) {
			t.Errorf("%s: the drop is %v and what leaks %v, and were %v and %v", rack, is.Drop, is.Leaks, was.Drop, was.Leaks)
		}
	}
	if d := end.Devices["row5-1/n1"]; !d.Backwards || !(*d.Flow < 0) || rest.Devices["row5-1/n1"].Backwards {
		t.Errorf("the server that stands is %+v", d)
	}
	if !(end.Devices["row5-1/n3"].Inlet > rest.Devices["row5-1/n3"].Inlet+1) {
		t.Errorf("beside it the inlet is %v, and was %v", end.Devices["row5-1/n3"].Inlet, rest.Devices["row5-1/n3"].Inlet)
	}
	if !(end.perTurn("row5-2/n1") < rest.perTurn("row5-2/n1")) {
		t.Errorf("a server moves %v of its free flow, and moved %v", end.perTurn("row5-2/n1"), rest.perTurn("row5-2/n1"))
	}
}

func TestAHotAisleThatIsOpened(t *testing.T) {
	at := story(t, "hot-aisle-opened", 600)
	rest, end := at[0], at[1]
	if end.pressure("hot-5") != 0 || end.Racks["row5-1"].Leaks != 0 || end.Racks["row5-1"].Drop != 0 {
		t.Errorf("the opened aisle is at %v Pa, and the rack %+v", end.pressure("hot-5"), end.Racks["row5-1"])
	}
	if got := end.Rooms["hall"].Aisles["hot-5"].Opened; got == nil || *got != (plant.Opening{By: "act"}) {
		t.Errorf("the opened aisle says %+v", got)
	}
	// The room takes what the aisle held back.
	if was, is := rest.path(t, "room", "aisle/hot-5", 3), end.path(t, "room", "aisle/hot-5", 3); !(is < was && is < 0) {
		t.Errorf("at the top %v goes from the room to the aisle, and was %v", is, was)
	}
	warmer := func(device string) float64 { return end.Devices[device].Inlet - rest.Devices[device].Inlet }
	if !(warmer("row5-1/n8") > 1 && warmer("row5-1/n8") > warmer("row5-1/n1")+1) {
		t.Errorf("the top of the rack is warmer by %v K, and its bottom by %v", warmer("row5-1/n8"), warmer("row5-1/n1"))
	}
}

func TestAColdAisleThatGetsTooLittle(t *testing.T) {
	at := story(t, "cold-aisle-short", 50, 600)
	rest, early, end := at[0], at[1], at[2]
	if !(rest.pressure("cold-3") > 0 && end.pressure("cold-3") < 0) {
		t.Errorf("the cold aisle is at %v Pa, and was at %v", end.pressure("cold-3"), rest.pressure("cold-3"))
	}
	if r := end.Racks["row3-1"]; !(r.Drop < 0 && r.Leaks < 0) {
		t.Errorf("the rack has %+v", r)
	}
	// The fans turn faster for the warmth, which takes the aisle further down.
	fast := func(i instant) float64 { return *i.Devices["row3-1/n8"].Speed }
	if !(fast(end) > fast(early) && end.pressure("cold-3") < early.pressure("cold-3")) {
		t.Errorf("the fans turn %v and %v, and the aisle is at %v and %v Pa", fast(early), fast(end), early.pressure("cold-3"),
			end.pressure("cold-3"))
	}
}

func TestAColdAisleThatGetsTooMuch(t *testing.T) {
	at := story(t, "cold-aisle-over", 600)
	rest, end := at[0], at[1]
	if !(end.pressure("cold-3") > rest.pressure("cold-3") && rest.pressure("cold-3") > 0) {
		t.Errorf("the cold aisle is at %v Pa, and was at %v", end.pressure("cold-3"), rest.pressure("cold-3"))
	}
	for l := 1; l <= 3; l++ {
		if was, is := rest.path(t, "room", "aisle/cold-3", l), end.path(t, "room", "aisle/cold-3", l); !(is < was && is < 0) {
			t.Errorf("layer %d: %v goes from the room to the aisle, and was %v", l, is, was)
		}
	}
}

// hottest is the part of a device that is hottest.
func (i instant) hottest(device string) (most float64) {
	for _, at := range i.Devices[device].Parts {
		most = max(most, at)
	}
	return most
}

func TestAContainmentBurstsWhenTheAirHandlersStop(t *testing.T) {
	held := story(t, "burst-containment", 200, 300, 600)
	whole := storyOf(t, sound, "burst-containment", 200, 300, 600, 900)
	rest, before, after, end := held[0], held[1], held[2], held[3]
	const server = "row5-1/n3"
	if !(before.pressure("hot-5") > rest.pressure("hot-5")+1 && before.Racks["row5-1"].Leaks < rest.Racks["row5-1"].Leaks) {
		t.Errorf("the aisle is at %v Pa before it goes, and was at %v", before.pressure("hot-5"), rest.pressure("hot-5"))
	}
	if !(before.perTurn(server) < rest.perTurn(server) && *before.Devices[server].Speed > *rest.Devices[server].Speed) {
		t.Errorf("a server moves %v of its free flow at %v, and moved %v at %v", before.perTurn(server),
			*before.Devices[server].Speed, rest.perTurn(server), *rest.Devices[server].Speed)
	}
	if after.pressure("hot-5") != 0 || after.Racks["row5-1"].Leaks != 0 || !(after.perTurn(server) > before.perTurn(server)) {
		t.Errorf("after it went the aisle is at %v Pa, and a server moves %v of its free flow", after.pressure("hot-5"),
			after.perTurn(server))
	}
	if got := after.Rooms["hall"].Aisles["hot-5"].Opened; before.Rooms["hall"].Aisles["hot-5"].Opened != nil ||
		got == nil || got.By != "burst" || !(got.Pressure > before.pressure("hot-5")) {
		t.Errorf("after it went the aisle says %+v", got)
	}
	// The open rows warm from the top: by what they are warmer than behind a sound containment.
	more := func(device string) float64 { return after.Devices[device].Inlet - whole[2].Devices[device].Inlet }
	if !(more("row1-1/n8") > 0.3 && more("row1-1/n8") > more("row1-1/n1")+0.3) {
		t.Errorf("the top of an open row is warmer by %v K, and its bottom by %v", more("row1-1/n8"), more("row1-1/n1"))
	}

	// A sound one: the aisle still lets air out, so the pressure settles.
	early, late, last := whole[1], whole[3], whole[4]
	if !(late.pressure("hot-5") > before.pressure("hot-5") && last.pressure("hot-5")-late.pressure("hot-5") < 0.2 &&
		late.pressure("hot-5")-early.pressure("hot-5") < 1) {
		t.Errorf("the pressure goes %v, %v, %v Pa", early.pressure("hot-5"), late.pressure("hot-5"), last.pressure("hot-5"))
	}
	if !(late.perTurn(server) < rest.perTurn(server) && *late.Devices[server].Speed > *end.Devices[server].Speed &&
		late.hottest(server) > end.hottest(server) && late.hottest(server) > rest.hottest(server)) {
		t.Errorf("a server moves %v of its free flow, its fans turn %v and it is at %v C, and behind the breach at %v and %v C",
			late.perTurn(server), *late.Devices[server].Speed, late.hottest(server), *end.Devices[server].Speed,
			end.hottest(server))
	}
}

func TestAContainmentBurstsWhenTheFansArePinned(t *testing.T) {
	held := story(t, "fans-burst-containment", 11, 600)
	whole := storyOf(t, sound, "fans-burst-containment", 600)
	rest, gone, end := held[0], held[1], held[2]
	const server = "row5-1/n3"
	if !(gone.pressure("hot-5") > rest.pressure("hot-5")+1 && end.pressure("hot-5") == 0) {
		t.Errorf("the aisle is at %v Pa as it goes and %v after, and was at %v", gone.pressure("hot-5"), end.pressure("hot-5"),
			rest.pressure("hot-5"))
	}
	if !(end.hottest(server) < rest.hottest(server)) {
		t.Errorf("the hottest part of a server of the aisle is %v, and was %v", end.hottest(server), rest.hottest(server))
	}
	top := func(i instant) float64 { l := i.Rooms["hall"].Layers; return l[len(l)-1] }
	if !(top(end) > top(rest)+0.5 && end.Devices["row5-1/n8"].Inlet > rest.Devices["row5-1/n8"].Inlet+0.3) {
		t.Errorf("the top of the room is %v, and was %v, and at the top of a rack %v, and was %v", top(end), top(rest),
			end.Devices["row5-1/n8"].Inlet, rest.Devices["row5-1/n8"].Inlet)
	}
	if w := whole[1]; !(w.pressure("hot-5") == gone.pressure("hot-5") && w.perTurn(server) < end.perTurn(server)) {
		t.Errorf("behind a sound containment the aisle stays at %v Pa, and a server moves %v of its free flow",
			w.pressure("hot-5"), w.perTurn(server))
	}
}
