// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/sineferro/updraft/capping"
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/inside"
)

// capper is a program that holds a group under a limit.
type capper struct {
	name    string
	feed    int // whose draw it holds, or none for that of its members
	limit   float64
	loop    *capping.Loop
	members []member
}

// member is a device that a program may cap.
type member struct {
	device int
	cords  []int // those that the limit is of
}

// place is where a device is a member.
type place struct{ capper, member int }

// CappingState is that of a program that caps devices.
type CappingState struct {
	Off  bool          `json:"off,omitempty"`
	Loop capping.State `json:"loop"` // without caps until its first step, which begins it
}

func (c *compiler) cappingKind(name string) (capping.Spec, error) {
	at := "/kinds/capping/" + name
	k, ok := c.plant.Kinds.Capping[name]
	if !ok {
		return capping.Spec{}, fmt.Errorf("%s: there is no such kind", at)
	}
	if k.Delay == nil {
		return capping.Spec{}, fmt.Errorf("%s/delay: it has to be said how long it takes until devices draw less", at)
	}
	s := capping.Spec{Limit: 1, Cut: c.or(at+"/cut", k.Cut, 0.97), Target: c.or(at+"/target", k.Target, 0.95),
		Release: c.or(at+"/release", k.Release, 0.9), Window: c.or(at+"/window", k.Window, 7), Delay: *k.Delay,
		Hold: c.or(at+"/hold", k.Hold, 30), Raise: c.or(at+"/raise", k.Raise, 0.05)}
	if !(s.Window >= 0.1 && s.Window <= 3600) {
		return s, fmt.Errorf("%s/window: from 0.1 s to an hour", at)
	}
	some := s
	some.Members = []capping.Member{{Weight: 1, Most: 1}}
	if _, err := capping.New(some); err != nil {
		return s, fmt.Errorf("%s: %w", at, err)
	}
	return s, nil
}

func (c *compiler) cappings() error {
	all, err := each("/capping", c.plant.Capping)
	if err != nil {
		return err
	}
	c.m.byCapper = indexOf(all)
	for i, e := range all {
		made, err := c.capper(e)
		if err != nil {
			return fmt.Errorf("/capping/%s%w", e.name, err)
		}
		for n, m := range made.members {
			c.m.devices[m.device].capped = append(c.m.devices[m.device].capped, place{i, n})
		}
		c.m.cappers = append(c.m.cappers, made)
	}
	return nil
}

func (c *compiler) capper(e entry[Capping]) (capper, error) {
	made := capper{name: e.name, limit: e.spec.Limit}
	spec, err := c.cappingKind(e.spec.Kind)
	if err != nil {
		return made, fmt.Errorf(": %w", err)
	}
	if made.feed, err = c.m.byFeed.findOr("feed", numbered(e.spec.Feed, e.number), none); err != nil {
		return made, fmt.Errorf("/feed: %w", err)
	}
	if made.limit == 0 && made.feed != none {
		made.limit = c.m.feeds[made.feed].rating
	}
	if !(made.limit > 0) {
		return made, errors.New("/limit: above 0. Only that of a feed with a breaker may be left out")
	}
	if made.members, err = c.members(made.feed, e); err != nil {
		return made, fmt.Errorf("/of: %w", err)
	}
	spec.Limit = made.limit
	for _, m := range made.members {
		between, err := c.rangeOf(m, e)
		if err != nil {
			return made, err
		}
		spec.Members = append(spec.Members, between)
	}
	if made.loop, err = capping.New(spec); err != nil {
		return made, fmt.Errorf(": %w", err)
	}
	return made, nil
}

// members returns the devices of a group, each with the cords that hang on the feed of the limit.
func (c *compiler) members(feed int, e entry[Capping]) ([]member, error) {
	names, err := expandEach(e.spec.Of, e.number)
	if err != nil {
		return nil, err
	}
	picked := make([]bool, len(c.m.devices))
	for _, name := range names {
		if i, ok := c.m.byDevice[name]; ok {
			picked[i] = true
			continue
		}
		if _, ok := c.m.byRack[name]; !ok {
			return nil, fmt.Errorf("there is no rack or device %q", name)
		}
		for i := range c.m.devices {
			picked[i] = picked[i] || strings.HasPrefix(c.m.devices[i].name, name+"/")
		}
	}
	var all []member
	hang := c.m.hangOn(feed)
	for i := range c.m.devices {
		if len(names) > 0 && !picked[i] || len(names) == 0 && feed == none {
			continue
		}
		m := member{device: i}
		for cord, on := range c.m.devices[i].feeds {
			if feed == none || hang[on] {
				m.cords = append(m.cords, cord)
			}
		}
		if len(m.cords) > 0 {
			all = append(all, m)
		} else if len(names) > 0 {
			return nil, fmt.Errorf("%s does not hang on that feed", c.m.devices[i].name)
		}
	}
	if len(all) == 0 {
		return nil, errors.New("it has no device")
	}
	return all, nil
}

