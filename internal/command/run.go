// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/spf13/cobra"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/scenario"
)

func runCommand() *cobra.Command {
	var asJSON bool
	var series string
	var of []string
	var step time.Duration
	var from source
	cmd := &cobra.Command{Use: "run --roost DIR PLANT SCENARIO",
		Short: "Run a scenario on a plant, and print what happens and when",
		Long: `Take a plant of a roost to its rest, do what the scenario says at its times, and print what happens. A breaker has
the instant in which it opens, as have a supply, a UPS, a transfer switch, a generator, a program that caps and a device that
goes dark, and all else has the end of the step in which it was so. At the end comes a table as that of rest.
A time in which air gets warm is worth little: see the line below what happened. From room/out-of-range to room/in-range
there is no answer for that room.

With --step the plant goes in longer or shorter steps than one second. Longer ones, as 10s or 1m, take less work and are
coarser. A coolant loop may hold its plant to shorter ones.

With --series a series is printed in place of that: a line for each time that the scenario names by every. It has all
feeds with the banks of PDUs, programs that cap, rooms, loops and probes, and of each device that --of names its inlet,
what the sensor there shows, its watts and what the sensors of its parts show. The units are those of the status of a plant.`,
		Args: cobra.ExactArgs(2)}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print what happens, and how it ends, as JSON")
	cmd.Flags().StringVar(&series, "series", "", "print a series, as csv or json, which has an object on each line")
	cmd.Flags().StringSliceVar(&of, "of", nil, "a device to have in the series, as r1/n1")
	cmd.Flags().DurationVar(&step, "step", 0, "the longest step, 1ms to 1h, in place of that of the plant")
	from.flag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		w := cmd.OutOrStdout()
		var length *float64
		if cmd.Flags().Changed("step") {
			length = new(step.Seconds())
		}
		switch {
		case series != "" && series != "csv" && series != "json":
			return exitcode.Usagef("--series is csv or json")
		case series != "" && asJSON:
			return exitcode.Usagef("--series and --json exclude each other")
		case series == "" && len(of) > 0:
			return exitcode.Usagef("--of is for a --series")
		case length != nil && (step < time.Millisecond || step > time.Hour):
			return exitcode.Usagef("--step is from 1ms to 1h")
		}
		l, err := from.read(args[0], length)
		if err != nil {
			return err
		}
		m := l.m
		story, err := scenario.Read(args[1])
		if err != nil {
			return exitcode.Usage.Of(err)
		}
		for _, name := range of {
			if !slices.Contains(m.Devices(), name) {
				return exitcode.Usagef("--of: there is no device %q", name)
			}
		}
		r := runner{m: m, path: args[1], scenario: story}
		if series != "" {
			lines := &sampler{of: of, json: series == "json", to: w, csv: csv.NewWriter(w)}
			if err := r.run(cmd, lines.line); err != nil {
				return err
			}
			lines.csv.Flush()
			return lines.csv.Error()
		}
		if err := r.run(cmd, nil); err != nil {
			return err
		}
		if asJSON {
			st, err := m.Status(r.state, r.out)
			if err != nil {
				return err
			}
			return writeJSON(w, map[string]any{"happened": append([]happening{}, r.happened...), "status": st,
				"numbers": m.Origins(),
				"filled":  l.filled})
		}
		return r.print(w, l)
	}
	return cmd
}

// happening is an act or an event.
type happening struct {
	plant.Event
	Act bool     `json:"act,omitempty"` // the scenario did it
	To  *float64 `json:"to,omitempty"`
}

type runner struct {
	m        *plant.Model
	path     string
	scenario scenario.Scenario
	state    plant.State
	out      plant.Output
	happened []happening
}

