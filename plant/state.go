// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/exchanger"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/internal/window"
	"github.com/sineferro/updraft/loop"
	"github.com/sineferro/updraft/overload"
	"github.com/sineferro/updraft/room"
)

// State is all that a plant remembers, with what is switched and set. It goes to JSON and back with the same bits. Save it and
// hand it back to a model of the same Plant: what its lists go by is the model's affair. One of a Plant that has something else
// in it, or that is wired another way, is refused. A number of the Plant may be another by then,
// Step too: the clock goes on, and a new grid of steps begins there.
type State struct {
	Of string `json:"of"` // a digest of what the lists go by: names and wiring
	// Steps of the plant that are over, and the seconds of the one that a call has ended in. Steps lie on this grid, so it
	// makes no difference but for rounding in how many calls a time passes, as long as each has whole steps.
	Since   float64        `json:"since,omitzero"` // s that had passed when the plant took to steps of this length
	Step    float64        `json:"step"`           // their length, s
	Steps   int64          `json:"steps"`
	Into    float64        `json:"into"`
	On      []bool         `json:"on"` // feeds that are not switched off
	Feeds   feeds.State    `json:"feeds"`
	Devices []DeviceState  `json:"devices"`
	Rooms   []RoomState    `json:"rooms"`
	Loops   []LoopState    `json:"loops"`
	Capping []CappingState `json:"capping,omitempty"`
	Jobs    []JobState     `json:"jobs,omitempty"`
	Probes  []ProbeState   `json:"probes,omitempty"`
	Pods    []PodState     `json:"pods,omitempty"` // of a plant that was worked out in parts
}

// DeviceState is that of a device.
type DeviceState struct {
	Off      bool          `json:"off,omitempty"`
	Loads    []float64     `json:"loads,omitempty"`    // by part
	Caps     []float64     `json:"caps,omitempty"`     // by part, W, -1 for none. Empty if no part has one
	Speeds   []float64     `json:"speeds,omitempty"`   // by fan, -1 for one that its curve sets
	FansOut  []bool        `json:"fansOut,omitempty"`  // empty if none is
	Failed   []bool        `json:"failed,omitempty"`   // by supply, empty if none has
	Supplies []SupplyState `json:"supplies,omitempty"` // empty if they remember nothing
	Inside   inside.State  `json:"inside"`
	Air      edge.Air      `json:"air"`            // that it is given
	Told     *edge.Out     `json:"told,omitempty"` // what somebody said last of a device that is outside
	Marks    Marks         `json:"marks"`

	bounds []bound // that programs of the hall set on a device of a pod
}

// Marks are what a run has said of a device, so that it says it once.
type Marks struct {
	Dark    bool   `json:"dark,omitempty"`
	Inlet   bool   `json:"inlet,omitempty"` // over its limit
	Parts   []bool `json:"parts,omitempty"` // over theirs. Empty if none is
	Strange bool   `json:"strange,omitempty"`
}

// RoomState is that of a room.
type RoomState struct {
	Air         room.State        `json:"air"`
	AirHandlers []AirHandlerState `json:"airHandlers"`
	Opened      []bool            `json:"opened"` // by aisle
	// By aisle, the Pa at which its containment gave way, and 0 for one that has not.
	Gave       []float64   `json:"gave,omitempty"`
	Doors      []DoorState `json:"doors"` // by rack
	OutOfRange bool        `json:"outOfRange,omitempty"`
}

// AirHandlerState is what an air handler is set to.
type AirHandlerState struct {
	Off   bool    `json:"off,omitempty"`
	Speed float64 `json:"speed"`
	Set   float64 `json:"set"`
	Water Water   `json:"water"` // unless it hangs on a loop
}

// DoorState is what a door is set to.
type DoorState struct {
	Open  bool    `json:"open,omitempty"`
	Shut  bool    `json:"shut,omitempty"` // its water is
	Speed float64 `json:"speed"`
}