// hangOn tells of each feed whether it is the one named or hangs on it, by either side of a switch.
func (m *Model) hangOn(feed int) []bool {
	is, seen := make([]bool, len(m.feeds)), make([]bool, len(m.feeds))
	var look func(int) bool
	look = func(f int) bool {
		if f == none {
			return false
		}
		if !seen[f] {
			seen[f] = true
			on, other := look(m.feeds[f].on), look(m.feeds[f].other)
			is[f] = f == feed || on || other
		}
		return is[f]
	}
	for f := range m.feeds {
		look(f)
	}
	return is
}

// rangeOf returns between what a device can be capped. A cut is shared by that: all give the same part of what they have to give.
func (c *compiler) rangeOf(m member, e entry[Capping]) (capping.Member, error) {
	d, member := &c.m.devices[m.device], capping.Member{}
	if d.kind.inside != nil {
		member.Floor, member.Most = c.m.lowest(d, m.cords)
	} else {
		if e.spec.Most == nil {
			return member, fmt.Errorf("/most: %s is outside, so its most has to be said", d.name)
		}
		member.Most = *e.spec.Most
		if e.spec.Floor == nil {
			c.or("/capping/"+e.written+"/floor", nil, 0)
		}
	}
	if e.spec.Floor != nil {
		member.Floor = *e.spec.Floor
	}
	if !(member.Floor >= 0 && member.Floor < member.Most) {
		return member, fmt.Errorf("/floor: %s draws at least %.6g and at most %.6g W, and cannot be capped", d.name,
			member.Floor, member.Most)
	}
	member.Weight = member.Most - member.Floor
	return member, nil
}

// lowest returns what a device draws from some cords alone with all of its load, or with that of its job if it is higher: capped
// as low as it goes, and without a cap. Its fans are taken at full speed, as that is the most that they may come to.
func (m *Model) lowest(d *device, cords []int) (floor, most float64) {
	k := d.kind
	in := inside.Input{PartOn: k.yes[:len(k.parts)], MoverOn: k.yes[:len(k.fans)], SupplyOn: make([]bool, len(k.cordOf)),
		Load: make([]float64, len(k.parts)), Cap: make([]float64, len(k.parts)), Speed: slices.Repeat([]float64{1}, len(k.fans)),
		Edge: edge.In{Air: edge.Air{Temperature: 22, Sensor: 22}, Coolant: make([]edge.Coolant, k.circuits)}}
	for n, cord := range k.cordOf {
		in.SupplyOn[n] = slices.Contains(cords, cord)
	}
	for part, name := range k.parts {
		if in.Load[part] = 1; k.watts[part] {
			in.Load[part] = d.loads[name]
			if d.job != none && slices.Contains(d.works, part) {
				in.Load[part] = max(in.Load[part], m.jobs[d.job].high)
			}
		}
	}
	for i := range in.Edge.Coolant {
		in.Edge.Coolant[i] = edge.Coolant{Temperature: 22, Stream: edge.Stream{Told: true}}
	}
	draw := func() (sum float64) {
		_, out, err := k.inside.Step(k.inside.Start(22), in, 1)
		if err != nil {
			return math.NaN()
		}
		for _, watts := range out.Edge.Feeds {
			sum += watts
		}
		return sum
	}
	floor = draw()
	copy(in.Cap, k.noCap)
	return floor, draw()
}

// bound is a cap at some of the cords of a device.
type bound struct {
	cords []int
	watts float64
}

// bounds returns the caps that are in force on a device.
func (m *Model) bounds(d *device, state *DeviceState, caps [][]float64) (all []bound) {
	all = state.bounds[:len(state.bounds):len(state.bounds)]
	for _, at := range d.capped {
		if of := caps[at.capper]; of != nil && !math.IsInf(of[at.member], 1) {
			all = append(all, bound{m.cappers[at.capper].members[at.member].cords, of[at.member]})
		}
	}
	return all
}

// capsOf returns the caps that each program has in force, by member, nil for one that is off.
func (m *Model) capsOf(s *State) [][]float64 {
	caps := make([][]float64, len(m.cappers))
	for i := range m.cappers {
		if s.Capping[i].Loop.Caps != nil {
			caps[i] = m.cappers[i].loop.Caps(s.Capping[i].Loop)
		}
	}
	return caps
}

// whole returns what a device may draw from all of its cords, as long as it shares its draw between them as it does now, and
// +Inf for a device without a cap. One that draws nothing is taken to share evenly.
func whole(bounds []bound, feeds []float64) float64 {
	least, all := math.Inf(1), sum(feeds)
	for _, b := range bounds {
		if part := sumOf(feeds, b.cords); part > 0 {
			least = min(least, float64(b.watts*(all/part)))
		} else if all == 0 {
			least = min(least, float64(b.watts*float64(len(feeds)))/float64(len(b.cords)))
		}
	}
	return least
}

func sum(all []float64) (sum float64) {
	for _, x := range all {
		sum += x
	}
	return sum
}

func sumOf(all []float64, which []int) (sum float64) {
	for _, i := range which {
		sum += all[i]
	}
	return sum
}

