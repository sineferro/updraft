// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/sineferro/libhootl/clock/duration"

	"github.com/sineferro/updraft/plant"
)

// table is rows of cells.
type table [][]string

func (t table) write(w io.Writer) error {
	var text strings.Builder
	to := tabwriter.NewWriter(&text, 0, 0, 2, ' ', 0)
	for _, row := range t {
		fmt.Fprintln(to, strings.Join(row, "\t"))
	}
	if err := to.Flush(); err != nil {
		return err
	}
	for line := range strings.Lines(text.String()) {
		if _, err := fmt.Fprintln(w, strings.TrimRight(line, " \n")); err != nil {
			return err
		}
	}
	return nil
}

func number(x float64) string    { return strconv.FormatFloat(x, 'g', 6, 64) }
func tenths(x float64) string    { return fixed(x, 1) }
func kilowatts(x float64) string { return fixed(x/1000, 1) }
func percent(x float64) string   { return fixed(float64(100*x), 0) + " %" }

// fixed writes a number with some digits after the point, and no minus before a zero.
func fixed(x float64, digits int) string {
	text := strconv.FormatFloat(x, 'f', digits, 64)
	if strings.Trim(text, "-0.") == "" {
		return strings.TrimPrefix(text, "-")
	}
	return text
}

// clock writes seconds as people do, to a tenth.
func clock(seconds float64) string {
	return duration.Of(time.Duration(float64(seconds * 1e9)).Round(time.Second / 10)).String()
}

// status writes what goes on in a plant: all feeds, rooms and loops, and of the devices of each room or rack the one that has it
// worst.
func status(w io.Writer, st plant.Status) error {
	for i, t := range tables(st) {
		if i > 0 {
			fmt.Fprintln(w)
		}
		if err := t.write(w); err != nil {
			return err
		}
	}
	for _, line := range unanswered(st) {
		if _, err := fmt.Fprintf(w, "\n%s\n", line); err != nil {
			return err
		}
	}
	return nil
}

// unanswered has a line for each room that the equations have no answer for.
func unanswered(st plant.Status) (lines []string) {
	for _, name := range names(st.Rooms) {
		if st.Rooms[name].OutOfRange {
			lines = append(lines, name+" is out of range: a closed aisle gets no air, or air is beyond -40 to 100 C. "+
				"What is told of it is no answer.")
		}
	}
	return lines
}

