// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/updraft/inside"
)

// Act is something that somebody does to a plant, or that breaks in it.
type Act struct {
	// What is done, as `feed/off`.
	Do Verb `yaml:"do"`
	// The name of what it is done to. It may have ranges, as `r{1..20}/n{1..8}`.
	Of string `yaml:"of"`
	// The number that some acts take, in the unit of the same thing in the plant.
	To *float64 `yaml:"to"`
}

// Verb is a kind of act.
type Verb string

// The acts. Each says what its Of names, and what its To is if it has one.
const (
	FeedOff Verb = "feed/off" // a feed
	FeedOn  Verb = "feed/on"

	BreakerOpen  Verb = "breaker/open"  // the feed whose breaker it is
	BreakerClose Verb = "breaker/close" // from the heat that is left in it, so that it may open again at once

	AirHandlerOff   Verb = "airHandler/off" // room/name
	AirHandlerOn    Verb = "airHandler/on"
	AirHandlerSpeed Verb = "airHandler/speed" // 0 to 1
	AirHandlerSet   Verb = "airHandler/set"   // C

	FanOff   Verb = "fan/off" // a device for all of its fans, or device/fan
	FanOn    Verb = "fan/on"
	FanSpeed Verb = "fan/speed" // 0 to 1
	FanCurve Verb = "fan/curve" // the same as FanOff, back from a speed to their curves

	PumpsRun  Verb = "pumps/run"  // a loop, and how many are to run, the others wait
	LoopSet   Verb = "loop/set"   // C that it gives its coolant, if it can
	PumpsHold Verb = "pumps/hold" // how much of what its pumps hold
	PumpOff   Verb = "pump/off"   // a loop for all of its pumps, or loop/number: it stands, and one that waits runs in its place
	PumpOn    Verb = "pump/on"

	ChillerOff Verb = "chiller/off" // a loop for all of its chillers, or loop/number
	ChillerOn  Verb = "chiller/on"  // it cools once its restart is over

	WaterFlow        Verb = "water/flow" // of the facility, for a loop or an air handler that has it, l/min
	WaterTemperature Verb = "water/temperature"

	DoorOpen       Verb = "door/open" // a rack
	DoorShut       Verb = "door/shut"
	DoorStopWater  Verb = "door/stopWater"
	DoorStartWater Verb = "door/startWater"
	DoorSpeed      Verb = "door/speed" // of its fans, 0 to 1

	AisleOpen Verb = "aisle/open" // room/name
	AisleShut Verb = "aisle/shut"

	DeviceOff Verb = "device/off" // a device
	DeviceOn  Verb = "device/on"
	Load      Verb = "load"      // a device for all of its parts, or device/part, 0 to 1 or W
	Cap       Verb = "cap"       // the same, W
	Uncap     Verb = "cap/clear" // the same

	SupplyFail  Verb = "supply/fail" // a device for all of its supplies, or device/supply, and the fans that are in it
	SupplyMend  Verb = "supply/mend"
	SupplyReset Verb = "supply/reset" // a device for all of its supplies, or device/supply: on again after its limit took it off
	UPSReset    Verb = "ups/reset"    // the same for a UPS, by the name of its feed

	CappingOff Verb = "capping/off" // a program that caps. Its caps are gone at once
	CappingOn  Verb = "capping/on"

	ProbeOff   Verb = "probe/off"   // a probe: it reads nothing
	ProbeOn    Verb = "probe/on"    // it reads again, also if it was stuck
	ProbeStick Verb = "probe/stick" // it goes on showing what it shows

	JobStop  Verb = "job/stop"  // a job: its devices have their own loads
	JobStart Verb = "job/start" // from the start of a high
)

// deed is how an act is done, with what it is done to and the number that it takes, "" for none.
type deed struct {
	of, to string
	do     doing
}

// doing changes one thing in a state that may be changed but for the lists of its devices.
type doing func(m *Model, s *State, of string, to float64) error

