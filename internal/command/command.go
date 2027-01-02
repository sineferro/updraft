// SPDX-License-Identifier: Apache-2.0

// Package command is the command line of updraft: it checks a plant, takes it to its rest, and runs a scenario on it.
package command

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	"github.com/sineferro/libhootl/process/watch"
	"github.com/sineferro/roost/format/plantfile"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/spf13/cobra"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/fromroost"
)

// Main runs the command line of this process, and returns the code to exit with. stamp is the version that the build gave, or "".
func Main(stamp string) int { return program.Main(commands(), stamp) }

var badFile = program.Exit{Code: exitcode.Usage,
	Text: "usage error: a bad flag, or a roost or file that is not there or is wrong"}

func commands() *cobra.Command {
	root := program.New("updraft", "Power and heat of a room full of machines",
		`Updraft works out which breaker opens and when, and how warm air and coolant get once something is lost.
It reads a plant from a roost: feeds, halls, racks, devices and loops of coolant.

check says whether a plant makes sense, and which of its numbers are invented. rest prints what goes on in it once nothing
changes any more, and run what becomes of it in a scenario. report writes a page about both
to hand on. serve runs a plant, and device one machine that a plant elsewhere has a link to.
The results are as good as the numbers in the roost.

`+watch.Help("updraft"),
		program.Exits(checkCommand(), badFile),
		program.Exits(restCommand(),
			program.Exit{Code: exitcode.Done, Text: "the plant rests, and every breaker holds what it carries"},
			program.Exit{Code: exitcode.Findings, Text: "the plant comes to no rest, or a breaker carries more than its rating"},
			badFile),
		program.Exits(runCommand(), program.Exit{Code: exitcode.Done, Text: "the scenario is over, whatever happened in it"},
			program.Exit{Code: exitcode.Findings, Text: "the plant comes to no rest from which the scenario could start"},
			badFile),
		program.Exits(serveCommand(), program.Exit{Code: exitcode.Done, Text: "it was stopped by a signal"}, badFile,
			program.Exit{Code: exitcode.Refused, Text: "a file of a secret can be read by others"}),
		program.Exits(deviceCommand(), program.Exit{Code: exitcode.Done, Text: "it was stopped by a signal"}, badFile,
			program.Exit{Code: exitcode.Refused, Text: "a file of a secret can be read by others"}),
		program.Exits(reportCommand(), program.Exit{Code: exitcode.Done, Text: "the page is written, whatever is on it"},
			program.Exit{Code: exitcode.Findings, Text: "the plant comes to no rest, so there is nothing to report"},
			badFile))
	root.PersistentPreRunE = program.NoneEmpty
	return root
}

// loaded is a plant of a roost: its model, what was made of it, and each number of it that nobody states.
type loaded struct {
	m      *plant.Model
	built  *fromroost.Built
	filled []plant.Filled
	// resolved is the plant as the roost resolved it.
	resolved *plantfile.Plant
}

// source is the roost that a command reads its plant from.
type source struct{ roost string }

func (s *source) flag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&s.roost, "roost", "", "the directory of the roost that has the plant")
}

// read makes the model of a plant of the roost, with steps of another length in seconds than its own, but for nil.
func (s *source) read(name string, step *float64, linked ...string) (loaded, error) {
	var l loaded
	if s.roost == "" {
		return l, exitcode.Usagef("--roost says where the plant is")
	}
	r, err := roostdir.Open(s.roost)
	if err != nil {
		return l, exitcode.Usage.Of(err)
	}
	resolved, err := r.Plant(name, nil)
	if err != nil {
		return l, exitcode.Usage.Of(err)
	}
	l.resolved = resolved
	if l.built, err = fromroost.Build(resolved, linked...); err != nil {
		return l, exitcode.Usage.Of(fmt.Errorf("%s: %w", name, err))
	}
	l.m, l.filled = l.built.Model, l.built.Filled
	if step != nil {
		if err := l.built.WithStep(*step); err != nil {
			return l, exitcode.Usage.Of(fmt.Errorf("%s: %w", name, err))
		}
		l.m, l.filled = l.built.Model, l.built.Filled
	}
	return l, nil
}

func writeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}

// numbers says where the numbers of a plant come from, in one line.
func numbers(l loaded) string {
	counted := l.m.Origins()
	var parts []string
	for _, from := range slices.Sorted(maps.Keys(counted)) {
		parts = append(parts, fmt.Sprintf("%d %s", counted[from], from))
	}
	if len(parts) == 0 {
		parts = []string{"none"}
	}
	return fmt.Sprintf("numbers in the roost: %s. Filled in where it says none, all invented: %d",
		strings.Join(parts, ", "), len(l.filled))
}

func checkCommand() *cobra.Command {
	var asJSON bool
	var from source
	cmd := &cobra.Command{Use: "check --roost DIR PLANT", Short: "Check a plant, and say which of its numbers are invented",
		Long: `Read a plant of a roost, and refuse it if it is wrong, with the place. Then print how many things it has, where
its numbers come from, and each number that the plant, its halls and its racks leave out, with what is taken in its place.
Those are invented. What the files of devices and of platforms leave out is listed once for each of them,
not for each machine, with flows in m3/s. It also says where circuits of coolant were paired with loops and what
no loop can cool, each with the number of units meant, and which devices take the air of the room and not that of their
aisle.`,
		Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	from.flag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		l, err := from.read(args[0], nil)
		if err != nil {
			return err
		}
		m, w := l.m, cmd.OutOrStdout()
		burst, err := burstAtRest(m)
		if err != nil {
			return err
		}
		has := map[string]int{"feeds": written(m), "rooms": len(m.Rooms()), "devices": len(m.Devices()),
			"loops": len(m.Loops())}
		pdus := ""
		if n := len(m.PDUs()); n > 0 {
			has["pdus"], pdus = n, fmt.Sprintf(", PDUs %d", n)
		}
		if asJSON {
			told := map[string]any{"has": has, "numbers": m.Origins(), "filled": l.filled,
				"unmoving": m.Unmoving(), "paired": l.built.Paired, "uncooled": l.built.Uncooled, "aside": l.built.Aside,
				"defaults": l.built.Defaults}
			if len(burst) > 0 {
				told["burst"] = burst
			}
			return writeJSON(w, told)
		}
		fmt.Fprintf(w, "%s: feeds %d%s, rooms %d, devices %d, loops %d\n%s\n", args[0], has["feeds"], pdus, has["rooms"],
			has["devices"], has["loops"], numbers(l))
		if still := m.Unmoving(); len(still) > 0 {
			fmt.Fprintf(w, "in no stage of the air, so these fans move none: %s\n", strings.Join(still, ", "))
		}
		for _, e := range burst {
			fmt.Fprintf(w, "at rest the containment of %s gives way, at %s Pa, and the aisle is open\n", e.Of, number(e.Pressure))
		}
		for _, said := range slices.Concat(l.built.Paired, l.built.Uncooled) {
			fmt.Fprintln(w, said)
		}
		for _, line := range slices.Concat(l.built.Aside, l.built.Defaults) {
			fmt.Fprintln(w, line)
		}
		rows := table{}
		for _, f := range l.filled {
			rows = append(rows, []string{"  " + f.Place, number(f.Is)})
		}
		return rows.write(w)
	}
	return cmd
}

// burstAtRest has each containment that does not hold at rest. Only a plant with one that can give way is taken to its rest,
// and one that has no rest says nothing of them.
func burstAtRest(m *plant.Model) (burst []plant.Event, err error) {
	if !m.Holds() {
		return nil, nil
	}
	_, out, err := m.Rest(m.Start(begins), nil)
	if errors.Is(err, plant.ErrNoRest) {
		return nil, nil
	}
	for _, e := range out.Events {
		if e.What == plant.AisleBurst {
			burst = append(burst, e)
		}
	}
	return burst, err
}

// written counts the feeds that a file names, without what PDUs are made of.
func written(m *plant.Model) int {
	made := 0
	for _, name := range m.Feeds() {
		if !strings.Contains(name, "/") {
			made++
		}
	}
	return made - len(m.PDUs())
}