// tables returns those of what goes on in a plant that have a line.
func tables(st plant.Status) (all []table) {
	feeds := table{{"FEED", "kW", "LOAD", "OPENS EARLY", "LATE"}}
	for _, name := range names(st.Feeds) {
		f := st.Feeds[name]
		if f.PDU != "" {
			continue
		}
		row := []string{name, kilowatts(f.Watts)}
		if b := f.Breaker; b != nil {
			load := percent(b.Load)
			if b.Warms != nil {
				load += " as " + percent(*b.Warms)
			}
			row = append(row, load, opens(b, b.OpensEarly), opens(b, b.OpensLate))
		}
		if !f.Live {
			row = append(row[:1], "dark")
			if f.Breaker != nil && f.Breaker.Open {
				row[1] = "open"
			}
		}
		feeds = append(feeds, row)
	}
	pdus := table{{"PDU", "kW", "BANKS", "OUTLETS IN USE", "SWITCHED OFF", "AMPERES"}}
	for _, name := range names(st.PDUs) {
		p := st.PDUs[name]
		used, off, banks := 0, 0, []string{}
		for _, o := range p.Outlets {
			if o.Of != "" {
				used++
			}
			if !o.On {
				off++
			}
		}
		for _, b := range p.Banks {
			switch {
			case b.Breaker != nil && b.Breaker.Open:
				banks = append(banks, "open")
			case !b.Live:
				banks = append(banks, "dark")
			case b.Breaker == nil:
				banks = append(banks, kilowatts(b.Watts)+" kW")
			default:
				banks = append(banks, percent(b.Breaker.Load))
			}
		}
		row := []string{name, kilowatts(st.Feeds[name].Watts), strings.Join(banks, ", "),
			fmt.Sprintf("%d of %d", used, len(p.Outlets))}
		switches := ""
		if off > 0 {
			switches = strconv.Itoa(off)
		}
		pdus = append(pdus, append(row, switches, amperes(st.Feeds[name].Lines)))
	}
	backups := table{{"UPS", "kW", "ON", "CHARGE", "BRIDGES"}}
	for _, name := range names(st.Feeds) {
		f := st.Feeds[name]
		if f.UPS == nil {
			continue
		}
		on, bridges := "feed", "for ever"
		switch {
		case f.UPS.Off:
			on = "off"
		case f.UPS.OnBattery && !f.Live:
			on = "dark"
		case f.UPS.OnBattery:
			on = "battery"
		}
		if s := f.UPS.Bridges; s != nil {
			bridges = clock(*s)
		} else if f.UPS.Off {
			bridges = ""
		}
		backups = append(backups, []string{name, kilowatts(f.UPS.Gives), on, percent(f.UPS.Charge), bridges})
	}
	switches, generators := table{{"TRANSFER", "ON"}}, table{{"GENERATOR", "kW"}}
	for _, name := range names(st.Feeds) {
		f := st.Feeds[name]
		if f.Transfer != nil {
			switches = append(switches, []string{name, f.Transfer.On})
		}
		if g := f.Generator; g != nil {
			does := "stands"
			if g.Runs {
				does = kilowatts(f.Watts)
			} else if g.Starts != nil {
				does = "starts in " + clock(*g.Starts)
			}
			generators = append(generators, []string{name, does})
		}
	}
	cappers := table{{"CAPPING", "kW", "LIMIT kW", "CAPPED", "SHORT kW"}}
	for _, name := range names(st.Capping) {
		c := st.Capping[name]
		row := []string{name, kilowatts(c.Watts), kilowatts(c.Limit), strconv.Itoa(c.Capped)}
		if c.Off {
			row[3] = "off"
		}
		if c.Short > 0 {
			row = append(row, kilowatts(c.Short))
		}
		cappers = append(cappers, row)
	}
	jobs := table{{"JOB", "LOAD"}}
	for _, name := range names(st.Jobs) {
		load := "stopped"
		if j := st.Jobs[name]; j.Runs {
			load = number(j.Load)
		}
		jobs = append(jobs, []string{name, load})
	}
	rooms := table{{"ROOM", "C", "PRESSURE Pa", "FLOW m3/s", "RETURN C", "kW"}}
	for _, name := range names(st.Rooms) {
		r := st.Rooms[name]
		rooms = append(rooms, []string{name, tenths(r.Temperature)})
		for _, aisle := range names(r.Aisles) {
			a := r.Aisles[aisle]
			rooms = append(rooms, []string{"  " + aisle, tenths(a.Temperature), tenths(a.Pressure)})
		}
		for _, unit := range names(r.AirHandlers) {
			u := r.AirHandlers[unit]
			rooms = append(rooms, []string{"  " + unit, tenths(u.Supply), "", fixed(u.Flow, 2), tenths(u.Return),
				kilowatts(u.Watts)})
		}
	}
	loops := table{{"LOOP", "SUPPLY C", "RETURN C", "FLOW l/min", "PUSH kPa", "PUMPS", "kW"}}
	for _, name := range names(st.Loops) {
		l := st.Loops[name]
		loops = append(loops, []string{name, tenths(l.Supply), tenths(l.Return), tenths(l.Flow), tenths(l.Push),
			percent(l.Speed), kilowatts(l.Watts)})
	}
	chillers := table{{"CHILLERS OF", "COOL", "DRAW kW"}}
	for _, name := range names(st.Loops) {
		if l := st.Loops[name]; l.Chillers != nil {
			chillers = append(chillers, []string{name, strconv.Itoa(cooling(l.Chillers)), kilowatts(*l.ChillerWatts)})
		}
	}
	probes := table{{"PROBE", "C", "AT"}}
	for _, name := range names(st.Probes) {
		p, reads := st.Probes[name], "none"
		switch {
		case p.Temperature != nil:
			reads = tenths(*p.Temperature)
		case p.Pressure != nil:
			reads = tenths(*p.Pressure) + " Pa"
		case p.Flow != nil:
			reads = strconv.FormatFloat(*p.Flow, 'f', 3, 64) + " m3/s"
		}
		at := p.At
		if p.Side != "" {
			at += " " + p.Side
		}
		if p.RU != 0 {
			at += " U" + strconv.Itoa(p.RU)
		}
		probes = append(probes, []string{name, reads, at})
	}
	for _, t := range []table{feeds, pdus, switches, generators, backups, cappers, jobs, rooms, loops, chillers, racks(st),
		probes} {
		if len(t) > 1 {
			all = append(all, t)
		}
	}
	return all
}