// What acts are done to.
const (
	aFeed    = "a feed"
	aBreaker = "the feed whose breaker it is"
	aUnit    = "an air handler, as `hall/crah1`"
	aFan     = "a device for all of its fans, or one of them, as `r1/n1/fan2`"
	aLoop    = "a loop"
	aPump    = "a loop for all of its pumps, or one of them by its number, as `cdu/1`"
	aChiller = "a loop for all of its chillers, or one of them by its number, as `chilled/1`"
	aSource  = "a loop or an air handler that has water of a facility"
	aDoor    = "the rack whose door it is"
	anAisle  = "a contained aisle, as `hall/c1`"
	aDevice  = "a device, as `r1/n1`"
	aPart    = "a device for all of its parts, or one of them, as `r1/n1/gpu2`"
	aSupply  = "a device for all of its supplies, or one of them, as `r1/n1/psu1`"
	aUPS     = "the feed that is a UPS"
	aCapper  = "a program that caps, by its name in `capping`"
	aJob     = "a job"
	aProbe   = "a probe"
	fromZero = "0 to 1"
)

// deeds has every act.
var deeds = func() map[Verb]deed {
	all := map[Verb]deed{}
	for _, some := range []map[Verb]deed{powerDeeds(), coolingDeeds(), roomDeeds(), deviceDeeds()} {
		maps.Copy(all, some)
	}
	return all
}()

// powerDeeds is what is done to feeds and to what stands in them, and to programs that watch them.
func powerDeeds() map[Verb]deed {
	return map[Verb]deed{
		FeedOff:      {of: aFeed, do: onFeed(false)},
		FeedOn:       {of: aFeed, do: onFeed(true)},
		BreakerOpen:  {of: aBreaker, do: onBreaker(true)},
		BreakerClose: {of: aBreaker, do: onBreaker(false)},
		UPSReset:     {of: aUPS, do: resetUPS},
		CappingOff:   {of: aCapper, do: onCapping(true)},
		CappingOn:    {of: aCapper, do: onCapping(false)},
	}
}

// coolingDeeds is what is done to air handlers and loops.
func coolingDeeds() map[Verb]deed {
	return map[Verb]deed{
		AirHandlerOff: {of: aUnit, do: onUnit(func(u *AirHandlerState, _ float64) error { u.Off = true; return nil })},
		AirHandlerOn:  {of: aUnit, do: onUnit(func(u *AirHandlerState, _ float64) error { u.Off = false; return nil })},
		AirHandlerSpeed: {of: aUnit, to: fromZero, do: toPart(onUnit(func(u *AirHandlerState, to float64) error {
			u.Speed = to
			return nil
		}))},
		AirHandlerSet: {of: aUnit, to: "C", do: onUnit(func(u *AirHandlerState, to float64) error {
			if !(math.Abs(to) <= 100) {
				return errors.New("to: from -100 to 100 C")
			}
			u.Set = to
			return nil
		})},
		PumpsRun: {of: aLoop, to: "how many run. The others wait, and take over from one that stands or has no power",
			do: onLoop(runPumps)},
		LoopSet: {of: aLoop, to: "C", do: onLoop(func(_ *circuit, s *LoopState, to float64) error {
			if !(math.Abs(to) <= 100) {
				return errors.New("to: from -100 to 100 C")
			}
			s.Set = to
			return nil
		})},
		PumpsHold:        {of: aLoop, to: "in the unit of what they hold", do: onLoop(holdPumps)},
		PumpOff:          {of: aPump, do: onPump(true)},
		PumpOn:           {of: aPump, do: onPump(false)},
		ChillerOff:       {of: aChiller, do: onChiller(true)},
		ChillerOn:        {of: aChiller, do: onChiller(false)},
		WaterFlow:        {of: aSource, to: "l/min", do: onWater(func(w *Water, to float64) { w.Flow = to })},
		WaterTemperature: {of: aSource, to: "C", do: onWater(func(w *Water, to float64) { w.Temperature = to })},
	}
}