// LoopState is that of a loop.
type LoopState struct {
	Coolant loop.State `json:"coolant"`
	Running int        `json:"running"`       // pumps that are wanted
	Out     []bool     `json:"out,omitempty"` // by pump, those that stand whatever is wanted. None if it is left out
	Held    float64    `json:"held"`          // 1, kPa or l/min
	Set     float64    `json:"set"`           // C
	Water   Water      `json:"water"`         // unless another loop or chillers cool it
	Flows   []float64  `json:"flows"`         // by branch, m3/s
	Speed   float64    `json:"speed"`         // of the pumps, as it was
	Wet     bool       `json:"wet,omitempty"`

	Chillers []ChillerState `json:"chillers,omitempty"`
	Chilled  float64        `json:"chilled,omitempty"` // W that they took out, as it was
}

// ChillerState is that of a chiller.
type ChillerState struct {
	Off     bool    `json:"off,omitempty"`
	Wait    float64 `json:"wait,omitempty"`    // s with power until it cools
	Stopped bool    `json:"stopped,omitempty"` // it did not cool in the last step
	Up      float64 `json:"up,omitempty"`      // how far it has come up, 0 to 1. Only of one with a ramp
}

// Seconds returns how much time has passed.
func (m *Model) Seconds(s State) float64 { return s.Since + float64(float64(s.Steps)*s.Step) + s.Into }

// WholeSteps returns the most of some seconds after which the plant is at the end of one of its steps, or 0 if it is at none in
// them. A call of Step that ends there makes no difference to what comes after it, and one that ends elsewhere does.
func (m *Model) WholeSteps(s State, seconds float64) float64 {
	if s.Step != m.step {
		s.Into = 0
	}
	return max(float64(math.Floor((s.Into+seconds+instant)/m.step)*m.step)-s.Into, 0)
}

// Start returns the plant as its description has it, with everything at one temperature and no breaker warm. Rest is what most
// runs begin with.
func (m *Model) Start(temperature float64) State {
	s := State{Of: m.digest, Step: m.step, On: slices.Repeat([]bool{true}, len(m.feeds)), Feeds: m.tree.Start(),
		Devices: make([]DeviceState, len(m.devices)),
		Rooms:   make([]RoomState, len(m.rooms)), Loops: make([]LoopState, len(m.loops))}
	for i := range m.devices {
		d, to := &m.devices[i], &s.Devices[i]
		to.Air = edge.Air{Temperature: temperature, Sensor: temperature}
		if d.room == none {
			to.Air.Temperature, to.Air.Sensor = d.air, d.air
		}
		if d.kind.inside == nil {
			to.Told = d.silent()
			continue
		}
		to.Inside, to.Supplies = d.kind.inside.Start(temperature), d.kind.startSupplies()
		to.Loads = slices.Repeat([]float64{d.load}, len(d.kind.parts))
		for part, name := range d.kind.parts {
			if load, ok := d.loads[name]; ok {
				to.Loads[part] = load
			} else if d.kind.watts[part] {
				to.Loads[part] = 0
			}
		}
		to.Speeds = slices.Repeat([]float64{d.speed}, len(d.kind.fans))
		for fan, curved := range d.kind.curved {
			if d.speed == inside.ByCurve && !curved {
				to.Speeds[fan] = 1
			}
		}
	}
	for i := range m.rooms {
		h, to := &m.rooms[i], &s.Rooms[i]
		to.Air, to.Opened = h.model.Start(temperature), make([]bool, len(h.aisles))
		to.Gave = make([]float64, len(h.aisles))
		to.AirHandlers, to.Doors = make([]AirHandlerState, len(h.units)), make([]DoorState, len(h.racks))
		for n, u := range h.units {
			to.AirHandlers[n] = AirHandlerState{Speed: u.speed, Set: u.set, Water: u.water.fixed}
		}
		for n := range to.Doors {
			to.Doors[n].Speed = 1
		}
	}
	for i := range m.loops {
		l := &m.loops[i]
		s.Loops[i] = LoopState{Coolant: l.model.Start(temperature), Running: l.running, Held: l.held,
			Set: l.given.Set, Water: l.given.Water,
			Flows: make([]float64, len(l.spec.Branches))}
		if l.chills != nil {
			s.Loops[i].Chillers = make([]ChillerState, l.chills.Number)
		}
	}
	for i := range m.jobs {
		s.Jobs = append(s.Jobs, m.jobs[i].begin())
	}
	for i := range m.probes {
		has := 0.0 // nothing pushes or flows before the first step
		if m.probes[i].given.Reads == readsTemperature {
			has = temperature
		}
		s.Probes = append(s.Probes, ProbeState{Temperature: has})
	}
	if len(m.cappers) > 0 {
		s.Capping = make([]CappingState, len(m.cappers))
	}
	return s
}

