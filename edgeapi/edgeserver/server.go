// SPDX-License-Identifier: Apache-2.0

// Package edgeserver serves the edge of a device, as package edgeapi has it: the three calls, the one driver and its lease, the
// numbering of its steps, the refusals and the OpenAPI document. A program writes only its Device.
//
// The handler answers the paths below /v0/edge, and asks for the operator's tokens. A program that has an operator API of its
// own passes "/v0/edge" and "/v0/edge/" on to it from the same listener.
package edgeserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"reflect"

	"github.com/danielgtaylor/huma/v2"
	"github.com/sineferro/libhootl/api/operator"
	"github.com/sineferro/libhootl/clock"

	"github.com/sineferro/updraft/edgeapi"
)

// Device is a device that a plant can have a link to. Its methods are safe for concurrent use.
type Device interface {
	// Edge is what the device is, without the driver.
	Edge() edgeapi.Edge
	// Step gives the device a step that fits its Edge, and no repeat, one at a time. The Number of the answer is filled in for
	// it. Its context does not end when the driver gives up. If it fails, it must have changed nothing. A *edgeapi.Refusal
	// reaches the driver, and any other error is only logged.
	Step(ctx context.Context, in edgeapi.Step) (edgeapi.Stepped, error)
	// Linked is told who drives the device from now on, "" once nobody does. It is called before the first step of a driver.
	Linked(driver string)
}

// Config describes a server.
type Config struct {
	Device Device      // nil for a machine that has no edge, which is refused with the word no-edge
	Clock  clock.Clock // by which a driver is missed, nil for the real one
	Log    *slog.Logger
	// Info and Token say of the document what the program is, and what its token is. The zero values name updraft.
	Info  huma.Info
	Token string
	// Calls are the program's own, beside those of the edge, with their Groups.
	Calls  []operator.Call
	Groups []*huma.Tag
}

// Server serves one device.
type Server struct {
	device Device
	log    *slog.Logger
	seat   *edgeapi.Seat
	api    *operator.API
}

const group = "Edge"

// refusal is an operator.Refusal with what only one word has. The document has only what this type does.
type refusal struct {
	operator.Refusal
	Expected uint64 `json:"expected,omitzero" doc:"With 'out-of-step': the number that is expected."`
}

var reasons = map[string]operator.Reason{
	edgeapi.BadBody: {Status: http.StatusBadRequest, Word: edgeapi.BadBody, Text: "The call is not as it is to be: a wrong " +
		"form, another count of cords or circuits, or a number out of its range. `detail` has the place."},
	edgeapi.OtherDriver: {Status: http.StatusConflict, Word: edgeapi.OtherDriver,
		Text: "Somebody else drives the device, and was heard within the lease of 10 s."},
	edgeapi.OutOfStep: {Status: http.StatusConflict, Word: edgeapi.OutOfStep, Text: "The step is not the last again with the " +
		"same body, nor the next. `expected` has the number of the next."},
	edgeapi.NoEdge: {Status: http.StatusConflict, Word: edgeapi.NoEdge,
		Text: "The machine does not tell what a plant has to know."},
}

func refusals(words ...string) (all []operator.Reason) {
	for _, word := range words {
		all = append(all, reasons[word])
	}
	return all
}

// New makes a server. Close ends it.
func New(c Config) *Server {
	s := &Server{device: c.Device, log: c.Log}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	linked := func(string) {}
	if c.Device != nil {
		linked = c.Device.Linked
	}
	s.seat = edgeapi.NewSeat(c.Clock, edgeapi.Lease, linked)
	if c.Info.Title == "" {
		c.Info = huma.Info{Title: "updraft edge API", Version: "v0", Description: "What a plant and a device that lives in " +
			"another program tell each other.", License: &huma.License{Name: "Apache-2.0", Identifier: "Apache-2.0"}}
	}
	if c.Token == "" {
		c.Token = "The operator's token of the program."
	}
	s.api = operator.New(operator.Config{
		Info: c.Info, Token: c.Token, ReadOnly: "A token that may only read.",
		Groups:  append([]*huma.Tag{{Name: group, Description: "What the device is given and does."}}, c.Groups...),
		Calls:   append(s.calls(), c.Calls...),
		Names:   map[reflect.Type]string{reflect.TypeFor[refusal](): "Reason"},
		Refusal: refusal{},
		Refuse:  s.refuse,
	})
	return s
}