// roomDeeds is what is done to the doors and aisles of a room, and to probes.
func roomDeeds() map[Verb]deed {
	return map[Verb]deed{
		DoorOpen:       {of: aDoor, do: onDoor(func(d *DoorState, _ float64) { d.Open = true })},
		DoorShut:       {of: aDoor, do: onDoor(func(d *DoorState, _ float64) { d.Open = false })},
		DoorStopWater:  {of: aDoor, do: onDoor(func(d *DoorState, _ float64) { d.Shut = true })},
		DoorStartWater: {of: aDoor, do: onDoor(func(d *DoorState, _ float64) { d.Shut = false })},
		DoorSpeed:      {of: aDoor, to: fromZero, do: toPart(onDoor(func(d *DoorState, to float64) { d.Speed = to }))},
		AisleOpen:      {of: anAisle, do: onAisle(true)},
		AisleShut:      {of: anAisle, do: onAisle(false)},
		ProbeOff:       {of: aProbe, do: onProbe(func(p *ProbeState) { p.Off = true })},
		ProbeOn:        {of: aProbe, do: onProbe(func(p *ProbeState) { p.Off, p.Stuck = false, false })},
		ProbeStick:     {of: aProbe, do: onProbe(func(p *ProbeState) { p.Stuck = true })},
	}
}

// deviceDeeds is what is done to devices, to what is in them, and to jobs.
func deviceDeeds() map[Verb]deed {
	return map[Verb]deed{
		FanOff: {of: aFan, do: onFans(func(d *DeviceState, fan int, _ float64) { d.FansOut[fan] = true })},
		FanOn:  {of: aFan, do: onFans(func(d *DeviceState, fan int, _ float64) { d.FansOut[fan] = false })},
		FanSpeed: {of: aFan, to: fromZero, do: toPart(onFans(func(d *DeviceState, fan int, to float64) {
			d.Speeds[fan] = to
		}))},
		FanCurve:    {of: aFan, do: curveFans},
		DeviceOff:   {of: aDevice, do: onDevice(true)},
		DeviceOn:    {of: aDevice, do: onDevice(false)},
		Load:        {of: aPart, to: "0 to 1, or W for a part whose load is in watts", do: onParts(loadPart)},
		Cap:         {of: aPart, to: "W", do: onParts(capPart)},
		Uncap:       {of: aPart, do: onParts(uncapPart)},
		SupplyFail:  {of: aSupply, do: failSupplies(true)},
		SupplyMend:  {of: aSupply, do: failSupplies(false)},
		SupplyReset: {of: aSupply, do: resetSupplies},
		JobStop:     {of: aJob, do: onJob(true)},
		JobStart:    {of: aJob, do: onJob(false)},
	}
}

func onFeed(on bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, err := m.byFeed.find("feed", of)
		if err == nil {
			s.On[i] = on
		}
		return err
	}
}

func onBreaker(open bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, err := m.byFeed.find("feed", of)
		if err == nil && m.feeds[i].breaker == nil {
			err = fmt.Errorf("the feed %s has no breaker", of)
		}
		if err == nil {
			s.Feeds.Breakers[i].Open = open
		}
		return err
	}
}

func resetUPS(m *Model, s *State, of string, _ float64) error {
	i, err := m.byFeed.find("feed", of)
	if err != nil {
		return err
	}
	ups := m.feeds[i].ups
	if ups == nil {
		return fmt.Errorf("the feed %s is no UPS", of)
	}
	s.Feeds.UPS[i] = ups.Reset(s.Feeds.UPS[i])
	return nil
}

func onUnit(set func(*AirHandlerState, float64) error) doing {
	return func(m *Model, s *State, of string, to float64) error {
		r, u, err := m.airHandler(of)
		if err != nil {
			return err
		}
		return set(&s.Rooms[r].AirHandlers[u], to)
	}
}

func onDoor(set func(*DoorState, float64)) doing {
	return func(m *Model, s *State, of string, to float64) error {
		i, err := m.byRack.find("rack", of)
		if err == nil && m.racks[i].door == nil {
			err = fmt.Errorf("the rack %s has no door", of)
		}
		if err == nil {
			set(&s.Rooms[m.racks[i].room].Doors[m.racks[i].inRoom], to)
		}
		return err
	}
}

func onAisle(open bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		r, name, err := m.inRoom(of)
		if err != nil {
			return err
		}
		a, err := m.rooms[r].byAisle.find("aisle", name)
		if err == nil && !m.rooms[r].spec.Aisles[a].Contained {
			err = fmt.Errorf("the aisle %s is not contained", of)
		}
		if err == nil {
			if s.Rooms[r].Opened[a] = open; !open {
				s.Rooms[r].Gave[a] = 0
			}
		}
		return err
	}
}