func opens(b *plant.BreakerStatus, seconds *float64) string {
	switch {
	case b.OutsidePoints:
		return "not known"
	case seconds == nil:
		return "never"
	}
	return clock(*seconds)
}

// racks has a line for each rack and for each device in none, or for some in a row that are alike, with the
// warmest inlet, the least flow and the hottest part.
func racks(st plant.Status) table {
	t := table{{"RACK", "kW", "INLET C", "FLOW", "BEHIND C", "DOOR kW", "HOTTEST PART", "C"}}
	type sum struct {
		watts, inlet, flow, hottest float64
		part                        string
		air                         bool
	}
	sums := map[string]*sum{}
	for _, name := range names(st.Devices) {
		d := st.Devices[name]
		in, _, _ := strings.Cut(name, "/")
		s := sums[in]
		if s == nil {
			s = &sum{inlet: math.Inf(-1), flow: math.Inf(1), hottest: math.Inf(-1)}
			sums[in] = s
		}
		s.watts, s.inlet = s.watts+d.Watts, max(s.inlet, d.Inlet)
		if d.Flow != nil && *d.Free > 0 {
			s.air, s.flow = true, min(s.flow, *d.Flow / *d.Free)
		}
		for _, part := range names(d.Parts) {
			if at := d.Parts[part]; at > s.hottest {
				s.hottest, s.part = at, strings.TrimPrefix(name+"/"+part, in+"/")
			}
		}
	}
	first := "" // of the racks of the last row, which are alike
	for _, name := range names(sums) {
		s, row := sums[name], make([]string, 8)
		row[0], row[1], row[2] = name, kilowatts(s.watts), tenths(s.inlet)
		if s.air {
			row[3] = percent(s.flow)
		}
		if r := st.Racks[name]; r != nil {
			row[4] = tenths(r.Behind)
			if r.Door != nil {
				row[5] = kilowatts(*r.Door)
			}
		}
		if s.part != "" {
			row[6], row[7] = s.part, tenths(s.hottest)
		}
		if last := t[len(t)-1]; slices.Equal(last[1:], row[1:]) {
			last[0] = first + " to " + name
			continue
		}
		first, t = name, append(t, row)
	}
	return t
}

func names[V any](m map[string]V) []string { return slices.SortedFunc(maps.Keys(m), plant.Natural) }

// amperes writes those of each line that something is on.
func amperes(l plant.Lines) string {
	if l.Amps != nil {
		return fmt.Sprintf("%s %.1f", l.Line, *l.Amps)
	}
	var all []string
	for _, one := range l.Three {
		if one.Amps != nil {
			all = append(all, fmt.Sprintf("%s %.1f", one.Line, *one.Amps))
		}
	}
	return strings.Join(all, ", ")
}

// cooling counts the chillers that run.
func cooling(all []plant.ChillerStatus) (n int) {
	for _, c := range all {
		if c.Runs {
			n++
		}
	}
	return n
}