// Handler serves the calls to the tokens.
func (s *Server) Handler(t operator.Tokens) http.Handler { return s.api.Handler(t) }

// Document is the OpenAPI document of the calls.
func (s *Server) Document() any { return s.api.Document() }

// Close ends the wait for the lease.
func (s *Server) Close() { s.seat.Close() }

func (s *Server) refuse(err error) huma.StatusError {
	if no, is := errors.AsType[*edgeapi.Refusal](err); is {
		return refusal{operator.Refusal{Status: no.Status, Reason: no.Reason, Detail: no.Detail}, no.Expected}
	}
	s.log.Error("the device failed", "error", err)
	return operator.Refusal{Status: http.StatusInternalServerError, Reason: operator.InternalError}
}

func (s *Server) calls() []operator.Call {
	return []operator.Call{
		{
			Method: "GET", Path: "/v0/edge", ID: "edge", Group: group, Summary: "The device and its driver", Readers: true,
			Text: "Gives what the device is, and who drives it. It changes nothing.", Refuses: refusals(edgeapi.NoEdge),
			Do: operator.Gives(func(context.Context, *struct{}) (edgeapi.Edge, error) { return s.about() }),
		},
		{
			Method: "POST", Path: "/v0/edge/step", ID: "edge-step", Group: group, Summary: "A step", Size: edgeapi.MaxBody,
			Text: "Gives the device what it is given from now on, whole, and answers what it does. The first step of a driver " +
				"takes the device, whatever its number.",
			Refuses: refusals(edgeapi.BadBody, edgeapi.OtherDriver, edgeapi.OutOfStep, edgeapi.NoEdge),
			Example: `{"driver": "plant-7f3a", "number": 42, "seconds": 1, "power": [true, true], ` +
				`"air": {"temperature": 24.1, "sensor": 24.1, "told": true, "flow": 0.052}, ` +
				`"coolant": [{"temperature": 32, "told": true, "flow": 0.00015}]}`,
			Do: operator.Gives(func(ctx context.Context, in *operator.Body[edgeapi.Step]) (edgeapi.Stepped, error) {
				return s.step(ctx, in.Body)
			}),
		},
		{
			Method: "POST", Path: "/v0/edge/leave", ID: "edge-leave", Group: group, Summary: "Let go",
			Text: "Lets go of the device, if the driver has it. The device keeps its last values.", Size: edgeapi.MaxBody,
			Refuses: refusals(edgeapi.BadBody), Example: `{"driver": "plant-7f3a"}`,
			Do: operator.Does(func(_ context.Context, in *operator.Body[edgeapi.Leave]) error {
				s.seat.Leave(in.Body.Driver)
				return nil
			}),
		},
	}
}

func (s *Server) about() (edgeapi.Edge, error) {
	if s.device == nil {
		return edgeapi.Edge{}, edgeapi.Refuse(edgeapi.NoEdge, "")
	}
	of := s.device.Edge()
	s.seat.Held(&of)
	return of, nil
}

func (s *Server) step(ctx context.Context, in edgeapi.Step) (edgeapi.Stepped, error) {
	if s.device == nil {
		return edgeapi.Stepped{}, edgeapi.Refuse(edgeapi.NoEdge, "")
	}
	// A driver that gives up sends the same again, and then the answer has to be there.
	ctx = context.WithoutCancel(ctx)
	return s.seat.Step(s.device.Edge(), in, func() (edgeapi.Stepped, error) { return s.device.Step(ctx, in) })
}