// silent is what a device outside does as long as nobody said it.
func (d *device) silent() *edge.Out {
	return &edge.Out{Feeds: make([]float64, d.kind.cords), Coolant: make([]edge.Branch, d.kind.circuits)}
}

var errOther = errors.New("plant: the state is that of another plant")

// wired is a digest of what the lists of a state go by: the names in their order, and what of the wiring decides what is at a
// place. A number of the plant, as a rating, is not in it.
func (m *Model) wired() string {
	type of struct {
		Names    Names
		Poles    bool     // of breakers
		Loose    []bool   // devices in no room, whose air no step changes
		Limits   [][]bool // of the supplies of a device that are guarded
		Branches []int    // of loops
		Members  [][]int  // of programs
	}
	w := of{Names: m.Names(), Poles: m.tree.Start().Poles != nil}
	for _, d := range m.devices {
		var limits []bool
		if d.kind.guarded {
			for _, supply := range d.kind.supplies {
				limits = append(limits, supply.limit != nil)
			}
		}
		w.Loose, w.Limits = append(w.Loose, d.room == none), append(w.Limits, limits)
	}
	for _, l := range m.loops {
		w.Branches = append(w.Branches, len(l.spec.Branches))
	}
	for _, c := range m.cappers {
		devices := []int{}
		for _, one := range c.members {
			devices = append(devices, one.device)
		}
		w.Members = append(w.Members, devices)
	}
	b, err := json.Marshal(w)
	if err != nil { // none of it can fail
		panic(err)
	}
	digest := sha256.Sum256(b)
	return hex.EncodeToString(digest[:])
}

