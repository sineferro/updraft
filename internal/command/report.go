// SPDX-License-Identifier: Apache-2.0

package command

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/spf13/cobra"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/scenario"
)

func reportCommand() *cobra.Command {
	var from source
	cmd := &cobra.Command{Use: "report --roost DIR PLANT [SCENARIO]",
		Short: "Write a page about a plant and a scenario, to hand on",
		Long: `Write a page in Markdown about a plant of a roost: what goes on in it at rest and, with a scenario, what happened
and how it ended. The page says which of the numbers are invented, and what it is not to be used for, so that it can be read
by somebody who has neither the roost nor updraft.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := from.read(args[0], nil)
			if err != nil {
				return err
			}
			m := l.m
			s, out, err := rest(m)
			if err != nil {
				return err
			}
			p := page{m: m, filled: l.filled, defaults: l.built.Defaults, plant: args[0]}
			if p.rest, err = m.Status(s, out); err != nil {
				return err
			}
			if len(args) == 2 {
				story, err := scenario.Read(args[1])
				if err != nil {
					return exitcode.Usage.Of(err)
				}
				p.runner = &runner{m: m, path: args[1], scenario: story}
				if err := p.runner.run(cmd, nil); err != nil {
					return err
				}
				if p.end, err = m.Status(p.runner.state, p.runner.out); err != nil {
					return err
				}
			}
			_, err = io.WriteString(cmd.OutOrStdout(), p.text())
			return err
		}}
	from.flag(cmd)
	return cmd
}

// page is a report. runner is nil for one without a scenario.
type page struct {
	m      *plant.Model
	filled []plant.Filled
	// defaults are the curves and dies that no file states, by device.
	defaults []string
	plant    string
	rest     plant.Status
	end      plant.Status // of the scenario
	runner   *runner
	strings.Builder
}

func (p *page) line(format string, args ...any) { fmt.Fprintf(p, format+"\n", args...) }

func (p *page) text() string {
	p.line("# Report on the plant `%s`\n", p.plant)
	p.line("Worked out by updraft, a small model of power and heat, from the numbers of it in its roost.")
	p.line("Nobody has compared it with this plant. It has %d feeds, %d rooms, %d devices and %d loops of coolant.",
		written(p.m), len(p.m.Rooms()),
		len(p.m.Devices()), len(p.m.Loops()))
	invented := p.m.Origins()[plant.Invented] + p.m.Origins()[plant.Unstated] + len(p.filled)
	p.line("**%d of its numbers are invented**, see [below](#what-is-invented).", invented)
	if p.runner != nil {
		p.line("\n## What happened\n")
		p.line("The scenario `%s`, which lasts %s. A `>` marks what it did, and the rest followed.\n", p.runner.path,
			p.runner.scenario.Lasts)
		p.table(p.runner.table())
		p.outcome(p.end)
		p.line("\n## How it ended")
		p.status(p.end)
	}
	p.line("\n## At rest, with nothing lost")
	p.status(p.rest)
	p.invented()
	p.limits()
	return p.String()
}

// outcome says in words what the end of a run is.
func (p *page) outcome(st plant.Status) {
	var open, dark []string
	for _, name := range names(st.Feeds) {
		if b := st.Feeds[name].Breaker; b != nil && b.Open {
			open = append(open, "`"+name+"`")
		}
	}
	for _, name := range names(st.Devices) {
		if !st.Devices[name].Live {
			dark = append(dark, name)
		}
	}
	p.line("")
	if len(open) == 0 {
		p.line("- No breaker is open at the end.")
	} else {
		p.line("- Open breakers at the end: %s.", strings.Join(open, ", "))
	}
	p.line("- %d of %d devices are dark at the end.", len(dark), len(st.Devices))
	back := map[string]bool{}
	for _, h := range p.runner.happened {
		if h.What == plant.DeviceDark && st.Devices[h.Of].Live {
			back[h.Of] = true
		}
	}
	if len(back) > 0 {
		p.line("- %d were dark for a while and are back. What ran on them is lost.", len(back))
	}
}

func (p *page) status(st plant.Status) {
	for _, t := range tables(st) {
		p.line("")
		p.table(t)
	}
	for _, line := range unanswered(st) {
		p.line("\n**%s**", line)
	}
}

func (p *page) table(t table) {
	columns := len(t[0])
	for i, row := range t {
		cells := append(slices.Clone(row), make([]string, columns-len(row))...)
		for n, cell := range cells {
			cells[n] = strings.ReplaceAll(strings.TrimSpace(cell), "|", "\\|")
		}
		p.line("| %s |", strings.Join(cells, " | "))
		if i == 0 {
			p.line("|%s", strings.Repeat("---|", columns))
		}
	}
}

func (p *page) invented() {
	p.line("\n## What is invented\n")
	p.line("The roost says of its numbers where they come from:\n")
	t := table{{"In the plant", "Invented", "Nobody said", "From elsewhere"}}
	for _, g := range p.m.Stated() {
		var others []string
		for _, from := range slices.Sorted(maps.Keys(g.By)) {
			if from != plant.Invented && from != plant.Unstated {
				others = append(others, fmt.Sprintf("%d %s", g.By[from], from))
			}
		}
		t = append(t, []string{"`" + g.Place + "`",
			some(g.By[plant.Invented]), some(g.By[plant.Unstated]), strings.Join(others, ", ")})
	}
	p.table(t)
	p.line("\nIt leaves these out, and they were filled in. All of them are invented:\n")
	at := ""
	for _, f := range p.filled {
		cut := strings.LastIndex(f.Place, "/")
		if in := f.Place[:cut]; in != at || at == "" {
			if at != "" {
				p.line("")
			}
			fmt.Fprintf(p, "- `%s/`: ", in)
			at = in
		} else {
			fmt.Fprint(p, ", ")
		}
		fmt.Fprintf(p, "%s %s", f.Place[cut+1:], number(f.Is))
	}
	p.line("")
	for _, line := range p.defaults {
		p.line("- `%s", strings.Replace(line, ": ", "`: ", 1))
	}
}

// some writes how many there are, and nothing for none.
func some(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func (p *page) limits() {
	air := ""
	if len(p.m.Rooms()) > 0 {
		air = "\n  How fast the air of a room warms hangs on leaks and stored heat that few halls know."
	}
	p.line(`
## What this is not to be used for

- **To design or approve** the wiring, the protection or the cooling of a real site, or for anything on which the safety of
  people hangs.
- **To plan by its times.** A breaker has two times, by two readings of its curve. They are assumptions and no bounds, and a
  real one may open before the first or after the second.%s
- **As evidence** that a program or a battery saves a real plant. It shows what follows from the numbers above, and no more.
- **For what it has not got:** faults, inrush, harmonics, power factor, and what a device does by itself once it is too hot.

What it is for: to see what comes first and what hangs on what, to find the numbers that decide, and to try software against
a feed that is lost. All that the model assumes is in the stand-ins of its documentation.`, air)
}
