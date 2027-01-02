// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sineferro/libhootl/api/endpoint"
	"github.com/sineferro/libhootl/api/eventlog"
	"github.com/sineferro/libhootl/api/operator"
	"github.com/sineferro/libhootl/cli/exitcode"
	"github.com/sineferro/libhootl/cli/program"
	libclock "github.com/sineferro/libhootl/clock"
	"github.com/sineferro/roost/format/roostdir"
	"github.com/sineferro/roost/platform/physics"
	"github.com/spf13/cobra"

	updraft "github.com/sineferro/updraft/device"
	"github.com/sineferro/updraft/edge"
	"github.com/sineferro/updraft/edgeapi"
	"github.com/sineferro/updraft/edgeapi/edgeserver"
	"github.com/sineferro/updraft/inside"
	"github.com/sineferro/updraft/plantapi"
)

const (
	longestPart = 1.0  // s, a longer step is worked out in parts
	instant     = 1e-9 // s, the shortest step, in which nothing warms
)

type deviceConfig struct {
	from     source
	endpoint endpoint.Config
	load     float64
}

func deviceCommand() *cobra.Command {
	var c deviceConfig
	cmd := &cobra.Command{Use: "device --roost DIR DEVICE", Short: "Work out one machine for a plant that is elsewhere",
		Args: cobra.ExactArgs(1),
		Long: `Work out a device of a roost, and serve its edge: what a plant in another program gives it, air, coolant and
power by cord, and what it does. It has no time but that of the plant's steps, and answers each with the mean of its
time. Each part is at the load of --load, but for one whose load is in watts, which draws none. It has no caps, and its
supplies neither trip nor go on without power. The calls are GET /v0/edge,
POST /v0/edge/step and /v0/edge/leave, beside status, clock and openapi.json.

It prints one line of JSON on stdout once it serves, as serve does.`}
	fl := cmd.Flags()
	c.from.flag(cmd)
	endpointFlags(fl, &c.endpoint)
	fl.Float64Var(&c.load, "load", 1, "the load of each part, from 0 to 1")
	cmd.MarkFlagsRequiredTogether("cert", "key")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return serveDevice(cmd.Context(), c, args[0], cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	return cmd
}

func serveDevice(ctx context.Context, c deviceConfig, name string, stdout, stderr io.Writer) error {
	program.OutliveReaders()
	m, err := readMachine(c, name)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	at := edgeserver.New(edgeserver.Config{Device: m, Log: log, Token: "The token of the file that `updraft device` " +
		"names as `tokenFile`.", Groups: []*huma.Tag{{Name: groupRun, Description: "The service and its time."}},
		Calls: m.calls()})
	defer at.Close()
	c.endpoint.Log = log
	server, err := open(c.endpoint)
	if err != nil {
		return err
	}
	defer server.Close()
	json.NewEncoder(stdout).Encode(server.Ready()) //nolint:errcheck,gosec // it serves on without a reader
	return server.Serve(ctx, at.Handler(server.Tokens()))
}

// machine is a device by itself, as an edgeserver.Device.
type machine struct {
	run   string
	from  *physics.Device
	model *updraft.Device
	load  float64

	mu     sync.Mutex
	state  *inside.State // nil until the first step
	now    time.Time
	number uint64 // of the last step
}

func readMachine(c deviceConfig, name string) (*machine, error) {
	if c.from.roost == "" {
		return nil, exitcode.Usagef("--roost says where the device is")
	}
	if !(c.load >= 0 && c.load <= 1) {
		return nil, exitcode.Usagef("--load is from 0 to 1")
	}
	r, err := roostdir.Open(c.from.roost)
	if err != nil {
		return nil, exitcode.Usage.Of(err)
	}
	defer r.Close()
	m := &machine{run: eventlog.New(1, func(*struct{}, uint64) {}).Run(), load: c.load, now: libclock.Real().Now().UTC()}
	if m.from, err = r.Device(name); err != nil {
		return nil, exitcode.Usage.Of(err)
	}
	if m.model, err = updraft.New(m.from); err != nil {
		return nil, exitcode.Usage.Of(errors.New(name + ": " + err.Error()))
	}
	return m, nil
}

// Edge is what the machine is.
func (m *machine) Edge() edgeapi.Edge {
	m.mu.Lock()
	defer m.mu.Unlock()
	of := edgeapi.Edge{Run: m.run, Mode: edgeapi.Driven, Now: m.now, Cords: []string{}, Circuits: len(m.from.Coolant)}
	for _, f := range m.from.Feeds {
		of.Cords = append(of.Cords, f.Name)
	}
	return of
}

// Linked has nothing to keep off, as only its driver does anything to a machine by itself.
func (m *machine) Linked(string) {}

// input is what package inside is told, as a plant tells a device of its own.
func (m *machine) input(asked edgeapi.Step) inside.Input {
	live := slices.Contains(asked.Power, true)
	all := func(n int, is bool) []bool { return slices.Repeat([]bool{is}, n) }
	in := inside.Input{PartOn: all(len(m.from.Parts), live), MoverOn: all(len(m.from.Movers), live),
		SupplyOn: all(len(m.from.Supplies), false), Edge: asked.Edge(),
		Cap: slices.Repeat([]float64{math.Inf(1)}, len(m.from.Parts))}
	for i, s := range m.from.Supplies {
		in.SupplyOn[i] = asked.Power[s.Feed]
	}
	for _, p := range m.from.Parts {
		load := m.load
		if p.Idle == 0 && p.Busy == 1 { // its load is its draw in watts
			load = 0
		}
		in.Load = append(in.Load, load)
	}
	for _, mover := range m.from.Movers {
		speed := 1.0
		if mover.Curve != nil {
			speed = inside.ByCurve
		}
		in.Speed = append(in.Speed, speed)
	}
	return in
}

// Step passes the time of a step with what it is given, and answers the mean of that time.
func (m *machine) Step(_ context.Context, asked edgeapi.Step) (edgeapi.Stepped, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in := m.input(asked)
	var state inside.State
	if m.state != nil {
		state = *m.state
	} else if rested, _, err := m.model.Rest(in); err == nil {
		state = rested
	} else {
		state = m.model.Start(asked.Air.Temperature)
	}
	parts := max(1, int(math.Ceil(asked.Seconds/longestPart)))
	length := max(asked.Seconds/float64(parts), instant)
	var mean edge.Out
	for i := range parts {
		next, out, err := m.model.Step(state, in, length)
		if err != nil {
			return edgeapi.Stepped{}, edgeapi.Refuse(edgeapi.BadBody, err.Error())
		}
		state = next
		average(&mean, out.Edge, i+1)
	}
	// A step of no length tells what the machine does with what it is given now, and warms nothing.
	if asked.Seconds >= instant {
		m.state = &state
		m.now = m.now.Add(time.Duration(float64(asked.Seconds * float64(time.Second))))
	}
	m.number = asked.Number
	return edgeapi.Stepped{Now: m.now, Mode: edgeapi.Driven, Out: edgeapi.OutOf(mean)}, nil
}

// average takes the nth of the outputs of equal parts of a step into their mean.
func average(mean *edge.Out, one edge.Out, n int) {
	if n == 1 {
		mean.Feeds, mean.Coolant = make([]float64, len(one.Feeds)), make([]edge.Branch, len(one.Coolant))
	}
	add := func(to *float64, x float64) { *to += float64((x - *to) / float64(n)) }
	for i := range one.Feeds {
		add(&mean.Feeds[i], one.Feeds[i])
	}
	add(&mean.Exhaust, one.Exhaust)
	add(&mean.Shed, one.Shed)
	add(&mean.Speed, one.Speed)
	for i := range one.Coolant {
		add(&mean.Coolant[i].Heat, one.Coolant[i].Heat)
		add(&mean.Coolant[i].Passes, one.Coolant[i].Passes)
	}
}

const groupRun = "Run"

// calls are those of the program beside the edge.
func (m *machine) calls() []operator.Call {
	return []operator.Call{
		{
			Method: "GET", Path: "/v0/openapi.json", ID: "openapi", Group: groupRun, Summary: "This document",
			Text: "Gives the OpenAPI document of the API as this program has it.", Readers: true, Do: operator.Reference(),
		},
		{
			Method: http.MethodGet, Path: "/v0/status", ID: "status", Group: groupRun, Summary: "The service", Readers: true,
			Text: "Gives the run, the time and the number of the last step.",
			Do: operator.Gives(func(context.Context, *struct{}) (plantapi.Status, error) {
				m.mu.Lock()
				defer m.mu.Unlock()
				return plantapi.Status{Run: m.run, Mode: plantapi.Driven, Now: m.now, Valid: true, Why: []string{},
					StandIns: []string{}, Step: m.number}, nil
			}),
		},
		{
			Method: http.MethodGet, Path: "/v0/clock", ID: "clock", Group: groupRun, Summary: "The time", Readers: true,
			Text: "Gives the time, which passes by the steps alone.",
			Do: operator.Gives(func(context.Context, *struct{}) (plantapi.Clock, error) {
				m.mu.Lock()
				defer m.mu.Unlock()
				return plantapi.Clock{Now: m.now}, nil
			}),
		},
	}
}