// Cap returns the watts that a device that is outside may draw from now on from all of its cords, as those of its last step
// share it, and +Inf if no program of the plant caps it. Of two programs the lower cap holds. Whoever works the device out hands
// that on to it, and Step does not check that it obeys. The delay of the program is over by then: a device that takes long to
// settle needs a kind with a shorter one. For a device that is worked out here it is +Inf too, as Step caps that itself.
func (m *Model) Cap(s State, device int) float64 {
	d := &m.devices[device]
	if d.kind.inside != nil {
		return math.Inf(1)
	}
	return whole(m.bounds(d, &s.Devices[device], m.capsOf(&s)), s.Devices[device].Told.Feeds)
}

// held caps the parts of a device so that its cords draw no more than they may. It takes from each part the same share of what
// that draws above its lowest, and tries again a few times, as less is lost and the fans draw on. in has the caps after it.
func (k *deviceKind) held(from inside.State, in *inside.Input, bounds []bound) error {
	_, out, err := k.inside.Step(from, *in, 1)
	if err != nil {
		return err
	}
	may := whole(bounds, out.Edge.Feeds)
	if may >= sum(out.Edge.Feeds) {
		return nil
	}
	free, floor := make([]float64, len(k.parts)), make([]float64, len(k.parts))
	for i, p := range out.Power.Parts {
		free[i], floor[i] = p.Watts, min(p.Watts, k.floors[i])
	}
	own := in.Cap
	most, least := sum(free), sum(floor)
	if !(most > least) {
		return nil
	}
	for now, pass := most, 0; pass < 4; pass++ {
		next := min(max(now+may-sum(out.Edge.Feeds), least), most)
		if math.Abs(next-now) <= float64(1e-4*most) {
			break
		}
		now = next
		part := (now - least) / (most - least)
		in.Cap = slices.Clone(own)
		for i := range in.Cap {
			if free[i] > floor[i] && part < 1 {
				in.Cap[i] = floor[i] + float64((free[i]-floor[i])*part)
			}
		}
		if _, out, err = k.inside.Step(from, *in, 1); err != nil {
			return err
		}
	}
	return nil
}

// CappingOutput is what a program that caps devices has read, as the mean of a step.
type CappingOutput struct{ Watts float64 }

// readings returns what each program reads: the draw that its limit is of, and that of each member.
func (m *Model) readings(now []feeds.Now, out *Output) (totals []float64, drawn [][]float64) {
	totals, drawn = make([]float64, len(m.cappers)), make([][]float64, len(m.cappers))
	for i := range m.cappers {
		c := &m.cappers[i]
		for _, member := range c.members {
			drawn[i] = append(drawn[i], sumOf(out.Devices[member.device].Out.Feeds, member.cords))
		}
		switch {
		case c.feed == none:
			totals[i] = sum(drawn[i])
		case m.feeds[c.feed].ups != nil:
			totals[i] = now[c.feed].Given // the limit of a UPS is of what it gives
		default:
			totals[i] = now[c.feed].Drawn
		}
	}
	return totals, drawn
}

// settleCapping takes over what h seconds of the readings did to each program.
func (m *Model) settleCapping(s *State, now []feeds.Now, h float64, out *Output) {
	totals, drawn := m.readings(now, out)
	at := m.Seconds(*s)
	out.Capping = make([]CappingOutput, len(m.cappers))
	for i := range m.cappers {
		out.Capping[i].Watts = totals[i]
		state, name := &s.Capping[i], m.cappers[i].name
		if state.Off {
			continue
		}
		loop := m.cappers[i].loop
		before := state.Loop
		state.Loop = loop.Step(state.Loop, totals[i], drawn[i], h)
		if was, now := caps(loop, before), caps(loop, state.Loop); (was == 0) != (now == 0) {
			out.note(at, map[bool]What{true: CappingCaps, false: CappingClear}[now > 0], name)
		}
		if before.Short == 0 && state.Loop.Short > 0 {
			out.note(at, CappingShort, name)
		}
	}
}

// caps counts the devices that are capped.
func caps(loop *capping.Loop, s capping.State) (n int) {
	for _, watts := range loop.Caps(s) {
		if !math.IsInf(watts, 1) {
			n++
		}
	}
	return n
}

// restCapping has each program that is on see the plant at its rest, where nothing is capped.
func (m *Model) restCapping(s *State, now []feeds.Now, out *Output) {
	m.beginCapping(s, now, out)
	totals, _ := m.readings(now, out)
	out.Capping = make([]CappingOutput, len(m.cappers))
	for i := range m.cappers {
		out.Capping[i].Watts = totals[i]
	}
}

// beginCapping begins each program that has no history, with what it reads first, and returns after how many seconds one
// decides something or its caps are in force.
func (m *Model) beginCapping(s *State, now []feeds.Now, out *Output) float64 {
	totals, drawn := m.readings(now, out)
	first := math.Inf(1)
	for i := range m.cappers {
		state := &s.Capping[i]
		if state.Off {
			continue
		}
		if state.Loop.Caps == nil {
			state.Loop = m.cappers[i].loop.Rest(totals[i], drawn[i])
		}
		first = min(first, m.cappers[i].loop.ChangesIn(state.Loop, totals[i]))
	}
	return first
}