// onWater works on the water of a facility.
func onWater(set func(*Water, float64)) doing {
	return func(m *Model, s *State, of string, to float64) error {
		water, err := m.fixedWater(s, of)
		if err != nil {
			return err
		}
		given := *water
		if set(&given, to); given.check() != nil {
			return given.check()
		}
		*water = given
		return nil
	}
}

func onDevice(off bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, err := m.byDevice.find("device", of)
		if err == nil {
			s.Devices[i].Off = off
		}
		return err
	}
}

// onParts works on one part of a device, or on all. Parts and fans change in lists of their own, as the state before has the same
// ones.
func onParts(set func(k *deviceKind, d *DeviceState, part int, to float64) error) doing {
	return func(m *Model, s *State, of string, to float64) error {
		i, parts, err := m.within(of, "part", func(k *deviceKind) []string { return k.parts })
		if err != nil {
			return err
		}
		d := &s.Devices[i]
		d.Loads, d.Caps = slices.Clone(d.Loads), slices.Clone(d.Caps)
		for _, part := range parts {
			if err := set(m.devices[i].kind, d, part, to); err != nil {
				return err
			}
		}
		return nil
	}
}

// onFans works on one fan of a device, or on all.
func onFans(set func(d *DeviceState, fan int, to float64)) doing {
	return func(m *Model, s *State, of string, to float64) error {
		i, fans, err := m.within(of, "fan", func(k *deviceKind) []string { return k.fans })
		if err != nil {
			return err
		}
		d := &s.Devices[i]
		d.Speeds = slices.Clone(d.Speeds)
		d.FansOut = append(make([]bool, 0, len(d.Speeds)), d.FansOut...)[:len(d.Speeds)]
		for _, fan := range fans {
			set(d, fan, to)
		}
		if !slices.Contains(d.FansOut, true) {
			d.FansOut = nil
		}
		return nil
	}
}

// curveFans leaves the fans that have a curve to it again.
func curveFans(m *Model, s *State, of string, _ float64) error {
	i, fans, err := m.within(of, "fan", func(k *deviceKind) []string { return k.fans })
	if err != nil {
		return err
	}
	d, curved := &s.Devices[i], m.devices[i].kind.curved
	d.Speeds = slices.Clone(d.Speeds)
	found := false
	for _, fan := range fans {
		if curved[fan] {
			d.Speeds[fan], found = inside.ByCurve, true
		}
	}
	if !found {
		return fmt.Errorf("%s has no curve", of)
	}
	return nil
}

// toPart refuses a number that is no part of a whole.
func toPart(do doing) doing {
	return func(m *Model, s *State, of string, to float64) error {
		if !part(to) {
			return errors.New("to: from 0 to 1")
		}
		return do(m, s, of, to)
	}
}

func onLoop(set func(l *circuit, s *LoopState, to float64) error) doing {
	return func(m *Model, s *State, of string, to float64) error {
		i, err := m.byLoop.find("loop", of)
		if err != nil {
			return err
		}
		return set(&m.loops[i], &s.Loops[i], to)
	}
}

func runPumps(l *circuit, s *LoopState, to float64) error {
	if !(to >= 0 && to <= float64(l.spec.Pumps)) || to != math.Trunc(to) {
		return fmt.Errorf("to: a number of pumps from 0 to %d", l.spec.Pumps)
	}
	s.Running = int(to)
	return nil
}

func holdPumps(l *circuit, s *LoopState, to float64) error {
	if !(to >= 0 && to <= 1e9) || l.unit == 1 && to > 1 {
		return errors.New("to: 0 or more, and a speed is at most 1")
	}
	s.Held = to
	return nil
}

// onPump works on one pump of a loop, or on all.
func onPump(out bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, from, to, err := m.numberedIn(of, "pumps", func(l *circuit) int { return l.spec.Pumps })
		if err != nil {
			return err
		}
		l, pumps := &s.Loops[i], m.loops[i].spec.Pumps
		l.Out = append(make([]bool, 0, pumps), l.Out...)[:pumps]
		for n := from; n < to; n++ {
			l.Out[n] = out
		}
		if !slices.Contains(l.Out, true) {
			l.Out = nil
		}
		return nil
	}
}