// run takes the plant through the scenario, and gives each sample to line if there is one.
func (r *runner) run(cmd *cobra.Command, line func(plant.Status) error) error {
	// All acts are tried first, so that a slip in the last one does not show after a long run.
	start := r.m.Start(begins)
	for i, a := range r.scenario.Acts {
		if _, err := r.m.Act(start, a.Act); err != nil {
			return exitcode.Usage.Of(fmt.Errorf("%s: /acts/%d: %w", r.path, i, err))
		}
	}
	var err error
	if at := r.scenario.StartsAt; at != nil {
		r.state = r.m.Start(*at)
	} else if r.state, r.out, err = rest(r.m); err != nil {
		return err
	}
	r.note(r.out.Events)
	if line != nil && r.scenario.StartsAt == nil { // a start has no output yet
		if err := r.tell(line, r.state, r.out); err != nil {
			return err
		}
	}
	acts, every, lasts := r.scenario.Acts, r.scenario.Every.Duration, r.scenario.Lasts.Duration
	for next := every; ; {
		if err := cmd.Context().Err(); err != nil {
			return err
		}
		until := min(next, lasts)
		if len(acts) > 0 {
			until = min(until, acts[0].At.Duration)
		}
		cuts := until == lasts || len(acts) > 0 && until == acts[0].At.Duration
		if err := r.forward(cmd.Context(), until.Seconds(), cuts); err != nil {
			return err
		}
		if until == next {
			if err := r.sample(until.Seconds(), line); err != nil {
				return err
			}
			next += every
		}
		for ; len(acts) > 0 && acts[0].At.Duration == until; acts = acts[1:] {
			if r.state, err = r.m.Act(r.state, acts[0].Act); err != nil {
				return exitcode.Usage.Of(fmt.Errorf("%s: %w", r.path, err))
			}
			event := plant.Event{At: until.Seconds(), What: plant.What(acts[0].Do), Of: acts[0].Of}
			r.happened = append(r.happened, happening{event, true, acts[0].To})
		}
		if until == lasts {
			return nil
		}
	}
}

// soon is a time in seconds that is too short to step through.
const soon = 1e-6

