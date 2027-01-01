// SPDX-License-Identifier: Apache-2.0

package command

import (
	"errors"
	"fmt"

	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/spf13/cobra"

	"github.com/sineferro/updraft/plant"
)

// begins is the temperature from which a rest is looked for. What it finds does not depend on it.
const begins = 22 // C

func restCommand() *cobra.Command {
	var asJSON bool
	var from source
	cmd := &cobra.Command{Use: "rest --roost DIR PLANT", Short: "Print a plant as it is once nothing changes any more",
		Long: `Take a plant of a roost to its rest, and print what its feeds, rooms and loops do then. Each rack has one line,
with the warmest inlet of its devices, the least flow of air as a part of what the fans move with nothing in the way,
and the hottest part. A breaker has two times, by the two readings of its curve: they are two assumptions, and no bounds.
A load "as" another goes up and down, and warms the breaker as much as the steady other one. BRIDGES is how long a UPS goes on if
its feed is lost now.`,
		Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&asJSON, "json", false, "print JSON, with every device and part")
	from.flag(cmd)
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		l, err := from.read(args[0], nil)
		if err != nil {
			return err
		}
		m := l.m
		s, out, err := rest(m)
		if err != nil {
			return err
		}
		st, err := m.Status(s, out)
		if err != nil {
			return err
		}
		w := cmd.OutOrStdout()
		if asJSON {
			err = writeJSON(w, map[string]any{"status": st, "numbers": m.Origins(), "filled": l.filled})
		} else if err = status(w, st); err == nil {
			_, err = fmt.Fprintf(w, "\n%s\n", numbers(l))
		}
		if err != nil {
			return err
		}
		for _, name := range names(st.Feeds) {
			b := st.Feeds[name].Breaker
			switch {
			case b != nil && b.OutsidePoints:
				return exitcode.Findings.Of(fmt.Errorf("the curve of its breaker says nothing of what %s carries, and that is "+
					"above its rating", name))
			case b != nil && b.OpensEarly != nil:
				return exitcode.Findings.Of(fmt.Errorf("the breaker of %s opens under what it carries", name))
			}
		}
		return nil
	}
	return cmd
}

func rest(m *plant.Model) (plant.State, plant.Output, error) {
	s, out, err := m.Rest(m.Start(begins), nil)
	if errors.Is(err, plant.ErrNoRest) {
		err = exitcode.Findings.Of(err)
	}
	return s, out, err
}