// onChiller works on one chiller of a loop, or on all.
func onChiller(off bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, from, to, err := m.numberedIn(of, "chillers", func(l *circuit) int {
			if l.chills == nil {
				return 0
			}
			return l.chills.Number
		})
		if err != nil {
			return err
		}
		for n := from; n < to; n++ {
			s.Loops[i].Chillers[n].Off = off
		}
		return nil
	}
}

// numberedIn finds a loop, and which of its pumps or chillers are meant: all, or the one whose number follows a slash.
func (m *Model) numberedIn(of, what string, count func(*circuit) int) (i, from, to int, err error) {
	name, number, only := strings.Cut(of, "/")
	if i, err = m.byLoop.find("loop", name); err != nil {
		return 0, 0, 0, err
	}
	all := count(&m.loops[i])
	if all == 0 {
		return 0, 0, 0, fmt.Errorf("the loop %s has no %s", name, what)
	}
	if !only {
		return i, 0, all, nil
	}
	n, err := strconv.Atoi(number)
	if err != nil || n < 1 || n > all || strconv.Itoa(n) != number {
		return 0, 0, 0, fmt.Errorf("the %s of %s are 1 to %d", what, name, all)
	}
	return i, n - 1, n, nil
}

func loadPart(k *deviceKind, d *DeviceState, part int, to float64) error {
	d.Loads[part] = to
	return k.loadFits(part, to)
}

func capPart(k *deviceKind, d *DeviceState, part int, to float64) error {
	if to < 0 {
		return errors.New("to: a cap is 0 W or more")
	}
	if len(d.Caps) == 0 {
		d.Caps = slices.Repeat([]float64{uncapped}, len(k.parts))
	}
	d.Caps[part] = to
	return nil
}

func uncapPart(_ *deviceKind, d *DeviceState, part int, _ float64) error {
	if len(d.Caps) == 0 {
		return nil
	}
	d.Caps[part] = uncapped
	if !slices.ContainsFunc(d.Caps, func(c float64) bool { return c != uncapped }) {
		d.Caps = nil
	}
	return nil
}

func onCapping(off bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, err := m.byCapper.find("program that caps", of)
		if err == nil && s.Capping[i].Off != off {
			s.Capping[i] = CappingState{Off: off}
		}
		return err
	}
}

func failSupplies(failed bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, which, err := m.within(of, "supply", func(k *deviceKind) []string { return k.supplyNames() })
		if err != nil {
			return err
		}
		d := &s.Devices[i]
		d.Failed = append(make([]bool, 0, len(m.devices[i].kind.supplies)), d.Failed...)[:len(m.devices[i].kind.supplies)]
		for _, n := range which {
			d.Failed[n] = failed
		}
		if !slices.Contains(d.Failed, true) {
			d.Failed = nil
		}
		return nil
	}
}

func resetSupplies(m *Model, s *State, of string, _ float64) error {
	i, which, err := m.within(of, "supply", func(k *deviceKind) []string { return k.supplyNames() })
	if err != nil {
		return err
	}
	d := &s.Devices[i]
	d.Supplies = slices.Clone(d.Supplies)
	for _, n := range which {
		limit := m.devices[i].kind.supplies[n].limit
		if limit == nil {
			return fmt.Errorf("%s: %s has no limits", of, m.devices[i].kind.supplies[n].name)
		}
		if d.Supplies[n].Limit.Off {
			d.Supplies[n].Limit = new(limit.Rest(0))
		}
	}
	return nil
}

func onJob(stop bool) doing {
	return func(m *Model, s *State, of string, _ float64) error {
		i, err := m.byJob.find("job", of)
		if err == nil && s.Jobs[i].Stopped != stop {
			if s.Jobs[i] = (JobState{Stopped: true}); !stop {
				s.Jobs[i] = m.jobs[i].begin()
			}
		}
		return err
	}
}

// uncapped stands in a state for a part without a cap, as JSON has no infinity.
const uncapped = -1

