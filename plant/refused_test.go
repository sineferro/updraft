// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// change replaces an entry of a map by one that is a bit different.
func change[V any](m map[string]V, name string, how func(*V)) {
	v := m[name]
	how(&v)
	m[name] = v
}

// Every refusal names the place, and what lies below it by its name.
func TestRefused(t *testing.T) {
	device := func(how func(*DeviceKind)) func(*Plant) {
		return func(p *Plant) { change(p.Kinds.Devices, "server", how) }
	}
	rack := func(how func(*Rack)) func(*Plant) { return func(p *Plant) { change(p.Racks, "r1-{1..10}", how) } }
	device1 := func(how func(*Device)) func(*Plant) {
		return rack(func(r *Rack) { change(r.Devices, "n{1..10}", how) })
	}
	hall := func(how func(*Room)) func(*Plant) { return func(p *Plant) { change(p.Rooms, "hall", how) } }
	loop := func(how func(*Loop)) func(*Plant) { return func(p *Plant) { change(p.Loops, "cdu", how) } }
	loopKind := func(how func(*LoopKind)) func(*Plant) { return func(p *Plant) { change(p.Kinds.Loops, "cdu", how) } }
	for _, c := range []struct {
		says string
		how  func(*Plant)
	}{
		{"/step: from 0.001", func(p *Plant) { p.Step = new(0.) }},
		{"/kinds/devices/server/parts/cpu/busy: a number is 0, or from 1e-15 to 1e15", device(func(k *DeviceKind) {
			change(k.Parts, "cpu", func(p *Part) { p.Busy = math.NaN() })
		})},
		{`/kinds/devices/server/from: "guessed", expected measured`, device(func(k *DeviceKind) { k.From = "guessed" })},
		{`/kinds/devices/server/except: no number here is "weight"`, device(func(k *DeviceKind) {
			k.Except = map[string]From{"weight": Measured}
		})},

		{`/feeds/a1/on: there is no feed "c"`, func(p *Plant) { change(p.Feeds, "a{1..1}", func(f *Feed) { f.On = "c" }) }},
		{"/feeds: feeds: some hang on each other", func(p *Plant) {
			change(p.Feeds, "{1..2}-main",
				func(f *Feed) { f.On = "a1" })
		}},
		{"/feeds/a1/rating: a breaker has a rating", func(p *Plant) {
			change(p.Feeds, "a{1..1}",
				func(f *Feed) { f.Rating = 0 })
		}},
		{"/feeds/1-main/rating: it is that of a breaker", func(p *Plant) {
			change(p.Feeds, "{1..2}-main",
				func(f *Feed) { f.Rating = 1 })
		}},
		{"/kinds/breakers/none: there is no such kind", func(p *Plant) {
			change(p.Feeds, "a{1..1}",
				func(f *Feed) { f.Breaker = "none" })
		}},
		{"/kinds/breakers/row: breaker: a curve has 2", func(p *Plant) { p.Kinds.Breakers["row"] = BreakerKind{} }},
		{"/kinds/breakers/row/runsOn: early or late", func(p *Plant) {
			change(p.Kinds.Breakers, "row",
				func(b *BreakerKind) { b.RunsOn = "x" })
		}},
		{"/feeds/a1/loss: loss: a fit needs three", func(p *Plant) {
			change(p.Feeds, "a{1..1}",
				func(f *Feed) { f.Loss = &Loss{Rated: 1} })
		}},
		{"/feeds/a1/loss/rated: above 0", func(p *Plant) {
			change(p.Feeds, "a{1..1}", func(f *Feed) { f.Loss = &Loss{Efficiency: server().Supplies["psu1"].Efficiency} })
		}},

		{"/kinds/devices/server: inside: part gpu1 has to draw", device(func(k *DeviceKind) {
			change(k.Parts, "gpu{1..2}", func(p *Part) { p.Idle = 400 })
		})},
		{"/kinds/devices/server: it has no parts", device(func(k *DeviceKind) { *k = DeviceKind{} })},
		{"/kinds/devices/server: a device that is outside has no parts", device(func(k *DeviceKind) { k.Outside = true })},
		{"/kinds/devices/server: cords, circuits and flow are for", device(func(k *DeviceKind) { k.Flow = 1 })},
		{`stages/1/past: there is no part, fan or supply "npu"`,
			device(func(k *DeviceKind) { k.Air[0].Stages[1].Past = []string{"npu"} })},
		{"stages/1/share/gpu1: no such part is in this stage",
			device(func(k *DeviceKind) { k.Air[0].Stages[1].Share = map[string]float64{"gpu1": 1} })},
		{"stages/1/behind/cpu: there is no fan \"cpu\"", device(func(k *DeviceKind) {
			k.Air[0].Stages[1].Behind = map[string][]string{"cpu": {"cpu"}}
		})},
		{"fans/fan1: a supply has the same name", device(func(k *DeviceKind) { k.Supplies["fan1"] = Supply{Rated: 1} })},
		{"supplies/psu1/efficiency: loss: a fit needs three", device(func(k *DeviceKind) {
			change(k.Supplies, "psu1", func(s *Supply) { s.Efficiency = s.Efficiency[:1] })
		})},
		{"supplies: a device has at most 1024 cords", device(func(k *DeviceKind) {
			change(k.Supplies, "psu1", func(s *Supply) { s.Cord = 2000 })
		})},
		{"stages/1/past/x{1..}: a range is written as",
			device(func(k *DeviceKind) { k.Air[0].Stages[1].Past = []string{"x{1..}"} })},
		{"stages/2/behind/cpu: no such part is in this stage", device(func(k *DeviceKind) {
			k.Air[0].Stages[2].Behind = map[string][]string{"cpu": {"fan1"}}
		})},
		{"air/1/walls: no part of it is behind a fan", device(func(k *DeviceKind) {
			k.Air = append(k.Air, Stream{Flow: 1, Walls: new(0.5), Stages: []Stage{{Past: []string{"psu1"}}}})
		})},
		{"air/1/chassis, hole: no fan is in it", device(func(k *DeviceKind) {
			k.Air = append(k.Air, Stream{Flow: 1, Hole: new(0.5), Stages: []Stage{{Past: []string{"psu1"}}}})
		})},
		{"coolant/0/passes: it has to let pass", func(p *Plant) {
			change(p.Kinds.Devices, "tray", func(k *DeviceKind) { k.Coolant[0].Passes = 0 })
		}},
		{"air/0/passes: only a circuit", device(func(k *DeviceKind) { k.Air[0].Passes = 1 })},
		{"parts/fan1: a fan or a supply has the same name", device(func(k *DeviceKind) { k.Parts["fan1"] = Part{Busy: 1} })},
		{"it has 1 circuits, and a device of it names 0 loops", device(func(k *DeviceKind) {
			k.Coolant = []Stream{{Flow: 1,
				Passes: 1}}
		})},
		{"more than 1024 parts", device(func(k *DeviceKind) { k.Parts["x{1..2000}"] = Part{Busy: 1} })},
		{"supplies/psu1/cord: from 1", device(func(k *DeviceKind) {
			change(k.Supplies, "psu1",
				func(s *Supply) { s.Cord = -1 })
		})},

		{`/racks/r1-1: there is no room "x"`, rack(func(r *Rack) { r.Room = "x" })},
		{"/racks/r1-1: the name of room is missing", rack(func(r *Rack) { r.Room = "" })},
		{`/racks/r1-1: cold: there is no aisle "x"`, rack(func(r *Rack) { r.Cold = "x" })},
		{"/rooms/hall: room: rack r1-1 has to breathe from a cold aisle", rack(func(r *Rack) { r.Cold = "h1" })},
		{"/rooms/hall: room: rack r1-1 stands between two contained", hall(func(r *Room) {
			change(r.Aisles, "h{1..1}", func(a *Aisle) { a.Contained = true })
		})},
		{"/rooms/hall: room: rack r1-1 takes its share of hot air by the mix", func(p *Plant) {
			change(p.Kinds.Racks, "rack", func(k *RackKind) { k.ByMix = true })
			change(p.Rooms, "hall", func(r *Room) { r.Floor = nil })
		}},
		{"/racks/r1-1: door: it has either a loop or water", rack(func(r *Rack) { r.DoorLoop = "" })},
		{"/racks/r1-1: door: it has none", rack(func(r *Rack) { r.Door = "" })},
		{"/racks/r1-1/devices/n1: feeds: one for each of the 2 cords", rack(func(r *Rack) {
			change(r.Devices, "n{1..10}", func(d *Device) { d.Feeds = []string{"a1"} })
		})},
		{`/racks/r1-1/devices/n1: loads: there is no part "x"`, rack(func(r *Rack) {
			change(r.Devices, "n{1..10}", func(d *Device) { d.Loads = map[string]float64{"x": 1} })
		})},
		{"/racks/r1-1/devices/n1: load, speed: from 0 to 1", rack(func(r *Rack) {
			change(r.Devices, "n{1..10}", func(d *Device) { d.Load = new(2.) })
		})},
		{`/racks/r1-1: there is no kind of rack "x"`, rack(func(r *Rack) { r.Kind = "x" })},
		{`/racks/r1-1: hot: there is no aisle "x"`, rack(func(r *Rack) { r.Hot = "x" })},
		{`/racks/r1-1: door: there is no kind of door "x"`, rack(func(r *Rack) { r.Door = "x" })},
		{`/racks/r1-1: door: there is no feed "x"`, rack(func(r *Rack) { r.DoorFeed = "x" })},
		{`/racks/r1-1: door: there is no loop "x"`, rack(func(r *Rack) { r.DoorLoop = "x" })},
		{"/racks/r1-1: door: its kind has to say what it `passes`", func(p *Plant) {
			change(p.Kinds.Doors, "passive", func(k *DoorKind) { k.Passes = 0 })
		}},
		{"/racks/r1-1/n1/room: its rack says that", device1(func(d *Device) { d.Room = "hall" })},
		{`/racks/r1-1/devices/n1: there is no kind of device "x"`, device1(func(d *Device) { d.Kind = "x" })},
		{`/racks/r1-1/devices/n1: feeds: there is no feed "x"`, device1(func(d *Device) { d.Feeds = []string{"a1", "x"} })},
		{`/racks/r1-1/devices/n1: loops: there is no loop "x"`, device1(func(d *Device) { d.Loops = []string{"x"} })},
		{"/racks/r1-1/devices/n1: air: its room says that", device1(func(d *Device) { d.Air = new(20.) })},
		{"/racks/r1-1/devices/n1: loads/cpu: a load is from 0 to 1", device1(func(d *Device) {
			d.Loads = map[string]float64{"cpu": 2}
		})},
		{"/devices/d: air: from -100 to 200 C", func(p *Plant) {
			p.Devices = map[string]Device{"d": {Kind: "server", Feeds: []string{"a1", "b1"}, Air: new(500.)}}
		}},
		{"/devices/o: load, loads, speed: it is outside", func(p *Plant) {
			p.Kinds.Devices["out"] = DeviceKind{Outside: true}
			p.Devices = map[string]Device{"o": {Kind: "out", Feeds: []string{"a1"}, Load: new(1.)}}
		}},
		{"/rooms/hall/dewPoint: from -100", hall(func(r *Room) { r.DewPoint = new(200.) })},
		{`/rooms/hall/aisles/c1/kind: there is no kind of aisle "x"`, hall(func(r *Room) {
			change(r.Aisles, "c{1..1}", func(a *Aisle) { a.Kind = "x" })
		})},
		{"/rooms/hall/airHandlers/crah1: a speed from 0 to 1", hall(func(r *Room) {
			change(r.AirHandlers, "crah{1..1}", func(a *AirHandler) { a.Speed = new(2.) })
		})},
		{`/rooms/hall/airHandlers/crah1: feed: there is no feed "x"`, hall(func(r *Room) {
			change(r.AirHandlers, "crah{1..1}", func(a *AirHandler) { a.Feed = "x" })
		})},
		{"/rooms/hall: room: a plenum has a volume, and units a pressure", hall(func(r *Room) { r.Push = 0 })},
		{"/rooms/hall/aisles/c1/side: cold or hot", hall(func(r *Room) {
			change(r.Aisles, "c{1..1}",
				func(a *Aisle) { a.Side = "" })
		})},
		{`/rooms/hall/airHandlers/crah1: there is no kind of air handler "x"`, hall(func(r *Room) {
			change(r.AirHandlers, "crah{1..1}", func(a *AirHandler) { a.Kind = "x" })
		})},

		{"/loops/cdu/held: how much pressure", loop(func(l *Loop) { l.Hold = "pressure" })},
		{"/loops/cdu/hold: speed, pressure or flow", loop(func(l *Loop) { l.Hold = "still" })},
		{"/loops/cdu/feeds: one for each of its 2 pumps", loop(func(l *Loop) { l.Feeds = []string{"a1"} })},
		{"/feeds/a1/rating: a number is 0, or", func(p *Plant) { change(p.Feeds, "a1", func(f *Feed) { f.Rating = 1e-160 }) }},
		{"/kinds/devices/server/units: up to 100", device(func(k *DeviceKind) { k.Units = math.MaxInt })},
		{"/devices/r1-1: there is a rack r1-1 as well", func(p *Plant) {
			p.Devices = map[string]Device{"r1-1": {Kind: "server", Room: "hall", Feeds: []string{"a1", "b1"}}}
		}},
		{"/loops/cdu: nothing cools it", loop(func(l *Loop) { l.Water = Water{} })},
		{"/kinds/racks/bent/manifold: a drop above 0", func(p *Plant) {
			p.Kinds.Racks["bent"] = RackKind{Manifold: &Drop{Flow: 10}}
		}},
		{"/loops/cdu: held is 0 or more", loop(func(l *Loop) { l.Running = new(3) })},
		{"/kinds/loops/cdu: coolant: water or pg25", loopKind(func(k *LoopKind) { k.Coolant = "oil" })},
		{"/loops/cdu: its pumps replace its volume", loopKind(func(k *LoopKind) { k.Volume = 0.01 })},
		{"/kinds/loops/cdu: exchanger: it has either ua", loopKind(func(k *LoopKind) { k.Exchanger.Watts = 1 })},
		{"/kinds/loops/cdu: unit, common, pump/falls", loopKind(func(k *LoopKind) { k.Pump.Falls = 0 })},
		{"/kinds/loops/cdu: pumps: from 1 to", loopKind(func(k *LoopKind) { k.Pumps = 0 })},
		{"/kinds/loops/cdu: pump/watts: 0 or more", loopKind(func(k *LoopKind) { k.Pump.Watts = -1 })},
		{`/loops/cdu/kind: there is no kind of loop "x"`, loop(func(l *Loop) { l.Kind = "x" })},
		{"/loops/cdu/water: a flow of 0 or more", loop(func(l *Loop) { l.Water.Flow = -1 })},
		{`/loops/cdu/feeds: there is no feed "x"`, loop(func(l *Loop) { l.Feeds = []string{"a1", "x"} })},
		{"/loops/more: nothing hangs on it", func(p *Plant) { p.Loops["more"] = p.Loops["cdu"] }},

		{"/feeds/a{1..}: a range is written as", func(p *Plant) { p.Feeds["a{1..}"] = Feed{} }},
		{"/feeds/a{1..1}: a1 is there twice", func(p *Plant) { p.Feeds["a1"] = Feed{} }},
		{"/feeds/a/b: a name has no blank", func(p *Plant) { p.Feeds["a/b"] = Feed{} }},
		{"/feeds/x{1..99999999}: a range has at most", func(p *Plant) { p.Feeds["x{1..99999999}"] = Feed{} }},
	} {
		p := aHall(1, "cold", "passive")
		c.how(&p)
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
}

// The same for what holds, bridges and swings power.
func TestRefusedOfPower(t *testing.T) {
	supply := func(how func(*Supply)) func(*Plant) {
		return func(p *Plant) { change(p.Kinds.Devices["node"].Supplies, "a{1..3}", how) }
	}
	kind := func(how func(*CappingKind)) func(*Plant) {
		return func(p *Plant) { change(p.Kinds.Capping, "rack", how) }
	}
	hold := func(how func(*Capping)) func(*Plant) { return func(p *Plant) { change(p.Capping, "hold", how) } }
	ups := func(how func(*UPSKind)) func(*Plant) { return func(p *Plant) { change(p.Kinds.UPS, "box", how) } }
	job := func(how func(*Job)) func(*Plant) { return func(p *Plant) { change(p.Jobs, "j", how) } }
	for _, c := range []struct {
		says string
		how  func(*Plant)
	}{
		{"/kinds/devices/node: supplies/a1/holdUp: from 0", supply(func(s *Supply) { s.HoldUp = -1 })},
		{"/kinds/devices/node: supplies/a1/limits: overload: a rule has", supply(func(s *Supply) { s.Limits[0][0] = 0 })},
		{"supplies/a1/limits: a mean is taken over", supply(func(s *Supply) { s.Limits = [][2]float64{{1, 1e-6}} })},
		{"supplies/a1/limits: retryAfter: 0.1 s", supply(func(s *Supply) { s.Retries = 1 })},
		{"supplies/a1/retries, retryAfter, forgets: it has no limits", supply(func(s *Supply) { s.Limits, s.Retries = nil, 1 })},

		{"/kinds/capping/rack/delay: it has to be said", kind(func(k *CappingKind) { k.Delay = nil })},
		{"/kinds/capping/rack: capping: a loop lets go below", kind(func(k *CappingKind) { k.Target = new(0.99) })},
		{"/kinds/capping/rack/window: from 0.1 s", kind(func(k *CappingKind) { k.Window = new(1e-9) })},
		{"/capping/hold: /kinds/capping/x: there is no such kind", hold(func(k *Capping) { k.Kind = "x" })},
		{`/capping/hold/feed: there is no feed "x"`, hold(func(k *Capping) { k.Feed = "x" })},
		{"/capping/hold/limit: above 0", hold(func(k *Capping) { k.Feed = "ups" })},
		{"/capping/hold/of: it has no device", hold(func(k *Capping) { k.Feed, k.Limit = "", 5 })},
		{`/capping/hold/of: there is no rack or device "x"`, hold(func(k *Capping) { k.Of = []string{"x"} })},
		{"/capping/hold/of: d does not hang on that feed", hold(func(k *Capping) { k.Feed, k.Of = "a", []string{"d"} })},
		{"/capping/hold/of: it names more than", hold(func(k *Capping) { k.Of = []string{"n{1..60000}{1..60000}"} })},
		{"/capping/hold/floor: n1 draws at least 9000", hold(func(k *Capping) { k.Of, k.Floor = []string{"n1"}, new(9000.) })},
		{"/capping/hold/most: o is outside", func(p *Plant) {
			p.Kinds.Devices["out"] = DeviceKind{Outside: true}
			p.Devices["o"] = Device{Kind: "out", Feeds: []string{"b"}}
		}},

		{"/feeds/ups/ups: it has neither", func(p *Plant) {
			change(p.Feeds, "ups", func(f *Feed) { f.Breaker, f.Rating = "row", 1 })
		}},
		{"/kinds/ups/x: there is no such kind", func(p *Plant) { change(p.Feeds, "ups", func(f *Feed) { f.UPS = "x" }) }},
		{"/feeds: feeds: some hang on each other", func(p *Plant) { change(p.Feeds, "ups", func(f *Feed) { f.On = "ups" }) }},
		{"/kinds/ups/box: backup: a UPS has a rating", ups(func(k *UPSKind) { k.Rated = 0 })},
		{"/kinds/ups/box/charge/watts: above 0", ups(func(k *UPSKind) { k.Charge.Watts = 0 })},
		{"/kinds/ups/box/transfer: from 0", ups(func(k *UPSKind) { k.Transfer = -1 })},
		{"/kinds/ups/box/runtimes: backup: a fit needs", ups(func(k *UPSKind) { k.Runtimes, k.Exponent = nil, nil })},
		{"/kinds/ups/box/runtimes: exponent is for", ups(func(k *UPSKind) { k.Runtimes = [][2]float64{{1, 60}, {0.5, 150}} })},
		{"/kinds/ups/box/runtimes: a battery lasts for a second", ups(func(k *UPSKind) { k.Runtimes = [][2]float64{{1, 0.1}} })},
		{"/kinds/ups/box/runtimes: a load is above 0", ups(func(k *UPSKind) { k.Runtimes = [][2]float64{{0, 100}} })},
		{"/kinds/ups/box/efficiency: loss: a fit needs three", ups(func(k *UPSKind) { k.Efficiency = [][2]float64{{1, 0.9}} })},
		{"/kinds/ups/box/limits: overload: a rule", ups(func(k *UPSKind) { k.Limits = [][2]float64{{0, 1}} })},
		{"/kinds/ups/box/batteryLimits: overload: a rule", ups(func(k *UPSKind) { k.BatteryLimits = [][2]float64{{0, 1}} })},

		{"/jobs/j/period: from 0.001", job(func(j *Job) { j.Period = 0 })},
		{"/jobs/j/share: from 0.01", job(func(j *Job) { j.Share = new(1.) })},
		{"/jobs/j: low is 0 or more, and high", job(func(j *Job) { j.Low = 2 })},
		{"/jobs/j: low is 0 or more, and high", job(func(j *Job) { j.Low = -1 })},
		{"/jobs/j/of: it runs on no device", job(func(j *Job) { j.Of = nil })},
		{`/jobs/j/of: there is no device "x"`, job(func(j *Job) { j.Of = []string{"x"} })},
		{"/jobs/j/of: n1: a load is from 0 to 1", job(func(j *Job) { j.High = 3 })},
		{"/jobs/j/of: n1/all is there twice", job(func(j *Job) { j.Of = []string{"n1", "n1/all"} })},
		{"/jobs/k/of: n1 has a job already", func(p *Plant) { p.Jobs["k"] = p.Jobs["j"] }},
	} {
		p := aRow(2700, 16)
		p.Kinds.UPS, p.Kinds.Devices["one"] = backed(0, 0).Kinds.UPS, plain(1)
		p.Feeds["ups"] = Feed{On: "b", UPS: "box"}
		p.Devices["d"] = Device{Kind: "one", Feeds: []string{"ups"}, Loads: watts(100)}
		p.Jobs = map[string]Job{"j": {Of: []string{"n1"}, High: 1, Low: 0.5, Period: 1}}
		model(t, p)
		c.how(&p)
		if _, err := New(p); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v, want %s", err, c.says)
		}
	}
}

func TestNatural(t *testing.T) {
	names := []string{"n10", "n2", "a", "n1", "n2b", "n", "b3-r10", "b3-r9", "n02"}
	slices.SortFunc(names, Natural)
	if want := []string{"a", "b3-r9", "b3-r10", "n", "n1", "n02", "n2", "n2b", "n10"}; !slices.Equal(names, want) {
		t.Errorf("%q, want %q", names, want)
	}
}

// A kind that names nothing yet is a good plant, as a file of numbers is to which a program adds the places.
func TestKindsAlone(t *testing.T) {
	p := Plant{Kinds: aHall(1, "", "").Kinds}
	m := model(t, p)
	if _, _, err := m.Step(m.Start(20), nil, 1); err != nil {
		t.Error(err)
	}
	// Their numbers are looked at all the same.
	change(p.Kinds.Devices, "tray", func(k *DeviceKind) { k.Parts = nil })
	if _, err := New(p); err == nil || !strings.HasPrefix(err.Error(), "/kinds/devices/tray: it has no parts") {
		t.Error(err)
	}
}
