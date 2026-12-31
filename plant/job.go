// SPDX-License-Identifier: Apache-2.0

package plant

import (
	"fmt"
	"math"
	"slices"

	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/feeds"
	"github.com/sineferro/updraft/inside"
)

// job is a load that goes up and down. One that is as short as a step or shorter counts by its mean and by its variance. A longer
// one is played: its devices are high and low by turns, and steps end where it turns.
type job struct {
	name      string
	high, low float64
	halves    [2]float64 // s that it is high and low
	share     float64
	played    bool
}

// JobState is that of a job.
type JobState struct {
	Stopped bool    `json:"stopped,omitempty"`
	Low     bool    `json:"low,omitempty"`
	Left    float64 `json:"left,omitempty"` // s until it turns. 0 for one that counts by its mean
}

func (j *job) begin() JobState {
	if j.played {
		return JobState{Left: j.halves[0]}
	}
	return JobState{}
}

func (j *job) mean() float64 { return float64(j.share*j.high) + float64((1-j.share)*j.low) }

func (c *compiler) jobs() error {
	all, err := each("/jobs", c.plant.Jobs)
	if err != nil {
		return err
	}
	c.m.byJob = indexOf(all)
	for i, e := range all {
		at := "/jobs/" + e.name
		j := job{name: e.name, high: e.spec.High, low: e.spec.Low,
			share: c.or("/jobs/"+e.written+"/share", e.spec.Share, 0.5)}
		switch period := e.spec.Period; {
		case !(period >= 0.001 && period <= 86400):
			return fmt.Errorf("%s/period: from 0.001 s to a day", at)
		case !(j.share >= 0.01 && j.share <= 0.99):
			return fmt.Errorf("%s/share: from 0.01 to 0.99", at)
		case !(j.low >= 0 && j.low < j.high):
			return fmt.Errorf("%s: low is 0 or more, and high is above it", at)
		default:
			j.played = period > c.m.step
			j.halves = [2]float64{float64(j.share * period), float64((1 - j.share) * period)}
		}
		names, err := expandEach(e.spec.Of, e.number)
		if err != nil {
			return fmt.Errorf("%s/of: %w", at, err)
		}
		if len(names) == 0 {
			return fmt.Errorf("%s/of: it runs on no device", at)
		}
		for _, name := range names {
			if err := c.runsOn(i, &j, name); err != nil {
				return fmt.Errorf("%s/of: %w", at, err)
			}
		}
		c.m.jobs = append(c.m.jobs, j)
	}
	return nil
}

func (c *compiler) runsOn(number int, j *job, name string) error {
	i, state := c.m.byDevice[name]
	var parts []int
	if !state || c.m.devices[i].kind.inside != nil {
		var err error
		if i, parts, err = c.m.within(name, "part", func(k *deviceKind) []string { return k.parts }); err != nil {
			return err
		}
	}
	d := &c.m.devices[i]
	if d.job != none && d.job != number {
		return fmt.Errorf("%s has a job already", d.name)
	}
	d.job = number
	for _, part := range parts {
		if slices.Contains(d.works, part) {
			return fmt.Errorf("%s is there twice", name)
		}
		if err := d.kind.loadFits(part, j.high); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		d.works = append(d.works, part)
	}
	return nil
}

// expandEach is Expand for a list, with the number of the entry that it is in.
func expandEach(patterns []string, number string) ([]string, error) {
	var all []string
	for _, pattern := range allNumbered(patterns, number) {
		names, err := Expand(pattern)
		if err != nil {
			return nil, err
		}
		if all = append(all, names...); len(all) > most {
			return nil, fmt.Errorf("it names more than %d", most)
		}
	}
	return all, nil
}

// jobOf returns the job that a device does now, or nil.
func (m *Model) jobOf(s *State, d *device) *job {
	if d.job == none || s.Jobs[d.job].Stopped {
		return nil
	}
	return &m.jobs[d.job]
}

// byMean tells whether a job counts by its mean in a step. At rest all do.
func (j *job) byMean(h float64) bool { return !j.played || math.IsInf(h, 1) }

// now is the load of a job that is played.
func (j *job) now(state JobState) float64 {
	if state.Low {
		return j.low
	}
	return j.high
}

// at returns the loads of a device while its job has a load.
func (k *desk) at(state *DeviceState, d *device, load float64) []float64 {
	k.loads = append(k.loads[:0], state.Loads...)
	for _, part := range d.works {
		k.loads[part] = load
	}
	return k.loads
}