// forward takes the plant to a time, or only to the end of the last of its steps before that, as a step that is cut has another
// result.
func (r *runner) forward(ctx context.Context, until float64, cuts bool) error {
	left := until - r.m.Seconds(r.state)
	if !cuts {
		left = r.m.WholeSteps(r.state, left)
	}
	for left >= soon {
		h := left
		if hour := r.m.WholeSteps(r.state, 3600); hour > 0 { // so that a signal ends a long one
			h = min(left, hour)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		if r.state, r.out, err = r.m.Step(r.state, nil, h); err != nil {
			return err
		}
		r.note(r.out.Events)
		left -= h
	}
	return nil
}

// sample gives a line of the plant at a time. What is within a step it looks up beside the run, which goes on from where it was.
func (r *runner) sample(at float64, line func(plant.Status) error) error {
	if line == nil {
		return nil
	}
	state, out := r.state, r.out
	if left := at - r.m.Seconds(state); left >= soon {
		var err error
		if state, out, err = r.m.Step(state, nil, left); err != nil {
			return err
		}
	}
	return r.tell(line, state, out)
}

func (r *runner) tell(to func(plant.Status) error, s plant.State, out plant.Output) error {
	st, err := r.m.Status(s, out)
	if err != nil {
		return err
	}
	return to(st)
}

func (r *runner) note(events []plant.Event) {
	for _, e := range events {
		r.happened = append(r.happened, happening{Event: e})
	}
}

// table has what happened, things alike at one time on one line.
func (r *runner) table() table {
	rows := table{{"AT", "WHAT", "OF"}}
	for i := 0; i < len(r.happened); {
		h := r.happened[i]
		var of []string
		for ; i < len(r.happened) && r.happened[i].At == h.At && r.happened[i].What == h.What && r.happened[i].Act == h.Act; i++ {
			one := r.happened[i].Of
			if r.happened[i].What == plant.AisleBurst {
				one += " at " + fixed(r.happened[i].Pressure, 2) + " Pa"
			}
			of = append(of, one)
			if h.Act {
				i++
				break
			}
		}
		const some = 3
		text := strings.Join(of, ", ")
		if len(of) > some+1 {
			text = fmt.Sprintf("%s and %d more", strings.Join(of[:some], ", "), len(of)-some)
		}
		what := string(h.What)
		if h.Act {
			what = "> " + what
			if h.To != nil {
				text += " to " + number(*h.To)
			}
		}
		rows = append(rows, []string{clock(h.At), what, text})
	}
	return rows
}

// print writes what happened and how it ended.
func (r *runner) print(w io.Writer, l loaded) error {
	if err := r.table().write(w); err != nil {
		return err
	}
	if len(r.m.Rooms()) > 0 {
		if _, err := fmt.Fprint(w, "\nDo not plan by the times in which air gets warm. They hang on leaks and stored heat that",
			" few halls know,\nand were off by many times against real rooms.\n"); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(w, "\nAfter %s:\n\n", r.scenario.Lasts); err != nil {
		return err
	}
	if err := r.tell(func(st plant.Status) error { return status(w, st) }, r.state, r.out); err != nil {
		return err
	}
	_, err := fmt.Fprintf(w, "\n%s\n", numbers(l))
	return err
}

// sampler writes the lines of a series.
type sampler struct {
	of     []string
	json   bool
	to     io.Writer
	csv    *csv.Writer
	header []string
}

func (s *sampler) line(st plant.Status) error {
	values := map[string]float64{"seconds": st.Seconds}
	for name, f := range st.Feeds {
		if f.PDU != "" && f.Breaker == nil {
			continue
		}
		values["feeds/"+name+"/watts"] = f.Watts
		for _, l := range f.Three {
			values["feeds/"+name+"/"+l.Line+"/load"] = l.Load
			if l.Amps != nil {
				values["feeds/"+name+"/"+l.Line+"/amps"] = *l.Amps
			}
		}
		if f.Amps != nil {
			values["feeds/"+name+"/amps"] = *f.Amps
		}
		if f.Breaker != nil {
			values["feeds/"+name+"/early"], values["feeds/"+name+"/late"] = f.Breaker.Early, f.Breaker.Late
		}
	}
	for name, f := range st.Feeds {
		if f.UPS != nil {
			values["feeds/"+name+"/charge"] = f.UPS.Charge
		}
		if f.Transfer != nil {
			values["feeds/"+name+"/onOther"] = 0
			if f.Transfer.Other {
				values["feeds/"+name+"/onOther"] = 1
			}
		}
		if f.Generator != nil {
			values["feeds/"+name+"/runs"] = 0
			if f.Generator.Runs {
				values["feeds/"+name+"/runs"] = 1
			}
		}
	}
	for name, c := range st.Capping {
		values["capping/"+name+"/watts"], values["capping/"+name+"/capped"] = c.Watts, float64(c.Capped)
	}
	for name, r := range st.Rooms {
		values["rooms/"+name+"/temperature"], values["rooms/"+name+"/outOfRange"] = r.Temperature, 0
		if r.OutOfRange {
			values["rooms/"+name+"/outOfRange"] = 1
		}
		for aisle, a := range r.Aisles {
			at := "rooms/" + name + "/" + aisle
			values[at+"/temperature"], values[at+"/pressure"] = a.Temperature, a.Pressure
		}
		for unit, u := range r.AirHandlers {
			values["rooms/"+name+"/"+unit+"/supply"], values["rooms/"+name+"/"+unit+"/watts"] = u.Supply, u.Watts
		}
	}
	for name, l := range st.Loops {
		at := "loops/" + name
		values[at+"/supply"], values[at+"/return"], values[at+"/flow"], values[at+"/watts"] = l.Supply, l.Return, l.Flow, l.Watts
	}
	for name, l := range st.Loops {
		if l.Chillers != nil {
			run := cooling(l.Chillers)
			values["loops/"+name+"/chillers"], values["loops/"+name+"/chillerWatts"] = float64(run), *l.ChillerWatts
		}
	}
	for name, p := range st.Probes {
		values["probes/"+name] = math.NaN()
		for _, value := range []*float64{p.Temperature, p.Pressure, p.Flow} {
			if value != nil {
				values["probes/"+name] = *value
			}
		}
	}
	for _, name := range s.of {
		d := st.Devices[name]
		values[name+"/watts"], values[name+"/inlet"], values[name+"/inletSensor"] = d.Watts, d.Inlet, d.InletSensor
		if d.Flow != nil {
			values[name+"/flow"] = *d.Flow
		}
		for part, at := range d.Parts {
			column := name + "/" + part
			if _, taken := values[column]; taken { // a part may be called flow
				column = name + "/parts/" + part
			}
			values[column] = at
		}
	}
	if s.json { // which has no word for what is not read
		maps.DeleteFunc(values, func(_ string, v float64) bool { return math.IsNaN(v) })
		return writeJSON(s.to, values)
	}
	if s.header == nil {
		delete(values, "seconds")
		s.header = append([]string{"seconds"}, slices.SortedFunc(maps.Keys(values), plant.Natural)...)
		values["seconds"] = st.Seconds
		if err := s.csv.Write(s.header); err != nil {
			return err
		}
	}
	row := make([]string, len(s.header))
	for i, column := range s.header {
		if v := values[column]; !math.IsNaN(v) {
			row[i] = number(v)
		}
	}
	return s.csv.Write(row)
}