// check refuses a state that does not fit. The packages below take the lengths of lists and what numbers are for granted.
func (m *Model) check(s *State) error {
	if s.Of != m.digest {
		return errOther
	}
	if len(s.On) != len(m.feeds) || len(s.Devices) != len(m.devices) ||
		len(s.Rooms) != len(m.rooms) || len(s.Loops) != len(m.loops) || !m.tree.Fits(s.Feeds) ||
		len(s.Capping) != len(m.cappers) || len(s.Jobs) != len(m.jobs) ||
		len(s.Probes) != len(m.probes) {
		return errOther
	}
	if err := m.checkPower(s); err != nil {
		return err
	}
	good := s.Steps >= 0 && s.Step > 0 && s.Into >= 0 && s.Into <= s.Step && s.Since >= 0 && finite(s.Since, s.Step)
	for _, b := range s.Feeds.Breakers {
		good = good && b.Heat[0] >= 0 && b.Heat[1] >= 0 && finite(b.Heat[:]...)
	}
	for i := range s.Devices {
		d, k := &s.Devices[i], m.devices[i].kind
		good = good && finite(d.Air.Temperature, d.Air.Sensor, d.Air.Flow)
		if k.inside == nil {
			if d.Told == nil {
				return errOther
			}
			if err := m.devices[i].fits(d.Told); err != nil {
				return err
			}
			continue
		}
		if len(d.Loads) != len(k.parts) || len(d.Speeds) != len(k.fans) || !either(len(d.Caps), len(k.parts)) ||
			!either(len(d.FansOut), len(k.fans)) ||
			!either(len(d.Failed), len(k.supplies)) || !either(len(d.Marks.Parts), len(k.parts)) ||
			k.guarded && len(d.Supplies) != len(k.supplies) {
			return errOther
		}
		for fan, speed := range d.Speeds {
			good = good && (part(speed) || speed == inside.ByCurve && k.curved[fan])
		}
		for n, supply := range d.Supplies {
			if !k.guarded || (supply.Limit == nil) != (k.supplies[n].limit == nil) {
				return errOther
			}
			good = good && part(supply.Used) && (supply.Limit == nil || goodLimit(supply.Limit))
		}
		good = good && finite(d.Caps...) // package inside judges the rest
		good = good && len(d.Air.Layers) <= room.MostLayers &&
			!slices.ContainsFunc(d.Air.Layers, func(l edge.Layer) bool { return !finite(l.Temperature) || !part(l.Share) })
	}
	for i := range s.Rooms {
		r, h := &s.Rooms[i], &m.rooms[i]
		n := max(h.spec.Layers, 1)
		if len(r.Air.Above) != n-1 || len(r.Air.StructureAbove) != n-1 || len(r.Air.Aisles) != n*len(h.aisles) ||
			len(r.Opened) != len(h.aisles) || len(r.Gave) != len(h.aisles) || len(r.AirHandlers) != len(h.units) ||
			len(r.Doors) != len(h.racks) || len(r.Air.Doors) != len(h.racks) ||
			len(r.Air.Metal) != h.byUnitIf(storing) || len(r.Air.Speeds) != h.byUnitIf(ramping) {
			return errOther
		}
		good = good && finite(r.Air.Room, r.Air.Structure, r.Air.Supply, r.Air.Floor, r.Air.Ceiling) && finite(r.Air.Aisles...) &&
			finite(r.Air.Above...) && finite(r.Air.StructureAbove...) &&
			finite(r.Air.Doors...) && finite(r.Air.Metal...) && !slices.ContainsFunc(r.Air.Speeds, notPart)
		for a, pressure := range r.Gave {
			good = good && finite(pressure) && (pressure == 0 || r.Opened[a])
		}
		for _, u := range r.AirHandlers {
			good = good && part(u.Speed) && finite(u.Set) && u.Water.check() == nil
		}
		for _, d := range r.Doors {
			good = good && part(d.Speed)
		}
	}
	for i := range s.Loops {
		l := &s.Loops[i]
		if len(l.Flows) != len(m.loops[i].spec.Branches) || !either(len(l.Out), m.loops[i].spec.Pumps) ||
			(m.loops[i].chills == nil) != (len(l.Chillers) == 0) {
			return errOther
		}
		if chills := m.loops[i].chills; chills != nil {
			if len(l.Chillers) != chills.Number {
				return errOther
			}
			for _, c := range l.Chillers {
				good = good && c.Wait >= 0 && c.Wait <= m.loops[i].restart && part(c.Up)
			}
			good = good && finite(l.Chilled) && l.Chilled >= 0
		}
		good = good && finite(l.Coolant.Supply, l.Coolant.Return, l.Held, l.Set, l.Speed) && finite(l.Flows...) &&
			l.Water.check() == nil &&
			l.Running >= 0 && l.Running <= m.loops[i].spec.Pumps && l.Held >= 0
	}
	for _, p := range s.Probes {
		good = good && finite(p.Temperature)
	}
	for _, p := range s.Pods {
		good = good && finite(p.Hall.FloorPush, p.Hall.Floor, p.Owed) && finite(p.Hall.Room...) && finite(p.Late...)
	}
	if !good {
		return errors.New("plant: the state has a number that makes no sense")
	}
	return nil
}