// swung works out a device whose job goes by its mean: what its parts draw high and low, and from that the load that draws the
// mean of both. A cap takes the tops alone, so with one that is less than the mean of the loads. It returns how far the draw from
// each cord departs from the mean of high and low.
func (m *Model) swung(d *device, state *DeviceState, j *job, in inside.Input, use *desk, h float64) (inside.State, inside.Output,
	[]float64, error) {
	kind, from := d.kind, state.Inside
	var next inside.State
	var out inside.Output
	var swing []float64
	passes := 1
	if math.IsInf(h, 1) {
		passes = 8 // as leaks hang on the temperature at rest, which hangs on the mean
	}
	for range passes {
		in.Load = use.at(state, d, j.high)
		_, high, err := kind.inside.Step(from, in, 1)
		if err != nil {
			return next, out, nil, err
		}
		in.Load = use.at(state, d, j.low)
		_, low, err := kind.inside.Step(from, in, 1)
		if err != nil {
			return next, out, nil, err
		}
		swing = make([]float64, len(high.Edge.Feeds))
		for cord := range swing {
			swing[cord] = (high.Edge.Feeds[cord] - low.Edge.Feeds[cord]) / 2
		}
		in.Load = use.at(state, d, j.mean())
		for _, part := range d.works {
			top, bottom := high.Power.Parts[part], low.Power.Parts[part]
			if span := kind.spans[part]; top.Clock < 1 && bottom.Clock == 1 && span > 0 {
				in.Load[part] = j.low + float64(j.share*(top.Watts-bottom.Watts))/span
			}
		}
		if next, out, err = kind.run(from, in, h); err != nil {
			return next, out, nil, err
		}
		from = next
	}
	return next, out, swing, nil
}

// run is a step of the inside of a device, or its rest if h is without end.
func (k *deviceKind) run(from inside.State, in inside.Input, h float64) (inside.State, inside.Output, error) {
	if math.IsInf(h, 1) {
		return k.inside.Rest(in)
	}
	return k.inside.Step(from, in, h)
}

// swayed is what was told for a device outside that has a job: what somebody told is a mean, and goes up and down with the job.
func (j *job) swayed(out edge.Out, state JobState, h float64) (edge.Out, []float64) {
	mean, swing := j.mean(), make([]float64, len(out.Feeds))
	if j.byMean(h) {
		for cord, watts := range out.Feeds {
			swing[cord] = float64(watts*(j.high-j.low)) / float64(2*mean)
		}
		return out, swing
	}
	out.Feeds = slices.Clone(out.Feeds)
	for cord := range out.Feeds {
		out.Feeds[cord] = float64(out.Feeds[cord] * (j.now(state) / mean))
	}
	return out, nil
}

// swings returns how the draws from the feeds go up and down within a step, by job.
func (m *Model) swings(out *Output) []feeds.Swing {
	if len(m.jobs) == 0 {
		return nil
	}
	all := make([]feeds.Swing, len(m.jobs))
	for i, j := range m.jobs {
		// A wave that is +1 for a part p of the time and -1 for the rest has the variance 1 - (2p - 1)^2.
		all[i] = feeds.Swing{Amplitude: make([]float64, len(m.feeds)), Variance: float64(4 * float64(j.share*(1-j.share)))}
	}
	for i := range m.devices {
		d := &m.devices[i]
		for cord, watts := range out.Devices[i].swing {
			all[d.job].Amplitude[d.feeds[cord]] += watts
		}
	}
	return all
}

// jobTurns returns the seconds until a job that is played turns.
func (m *Model) jobTurns(s *State) float64 {
	first := math.Inf(1)
	for i := range m.jobs {
		if m.jobs[i].played && !s.Jobs[i].Stopped {
			first = min(first, s.Jobs[i].Left)
		}
	}
	return first
}

func (m *Model) settleJobs(s *State, h float64) {
	for i := range m.jobs {
		if state := &s.Jobs[i]; m.jobs[i].played && !state.Stopped {
			if state.Left = less(state.Left, h); state.Left == 0 {
				state.Low = !state.Low
				state.Left = m.jobs[i].halves[map[bool]int{true: 1}[state.Low]]
			}
		}
	}
}

// less takes some seconds from what is left, and leaves no crumbs.
func less(left, seconds float64) float64 {
	if left -= seconds; left < instant {
		return 0
	}
	return left
}
