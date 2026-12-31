// SPDX-License-Identifier: Apache-2.0

// Package command is the command line of updraft: it checks a plant, takes it to its rest, and runs a scenario on it.
package command

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	"github.com/spf13/cobra"

	"github.com/sineferro/updraft/plant"
	"github.com/sineferro/updraft/plant/plantfile"
)

// Main runs the command line of this process, and returns the code to exit with. stamp is the version that the build gave, or "".
func Main(stamp string) int { return program.Main(commands(), stamp) }

var badFile = program.Exit{Code: exitcode.Usage, Text: "usage error: a bad flag, or a file that is not there or is wrong"}

func commands() *cobra.Command {
	root := program.New("updraft", "Power and heat of a room full of machines",
		`Updraft works out which breaker opens and when, and how warm air and coolant get once something is lost.
It reads a plant from a file: feeds, rooms, racks, devices and loops of coolant.

check says whether a plant makes sense, and which of its numbers are invented. rest prints what goes on in it once nothing
changes any more, and run what becomes of it in a scenario. report writes a page about both
to hand on. The results are as good as the numbers in the file.`,
		program.Exits(checkCommand(), badFile),
		program.Exits(restCommand(),
			program.Exit{Code: exitcode.Done, Text: "the plant rests, and every breaker holds what it carries"},
			program.Exit{Code: exitcode.Findings, Text: "the plant comes to no rest, or a breaker carries more than its rating"},
			badFile),
		program.Exits(runCommand(), program.Exit{Code: exitcode.Done, Text: "the scenario is over, whatever happened in it"},
			program.Exit{Code: exitcode.Findings, Text: "the plant comes to no rest from which the scenario could start"},
			badFile),
		program.Exits(reportCommand(), program.Exit{Code: exitcode.Done, Text: "the page is written, whatever is on it"},
			program.Exit{Code: exitcode.Findings, Text: "the plant comes to no rest, so there is nothing to report"},
			badFile))
	root.PersistentPreRunE = program.NoneEmpty
	return root
}

// read makes the model of the plant in a file.
func read(path string) (*plant.Model, error) { return readBy(path, nil) }

// readBy is read with steps of another length in seconds than the file has, but for nil.
func readBy(path string, step *float64) (*plant.Model, error) {
	p, err := plantfile.ReadFile(path)
	if err != nil {
		return nil, exitcode.Usage.Of(err)
	}
	if step != nil {
		p.Step = step
	}
	m, err := plant.New(p)
	if err != nil {
		return nil, exitcode.Usage.Of(fmt.Errorf("%s: %w", path, err))
	}
	return m, nil
}

func writeJSON(w io.Writer, v any) error {
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	return e.Encode(v)
}

// numbers says where the numbers of a plant come from, in one line.
func numbers(m *plant.Model) string {
	counted := m.Origins()
	var parts []string
	for _, from := range slices.Sorted(maps.Keys(counted)) {
		parts = append(parts, fmt.Sprintf("%d %s", counted[from], from))
	}
	if len(parts) == 0 {
		parts = []string{"none"}
	}
	return fmt.Sprintf("numbers in the file: %s. Filled in by updraft, all invented: %d",
		strings.Join(parts, ", "), len(m.Filled()))
}

func checkCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "check FILE", Short: "Check a plant, and say which of its numbers are invented",
		Long: `Read the plant of a file, and refuse it if it is wrong, with the place. Then print how many things it has, where
its numbers come from, and each number that it leaves out with what updraft takes in its place. Those are invented.`,
		Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		m, err := read(args[0])
		if err != nil {
			return err
		}
		w := cmd.OutOrStdout()
		has := map[string]int{"feeds": written(m), "rooms": len(m.Rooms()), "devices": len(m.Devices()),
			"loops": len(m.Loops())}
		pdus := ""
		if n := len(m.PDUs()); n > 0 {
			has["pdus"], pdus = n, fmt.Sprintf(", PDUs %d", n)
		}
		if asJSON {
			return writeJSON(w, map[string]any{"has": has, "numbers": m.Origins(), "filled": m.Filled(),
				"unmoving": m.Unmoving()})
		}
		fmt.Fprintf(w, "%s: feeds %d%s, rooms %d, devices %d, loops %d\n%s\n", args[0], has["feeds"], pdus, has["rooms"],
			has["devices"], has["loops"], numbers(m))
		if still := m.Unmoving(); len(still) > 0 {
			fmt.Fprintf(w, "in no stage of the air, so these fans move none: %s\n", strings.Join(still, ", "))
		}
		rows := table{}
		for _, f := range m.Filled() {
			rows = append(rows, []string{"  " + f.Place, number(f.Is)})
		}
		return rows.write(w)
	}
	return cmd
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