// checkPower looks at what batteries, programs that cap and jobs remember.
func (m *Model) checkPower(s *State) error {
	good := true
	for i, u := range s.Feeds.UPS {
		good = good && (m.feeds[i].ups == nil || part(u.Used) && part(u.Knee) && goodLimit(&u.Limit) &&
			u.Gap >= 0 && finite(u.Gap))
	}
	for i := range s.Capping {
		l, members := &s.Capping[i].Loop, len(m.cappers[i].members)
		if l.Caps == nil {
			continue
		}
		if len(l.Caps) != members || !either(len(l.Next), members) || s.Capping[i].Off {
			return errOther
		}
		good = good && finite(l.Caps...) && finite(l.Next...) && finite(l.Left, l.Low, l.Short) && l.Left >= 0 && l.Low >= 0 &&
			goodWindow(l.Drawn, 1+members)
	}
	for i := range s.Jobs {
		j, longest := &s.Jobs[i], max(m.jobs[i].halves[0], m.jobs[i].halves[1])
		// By another step another job may be played: see take.
		good = good && j.Left >= 0 && j.Left <= longest && (j.Left == 0 || !j.Stopped) &&
			(s.Step != m.step || (j.Left > 0) == (m.jobs[i].played && !j.Stopped))
	}
	if !good {
		return errors.New("plant: the state of a UPS, a job or a program that caps has a number that makes no sense")
	}
	return nil
}

func goodLimit(s *overload.State) bool {
	return finite(s.Since) && s.Since >= 0 && s.Tried >= 0 && goodWindow(s.Loads, 1)
}

func goodWindow(w window.Window, values int) bool {
	for _, span := range w {
		if len(span.Values) != values || !finite(span.Values...) || !finite(span.Seconds) || span.Seconds < 0 {
			return false
		}
	}
	return len(w) > 0
}

func either(n, whole int) bool { return n == 0 || n == whole }

func part(x float64) bool { return x >= 0 && x <= 1 }

func notPart(x float64) bool { return !part(x) }

func storing(u room.Unit) bool { return u.Stores > 0 }

func ramping(u room.Unit) bool { return u.Ramp > 0 }

// byUnitIf is how long a list of a room's state is that has one for each air handler, if any of them is of the kind.
func (h *hall) byUnitIf(kind func(room.Unit) bool) int {
	if slices.ContainsFunc(h.spec.Units, kind) {
		return len(h.spec.Units)
	}
	return 0
}

func finite(numbers ...float64) bool {
	for _, x := range numbers {
		if !(math.Abs(x) < math.Inf(1)) {
			return false
		}
	}
	return true
}

// fits refuses what somebody says of a device that is outside, if it does not fit it.
func (d *device) fits(out *edge.Out) error {
	if d.kind.inside != nil {
		return fmt.Errorf("plant: %s is worked out here, and nobody else says what it does", d.name)
	}
	if len(out.Feeds) != d.kind.cords || len(out.Coolant) != d.kind.circuits {
		return fmt.Errorf("plant: %s has %d cords and %d circuits", d.name, d.kind.cords, d.kind.circuits)
	}
	good := finite(out.Exhaust, out.Shed) && math.Abs(out.Exhaust) <= 1e15 && math.Abs(out.Shed) <= 1e15 && part(out.Speed)
	for _, watts := range out.Feeds {
		good = good && watts >= 0 && watts <= 1e15
	}
	for _, b := range out.Coolant {
		good = good && math.Abs(b.Heat) <= 1e15 && b.Passes >= 0 && b.Passes <= 1 // 60 000 l/min: it was told in l/min
	}
	if !good {
		return fmt.Errorf("plant: %s is told what is no number or above 1e15, a draw below 0, or a passage not from 0 to 1 m3/s",
			d.name)
	}
	return nil
}

// Next returns what a device is given in the next step: the air and coolant that come to it. Whoever works out a device that is
// outside steps it with this, and tells Step what came of it. Both are in the units of package edge, with m3/s for coolant too.
func (m *Model) Next(s State, device int) edge.In {
	d := &m.devices[device]
	return edge.In{Air: s.Devices[device].Air, Coolant: m.coolant(&s, d, make([]edge.Coolant, 0, len(d.branches)))}
}