// Help says how a kind of act is written: what its Of names, and what its To is, "" if it takes none.
type Help struct {
	Do     Verb
	Of, To string
}

// Verbs returns all kinds of acts, sorted.
func Verbs() []Help {
	all := make([]Help, 0, len(deeds))
	for _, verb := range slices.Sorted(maps.Keys(deeds)) {
		all = append(all, Help{verb, deeds[verb].of, deeds[verb].to})
	}
	return all
}

// Act returns the state after some acts, one after the other. If one cannot be done, none is. No time passes: what follows comes
// with the next step. Nothing that is given is changed.
func (m *Model) Act(s State, acts ...Act) (State, error) {
	next, err := m.take(s, nil)
	if err != nil {
		return State{}, err
	}
	for _, a := range acts {
		if err := m.act(&next, a); err != nil {
			return State{}, fmt.Errorf("%s of %q: %w", a.Do, a.Of, err)
		}
	}
	return next, nil
}

func (m *Model) act(s *State, a Act) error {
	d, ok := deeds[a.Do]
	if !ok {
		return errors.New("there is no such act")
	}
	if (d.to != "") != (a.To != nil) {
		if d.to != "" {
			return fmt.Errorf("to: it takes a number, %s", d.to)
		}
		return errors.New("to: it takes no number")
	}
	to := 0.0
	if a.To != nil {
		if to = *a.To; !sane(to) {
			return errors.New("to: " + insane)
		}
	}
	names, err := Expand(a.Of)
	if err != nil {
		return err
	}
	for _, of := range names {
		if err := d.do(m, s, of, to); err != nil {
			return err
		}
	}
	return nil
}

// inRoom takes apart the name of something in a room.
func (m *Model) inRoom(of string) (int, string, error) {
	in, name, two := strings.Cut(of, "/")
	if !two {
		return 0, "", errors.New("of: a room and a name in it, as hall/a1")
	}
	i, err := m.byRoom.find("room", in)
	return i, name, err
}

func (m *Model) airHandler(of string) (inRoom, at int, err error) {
	if inRoom, of, err = m.inRoom(of); err == nil {
		at, err = m.rooms[inRoom].byUnit.find("air handler", of)
	}
	return inRoom, at, err
}

// fixedWater finds the water of a facility: that of a loop, or that of the coil of an air handler.
func (m *Model) fixedWater(s *State, of string) (*Water, error) {
	if i, ok := m.byLoop[of]; ok {
		if l := &m.loops[i]; l.chills != nil || l.water.loop != none {
			return nil, fmt.Errorf("the loop %s has no water of a facility: another loop or chillers cool it", of)
		}
		return &s.Loops[i].Water, nil
	}
	if !strings.Contains(of, "/") {
		return nil, fmt.Errorf("there is no loop %q", of)
	}
	r, u, err := m.airHandler(of)
	if err != nil {
		return nil, err
	}
	if m.rooms[r].units[u].water.loop != none {
		return nil, fmt.Errorf("the air handler %s gets its coolant from a loop", of)
	}
	return &s.Rooms[r].AirHandlers[u].Water, nil
}

// within finds a device and some of what is in it: all of a list if only the device is named, or one of them.
func (m *Model) within(of, what string, list func(*deviceKind) []string) (device int, which []int, err error) {
	device, ok := m.byDevice[of]
	name := ""
	if !ok {
		cut := strings.LastIndex(of, "/")
		if cut < 0 {
			return 0, nil, fmt.Errorf("there is no device %q", of)
		}
		name = of[cut+1:]
		if device, err = m.byDevice.find("device", of[:cut]); err != nil {
			return 0, nil, err
		}
	}
	kind := m.devices[device].kind
	if kind.inside == nil {
		return 0, nil, fmt.Errorf("%s is worked out elsewhere, and so is what is in it", m.devices[device].name)
	}
	for i, n := range list(kind) {
		if name == "" || n == name {
			which = append(which, i)
		}
	}
	if len(which) == 0 {
		return 0, nil, fmt.Errorf("%s has no %s %q", m.devices[device].name, what, name)
	}
	return device, which, nil
}