func (m *Model) coolant(s *State, d *device, to []edge.Coolant) []edge.Coolant {
	for _, b := range d.branches {
		l := &s.Loops[b.loop]
		// A loop that nothing cools gets ever hotter. Package inside takes no more, and says out of range long before.
		to = append(to, edge.Coolant{Temperature: min(l.Coolant.Supply, 1000),
			Stream: edge.Stream{Told: true, Flow: l.Flows[b.at]}})
	}
	return to
}

// water returns what comes to a coil in the next step.
func (m *Model) water(s *State, from supplyOf, fixed Water) exchanger.Fluid {
	if from.loop == none {
		return exchanger.Fluid{Temperature: fixed.Temperature, Flow: float64(fixed.Flow * litre)}
	}
	l := &s.Loops[from.loop]
	return exchanger.Fluid{Temperature: l.Coolant.Supply, Flow: l.Flows[from.at]}
}

// Live tells of each feed whether it has power and gives it.
func (m *Model) Live(s State) []bool {
	return m.tree.Live(s.Feeds, s.On)
}

// Pumps tells of each loop how many of its pumps run: as many as are wanted, or fewer if more than the rest stand or have no
// power.
func (m *Model) Pumps(s State) []int {
	live, run := m.Live(s), make([]int, len(m.loops))
	for i := range run {
		run[i] = len(m.pumps(&s, i, live))
	}
	return run
}

// The names of what there is, in the order of all lists.

// Feeds returns the names of the feeds.
func (m *Model) Feeds() []string { return namesBy(m.feeds, func(f feed) string { return f.name }) }

// PDUs returns the names of the PDUs. Each has a feed of its name, and more for its banks and outlets.
func (m *Model) PDUs() []string {
	return namesBy(m.pdus, func(p pdu) string { return m.feeds[p.inlet].name })
}

// Behind says whether the feed of a name is that of, or has its power through it.
func (m *Model) Behind(feed, of string) bool {
	i, is := m.byFeed[feed]
	for ; is && i != none; i = m.feeds[i].on {
		if m.feeds[i].name == of {
			return true
		}
	}
	return false
}

// Unused returns the names of the feeds on which nothing hangs that could draw: no device, pump, air handler or door, nor
// another feed on which one does. In a plant put together from more than one source that may be a name written wrong.
func (m *Model) Unused() (all []string) {
	used := make([]bool, len(m.feeds))
	var use func(int)
	use = func(feed int) {
		if feed != none && !used[feed] {
			used[feed] = true
			use(m.feeds[feed].on)
			use(m.feeds[feed].other)
		}
	}
	for i := range m.devices {
		for _, feed := range m.devices[i].feeds {
			use(feed)
		}
	}
	for i := range m.loops {
		for _, feed := range slices.Concat(m.loops[i].feeds, m.loops[i].chillOn) {
			use(feed)
		}
	}
	for i := range m.rooms {
		for _, u := range m.rooms[i].units {
			use(u.feed)
		}
	}
	for i := range m.racks {
		if m.racks[i].door != nil {
			use(m.racks[i].feed)
		}
	}
	for i, ok := range used {
		if !ok && !m.feeds[i].within {
			all = append(all, m.feeds[i].name)
		}
	}
	return all
}

// Devices returns the names of the devices. One in a rack has that before its own: r1/n1.
func (m *Model) Devices() []string {
	return namesBy(m.devices, func(d device) string { return d.name })
}

// Rooms returns the names of the rooms.
func (m *Model) Rooms() []string { return namesBy(m.rooms, func(h hall) string { return h.name }) }

// Loops returns the names of the loops.
func (m *Model) Loops() []string { return namesBy(m.loops, func(l circuit) string { return l.name }) }

func namesBy[V any](all []V, name func(V) string) []string {
	names := make([]string, len(all))
	for i := range all {
		names[i] = name(all[i])
	}
	return names
}
